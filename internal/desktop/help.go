package desktop

import (
	"image"
	"runtime"
	"strconv"

	"github.com/guigui-gui/guigui"
	bw "github.com/guigui-gui/guigui/basicwidget"
	"github.com/linuxmatters/jive-vocals/internal/locale"
	"github.com/nicksnyder/go-i18n/v2/i18n"
)

// helpPanel is a card that explains the window. It must fit the smallest window
// without scrolling, so cut words before adding any.
type helpPanel struct {
	guigui.DefaultWidget
	popup          bw.Popup
	title, purpose bw.Text
	numbers, steps guigui.WidgetSlice[*bw.Text]
	divider        bw.Divider
	keys, actions  guigui.WidgetSlice[*bw.Text]
	focus          bool
}

func helpSteps() []string {
	return []string{
		locale.Say(i18n.Message{
			ID:    "help-add",
			Other: "Add recordings: drop them on the window, or choose them.",
		}),
		locale.Say(i18n.Message{
			ID:    "help-analyse",
			Other: "Analyse: measure each recording, and see how good it is and how to record the next one better.",
		}),
		locale.Say(i18n.Message{
			ID:    "help-polish",
			Other: "Polish: make a finished copy beside each recording. The original stays as it is.",
		}),
	}
}

var (
	copyText   = i18n.Message{ID: "copy-the-report", Description: "It copies the results of one recording as text, to paste them somewhere.", Other: "Copy the report"}
	removeText = i18n.Message{ID: "remove-from-the-list", Other: "Remove from the list"}
)

func removeKey() string {
	if runtime.GOOS == "darwin" {
		return "⌫"
	}
	return locale.Say(i18n.Message{ID: "key-delete", Description: "The Delete key on the keyboard.", Other: "Delete"})
}

func helpKeys() [][2]string {
	mod := commandName()
	return [][2]string{
		{mod + "O", locale.Say(addText)},
		{removeKey(), locale.Say(removeText)},
		{"↑ ↓", locale.Say(i18n.Message{ID: "choose-a-recording", Other: "Choose a recording"})},
		{mod + "C", locale.Say(copyText)},
		{mod + "1", locale.Say(analyseText)},
		{mod + "2", locale.Say(polishText)},
		{mod + "Q", locale.Say(quitText)},
	}
}

func (p *helpPanel) Build(_ *guigui.Context, a *guigui.ChildAdder) error {
	wrapped := func(t *bw.Text) {
		t.SetMultiline(true)
		t.SetWrapMode(bw.WrapModeNormal)
		t.SetVerticalAlign(bw.VerticalAlignTop)
	}
	a.AddWidget(&p.title)
	a.AddWidget(&p.purpose)
	label(&p.title, appName, theme.ink, 1.2, true)
	label(&p.purpose, locale.Say(i18n.Message{
		ID:    "help-purpose",
		Other: "Turn raw voice recordings into broadcast-ready audio.",
	}), theme.subtle, 1, false)
	wrapped(&p.purpose)
	steps := helpSteps()
	p.numbers.SetLen(len(steps))
	p.steps.SetLen(len(steps))
	for i, text := range steps {
		number, step := p.numbers.At(i), p.steps.At(i)
		a.AddWidget(number)
		a.AddWidget(step)
		label(number, strconv.Itoa(i+1), theme.sync.text, 1, true)
		number.SetVerticalAlign(bw.VerticalAlignTop)
		label(step, text, theme.ink, 1, false)
		wrapped(step)
	}
	a.AddWidget(&p.divider)
	keys := helpKeys()
	p.keys.SetLen(len(keys))
	p.actions.SetLen(len(keys))
	for i, k := range keys {
		key, action := p.keys.At(i), p.actions.At(i)
		a.AddWidget(key)
		a.AddWidget(action)
		label(key, k[0], theme.ink, 1, true)
		label(action, k[1], theme.subtle, 1, false)
	}
	return nil
}

// arrange gives each text its place and returns the height that they need.
func (p *helpPanel) arrange(c *guigui.Context, width int, place func(guigui.Widget, image.Rectangle)) int {
	u := bw.UnitSize(c)
	y := 0
	line := func(t *bw.Text, x int) {
		h := t.Measure(c, guigui.FixedWidthConstraints(width-x)).Y
		place(t, image.Rect(x, y, width, y+h))
		y += h
	}
	line(&p.title, 0)
	y += u / 6
	line(&p.purpose, 0)
	y += u / 2
	for i, step := range p.steps.All() {
		place(p.numbers.At(i), image.Rect(0, y, 3*u/4, y+bw.LineHeight(c)))
		line(step, 3*u/4)
		y += u / 5
	}
	y += u / 3
	place(&p.divider, image.Rect(0, y, width, y+u/3))
	y += 2 * u / 3
	left := 0
	for _, key := range p.keys.All() {
		left = max(left, key.Measure(c, guigui.Constraints{}).X)
	}
	for i, key := range p.keys.All() {
		h := bw.LineHeight(c)
		place(key, image.Rect(0, y, left, y+h))
		place(p.actions.At(i), image.Rect(left+3*u/4, y, width, y+h))
		y += h
	}
	return y
}

func (p *helpPanel) Measure(c *guigui.Context, _ guigui.Constraints) image.Point {
	u := bw.UnitSize(c)
	width := 17 * u
	return image.Pt(width, p.arrange(c, width-2*u, func(guigui.Widget, image.Rectangle) {})+3*u/2)
}

func (p *helpPanel) Layout(c *guigui.Context, b *guigui.WidgetBounds, l *guigui.ChildLayouter) {
	u := bw.UnitSize(c)
	at := b.Bounds().Min.Add(image.Pt(u, 3*u/4))
	p.arrange(c, b.Bounds().Dx()-2*u, func(w guigui.Widget, r image.Rectangle) { l.LayoutWidget(w, r.Add(at)) })
}

// Take focus from the control behind the card.
func (p *helpPanel) Tick(c *guigui.Context, _ *guigui.WidgetBounds) error {
	if p.focus {
		c.SetFocused(p, true)
		p.focus = false
	}
	return nil
}

func (v *app) toggleHelp() {
	open := !v.help.popup.IsOpen()
	v.help.focus = open
	v.help.popup.SetOpen(open)
}

func (v *app) buildHelp(a *guigui.ChildAdder) {
	p := &v.help
	if !p.popup.IsOpen() {
		return
	}
	a.AddWidget(&p.popup)
	p.popup.SetContent(p)
	p.popup.SetCloseByClickingOutside(true)
	p.popup.SetAnimated(false)
	p.popup.SetTintColor(theme.chrome)
}
