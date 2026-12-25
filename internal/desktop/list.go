package desktop

import (
	"fmt"
	"image"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/guigui-gui/guigui"
	bw "github.com/guigui-gui/guigui/basicwidget"
	"github.com/guigui-gui/guigui/basicwidget/basicwidgetdraw"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"github.com/linuxmatters/jive-vocals/internal/audio"
	"github.com/linuxmatters/jive-vocals/internal/locale"
	"github.com/nicksnyder/go-i18n/v2/i18n"
)

// A recording keeps its results until the person removes it.
type recording struct {
	path     string
	meta     audio.Metadata
	analysis analysis
	polish   polish
}

// outcome returns the state of the recording in a workspace.
func (r *recording) outcome(mode workspace) *outcome {
	if mode == polishing {
		return &r.polish.outcome
	}
	return &r.analysis.outcome
}

// busy reports that a worker needs the recording, so it must stay in the list.
func (r *recording) busy() bool { return r.analysis.busy() || r.polish.busy() }

var monoText = i18n.Message{ID: "mono", Description: "A recording with one channel.", Other: "Mono"}

func (r *recording) name() string { return filepath.Base(r.path) }

// about describes the format on one line.
func (r *recording) about() string {
	var channels string
	switch r.meta.Channels {
	case 1:
		channels = locale.Say(monoText)
	case 2:
		channels = locale.Say(i18n.Message{ID: "stereo", Description: "A recording with two channels.", Other: "Stereo"})
	default:
		channels = locale.Say(i18n.Message{
			ID:          "channels",
			Description: "The channels of a sound recording.",
			One:         "{{.Count}} channel",
			Other:       "{{.Count}} channels",
		}, locale.With{"Count": r.meta.Channels})
	}
	length := ""
	if r.meta.Duration > 0 {
		length = clock(r.meta.Duration)
	}
	return facts(length, locale.Decimal(float64(r.meta.SampleRate)/1000, -1)+" kHz", channels)
}

// facts puts separate statements side by side on one line.
func facts(texts ...string) string {
	return strings.Join(slices.DeleteFunc(texts, func(t string) bool { return t == "" }), " · ")
}

func clock(seconds float64) string {
	s := int(seconds + 0.5)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// recordingList draws the rows that both workspaces share, inside a panel that
// scrolls it.
type recordingList struct {
	guigui.DefaultWidget
	app    *app
	over   int  // The row under the pointer, from 1.
	bin    bool // The pointer is on its Remove button.
	reveal bool // Scroll to the selected row.
}

func rowHeight(u int) int { return 9 * u / 4 }

func (w *recordingList) Measure(c *guigui.Context, limits guigui.Constraints) image.Point {
	width, _ := limits.FixedWidth()
	return image.Pt(width, len(w.app.recordings)*rowHeight(bw.UnitSize(c)))
}

func (w *recordingList) WriteStateKey(_ *guigui.Context, k *guigui.StateKeyWriter) {
	k.WriteInt(w.app.generation)
	k.WriteInt(w.app.selected)
	k.WriteInt(int(w.app.mode))
	k.WriteString(w.app.speaks.code())
	k.WriteBool(w.focused())
}

func (w *recordingList) focused() bool {
	s, ok := w.app.ring.current()
	return ok && s.widget == w
}

func (w *recordingList) row(b image.Rectangle, i, u int) image.Rectangle {
	h := rowHeight(u)
	return image.Rect(b.Min.X, b.Min.Y+i*h, b.Max.X, b.Min.Y+(i+1)*h)
}

func removeButton(row image.Rectangle, u int) image.Rectangle {
	middle := (row.Min.Y + row.Max.Y) / 2
	return image.Rect(row.Max.X-3*u/2, middle-u/2, row.Max.X-u/2, middle+u/2)
}

// under returns the row at the pointer, from 1, and whether the pointer is on
// its Remove button.
func (w *recordingList) under(c *guigui.Context, b *guigui.WidgetBounds) (row int, bin bool) {
	if !b.IsHitAtCursor() {
		return 0, false
	}
	u, at := bw.UnitSize(c), image.Pt(ebiten.CursorPosition())
	i := (at.Y - b.Bounds().Min.Y) / rowHeight(u)
	if i < 0 || i >= len(w.app.recordings) {
		return 0, false
	}
	return i + 1, !w.app.recordings[i].busy() && at.In(removeButton(w.row(b.Bounds(), i, u), u))
}

func (w *recordingList) Tick(c *guigui.Context, b *guigui.WidgetBounds) error {
	if row, bin := w.under(c, b); row != w.over || bin != w.bin {
		w.over, w.bin = row, bin
		guigui.RequestRedraw(w)
	}
	if w.reveal {
		w.reveal = false
		row := w.row(image.Rectangle{Max: b.Bounds().Size()}, w.app.selected, bw.UnitSize(c))
		w.app.panel.EnsureRectangleVisible(row)
	}
	return nil
}

func (w *recordingList) HandlePointingInput(c *guigui.Context, b *guigui.WidgetBounds) guigui.HandleInputResult {
	row, bin := w.under(c, b)
	if row == 0 || !inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) {
		return guigui.HandleInputResult{}
	}
	if bin {
		w.app.remove(row - 1)
	} else {
		w.app.selected = row - 1
	}
	return guigui.HandleInputByWidget(w)
}

func (w *recordingList) CursorShape(*guigui.Context, *guigui.WidgetBounds) (ebiten.CursorShapeType, bool) {
	return ebiten.CursorShapePointer, w.over != 0
}

// keys moves the selection. The arrow keys have no other use in the window, so
// they work wherever the focus is.
func (w *recordingList) keys() {
	v := w.app
	if len(v.recordings) == 0 {
		return
	}
	at := v.selected
	switch {
	case inpututil.IsKeyJustPressed(ebiten.KeyArrowDown):
		at++
	case inpututil.IsKeyJustPressed(ebiten.KeyArrowUp):
		at--
	case inpututil.IsKeyJustPressed(ebiten.KeyHome):
		at = 0
	case inpututil.IsKeyJustPressed(ebiten.KeyEnd):
		at = len(v.recordings) - 1
	case inpututil.IsKeyJustPressed(ebiten.KeyDelete),
		runtime.GOOS == "darwin" && inpututil.IsKeyJustPressed(ebiten.KeyBackspace):
		v.remove(at)
		return
	default:
		return
	}
	v.selected = max(0, min(at, len(v.recordings)-1))
	w.reveal = true
}

func (v *app) remove(i int) {
	if v.recordings[i].busy() {
		return
	}
	v.recordings = slices.Delete(v.recordings, i, i+1)
	if v.selected > i || v.selected == len(v.recordings) {
		v.selected = max(0, v.selected-1)
	}
	v.generation++
	guigui.RequestRebuild()
}

func (w *recordingList) Draw(ctx *guigui.Context, b *guigui.WidgetBounds, dst *ebiten.Image) {
	c := newCanvas(ctx, dst)
	u := c.u
	for i, rec := range w.app.recordings {
		r := w.row(b.Bounds(), i, u)
		if !r.Overlaps(b.VisibleBounds()) {
			continue
		}
		box := image.Rect(r.Min.X+u/4, r.Min.Y+1, r.Max.X-u/4, r.Max.Y-1)
		chosen, over := i == w.app.selected, i+1 == w.over
		switch {
		case chosen:
			basicwidgetdraw.DrawRoundedRect(ctx, dst, box, theme.raised, u/4)
			c.fill(image.Rect(box.Min.X, box.Min.Y+u/2, box.Min.X+u/8, box.Max.Y-u/2), theme.music.fill)
		case over:
			basicwidgetdraw.DrawRoundedRect(ctx, dst, box, blend(theme.chrome, theme.raised, 0.5), u/4)
		}
		if chosen && w.focused() {
			basicwidgetdraw.DrawRoundedRectBorder(ctx, dst, box, theme.sync.fill, theme.sync.fill, u/4, 2, basicwidgetdraw.RoundedRectBorderTypeRegular)
		}
		x, room := r.Min.X+3*u/4, r.Dx()-5*u/2
		c.code().put(c.code().fit(rec.name(), 1, chosen, room), x, r.Min.Y+3*u/4, 1, theme.ink, chosen, text.AlignStart)
		about := theme.subtle
		if chosen { // Subtle text is too pale on the raised row in light mode.
			about = theme.ink
		}
		c.put(c.fit(rec.about(), 0.95, false, room), x, r.Min.Y+3*u/2, 0.95, about, false, text.AlignStart)
		w.drawState(c, r, rec, chosen || over, over && w.bin)
	}
}

// drawState shows how far a recording is, or its Remove button.
func (w *recordingList) drawState(c canvas, r image.Rectangle, rec *recording, near, bin bool) {
	u, o, at := c.u, rec.outcome(w.app.mode), removeButton(r, c.u)
	var glyph string
	ink := theme.subtle
	switch {
	case o.busy():
		track := image.Rect(r.Min.X+3*u/4, r.Max.Y-u/4, r.Max.X-u/2, r.Max.Y-u/8)
		c.progress(track, 0, o.done)
		if o.stage == working && o.done > 0 {
			c.code().put(percent(o.done), r.Max.X-u/2, (r.Min.Y+r.Max.Y)/2, 0.95, theme.ink, false, text.AlignEnd)
		}
		return
	case near && !rec.busy():
		glyph = "remove"
		if bin {
			ink = theme.end.text
		}
	case o.err != "":
		glyph, ink = "cancel", theme.end.text
	case o.stage == finished:
		glyph, ink = "check", theme.accent.text
	default:
		return
	}
	c.glyph(glyph, at.Min.Add(at.Size().Div(2)), 4*u/5, ink)
}
