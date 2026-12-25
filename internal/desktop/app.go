// Package desktop is the window of Vocals. It shares the worker pools with the
// terminal, so both write the same files.
package desktop

import (
	"context"
	"image"
	"image/color"
	"os"
	"os/signal"
	"runtime"
	"syscall"

	"github.com/guigui-gui/guigui"
	bw "github.com/guigui-gui/guigui/basicwidget"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"github.com/linuxmatters/jive-vocals/internal/appearance"
	"github.com/linuxmatters/jive-vocals/internal/locale"
	"github.com/nicksnyder/go-i18n/v2/i18n"
)

type workspace int

const (
	analysing workspace = iota
	polishing
)

// app is the root widget. It owns the list that both workspaces share.
type app struct {
	guigui.DefaultWidget
	ctx     context.Context
	version string
	paths   []string    // From the command line.
	dark    <-chan bool // The Linux desktop's preference. Nil elsewhere.
	speaks  interfaceLanguage

	recordings []*recording
	run        *run // Nil while nothing works.
	selected   int
	generation int // Counts the changes to the list.
	arrivals   chan []candidate
	checking   int // The groups of files that Vocals still reads.
	problems   []problem
	chooser    fileChooser

	mode     workspace
	ring     focusRing
	tabs     [2]control
	language languagePicker
	help     helpPanel
	helps    tipped
	quits    tipped
	main     control // The action of the workspace.
	retry    control
	leaving  quitPanel
	add      tipped
	choose   control
	dismiss  tipped
	list     recordingList
	panel    bw.Panel
	detail   detail
	covered  bool // At the last tick, so that Esc closes only one thing.
	opened   bool
	done     bool
}

// tipped is a button with only an icon, and a tooltip with its name.
type tipped struct {
	control
	tip bw.TooltipArea
}

// Run opens the window with the files in the list, and returns when it closes.
// It also reports whether the window opened at all.
func Run(version string, paths []string) (opened bool, err error) {
	if err := setAppIcon(); err != nil {
		return false, err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	v := &app{ctx: ctx, version: version, paths: paths, arrivals: make(chan []candidate)}
	v.list.app, v.detail.app, v.leaving.app = v, v, v
	if runtime.GOOS == "linux" {
		// Without a preference Guigui runs gsettings to find the mode. Start
		// dark and let the desktop portal change it. macOS needs neither.
		ebiten.SetPreferredColorMode(ebiten.ColorModeDark)
		v.dark = appearance.Watch(ctx)
	}
	ebiten.SetWindowClosingHandled(true) // The window can ask first.
	err = guigui.Run(v, &guigui.RunOptions{
		Title:          appName,
		RunGameOptions: &ebiten.RunGameOptions{X11ClassName: "jive-vocals", X11InstanceName: "jive-vocals"},
		WindowSize:     image.Pt(1150, 760), WindowMinSize: image.Pt(940, 560), AppScale: 1.125,
	})
	cancel()
	if v.run != nil { // The workers remove their temporary files first.
		<-v.run.over
	}
	return v.opened, err
}

const appName = "Jive Vocals"

func (v *app) Tick(c *guigui.Context, _ *guigui.WidgetBounds) error {
	v.opened = true
	if v.done || v.ctx.Err() != nil {
		return ebiten.Termination
	}
	if ebiten.IsWindowBeingClosed() {
		v.quit()
	}
	v.follow()
	select {
	case dark := <-v.dark:
		mode := ebiten.ColorModeLight
		if dark {
			mode = ebiten.ColorModeDark
		}
		c.SetPreferredColorMode(mode)
	default:
	}
	select {
	case group := <-v.arrivals:
		v.checking--
		v.receive(group)
	default:
	}
	v.takeDrop()
	defer func() { v.covered = v.hidden() }()
	if v.chooser.pending != nil {
		select {
		case apply := <-v.chooser.pending:
			v.chooser.pending = nil
			apply()
			guigui.RequestRebuild()
		default:
		}
		return nil
	}
	if menu := &v.language.menu; menu.IsOpen() && !c.IsFocusedOrHasFocusedDescendant(menu) {
		c.SetFocused(menu, true) // Or the menu gets no keys.
	}
	if !v.language.menu.IsOpen() &&
		(inpututil.IsKeyJustPressed(ebiten.KeyF1) || v.help.popup.IsOpen() && inpututil.IsKeyJustPressed(ebiten.KeyEscape)) {
		v.toggleHelp()
	}
	if commandKey() && letterPressed(ebiten.KeyQ) {
		v.quit()
		return nil
	}
	if v.front() {
		v.shortcuts()
		v.ring.keys(c)
	}
	return nil
}

func (v *app) shortcuts() {
	if commandKey() {
		switch {
		case letterPressed(ebiten.KeyO):
			v.chooseFiles()
		case inpututil.IsKeyJustPressed(ebiten.KeyDigit1):
			v.show(analysing)
		case inpututil.IsKeyJustPressed(ebiten.KeyDigit2):
			v.show(polishing)
		}
		return
	}
	v.list.keys()
}

func (v *app) show(mode workspace) {
	v.mode = mode
	guigui.RequestRebuild()
}

// hidden reports that something covers the screen, so its keys must wait.
func (v *app) hidden() bool {
	return v.chooser.pending != nil || v.help.popup.IsOpen() || v.language.menu.IsOpen() || v.leaving.popup.IsOpen()
}

func (v *app) front() bool { return !v.covered && !v.hidden() }

func (v *app) WriteStateKey(_ *guigui.Context, k *guigui.StateKeyWriter) {
	k.WriteInt(v.generation)
	k.WriteInt(v.selected)
	k.WriteInt(v.checking)
	k.WriteInt(int(v.mode))
	k.WriteString(v.speaks.code())
	k.WriteBool(v.chooser.pending != nil)
	k.WriteBool(v.help.popup.IsOpen())
	k.WriteBool(v.language.menu.IsOpen())
	k.WriteBool(v.leaving.popup.IsOpen())
	v.ring.writeStateKey(k)
}

func (v *app) Build(c *guigui.Context, a *guigui.ChildAdder) error {
	if v.speaks.desktop == "" {
		v.speaks.begin(c)
		v.check(v.paths)
	}
	usePalette(c.ColorMode())
	useFace(c, v.speaks.code())
	c.SetPassthrough(v, v.chooser.pending != nil)
	v.ring.reset()
	v.buildBar(a)
	if len(v.recordings) == 0 {
		v.choose.look, v.choose.glyph, v.choose.text, v.choose.act = primary, "folder", locale.Say(i18n.Message{
			ID:          "choose-recordings",
			Description: "A button. It opens the file chooser.",
			Other:       "Choose recordings",
		}), v.chooseFiles
		if v.checking == 0 {
			v.ring.add(a, &v.choose)
		}
	} else {
		v.add.glyph = "add"
		v.addTipped(a, &v.add, withKeys(locale.Say(addText), commandName()+"O"), v.chooseFiles)
		a.AddWidget(&v.panel)
		v.panel.SetContent(&v.list)
		v.panel.SetContentConstraints(bw.PanelContentConstraintsFixedWidth)
		v.ring.field(&v.list)
		a.AddWidget(&v.detail)
		if o := v.trouble(); o != nil {
			v.retry.text = locale.Say(i18n.Message{ID: "try-again", Other: "Try again"})
			v.ring.add(a, &v.retry)
		}
	}
	if len(v.problems) != 0 {
		v.dismiss.glyph, v.dismiss.look = "cancel", quiet
		v.addTipped(a, &v.dismiss, locale.Say(i18n.Message{
			ID:          "dismiss",
			Description: "A tip on the button that closes a message.",
			Other:       "Dismiss",
		}), v.dismissProblems)
	}
	v.buildHelp(a)
	v.buildLeaving(a)
	return nil
}

// trouble returns the problem of the selected recording in the workspace, and
// prepares the button for another try. Nil means that all is well.
func (v *app) trouble() *outcome {
	rec := v.recordings[v.selected]
	o := rec.outcome(v.mode)
	if o.err == "" || len(v.problems) != 0 { // The notice covers its place.
		return nil
	}
	v.retry.act = nil
	if v.run == nil {
		v.retry.act = func() { v.start([]*recording{rec}) }
	}
	return o
}

func (v *app) addTipped(a *guigui.ChildAdder, t *tipped, tip string, act func()) {
	t.act = act
	v.ring.add(a, &t.control)
	a.AddWidget(&t.tip)
	t.tip.SetText(tip)
}

func (v *app) placeTipped(l *guigui.ChildLayouter, t *tipped, r image.Rectangle) {
	v.ring.place(l, &t.control, r)
	l.LayoutWidget(&t.tip, r)
}

// A plan divides the window. Layout and Draw both use it.
type plan struct {
	bar, list, body, notice image.Rectangle
}

func (v *app) plan(c *guigui.Context, app image.Rectangle) plan {
	u := bw.UnitSize(c)
	var p plan
	p.bar, p.body = app, app
	p.bar.Max.Y = app.Min.Y + 9*u/4
	p.body.Min.Y = p.bar.Max.Y
	if n := v.noticeLines(); n != 0 {
		p.notice = app
		p.notice.Min.Y = app.Max.Y - noticeHeight(n, u)
		p.body.Max.Y = p.notice.Min.Y
	}
	if len(v.recordings) != 0 {
		p.list = p.body
		p.list.Max.X = app.Min.X + max(11*u, min(16*u, 3*app.Dx()/10))
		p.body.Min.X = p.list.Max.X
	}
	return p
}

func (v *app) Layout(c *guigui.Context, b *guigui.WidgetBounds, l *guigui.ChildLayouter) {
	u := bw.UnitSize(c)
	p := v.plan(c, b.Bounds())
	v.layoutBar(c, l, p.bar)
	if len(v.recordings) == 0 {
		mid := p.body.Min.Add(p.body.Size().Div(2))
		half := wide(c, 8*u, &v.choose) / 2
		v.ring.place(l, &v.choose, image.Rect(mid.X-half, mid.Y+3*u, mid.X+half, mid.Y+9*u/2))
	} else {
		head := p.list
		head.Max.Y = head.Min.Y + 2*u
		v.placeTipped(l, &v.add, image.Rect(head.Max.X-7*u/4, head.Min.Y+3*u/8, head.Max.X-u/2, head.Min.Y+13*u/8))
		rows := p.list
		rows.Min.Y, rows.Max.X = head.Max.Y, rows.Max.X-1
		l.LayoutWidget(&v.panel, rows)
		l.LayoutWidget(&v.detail, p.body)
		if o := v.trouble(); o != nil {
			at := v.detail.troubleAt(o, p.body, u)
			v.ring.place(l, &v.retry, image.Rect(at.Max.X-wide(c, 5*u, &v.retry), at.Min.Y, at.Max.X, at.Min.Y+5*u/4))
		}
	}
	if n := p.notice; !n.Empty() {
		v.placeTipped(l, &v.dismiss, image.Rect(n.Max.X-7*u/4, n.Min.Y+u/4, n.Max.X-u/2, n.Min.Y+3*u/2))
	}
	if v.leaving.popup.IsOpen() {
		half := v.leaving.Measure(c, guigui.Constraints{}).Div(2)
		mid := b.Bounds().Min.Add(b.Bounds().Size().Div(2))
		l.LayoutWidget(&v.leaving.popup, image.Rectangle{Min: mid.Sub(half), Max: mid.Add(half)})
	}
	if v.help.popup.IsOpen() {
		size := v.help.Measure(c, guigui.Constraints{})
		at := image.Pt(p.bar.Max.X-u/2-size.X, p.bar.Max.Y)
		l.LayoutWidget(&v.help.popup, image.Rectangle{Min: at, Max: at.Add(size)})
	}
}

func (v *app) Draw(ctx *guigui.Context, b *guigui.WidgetBounds, dst *ebiten.Image) {
	c := newCanvas(ctx, dst)
	u, p := c.u, v.plan(ctx, b.Bounds())
	c.fill(b.Bounds(), theme.paper)
	c.fill(p.bar, theme.chrome)
	if len(v.recordings) == 0 {
		v.drawEmpty(c, p.body)
	} else {
		c.fill(p.list, theme.chrome)
		c.fill(image.Rect(p.list.Max.X-1, p.list.Min.Y, p.list.Max.X, p.list.Max.Y), theme.line)
		count := locale.Say(i18n.Message{
			ID:    "recordings-in-the-list",
			One:   "{{.Count}} recording",
			Other: "{{.Count}} recordings",
		}, locale.With{"Count": len(v.recordings)})
		c.put(c.fit(count, 1, true, p.list.Dx()-3*u), p.list.Min.X+3*u/4, p.list.Min.Y+u, 1, theme.ink, true, text.AlignStart)
	}
	c.fill(image.Rect(p.bar.Min.X, p.bar.Max.Y-1, p.bar.Max.X, p.bar.Max.Y), theme.line)
	v.drawBar(c, p.bar)
	if !p.notice.Empty() {
		v.drawNotice(c, p.notice)
	}
	v.ring.draw(c)
}

// drawEmpty shows that the whole window takes recordings.
func (v *app) drawEmpty(c canvas, r image.Rectangle) {
	u := c.u
	mid := r.Min.Add(r.Size().Div(2))
	roomy := r.Dy() >= 16*u // A full notice leaves less in the smallest window.
	c.dashes(r.Inset(u), theme.subtle)
	if roomy {
		drawAppIcon(c.dst, mid.Sub(image.Pt(0, 11*u/2)), 7*u/2)
	}
	c.put(appName, mid.X, mid.Y-5*u/2, 2.4, theme.ink, true, text.AlignCenter)
	title, hint := locale.Say(i18n.Message{
		ID:    "drop-recordings-here",
		Other: "Drop recordings here",
	}), locale.Say(i18n.Message{
		ID:          "drop-hint",
		Description: "Under the text \"Drop recordings here\", and above the button \"Choose recordings\".",
		Other:       "One file for each voice. Vocals never changes the files that you add.",
	})
	if v.checking != 0 {
		title, hint = locale.Say(i18n.Message{
			ID:    "reading-the-files",
			Other: "Reading the files",
		}), ""
	}
	c.put(title, mid.X, mid.Y-u/4, 1.4, theme.ink, false, text.AlignCenter)
	c.note(hint, mid.X, mid.Y+5*u/4, r.Dx()-6*u, theme.subtle, text.AlignCenter)
	if !roomy {
		return
	}
	version := locale.Say(i18n.Message{ID: "version", Other: "Version {{.Version}}"}, locale.With{"Version": v.version})
	c.put(version, mid.X, r.Max.Y-2*u, 1, theme.subtle, false, text.AlignCenter)
}

func label(t *bw.Text, value string, clr color.Color, scale float64, bold bool) {
	var style bw.TextStyle
	style.SetBold(bold)
	style.SetColor(clr)
	style.SetTabular(true)
	t.SetBaseStyle(&style)
	t.SetScale(scale)
	t.SetVerticalAlign(bw.VerticalAlignMiddle)
	t.SetValue(value)
}
