package desktop

import (
	"image"
	"image/color"
	"math"
	"slices"
	"strings"
	"unicode"

	"github.com/guigui-gui/guigui"
	bw "github.com/guigui-gui/guigui/basicwidget"
	"github.com/guigui-gui/guigui/basicwidget/basicwidgetdraw"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
	"golang.org/x/text/width"
)

// The parts of a screen that fills the window: buttons that work with the
// keyboard, which Guigui's own do not, and text with a known width.

type look int

const (
	plain look = iota
	primary
	quiet // Only its text and icon.
)

// A control is a button. A screen can give it another picture, such as a card.
type control struct {
	guigui.DefaultWidget
	act         func() // Nil while it is not available.
	look        look
	glyph, text string
	paint       func(c canvas, r image.Rectangle, over bool)
	state       string // Everything that paint reads, or the picture gets stale.
	over        bool
}

func (v *control) WriteStateKey(_ *guigui.Context, k *guigui.StateKeyWriter) {
	k.WriteBool(v.act != nil)
	k.WriteInt(int(v.look))
	k.WriteString(v.glyph)
	k.WriteString(v.text)
	k.WriteString(v.state)
}

func (v *control) Tick(_ *guigui.Context, b *guigui.WidgetBounds) error {
	if over := v.act != nil && b.IsHitAtCursor(); over != v.over {
		v.over = over
		guigui.RequestRedraw(v)
	}
	return nil
}

func (v *control) HandlePointingInput(_ *guigui.Context, b *guigui.WidgetBounds) guigui.HandleInputResult {
	if v.act == nil || !b.IsHitAtCursor() || !inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) {
		return guigui.HandleInputResult{}
	}
	v.act()
	return guigui.HandleInputByWidget(v)
}

func (v *control) CursorShape(*guigui.Context, *guigui.WidgetBounds) (ebiten.CursorShapeType, bool) {
	return ebiten.CursorShapePointer, v.act != nil
}

func (v *control) Draw(ctx *guigui.Context, b *guigui.WidgetBounds, dst *ebiten.Image) {
	c := newCanvas(ctx, dst)
	if v.paint != nil {
		v.paint(c, b.Bounds().Inset(1), v.over)
		return
	}
	c.button(b.Bounds().Inset(1), v.look, v.glyph, v.text, v.act != nil, v.over)
}

func (c canvas) button(r image.Rectangle, look look, glyph, value string, enabled, over bool) {
	surface, edge, ink, bold := theme.raised, theme.line, theme.ink, false
	switch {
	case !enabled:
		surface, ink = theme.chrome, blend(theme.chrome, theme.subtle, 0.6)
	case look == primary:
		surface, edge, ink, bold = theme.accent.text, theme.accent.text, theme.chrome, true
	case look == quiet:
		ink = theme.subtle
	}
	if over {
		surface = blend(surface, theme.ink, 0.12)
		if look == quiet {
			ink = theme.ink
		}
	}
	if look != quiet {
		c.box(r, surface, edge)
	}
	middle := r.Min.Add(r.Size().Div(2))
	if value == "" {
		c.glyph(glyph, middle, c.u*4/5, ink)
		return
	}
	room := r.Dx() - c.u/2 + c.u/8 // The margins that wide allows.
	if glyph != "" {
		room -= c.u
	}
	value = c.fit(value, 1, bold, room)
	if glyph != "" {
		middle.X += c.u / 2
		c.glyph(glyph, middle.Sub(image.Pt((c.measure(value, 1, bold)+c.u*6/5)/2, 0)), c.u*4/5, ink)
	}
	c.put(value, middle.X, middle.Y, 1, ink, bold, text.AlignCenter)
}

// A canvas draws text and graphics in the current theme. It draws live values
// without rebuilding the widget tree.
type canvas struct {
	ctx  *guigui.Context
	dst  *ebiten.Image
	u    int
	mono bool // For measurements and file names.
}

func newCanvas(ctx *guigui.Context, dst *ebiten.Image) canvas {
	return canvas{ctx: ctx, dst: dst, u: bw.UnitSize(ctx)}
}

func (c canvas) code() canvas {
	c.mono = true
	return c
}

func (c canvas) face(scale float64, bold bool) text.Face {
	first := interfaceFace()
	if c.mono {
		first = monoFace()
	}
	sources := []*text.GoTextFaceSource{first, bw.DefaultFaceSourceEntry().FaceSource}
	local := localFace(c.ctx)
	if local != nil {
		sources = append(sources, local)
	}
	faces := make([]text.Face, len(sources))
	for i, source := range sources {
		face := &text.GoTextFace{Source: source, Size: float64(c.u) * scale / 2}
		face.SetFeature(text.MustParseTag("tnum"), 1)
		if c.mono {
			face.SetFeature(text.MustParseTag("calt"), 0) // Show -- in a name as typed.
		}
		switch {
		case bold:
			face.SetVariation(text.MustParseTag("wght"), 650)
		case source == local || c.mono:
			face.SetVariation(text.MustParseTag("wght"), 400) // The font starts at its thinnest.
		}
		faces[i] = face
	}
	face, err := text.NewMultiFace(faces...)
	if err != nil {
		panic(err)
	}
	return face
}

func (c canvas) measure(value string, scale float64, bold bool) int {
	width, _ := text.Measure(value, c.face(scale, bold), 0)
	return int(math.Ceil(width))
}

func (c canvas) put(value string, x, y int, scale float64, clr color.RGBA, bold bool, align text.Align) int {
	face := c.face(scale, bold)
	var op text.DrawOptions
	op.PrimaryAlign, op.SecondaryAlign = align, text.AlignCenter
	op.GeoM.Translate(float64(x), float64(y))
	op.ColorScale.ScaleWithColor(clr)
	text.Draw(c.dst, value, face, &op)
	width, _ := text.Measure(value, face, 0)
	return int(math.Ceil(width))
}

// Measure returns the width that the text needs in a button.
func (v *control) Measure(ctx *guigui.Context, _ guigui.Constraints) image.Point {
	c := newCanvas(ctx, nil)
	width := c.measure(v.text, 1, v.look == primary) + c.u/2
	if v.glyph != "" {
		width += c.u
	}
	return image.Pt(width, 5*c.u/4)
}

// wide is the width of a button: least, or more for a longer text.
func wide(c *guigui.Context, least int, w *control) int {
	slack := bw.UnitSize(c) / 8 // A button has margins.
	if need := w.Measure(c, guigui.Constraints{}).X; need > least+slack {
		return need
	}
	return least
}

// box draws a rounded surface with its edge outside r.
func (c canvas) box(r image.Rectangle, surface, edge color.RGBA) {
	radius := 2 * c.u / 5
	basicwidgetdraw.DrawRoundedRect(c.ctx, c.dst, r.Inset(-1), edge, radius+1)
	basicwidgetdraw.DrawRoundedRect(c.ctx, c.dst, r, surface, radius)
}

func (c canvas) fill(r image.Rectangle, clr color.RGBA) {
	vector.FillRect(c.dst, float32(r.Min.X), float32(r.Min.Y), float32(r.Dx()), float32(r.Dy()), clr, false)
}

func (c canvas) frame(r image.Rectangle, clr color.RGBA) {
	vector.StrokeRect(c.dst, float32(r.Min.X)+0.5, float32(r.Min.Y)+0.5, float32(r.Dx())-1, float32(r.Dy())-1, 1, clr, false)
}

func (c canvas) dashes(r image.Rectangle, clr color.RGBA) {
	d := c.u / 4
	for x := r.Min.X; x < r.Max.X; x += 2 * d {
		c.fill(image.Rect(x, r.Min.Y, min(x+d, r.Max.X), r.Min.Y+2), clr)
		c.fill(image.Rect(x, r.Max.Y-2, min(x+d, r.Max.X), r.Max.Y), clr)
	}
	for y := r.Min.Y; y < r.Max.Y; y += 2 * d {
		c.fill(image.Rect(r.Min.X, y, r.Min.X+2, min(y+d, r.Max.Y)), clr)
		c.fill(image.Rect(r.Max.X-2, y, r.Max.X, min(y+d, r.Max.Y)), clr)
	}
}

func (c canvas) glyph(name string, at image.Point, size int, clr color.RGBA) {
	var op ebiten.DrawImageOptions
	op.GeoM.Translate(float64(at.X-size/2), float64(at.Y-size/2))
	c.dst.DrawImage(iconImage(name, clr, size), &op)
}

// fit shortens a value that is wider than the room for it.
func (c canvas) fit(value string, scale float64, bold bool, room int) string {
	if c.measure(value, scale, bold) <= room {
		return value
	}
	runes := []rune(value)
	low, high := 0, len(runes)
	for low < high {
		if n := (low + high + 1) / 2; c.measure(string(runes[:n])+"…", scale, bold) <= room {
			low = n
		} else {
			high = n - 1
		}
	}
	return strings.TrimSpace(string(runes[:low])) + "…"
}

// lines breaks a value into at most n lines, and shortens the last one.
func (c canvas) lines(value string, scale float64, room, n int) []string {
	if first, rest, broken := strings.Cut(value, "\n"); broken && n > 1 {
		lines := c.lines(first, scale, room, n-1)
		return append(lines, c.lines(rest, scale, room, n-len(lines))...)
	}
	var lines []string
	for value = strings.Join(strings.Fields(value), " "); value != ""; {
		if len(lines) == n-1 {
			return append(lines, c.fit(value, scale, false, room))
		}
		at, prev := 0, ' ' // Korean has spaces, so break it only there.
		for i, r := range value + " " {
			if i == 0 || !breaks(prev, r) || prev == ' ' || r != ' ' && unicode.Is(unicode.Hangul, prev) {
				prev = r
				continue
			}
			prev = r
			if at > 0 && c.measure(value[:i], scale, false) > room {
				break
			}
			at = i
		}
		lines = append(lines, c.fit(value[:at], scale, false, room))
		value = strings.TrimSpace(value[at:])
	}
	return lines
}

// breaks reports whether a line can end between two characters.
func breaks(prev, next rune) bool {
	switch {
	case next == ' ', prev == ' ':
		return true
	case unicode.Is(unicode.Katakana, prev) && unicode.Is(unicode.Katakana, next),
		unicode.In(prev, unicode.Ps, unicode.Pi), unicode.In(next, unicode.Pe, unicode.Pf, unicode.Po),
		strings.ContainsRune("ーぁぃぅぇぉっゃゅょァィゥェォッャュョ々", next):
		return false // Inside a katakana word, or beside a mark.
	}
	return broad(prev) || broad(next)
}

func broad(r rune) bool {
	kind := width.LookupRune(r).Kind()
	return kind == width.EastAsianWide || kind == width.EastAsianFullwidth
}

// note writes a message of up to two lines with its middle at y.
func (c canvas) note(value string, x, y, room int, clr color.RGBA, align text.Align) {
	lines := c.lines(value, 1, room, 2)
	step := 3 * c.u / 4
	y -= (len(lines) - 1) * step / 2
	for i, line := range lines {
		c.put(line, x, y+i*step, 1, clr, false, align)
	}
}

// A stop is one control that Tab can reach. The list has no action, and shows
// the focus itself.
type stop struct {
	widget guigui.Widget
	act    func()
	rect   image.Rectangle
}

// focusRing moves the keyboard between the controls of a screen. The ring
// appears with the first Tab, so a person who uses the pointer never sees it.
type focusRing struct {
	stops []stop
	index int           // The place of the last focus, for the next Tab.
	on    guigui.Widget // A control can leave the screen. Its neighbour must not get its keys.
	shown bool
}

// Each Build adds the controls again, in reading order.
func (f *focusRing) reset() { f.stops = f.stops[:0] }

func (f *focusRing) add(a *guigui.ChildAdder, v *control) {
	a.AddWidget(v)
	if v.act != nil {
		f.stops = append(f.stops, stop{widget: v, act: v.act})
	}
}

// field adds a widget that reads the keys itself, such as the list.
func (f *focusRing) field(w guigui.Widget) {
	f.stops = append(f.stops, stop{widget: w})
}

func (f *focusRing) place(l *guigui.ChildLayouter, w guigui.Widget, r image.Rectangle) {
	l.LayoutWidget(w, r.Inset(-1)) // The edge of a control is outside r.
	f.mark(w, r)
}

func (f *focusRing) mark(w guigui.Widget, r image.Rectangle) {
	for i := range f.stops {
		if f.stops[i].widget == w {
			f.stops[i].rect = r
		}
	}
}

// at returns the place of a control.
func (f *focusRing) at(w guigui.Widget) image.Rectangle {
	for _, s := range f.stops {
		if s.widget == w {
			return s.rect
		}
	}
	return image.Rectangle{}
}

func (f *focusRing) current() (stop, bool) {
	i := slices.IndexFunc(f.stops, func(s stop) bool { return s.widget == f.on })
	if !f.shown || i < 0 {
		return stop{}, false
	}
	return f.stops[i], true
}

// keys handles Tab, Enter and Space. The screen calls it in Tick, while nothing
// covers it.
func (f *focusRing) keys(c *guigui.Context) {
	if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) {
		f.shown = false
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyTab) && len(f.stops) > 0 {
		step := 1
		if ebiten.IsKeyPressed(ebiten.KeyShift) {
			step = -1
		}
		for i, s := range f.stops {
			if s.widget == f.on || c.IsFocusedOrHasFocusedDescendant(s.widget) {
				f.index, f.shown = i, true // Also from the list that the person clicked.
			}
		}
		f.index = min(f.index, len(f.stops)-1) // Controls can leave the screen.
		if f.shown {
			f.index = (f.index + step + len(f.stops)) % len(f.stops)
		}
		f.on, f.shown = f.stops[f.index].widget, true
	}
	s, ok := f.current()
	if !ok {
		return
	}
	if !c.IsFocusedOrHasFocusedDescendant(s.widget) {
		c.SetFocused(s.widget, true) // Guigui draws the whole window again.
	}
	if s.act == nil {
		return
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyEnter) || inpututil.IsKeyJustPressed(ebiten.KeyNumpadEnter) || inpututil.IsKeyJustPressed(ebiten.KeySpace) {
		s.act()
		guigui.RequestRebuild()
	}
}

func (f *focusRing) writeStateKey(k *guigui.StateKeyWriter) {
	k.WriteBool(f.shown)
	k.WriteInt(f.index)
}

func (f *focusRing) draw(c canvas) {
	if s, ok := f.current(); ok && s.act != nil {
		clr := theme.sync.fill
		basicwidgetdraw.DrawRoundedRectBorder(c.ctx, c.dst, s.rect.Inset(-4), clr, clr, 2*c.u/5+4, 2, basicwidgetdraw.RoundedRectBorderTypeRegular)
	}
}
