// Package desktop is the window of Vocals. It shares the worker pools with the
// terminal, so both write the same files.
package desktop

import (
	"context"
	"image"
	"image/color"
	"math"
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

// passes is how many times a run in the workspace reads each recording.
func (m workspace) passes() float64 {
	if m == polishing {
		return float64(passes)
	}
	return 1
}

// app is the root widget. It owns the list that both workspaces share.
type app struct {
	guigui.DefaultWidget
	ctx     context.Context
	version string
	paths   []string    // From the command line.
	dark    <-chan bool // The Linux desktop's preference. Nil elsewhere.
	speaks  interfaceLanguage

	recordings []*recording
	run        *run  // Nil while nothing works.
	line       glide // How far the whole run is.
	selected   int
	generation int // Counts the changes to the list.
	arrivals   chan []candidate
	checking   int // The groups of files that Vocals still reads.
	problems   []problem
	chooser    fileChooser

	mode     workspace
	ring     focusRing
	tabs     [2]tipped
	language languagePicker
	help     helpPanel
	helps    tipped
	quits    tipped
	main     control // The action of the workspace.
	leaving  quitPanel
	add      tipped
	delivery delivery
	choose   control
	dismiss  tipped
	panel    bw.Panel
	lanes    lanes
	intro    int  // The steps since the empty window opened.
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
	v.lanes.app, v.leaving.app = v, v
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
		WindowSize:     image.Pt(1280, 820), WindowMinSize: image.Pt(1024, 640), AppScale: 1.25,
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
	if len(v.recordings) == 0 && v.intro < opening {
		v.intro++
		guigui.RequestRedraw(v)
	} else if v.run != nil {
		v.line.follow(v.run.done(), steady)
		guigui.RequestRedraw(v)
	}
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
	v.delivery.tick(v, c)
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
		case letterPressed(ebiten.KeyC):
			v.lanes.copy()
		case inpututil.IsKeyJustPressed(ebiten.KeyDigit1):
			v.show(analysing)
		case inpututil.IsKeyJustPressed(ebiten.KeyDigit2):
			v.show(polishing)
		}
		return
	}
	v.lanes.keys()
}

func (v *app) show(mode workspace) {
	v.mode = mode
	guigui.RequestRebuild()
}

// hidden reports that something covers the screen, so its keys must wait.
func (v *app) hidden() bool {
	return v.chooser.pending != nil || v.help.popup.IsOpen() || v.language.menu.IsOpen() || v.leaving.popup.IsOpen()
}

func (v *app) front() bool { return !v.covered && !v.hidden() && !v.delivery.moving() }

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
	k.WriteBool(v.delivery.moving())
	v.ring.writeStateKey(k)
}

func (v *app) Build(c *guigui.Context, a *guigui.ChildAdder) error {
	if runtime.GOOS == "linux" {
		// Without a preference Guigui runs gsettings or xfconf-query.
		c.SetPreferredKeyBindingMode(guigui.KeyBindingModeControlDefault)
	}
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
		a.AddWidget(&v.panel)
		v.panel.SetContent(&v.lanes)
		v.panel.SetContentConstraints(bw.PanelContentConstraintsFixedWidth)
		v.ring.field(&v.lanes)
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
	bar, body, notice image.Rectangle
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
		v.lanes.room = p.body.Dy()
		l.LayoutWidget(&v.panel, p.body)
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
	p := v.plan(ctx, b.Bounds())
	c.fill(b.Bounds(), theme.paper)
	c.fill(p.bar, theme.chrome)
	if len(v.recordings) == 0 {
		v.drawEmpty(c, p.body)
	}
	c.fill(image.Rect(p.bar.Min.X, p.bar.Max.Y-1, p.bar.Max.X, p.bar.Max.Y), theme.line)
	v.drawBar(c, p.bar)
	v.drawRun(c, p.bar)
	if !p.notice.Empty() {
		v.drawNotice(c, p.notice)
	}
	v.ring.draw(c)
}

// drawRun shows how far the whole run is, along the lower edge of the bar.
func (v *app) drawRun(c canvas, bar image.Rectangle) {
	if v.run != nil {
		c.sweep(image.Rect(bar.Min.X, bar.Max.Y-c.u/8, bar.Max.X, bar.Max.Y), v.line.at)
	}
}

// opening is how long the picture of the empty window grows, in ticks.
const opening = 110

// drawEmpty shows that the whole window takes recordings.
func (v *app) drawEmpty(c canvas, r image.Rectangle) {
	u := c.u
	mid := r.Min.Add(r.Size().Div(2))
	roomy := r.Dy() >= 14*u // A full notice leaves less in the smallest window.
	v.drawCrowd(c, r)
	c.dashes(r.Inset(2*u/3), theme.subtle)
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

// drawCrowd is the background of the empty window: three voices that rise once.
func (v *app) drawCrowd(c canvas, r image.Rectangle) {
	step := c.u / 2
	for x, i := r.Min.X, 0; x < r.Max.X; x, i = x+step, i+1 {
		at := float64(x-r.Min.X) / float64(r.Dx())
		grow := smooth(float64(v.intro)/opening*1.6 - 0.6*at)
		clear := 0.55 * smooth(math.Abs(2*at-1)*1.5-0.6) // The texts are in the middle.
		for voice := range 3 {
			f, place := float64(i), float64(voice)
			size := math.Abs(math.Sin(f*0.23+place*2.1)*math.Sin(f*0.071+place)*math.Cos(f*0.53+place*1.3)) + 0.03
			tall := int(size * grow * float64(r.Dy()) * (0.62 - 0.12*place))
			middle := r.Min.Y + r.Dy()/2
			bar := image.Rect(x+voice*step/3, middle-tall/2, x+(voice+1)*step/3-1, middle+tall/2)
			c.round(bar, blend(theme.paper, theme.gradient(math.Mod(at+place/3, 1)), clear), step/8)
		}
	}
}
