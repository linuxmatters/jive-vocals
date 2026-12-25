package desktop

import (
	"image"

	"github.com/guigui-gui/guigui"
	bw "github.com/guigui-gui/guigui/basicwidget"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"github.com/linuxmatters/jive-vocals/internal/locale"
	"github.com/nicksnyder/go-i18n/v2/i18n"
)

// quitPanel asks before Quit stops a run.
type quitPanel struct {
	guigui.DefaultWidget
	app         *app
	popup       bw.Popup
	ring        focusRing
	stay, leave control
}

func (v *app) quit() {
	if v.run == nil {
		v.done = true
		return
	}
	p := &v.leaving
	p.ring.on, p.ring.shown = &p.leave, true
	p.popup.SetOpen(true)
}

func (v *app) buildLeaving(a *guigui.ChildAdder) {
	p := &v.leaving
	if !p.popup.IsOpen() {
		return
	}
	a.AddWidget(&p.popup)
	p.popup.SetContent(p)
	p.popup.SetBackgroundDark(true)
	p.popup.SetAnimated(false)
	p.popup.SetTintColor(theme.chrome)
}

func (p *quitPanel) WriteStateKey(_ *guigui.Context, k *guigui.StateKeyWriter) {
	p.ring.writeStateKey(k)
}

func (p *quitPanel) Build(_ *guigui.Context, a *guigui.ChildAdder) error {
	p.ring.reset()
	p.stay.text = locale.Say(i18n.Message{
		ID:          "keep-working",
		Description: "A button. The person does not quit, and the work continues.",
		Other:       "Keep working",
	})
	p.stay.act = func() { p.popup.SetOpen(false) }
	p.leave.text, p.leave.look = locale.Say(quitText), primary
	p.leave.act = func() { p.app.done = true }
	p.ring.add(a, &p.stay)
	p.ring.add(a, &p.leave)
	return nil
}

func (p *quitPanel) Tick(c *guigui.Context, _ *guigui.WidgetBounds) error {
	if inpututil.IsKeyJustPressed(ebiten.KeyEscape) {
		p.stay.act()
	} else {
		p.ring.keys(c)
	}
	return nil
}

func (p *quitPanel) Measure(c *guigui.Context, _ guigui.Constraints) image.Point {
	u := bw.UnitSize(c)
	return image.Pt(20*u, 6*u)
}

func (p *quitPanel) Layout(c *guigui.Context, b *guigui.WidgetBounds, l *guigui.ChildLayouter) {
	u := bw.UnitSize(c)
	r := b.Bounds().Inset(3 * u / 4)
	for _, button := range []*control{&p.leave, &p.stay} {
		width := wide(c, 4*u, button)
		p.ring.place(l, button, image.Rect(r.Max.X-width, r.Max.Y-3*u/2, r.Max.X, r.Max.Y))
		r.Max.X -= width + u/2
	}
}

func (p *quitPanel) Draw(ctx *guigui.Context, b *guigui.WidgetBounds, dst *ebiten.Image) {
	c := newCanvas(ctx, dst)
	u, r := c.u, b.Bounds().Inset(3*c.u/4)
	title := locale.Say(i18n.Message{ID: "quit-jive-vocals", Other: "Quit Jive Vocals?"})
	c.put(title, r.Min.X, r.Min.Y+u/2, 1.15, theme.ink, true, text.AlignStart)
	c.note(locale.Say(i18n.Message{
		ID:    "quit-stops-the-run",
		Other: "Vocals is still working. Quit stops the work and removes the unfinished files.",
	}), r.Min.X, r.Min.Y+15*u/8, r.Dx(), theme.subtle, text.AlignStart)
	p.ring.draw(c)
}
