package desktop

import (
	"github.com/guigui-gui/guigui"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
)

// detail shows the selected recording in the current workspace.
type detail struct {
	guigui.DefaultWidget
	app *app
}

func (d *detail) WriteStateKey(_ *guigui.Context, k *guigui.StateKeyWriter) {
	k.WriteInt(d.app.generation)
	k.WriteInt(d.app.selected)
	k.WriteInt(int(d.app.mode))
	k.WriteString(d.app.speaks.code())
}

func (d *detail) Draw(ctx *guigui.Context, b *guigui.WidgetBounds, dst *ebiten.Image) {
	if len(d.app.recordings) == 0 {
		return // A key removed the last one, and the next Build removes this widget.
	}
	c := newCanvas(ctx, dst)
	u, r, rec := c.u, b.Bounds().Inset(bodyMargin(c.u)), d.app.recordings[d.app.selected]
	c.code().put(c.code().fit(rec.name(), 1.5, true, r.Dx()), r.Min.X, r.Min.Y+u/2, 1.5, theme.ink, true, text.AlignStart)
	c.put(rec.about(), r.Min.X, r.Min.Y+3*u/2, 1.05, theme.subtle, false, text.AlignStart)
}

func bodyMargin(u int) int { return u }
