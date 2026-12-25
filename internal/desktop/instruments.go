package desktop

import (
	_ "embed"
	"image"
	"image/color"
	"math"
	"sync"

	"github.com/guigui-gui/guigui/basicwidget/basicwidgetdraw"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
	"github.com/linuxmatters/jive-vocals/internal/locale"
	"github.com/nicksnyder/go-i18n/v2/i18n"
)

//go:embed shaders/voiceprint.kage
var voiceprintSource []byte

//go:embed shaders/ring.kage
var ringSource []byte

func compiled(source []byte) *ebiten.Shader {
	s, err := ebiten.NewShader(source)
	if err != nil {
		panic(err) // The source is part of Vocals.
	}
	return s
}

var (
	voiceprintShader = sync.OnceValue(func() *ebiten.Shader { return compiled(voiceprintSource) })
	ringShader       = sync.OnceValue(func() *ebiten.Shader { return compiled(ringSource) })
)

// wave goes from 0 to 1 and back, once for each count of ticks.
func wave(ticks, count int) float64 {
	return 0.5 - 0.5*math.Cos(2*math.Pi*float64(ticks)/float64(count))
}

func fade(clr color.RGBA, a float64) color.RGBA {
	part := func(v uint8) uint8 { return uint8(float64(v) * a) }
	return color.RGBA{part(clr.R), part(clr.G), part(clr.B), part(clr.A)}
}

func vec3(colours ...color.RGBA) []float32 {
	var out []float32
	for _, clr := range colours {
		out = append(out, float32(clr.R)/255, float32(clr.G)/255, float32(clr.B)/255)
	}
	return out
}

// shade draws a shader in r. The shader gets its place in r as a colour.
func (c canvas) shade(r image.Rectangle, s *ebiten.Shader, img *ebiten.Image, uniforms map[string]any) {
	corner := func(x, y int, u, v float32) ebiten.Vertex {
		return ebiten.Vertex{DstX: float32(x), DstY: float32(y), ColorR: u, ColorG: v, ColorA: 1}
	}
	op := ebiten.DrawTrianglesShaderOptions{Uniforms: uniforms}
	op.Images[0] = img
	c.dst.DrawTrianglesShader([]ebiten.Vertex{
		corner(r.Min.X, r.Min.Y, 0, 0), corner(r.Max.X, r.Min.Y, 1, 0),
		corner(r.Min.X, r.Max.Y, 0, 1), corner(r.Max.X, r.Max.Y, 1, 1),
	}, []uint16{0, 1, 2, 1, 2, 3}, s, &op)
}

// A look at a voiceprint.
type portrait struct {
	tones  [3]color.RGBA
	length float64 // Of the recording in seconds, or 0.
	gate   float64 // Louder sound is voice, in dB.
	reach  float64 // The colour ends here.
	beam   float64 // The place of the light. Less than 0 for none.
}

func (c canvas) voice(r image.Rectangle, v *voiceprint, p portrait) {
	if r.Dx() < c.u || r.Dy() < c.u/2 {
		return
	}
	if v == nil || v.image == nil || v.drawn == 0 {
		c.round(r, theme.paper, c.u/4)
		return
	}
	filled := 1.0
	if !v.whole && p.length > 0 {
		filled = min(1, v.length/p.length)
	}
	split := 0.46
	if r.Dy() < 5*c.u/2 { // Too little for two pictures.
		split = 1
	}
	c.shade(r, voiceprintShader(), v.image, map[string]any{
		"Size":    []float32{float32(r.Dx()), float32(r.Dy())},
		"Radius":  float32(c.u) / 4,
		"Columns": float32(v.drawn),
		"Filled":  float32(filled),
		"Split":   float32(split),
		"Bar":     float32(max(3, c.u/7)),
		"Gate":    float32(height(math.Pow(10, p.gate/20))),
		"Reach":   float32(p.reach),
		"Beam":    float32(p.beam),
		"Paper":   vec3(theme.paper),
		"Ghost":   vec3(theme.subtle),
		"Quiet":   vec3(blend(theme.paper, theme.subtle, 0.7)),
		"Light":   vec3(theme.gradient(max(0, p.beam))),
		"Voice":   vec3(p.tones[:]...),
		"Heat":    vec3(theme.heat[:]...),
	})
}

func (c canvas) ring(r image.Rectangle, done, pulse float64) {
	c.shade(r, ringShader(), nil, map[string]any{
		"Size":  float32(r.Dx()),
		"Thick": float32(r.Dx()) / 11,
		"Done":  float32(done),
		"Pulse": float32(pulse),
		"Track": vec3(theme.line),
		"Stops": vec3(theme.stops[:]...),
	})
}

// The meter shows the same range as the terminal.
const quietest = -70.0

// meter draws the level as a row of lights, with its falling peak.
func (c canvas) meter(r image.Rectangle, level, peak float64) {
	step := max(5, c.u/4)
	count := r.Dx() / step
	for i := range count {
		at := image.Rect(r.Min.X+i*step, r.Min.Y, r.Min.X+(i+1)*step-max(2, step/4), r.Max.Y)
		db := quietest * (1 - (float64(i)+0.5)/float64(count))
		clr := theme.loudness(db)
		switch {
		case db <= level:
		case math.Abs(db-peak) <= -quietest/float64(count)/2 && peak > quietest+1:
			clr = theme.ink
		default:
			clr = blend(theme.chrome, clr, 0.16)
		}
		c.round(at, clr, max(1, step/6))
	}
}

// A gauge is one measurement with its place on a scale.
type gauge struct {
	name, unit string
	low, high  float64
	from, to   float64 // From is the value before, or the low end of a range.
	hasFrom    bool
	known      bool
	span       bool // From and to are the ends of a range.
	digits     int
	target     float64 // The delivery target. 0 for none.
	value      string  // Instead of the number.
	tone       color.RGBA
}

// amount writes a level. The terminal shows the same limit for the noise floor.
func (g gauge) amount(v float64) string {
	if g.digits == 0 && (math.IsInf(v, -1) || v <= -96) {
		return "< -96"
	}
	return locale.Decimal(v, g.digits)
}

// gauge draws a measurement. The part from 0 to 1 moves it from its old value
// to its new one.
func (c canvas) gauge(r image.Rectangle, g gauge, part float64) {
	u := c.u
	top, middle, bar := r.Min.Y+u/3, r.Min.Y+r.Dy()/2+u/10, r.Max.Y-u/6
	c.put(c.fit(g.name, 1, false, r.Dx()), r.Min.X, top, 1, theme.subtle, false, text.AlignStart)
	track := image.Rect(r.Min.X, bar-u/12, r.Max.X, bar+u/12)
	c.round(track, theme.line, u/12)
	if !g.known {
		value := locale.Say(notMeasuredText)
		c.put(c.fit(value, 1.1, false, r.Dx()), r.Min.X, middle, 1.1, theme.subtle, false, text.AlignStart)
		return
	}
	now := g.to
	if g.hasFrom && !g.span && !math.IsInf(g.from+g.to, 0) {
		now = g.from + (g.to-g.from)*part
	}
	old, value, unit := "", g.value, " "+g.unit
	if value == "" {
		value = g.amount(now)
	}
	if g.hasFrom && !g.span {
		old = g.amount(g.from) + " → "
	}
	code := c.code()
	need := code.measure(old, 1.1, false) + code.measure(value, 1.6, true) + code.measure(unit, 1, false)
	scale := min(1, float64(r.Dx())/float64(max(1, need)))
	x := r.Min.X
	x += code.put(old, x, middle, 1.1*scale, theme.subtle, false, text.AlignStart)
	x += code.put(value, x, middle, 1.6*scale, theme.ink, true, text.AlignStart)
	code.put(unit, x, middle, scale, theme.subtle, false, text.AlignStart)

	place := func(v float64) int {
		return track.Min.X + int(max(0, min(1, (v-g.low)/(g.high-g.low)))*float64(track.Dx()))
	}
	start := place(g.low)
	if g.hasFrom {
		start = place(g.from)
	}
	end := place(now)
	lit := image.Rect(min(start, end), track.Min.Y, max(start, end), track.Max.Y)
	c.round(lit, blend(theme.line, g.tone, 0.6), u/12)
	if g.target != 0 {
		x := place(g.target)
		c.fill(image.Rect(x-1, bar-u/4, x+1, bar+u/6), theme.ink)
	}
	if g.hasFrom {
		c.dot(start, bar, float32(u)/8, theme.subtle)
	}
	c.dot(end, bar, float32(u)/3.2, fade(g.tone, 0.3))
	c.dot(end, bar, float32(u)/6, g.tone)
}

func (c canvas) round(r image.Rectangle, clr color.RGBA, radius int) {
	basicwidgetdraw.DrawRoundedRect(c.ctx, c.dst, r, clr, radius)
}

func (c canvas) dot(x, y int, radius float32, clr color.RGBA) {
	vector.FillCircle(c.dst, float32(x), float32(y), radius, clr, true)
}

func rating(stars int) string {
	switch stars {
	case 5:
		return locale.Say(i18n.Message{ID: "rating-excellent", Description: "A rating with five of five stars.", Other: "Excellent"})
	case 4:
		return locale.Say(i18n.Message{ID: "rating-great", Description: "A rating with four of five stars.", Other: "Great"})
	case 3:
		return locale.Say(i18n.Message{ID: "rating-good", Description: "A rating with three of five stars.", Other: "Good"})
	case 2:
		return locale.Say(i18n.Message{ID: "rating-fair", Description: "A rating with two of five stars.", Other: "Fair"})
	}
	return locale.Say(i18n.Message{ID: "rating-poor", Description: "The lowest rating, with one of five stars.", Other: "Poor"})
}

// rated draws the stars and the name of a rating with its right end at x, and
// returns its left end. The name can stay out. New stars arrive one after another and throw sparks.
func (c canvas) rated(x, y, stars, since int, named bool) int {
	const apart = 7
	u := c.u
	size, step := 4*u/5, u
	if named {
		word := rating(stars)
		x -= c.measure(word, 1.2, true)
		if since > stars*apart {
			c.put(word, x, y, 1.2, theme.ink, true, text.AlignStart)
		}
		x -= u / 4
	}
	x -= 5 * step
	for i := range 5 {
		at := image.Pt(x+i*step+step/2, y)
		c.star(at, size, false, theme.line)
		if i >= stars || since <= i*apart {
			continue
		}
		age := float64(since-i*apart) / 18
		grow := 1.0
		if age < 1 {
			grow = 1 + 0.7*math.Sin(math.Pi*min(1, age))*(1-age)
		}
		c.star(at, int(float64(size)*grow*min(1, 3*age)), true, theme.warning.fill)
		if age < 1.6 {
			for ray := range 6 {
				sin, cos := math.Sincos(float64(ray)*math.Pi/3 + float64(i))
				far := float64(size) * (0.5 + 0.9*smooth(age/1.6))
				c.dot(at.X+int(far*cos), at.Y+int(far*sin), float32(u)/14, fade(theme.gradient(float64(ray)/5), 1-age/1.6))
			}
		}
	}
	return x
}

// star draws one star of a rating.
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

// sweep fills r from its start with the gradient of progress.
func (c canvas) sweep(r image.Rectangle, done float64) {
	end := r.Min.X + int(done*float64(r.Dx()))
	for x := r.Min.X; x < end; x += 4 {
		c.fill(image.Rect(x, r.Min.Y, min(x+4, end), r.Max.Y), theme.gradient(float64(x-r.Min.X)/float64(r.Dx())))
	}
}
