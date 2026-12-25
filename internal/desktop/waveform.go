package desktop

import (
	"image"
	"image/color"
	"math"
	"slices"
	"time"

	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

// A waveform eases its bars to the latest heights.
type waveform struct {
	of     *recording
	news   int // How much the heights come from.
	target []float64
	bars   []float64 // From 0 to 1.
}

func barStep(u int) int { return max(3, u/7) }

// tick moves n bars towards their heights, and reports whether the picture
// changed. It asks for new heights when there is news.
func (w *waveform) tick(rec *recording, n, news int, heights func(bars []float64)) bool {
	fresh := w.of != rec || len(w.bars) != n
	if fresh || w.news != news {
		w.target = make([]float64, n)
		heights(w.target)
	}
	w.of, w.news = rec, news
	if fresh { // Another recording or another size is not news, so nothing moves.
		w.bars = slices.Clone(w.target)
		return true
	}
	moved := false
	for i, to := range w.target {
		if d := to - w.bars[i]; math.Abs(d) < 0.004 {
			moved = moved || d != 0
			w.bars[i] = to
		} else {
			moved = true
			w.bars[i] += d * 0.2
		}
	}
	return moved
}

// loudness gives each bar its part of the levels. The loudest bar has a height of 1.
func loudness(bars, levels []float64) {
	for i := range bars {
		from := i * len(levels) / len(bars)
		part := levels[from:max(from+1, (i+1)*len(levels)/len(bars))]
		for _, db := range part {
			bars[i] += math.Pow(10, db/10)
		}
		bars[i] = math.Sqrt(bars[i] / float64(len(part)))
	}
	level(bars)
}

// arriving fills the bars up to the newest level. The processor reports a level
// for about each two seconds of sound, so several bars share one.
func arriving(bars []float64, levels []heard) {
	next := 0
	for i := range bars {
		for next < len(levels) && levels[next].at < (float64(i)+0.5)/float64(len(bars)) {
			next++
		}
		if next == len(levels) {
			break
		}
		bars[i] = math.Pow(10, levels[next].level/20)
	}
	level(bars)
}

// samples returns how many bars the levels of a whole pass fill: one for each,
// or fewer in a narrow picture.
func samples(levels []heard, room int) int {
	if len(levels) < 2 {
		return room
	}
	apart := (levels[len(levels)-1].at - levels[0].at) / float64(len(levels)-1)
	return max(1, min(room, int(1/apart)))
}

// sampled shows the loudest level in each bar, on the scale of the level meter.
func sampled(bars []float64, levels []heard) {
	for _, l := range levels {
		i := min(len(bars)-1, int(l.at*0.999*float64(len(bars))))
		bars[i] = max(bars[i], 0.01, 1-l.level/quietest)
	}
}

func level(bars []float64) {
	peak := max(1e-3, slices.Max(append(bars, 0)))
	for i := range bars {
		bars[i] /= peak
	}
}

// draw shows the bars in r, and the marked parts of the recording in their
// colours.
func (w *waveform) draw(c canvas, r image.Rectangle, bar color.RGBA, length float64, marks []mark) {
	middle, step := float32(r.Min.Y+r.Max.Y)/2, max(1, r.Dx()/max(1, len(w.bars)))
	first := r.Min.X + (r.Dx()-step*len(w.bars))/2
	for _, m := range marks {
		if at := m.place(r, length); !at.Empty() {
			c.fill(at, m.tone.wash)
		}
	}
	c.fill(image.Rect(r.Min.X, int(middle), r.Max.X, int(middle)+1), theme.subtle)
	for i, v := range w.bars {
		x := first + i*step
		if v == 0 {
			continue
		}
		clr := bar
		for _, m := range marks {
			if at := m.place(r, length); x >= at.Min.X && x < at.Max.X {
				clr = m.tone.fill
			}
		}
		h := float32(max(2, 0.94*v*float64(r.Dy())))
		vector.FillRect(c.dst, float32(x), middle-h/2, float32(step-max(1, step/5)), h, clr, false)
	}
}

// A mark is a named part of a recording, with its label above or under the
// waveform.
type mark struct {
	span
	name, none string // None is the label when the recording has no such part.
	tone       tone
	under      bool
}

func (m mark) place(r image.Rectangle, length float64) image.Rectangle {
	if m.to <= m.from || length <= 0 {
		return image.Rectangle{}
	}
	x := func(t time.Duration) int { return r.Min.X + int(min(1, t.Seconds()/length)*float64(r.Dx())) }
	r.Min.X, r.Max.X = x(m.from), min(r.Max.X, max(x(m.to), x(m.from)+3))
	return r
}

// label names the part in the lane beside the waveform, with a line as wide as
// the part.
func (m mark) label(c canvas, wave, lane image.Rectangle, length float64) {
	at, y := m.place(wave, length), (lane.Min.Y+lane.Max.Y)/2
	if at.Empty() {
		c.put(m.none, lane.Min.X, y, 1, theme.subtle, false, text.AlignStart)
		return
	}
	line := image.Rect(at.Min.X, lane.Max.Y-c.u/8, at.Max.X, lane.Max.Y)
	if m.under {
		line.Min.Y, line.Max.Y = lane.Min.Y, lane.Min.Y+c.u/8
	}
	c.fill(line, m.tone.fill)
	value := facts(m.name, clock(m.from.Seconds())+"-"+clock(m.to.Seconds()))
	width := c.measure(value, 1, true)
	x := max(lane.Min.X, min(lane.Max.X-width, (at.Min.X+at.Max.X-width)/2))
	c.put(value, x, y, 1, m.tone.text, true, text.AlignStart)
}

// progress shows a part of the work, usually from its start. The gradient stays in its place
// and does not stretch.
func (c canvas) progress(r image.Rectangle, from, to float64) {
	c.fill(r, theme.line)
	width := float64(r.Dx())
	c.sweep(r, r.Min.X+int(from*width), r.Min.X+int(min(1, to)*width), theme.gradient)
}

// sweep fills r from x to end. The colour depends on the place in r, from 0 to 1.
func (c canvas) sweep(r image.Rectangle, x, end int, at func(float64) color.RGBA) {
	for ; x < end; x += 3 {
		c.fill(image.Rect(x, r.Min.Y, min(x+3, end), r.Max.Y), at(float64(x-r.Min.X)/float64(r.Dx())))
	}
}

// star draws one star of a rating. An empty star is only an outline.
func (c canvas) star(centre image.Point, size int, full bool, clr color.RGBA) {
	var p vector.Path
	for i := range 10 {
		radius := float64(size) / 2
		if i%2 == 1 {
			radius *= 0.45
		}
		sin, cos := math.Sincos(float64(i)*math.Pi/5 - math.Pi/2)
		x, y := float32(float64(centre.X)+radius*cos), float32(float64(centre.Y)+radius*sin)
		if i == 0 {
			p.MoveTo(x, y)
		} else {
			p.LineTo(x, y)
		}
	}
	p.Close()
	op := &vector.DrawPathOptions{AntiAlias: true}
	op.ColorScale.ScaleWithColor(clr)
	if full {
		vector.FillPath(c.dst, &p, nil, op)
	}
	vector.StrokePath(c.dst, &p, &vector.StrokeOptions{Width: float32(c.u) / 16, LineJoin: vector.LineJoinRound}, op)
}
