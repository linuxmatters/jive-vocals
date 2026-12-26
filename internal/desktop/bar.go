package desktop

import (
	"image"
	"runtime"

	"github.com/guigui-gui/guigui"
	bw "github.com/guigui-gui/guigui/basicwidget"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"github.com/linuxmatters/jive-vocals/internal/locale"
	"github.com/nicksnyder/go-i18n/v2/i18n"
)

var (
	analyseText = i18n.Message{
		ID:          "analyse",
		Description: "The name of the workspace that measures recordings, and its button. A verb.",
		Other:       "Analyse",
	}
	polishText = i18n.Message{
		ID:          "polish",
		Description: "The name of the workspace that makes recordings sound better, and its button. A verb, as in \"polish the sound\". Not the Polish language.",
		Other:       "Polish",
	}
	analyseHint = i18n.Message{ID: "analyse-hint", Description: "The tooltip of the workspace Analyse.", Other: "Measure each recording and write a report. The sound stays as it is."}
	polishHint  = i18n.Message{ID: "polish-hint", Description: "The tooltip of the workspace Polish.", Other: "Make a broadcast-ready copy beside each recording. The original stays as it is."}
	addText     = i18n.Message{ID: "add-recordings", Other: "Add recordings"}
	helpText    = i18n.Message{ID: "help", Other: "Help"}
	cancelText  = i18n.Message{ID: "cancel", Description: "A button. It stops the work that runs.", Other: "Cancel"}
	quitText    = i18n.Message{ID: "quit", Other: "Quit"}
)

// The top bar has the workspaces at the left, and the language, Help and Quit
// at the right.
func (v *app) buildBar(a *guigui.ChildAdder) {
	for i, name := range []i18n.Message{analyseText, polishText} {
		tab, mode := &v.tabs[i], workspace(i)
		hint := locale.Say([]i18n.Message{analyseHint, polishHint}[i])
		tab.text, tab.glyph = locale.Say(name), []string{"measure", "auto"}[i]
		tab.state = tab.text
		if v.mode == mode {
			tab.state += "*"
		}
		tab.paint = func(c canvas, r image.Rectangle, over bool) {
			chosen := v.mode == mode
			ink := theme.subtle
			if chosen {
				c.box(r, theme.raised, theme.line)
			}
			if chosen || over {
				ink = theme.ink
			}
			middle := (r.Min.Y + r.Max.Y) / 2
			width := c.measure(tab.text, 1, true)
			x := (r.Min.X+r.Max.X)/2 - (width+c.u)/2
			c.glyph(tab.glyph, image.Pt(x+3*c.u/8, middle), 3*c.u/4, ink)
			c.put(tab.text, x+c.u, middle, 1, ink, chosen, text.AlignStart)
			if chosen { // The shape of the choice does not depend on its colour.
				c.fill(image.Rect(r.Min.X+c.u/2, r.Max.Y-c.u/10, r.Max.X-c.u/2, r.Max.Y), theme.music.fill)
			}
		}
		v.addTipped(a, tab, hint, func() { v.show(mode) })
	}
	v.buildStart(a)
	if len(v.recordings) != 0 {
		v.add.glyph = "add"
		v.addTipped(a, &v.add, withKeys(locale.Say(addText), commandName()+"O"), v.chooseFiles)
	}
	v.delivery.build(v, a)
	v.language.build(v, a)
	v.helps.glyph = "help"
	v.addTipped(a, &v.helps, withKeys(locale.Say(helpText), "F1"), v.toggleHelp)
	v.addTipped(a, &v.quits, withKeys(locale.Say(quitText), commandName()+"Q"), v.quit)
	v.quits.paint = func(c canvas, r image.Rectangle, over bool) {
		surface := theme.end.wash
		if over {
			surface = blend(surface, theme.end.fill, 0.25)
		}
		c.box(r, surface, blend(theme.line, theme.end.fill, 0.4))
		c.glyph("quit", r.Min.Add(r.Size().Div(2)), 4*c.u/5, theme.end.text)
	}
}

// buildStart adds the main action. While a run works, it stops that run.
func (v *app) buildStart(a *guigui.ChildAdder) {
	b := &v.main
	b.act = nil
	switch {
	case v.run != nil:
		b.look, b.glyph, b.text = plain, "cancel", locale.Say(cancelText)
		if v.run.stopping {
			b.text = locale.Say(i18n.Message{ID: "cancelling", Description: "Vocals stops the work, which takes a moment.", Other: "Cancelling"})
		} else {
			b.act = v.cancelRun
		}
	case len(v.recordings) != 0:
		name, some := analyseText, i18n.Message{
			ID:          "analyse-recordings",
			Description: "A button. It measures the recordings that have no measurements.",
			One:         "Analyse {{.Count}} recording",
			Other:       "Analyse {{.Count}} recordings",
		}
		if v.mode == polishing {
			name, some = polishText, i18n.Message{
				ID:          "polish-recordings",
				Description: "A button. It makes a better copy of the recordings that have none. A verb. Not the Polish language.",
				One:         "Polish {{.Count}} recording",
				Other:       "Polish {{.Count}} recordings",
			}
		}
		b.look, b.glyph, b.text = primary, v.tabs[v.mode].glyph, locale.Say(name)
		if rest := v.rest(); len(rest) != 0 {
			b.text = locale.Say(some, locale.With{"Count": len(rest)})
			b.act = func() { v.start(rest) }
		}
	default:
		return
	}
	v.ring.add(a, b)
}

// roomy reports that the bar has space for the application icon.
func roomy(bar image.Rectangle, u int) bool { return bar.Dx() >= 38*u }

func (v *app) layoutBar(c *guigui.Context, l *guigui.ChildLayouter, bar image.Rectangle) {
	u := bw.UnitSize(c)
	r := bar.Inset(u / 2)
	if roomy(bar, u) {
		r.Min.X += 7 * u / 4
	}
	x := r.Min.X
	for i := range v.tabs {
		width := v.tabs[i].Measure(c, guigui.Constraints{}).X + u/2
		v.placeTipped(l, &v.tabs[i], image.Rect(x, r.Min.Y, x+width, r.Max.Y))
		x += width + u/4
	}
	left := x
	x = r.Max.X
	for _, t := range []*tipped{&v.quits, &v.helps, &v.language.button, &v.add} {
		if t == &v.add && len(v.recordings) == 0 {
			break
		}
		at := image.Rect(x-r.Dy(), r.Min.Y, x, r.Max.Y)
		v.placeTipped(l, t, at)
		x -= r.Dy() + 3*u/8
	}
	// In the centre of the bar, unless a long language needs the space.
	half := wide(c, 6*u, &v.main) / 2
	free := x - v.delivery.need(c, v)
	middle := max(left+u/4+half, min(free-half, (bar.Min.X+bar.Max.X)/2))
	v.ring.place(l, &v.main, image.Rect(middle-half, r.Min.Y, middle+half, r.Max.Y))
	v.delivery.place(c, v, l, image.Rect(middle+half+3*u/8, r.Min.Y, x, r.Max.Y))
	v.language.place(l, v.ring.at(&v.language.button.control))
}

func (v *app) drawBar(c canvas, bar image.Rectangle) {
	if roomy(bar, c.u) {
		drawAppIcon(c.dst, image.Pt(bar.Min.X+9*c.u/8, (bar.Min.Y+bar.Max.Y)/2), 5*c.u/4)
	}
}

// commandName names the modifier key for commands.
func commandName() string {
	if runtime.GOOS == "darwin" {
		return locale.Say(i18n.Message{
			ID:          "key-command",
			Description: "A key on the keyboard of a Mac.",
			Other:       "Command",
		}) + "+"
	}
	return locale.Say(i18n.Message{
		ID:          "key-ctrl",
		Description: "The Control key as printed on the keyboard.",
		Other:       "Ctrl",
	}) + "+"
}

func commandKey() bool {
	if runtime.GOOS == "darwin" {
		return ebiten.IsKeyPressed(ebiten.KeyMeta)
	}
	return ebiten.IsKeyPressed(ebiten.KeyControl)
}

// withKeys adds the shortcut to a tooltip.
func withKeys(tip, keys string) string { return tip + "  " + keys }
