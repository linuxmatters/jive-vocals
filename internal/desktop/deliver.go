package desktop

import (
	"context"
	"image"
	"strconv"

	"github.com/guigui-gui/guigui"
	bw "github.com/guigui-gui/guigui/basicwidget"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"github.com/linuxmatters/jive-vocals/internal/deliver"
	"github.com/linuxmatters/jive-vocals/internal/locale"
	"github.com/nicksnyder/go-i18n/v2/i18n"
)

// delivery gives the finished files to other programs. The person drags them all
// by a handle, or opens their folder.
type delivery struct {
	handle, folder tipped
	files          []*recording // With a finished file, in the order of the list.
	fresh          int          // The ticks that the handle still glows for a new file.
	taken          int          // The ticks that the check mark still shows.
	from           *image.Point // Where the person holds the handle.
	stop           context.CancelFunc
	dropped        chan dropped // Nil while nothing moves.
	shown          chan error   // Nil while no folder opens.
}

type dropped struct {
	taken bool
	err   error
}

func (d *delivery) moving() bool { return d.dropped != nil }

func (d *delivery) count() string { return strconv.Itoa(len(d.files)) }

func (d *delivery) paths() []string {
	paths := make([]string, len(d.files))
	for i, rec := range d.files {
		paths[i] = rec.polish.result.OutputPath
	}
	return paths
}

func (d *delivery) build(v *app, a *guigui.ChildAdder) {
	before := len(d.files)
	d.files = d.files[:0]
	for _, rec := range v.recordings {
		if rec.polish.stage == finished {
			d.files = append(d.files, rec)
		}
	}
	if len(d.files) > before {
		d.fresh = 120
	}
	if v.mode != polishing || len(d.files) == 0 {
		return
	}
	if deliver.CanDrag { // The keyboard has the folder instead, so Tab skips it.
		h := &d.handle
		a.AddWidget(&h.control)
		a.AddWidget(&h.tip)
		h.tip.SetText(locale.Say(i18n.Message{
			ID:          "drag-hint",
			Description: "The tooltip of the button \"Drag 3 files\".",
			Other:       "Drag the finished files to another program, such as Jive Studio.",
		}))
		h.text = locale.Say(i18n.Message{
			ID:          "drag-files",
			Description: "A handle that holds the finished files. The person drags it to another program. Keep it short.",
			One:         "Drag {{.Count}} file",
			Other:       "Drag {{.Count}} files",
		}, locale.With{"Count": len(d.files)})
		h.act, h.state, h.paint = nil, d.count(), d.draw
		if !d.moving() {
			h.act = func() {
				at := image.Pt(ebiten.CursorPosition())
				d.from = &at
			}
		}
	}
	d.folder.glyph = "folder"
	v.addTipped(a, &d.folder, locale.Say(i18n.Message{
		ID:          "show-in-folder",
		Description: "The tooltip of a button. It opens the file manager.",
		Other:       "Show the finished files in their folder",
	}), func() { d.show(v) })
}

// room is the width of the handle with a text.
func (d *delivery) room(c *guigui.Context, text string) int {
	return newCanvas(c, nil).measure(text, 1, true) + 13*bw.UnitSize(c)/5
}

// need is the width that the folder and the whole handle take in the bar.
func (d *delivery) need(c *guigui.Context, v *app) int {
	u, width := bw.UnitSize(c), 0
	if v.mode == polishing && len(d.files) != 0 {
		width = 5*u/4 + 3*u/8
		if deliver.CanDrag {
			width += d.room(c, d.handle.text) + 3*u/8
		}
	}
	return width
}

// place puts the folder at the right end of the free part of the bar, and the
// handle beside it. When a long language does not fit, the handle has only the
// number of files.
func (d *delivery) place(c *guigui.Context, v *app, l *guigui.ChildLayouter, room image.Rectangle) {
	if v.mode != polishing || len(d.files) == 0 {
		return
	}
	u, r := bw.UnitSize(c), room
	r.Min.X = r.Max.X - r.Dy()
	v.placeTipped(l, &d.folder, r)
	if deliver.CanDrag {
		r.Max.X = r.Min.X - 3*u/8
		r.Min.X = r.Max.X - d.room(c, d.handle.text)
		if r.Min.X < room.Min.X {
			r.Min.X = r.Max.X - d.room(c, d.count())
		}
		l.LayoutWidget(&d.handle.control, r.Inset(-1))
		l.LayoutWidget(&d.handle.tip, r)
	}
}

func (d *delivery) draw(c canvas, r image.Rectangle, over bool) {
	u, y := c.u, (r.Min.Y+r.Max.Y)/2
	if d.moving() { // The files are away.
		c.dashes(r, theme.subtle)
	} else {
		part := 0.14 + 0.3*wave(d.fresh, 60)
		if over {
			part += 0.12
		}
		c.box(r, blend(theme.raised, theme.stops[1], part), blend(theme.line, theme.stops[1], 0.7))
		for i := range 6 { // A grip.
			c.dot(r.Min.X+u/3+i%2*u/5, y+(i/2-1)*u/4, float32(u)/16, theme.gradient(float64(i/2)/2))
		}
	}
	x := r.Min.X + 5*u/4
	if d.taken > 0 {
		c.glyph("check", image.Pt(x, y), 4*u/5, theme.ink)
	} else {
		c.stack(image.Pt(x, y), min(3, len(d.files)))
	}
	label, x := d.handle.text, x+4*u/5
	if c.measure(label, 1, true) > r.Max.X-x {
		label = d.count()
	}
	c.put(label, x, y, 1, theme.ink, true, text.AlignStart)
}

// stack draws up to three sheets with sound, one behind another.
func (c canvas) stack(at image.Point, n int) {
	w, h, step := 3*c.u/5, 3*c.u/4, c.u/6
	x, y := at.X-(w+(n-1)*step)/2, at.Y-h/2
	for i := n - 1; i >= 0; i-- {
		sheet := image.Rect(0, 0, w, h).Add(image.Pt(x+i*step, y))
		c.round(sheet.Inset(-1), theme.chrome, c.u/8+1)
		c.round(sheet, theme.gradient(float64(i)/2), c.u/8)
	}
	for i, size := range []int{4, 9, 6} {
		bar := x + (i+1)*w/4
		c.fill(image.Rect(bar-1, at.Y-size*c.u/40, bar+1, at.Y+size*c.u/40), theme.chrome)
	}
}

// tick starts a drag when the person moves the handle, and ends it.
func (d *delivery) tick(v *app, c *guigui.Context) {
	if d.fresh > 0 || d.taken > 0 {
		d.fresh, d.taken = max(0, d.fresh-1), max(0, d.taken-1)
		guigui.RequestRedraw(&d.handle.control)
	}
	if !ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft) {
		d.from = nil
	}
	if d.from != nil {
		away := image.Pt(ebiten.CursorPosition()).Sub(*d.from)
		if least := bw.UnitSize(c) / 5; away.X*away.X+away.Y*away.Y > least*least {
			d.from = nil
			d.drag(v, c)
		}
	}
	if d.moving() && inpututil.IsKeyJustPressed(ebiten.KeyEscape) {
		d.stop()
	}
	select {
	case end := <-d.dropped:
		d.stop()
		d.dropped = nil
		if end.taken {
			d.taken = 120
		}
		if end.err != nil {
			v.report("", i18n.Message{ID: "drag-failed", Other: "Could not hand over the files: {{.Error}}"}, end.err)
		}
	case err := <-d.shown:
		d.shown = nil
		if err != nil {
			v.report("", i18n.Message{ID: "no-file-manager", Other: "Cannot open the folder: {{.Error}}"}, err)
		}
	default:
	}
}

func (d *delivery) drag(v *app, c *guigui.Context) {
	if len(d.files) == 0 {
		return // The person removed the last one.
	}
	ctx, stop := context.WithCancel(v.ctx)
	ch, paths := make(chan dropped, 1), d.paths()
	card, ready := d.card(c, false), d.card(c, true)
	d.stop, d.dropped = stop, ch
	go func() {
		taken, err := deliver.Drag(ctx, paths, card, ready)
		ch <- dropped{taken, err}
	}()
}

func (d *delivery) show(v *app) {
	if d.shown != nil {
		return
	}
	ch, paths := make(chan error, 1), d.paths()
	d.shown = ch
	go func() { ch <- deliver.Show(v.ctx, paths) }()
}

// card draws what follows the pointer: the finished sound of up to three
// recordings. It is bright over a program that takes the files.
func (d *delivery) card(ctx *guigui.Context, ready bool) *image.RGBA {
	u := bw.UnitSize(ctx)
	some := d.files[:min(3, len(d.files))]
	r := image.Rect(0, 0, 8*u, len(some)*u+u/2)
	if len(d.files) > len(some) {
		r.Max.Y += 3 * u / 4
	}
	img := ebiten.NewImage(r.Dx(), r.Dy())
	defer img.Deallocate()
	c := newCanvas(ctx, img)
	edge, clear := blend(theme.line, theme.stops[1], 0.5), 0.75
	if ready {
		edge, clear = theme.stops[1], 1
	}
	c.box(r.Inset(3), theme.raised, edge)
	if ready {
		c.box(r.Inset(4), theme.raised, edge)
	}
	for i, rec := range some {
		look := portrait{tones: theme.stops, length: rec.meta.Duration, gate: everything, reach: 1, beam: -1}
		c.voice(image.Rect(u/3, u/3+i*u, r.Max.X-u/3, u/3+i*u+5*u/6), rec.after, look)
	}
	if rest := len(d.files) - len(some); rest > 0 {
		c.put("+"+strconv.Itoa(rest), r.Max.X/2, r.Max.Y-u/2, 1, theme.ink, true, text.AlignCenter)
	}
	out := image.NewRGBA(r)
	img.ReadPixels(out.Pix)
	for i := range out.Pix {
		out.Pix[i] = uint8(float64(out.Pix[i]) * clear)
	}
	return out
}
