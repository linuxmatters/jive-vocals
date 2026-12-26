// Command film makes the feature film from the recorded shots.
//
//	film DIR OUT.mp4            writes the film.
//	film DIR OUT.png SECONDS    writes one picture of the film, OUT-SECONDS.png.
//	film -shrink IN.png OUT.png WIDTH   makes a smaller picture.
//
// DIR is the work folder of run.sh. The sound is DIR/art/film.wav, and FONTS is
// the folder with Poppins.
package main

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

const (
	width, height = 1920, 1080
	fps           = 30
	winX, winY    = 160, 152
	winW, winH    = 1600, 900
	corner        = 18
	source        = 2 // Pixels in a shot for each logical pixel.
	fade          = 7 // Frames of a change of scene.
)

func check(err error) {
	if err != nil {
		_ = log.Output(2, err.Error())
		os.Exit(1)
	}
}

func hex(n uint32) color.RGBA { return color.RGBA{byte(n >> 16), byte(n >> 8), byte(n), 255} }

var (
	ink    = hex(0xcdd6f4)
	subtle = hex(0xa6adc8)
	teal   = hex(0x94e2d5)
	peach  = hex(0xfab387)
	mauve  = hex(0xcba6f7)
	red    = hex(0xf38ba8)
	yellow = hex(0xf9e2af)
	green  = hex(0xa6e3a1)
	blue   = hex(0x89b4fa)
	pink   = hex(0xf5c2e7)
)

func ease(t float64) float64 {
	t = max(0, min(1, t))
	return t * t * t * (t*(6*t-15) + 10)
}

func lerp(a, b, t float64) float64 { return a + (b-a)*t }

// A view is the part of the window on screen: its centre in logical pixels and the zoom.
type view struct{ at, x, y, zoom float64 }

type scene struct {
	seconds float64
	shot    string  // Folder of the shot under DIR.
	from    float64 // Start in the shot, in seconds.
	speed   float64
	caption string // The words between stars are in the accent.
	accent  color.RGBA
	views   []view
	draw    func(img *image.RGBA, t float64)
	frames  []frame
}

type frame struct {
	path  string
	x, y  float64
	press int // Frames since the button went down.
}

var whole = view{0, 640, 360, 1}

var scenes = []scene{
	{seconds: 4, draw: hook},
	{seconds: 4, shot: "run-final/add", speed: 0.87, caption: "Add *one recording for each presenter*", accent: teal},
	{
		seconds: 4, shot: "run-final/analyse", speed: 1.75, caption: "*Analyse* says how to record the next one better", accent: yellow,
		views: []view{whole, {2.3, 640, 360, 1}, {3.1, 480, 395, 1.33}},
	},
	{
		seconds: 5, shot: "run-final/polish", from: 0.6, speed: 2.8, caption: "*Polish* sets every filter to fit each voice", accent: mauve,
		views: []view{whole, {1.2, 640, 360, 1}, {2.1, 500, 270, 1.28}},
	},
	{seconds: 3, shot: "run-final/polish", from: 14.6, speed: 1, caption: "Every voice, *at the same level*", accent: pink},
	{seconds: 12, draw: hear},
	{
		seconds: 6, shot: "run-final/take", from: 0.2, speed: 0.75, caption: "Finished files, *ready for your editor*", accent: green,
		views: []view{whole, {0.8, 640, 360, 1}, {2.2, 850, 200, 1.5}},
	},
	{seconds: 4, draw: card},
}

func load(dir string) {
	for i := range scenes {
		s := &scenes[i]
		if s.shot == "" {
			continue
		}
		f, err := os.Open(filepath.Join(dir, s.shot, "frames.txt"))
		check(err)
		press := 1000
		was := 0
		for sc := bufio.NewScanner(f); sc.Scan(); {
			var name string
			var fr frame
			var down, shape int
			_, err := fmt.Sscan(sc.Text(), &name, &fr.x, &fr.y, &down, &shape)
			check(err)
			press++
			if down == 1 && was == 0 {
				press = 0
			}
			was = down
			fr.press = press
			fr.path = filepath.Join(dir, s.shot, name)
			s.frames = append(s.frames, fr)
		}
		check(f.Close())
	}
}

var faces sync.Map

type faceKey struct {
	size float64
	bold bool
}

func lettering(bold bool) []byte {
	name := "Poppins-Regular.ttf"
	if bold {
		name = "Poppins-Bold.ttf"
	}
	data, err := os.ReadFile(filepath.Join(os.Getenv("FONTS"), name))
	check(err)
	return data
}

// A face is not safe for more than one goroutine, so each text run makes its own.
var fonts = func() (f [2]*opentype.Font) {
	for i := range f {
		var err error
		f[i], err = opentype.Parse(lettering(i == 1))
		check(err)
	}
	return
}()

func face(size float64, bold bool) font.Face {
	pool, _ := faces.LoadOrStore(faceKey{size, bold}, &sync.Pool{New: func() any {
		i := 0
		if bold {
			i = 1
		}
		f, err := opentype.NewFace(fonts[i], &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingNone})
		check(err)
		return f
	}})
	return pool.(*sync.Pool).Get().(font.Face)
}

func done(size float64, bold bool, f font.Face) {
	pool, _ := faces.Load(faceKey{size, bold})
	pool.(*sync.Pool).Put(f)
}

func measure(s string, size float64, bold bool) float64 {
	f := face(size, bold)
	defer done(size, bold, f)
	return float64(font.MeasureString(f, s)) / 64
}

func text(img *image.RGBA, s string, size, x, y float64, bold bool, c color.RGBA, alpha float64) {
	if alpha <= 0 {
		return
	}
	f := face(size, bold)
	defer done(size, bold, f)
	c2 := color.NRGBA{c.R, c.G, c.B, uint8(255 * min(1, alpha))}
	d := font.Drawer{Dst: img, Src: image.NewUniform(c2), Face: f, Dot: fixed.Point26_6{X: fixed.Int26_6(x * 64), Y: fixed.Int26_6(y * 64)}}
	d.DrawString(s)
}

func centre(img *image.RGBA, s string, size, y float64, bold bool, c color.RGBA, alpha float64) {
	text(img, s, size, (width-measure(s, size, bold))/2, y, bold, c, alpha)
}

func mix(p []uint8, c color.RGBA, a float64) {
	for k, v := range []uint8{c.R, c.G, c.B} {
		p[k] = uint8(float64(p[k])*(1-a) + float64(v)*a + 0.5)
	}
}

func fill(img *image.RGBA, r image.Rectangle, c color.RGBA, a float64) {
	r = r.Intersect(img.Rect)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			mix(img.Pix[img.PixOffset(x, y):], c, a)
		}
	}
}

// edge is the distance from the rounded edge of the window. It is negative inside.
func edge(x, y float64) float64 {
	dx := math.Abs(x-(winX+winW/2.0)) - winW/2.0 + corner
	dy := math.Abs(y-(winY+winH/2.0)) - winH/2.0 + corner
	return math.Hypot(max(0, dx), max(0, dy)) + min(0, max(dx, dy)) - corner
}

// The backgrounds are drawn once: 0 is plain, 1 has the shadow of the window.
var backs = func() (b [2]*image.RGBA) {
	for i := range b {
		img := image.NewRGBA(image.Rect(0, 0, width, height))
		for y := range height {
			for x := range width {
				u, v := float64(x)/width, float64(y)/height
				glow := func(cx, cy, r float64) float64 {
					d := math.Hypot((u-cx)*1.78, v-cy) / r
					return math.Exp(-d * d * 2)
				}
				a, c, e := glow(0.1, 0, 0.9), glow(0.95, 0.15, 0.8), glow(0.5, 1.15, 0.9)
				shade := 1.0
				if i == 1 {
					shade = 1 - 0.5*math.Exp(-max(0, edge(float64(x), float64(y)-10))/22)
				}
				// A little noise stops bands in the gradient.
				n := (math.Mod(52.9829189*math.Mod(0.06711056*float64(x)+0.00583715*float64(y), 1), 1) - 0.5)
				px := img.Pix[img.PixOffset(x, y):]
				for k, base := range []float64{17, 17, 27} {
					px[k] = uint8(max(0, (base+a*[]float64{26, 14, 52}[k]+c*[]float64{4, 32, 38}[k]+e*[]float64{34, 16, 34}[k])*shade+n+0.5))
				}
				px[3] = 255
			}
		}
		b[i] = img
	}
	return
}()

// resample draws the source from (x, y) at step source pixels for each pixel of dst.
// The position is exact, so that a slow zoom does not shake.
func resample(dst *image.RGBA, src *image.RGBA, x, y, step float64) {
	w, h := dst.Rect.Dx(), dst.Rect.Dy()
	type tap struct {
		first int
		w     []float32
	}
	taps := func(n int, from float64) []tap {
		out := make([]tap, n)
		r := max(1, step)
		for i := range out {
			c := from + (float64(i)+0.5)*step - 0.5
			a, b := int(math.Ceil(c-2*r)), int(math.Floor(c+2*r))
			ws := make([]float32, b-a+1)
			var sum float32
			for k := range ws {
				t := math.Abs(float64(a+k)-c) / r
				var v float64
				if t < 1 {
					v = 1.5*t*t*t - 2.5*t*t + 1
				} else if t < 2 {
					v = -0.5*t*t*t + 2.5*t*t - 4*t + 2
				}
				ws[k] = float32(v)
				sum += float32(v)
			}
			for k := range ws {
				ws[k] /= sum
			}
			out[i] = tap{a, ws}
		}
		return out
	}
	tx, ty := taps(w, x), taps(h, y)
	lo := max(0, ty[0].first)
	hi := min(src.Rect.Dy(), ty[h-1].first+len(ty[h-1].w))
	mid := make([]float32, (hi-lo)*w*3)
	sw, sh := src.Rect.Dx(), src.Rect.Dy()
	for row := lo; row < hi; row++ {
		line := src.Pix[row*src.Stride:]
		out := mid[(row-lo)*w*3:]
		for i, t := range tx {
			var r, g, b float32
			for k, v := range t.w {
				p := line[4*max(0, min(sw-1, t.first+k)):]
				r += v * float32(p[0])
				g += v * float32(p[1])
				b += v * float32(p[2])
			}
			out[3*i], out[3*i+1], out[3*i+2] = r, g, b
		}
	}
	sum := make([]float32, w*3)
	for j, t := range ty {
		clear(sum)
		for k, v := range t.w {
			row := max(0, min(sh-1, t.first+k))
			row = max(lo, min(hi-1, row))
			for i, p := range mid[(row-lo)*w*3 : (row-lo+1)*w*3] {
				sum[i] += v * p
			}
		}
		out := dst.Pix[j*dst.Stride:]
		for i := range w {
			for k := range 3 {
				out[4*i+k] = uint8(max(0, min(255, sum[3*i+k]+0.5)))
			}
			out[4*i+3] = 255
		}
	}
}

func open(path string) *image.RGBA {
	f, err := os.Open(path)
	check(err)
	defer f.Close()
	img, err := png.Decode(f)
	check(err)
	if rgba, ok := img.(*image.RGBA); ok {
		return rgba
	}
	rgba := image.NewRGBA(image.Rect(0, 0, img.Bounds().Dx(), img.Bounds().Dy()))
	draw.Draw(rgba, rgba.Rect, img, img.Bounds().Min, draw.Src)
	return rgba
}

func (s *scene) view(t float64) view {
	if len(s.views) == 0 {
		return whole
	}
	v := s.views[0]
	for i := 1; i < len(s.views); i++ {
		a, b := s.views[i-1], s.views[i]
		if t > a.at {
			k := ease((t - a.at) / (b.at - a.at))
			v = view{t, lerp(a.x, b.x, k), lerp(a.y, b.y, k), lerp(a.zoom, b.zoom, k)}
		}
	}
	w, h := 640/v.zoom, 360/v.zoom
	v.x, v.y = max(w, min(1280-w, v.x)), max(h, min(720-h, v.y))
	return v
}

func (s *scene) window(img *image.RGBA, t float64) {
	fr := s.frames[min(len(s.frames)-1, int((s.from+t*s.speed)*fps+0.001))]
	src := open(fr.path)
	v := s.view(t)
	win := image.NewRGBA(image.Rect(0, 0, winW, winH))
	left, top := v.x-640/v.zoom, v.y-360/v.zoom
	resample(win, src, left*source, top*source, 1280/v.zoom*source/winW)
	k := winW / (1280 / v.zoom)
	pointer(win, (fr.x-left)*k, (fr.y-top)*k, fr.press)
	for y := range winH {
		for x := range winW {
			d := edge(float64(winX+x)+0.5, float64(winY+y)+0.5)
			if d >= 0.5 {
				continue
			}
			p := win.Pix[win.PixOffset(x, y):]
			c := color.RGBA{p[0], p[1], p[2], 255}
			o := img.Pix[img.PixOffset(winX+x, winY+y):]
			mix(o, c, min(1, 0.5-d))
			if d > -1.5 {
				mix(o, hex(0x585b70), 0.8*min(1, 0.5-d))
			}
		}
	}
}

func pointer(img *image.RGBA, x, y float64, press int) {
	if press < 14 {
		// A ring shows a click.
		r, a := 12+3.2*float64(press), 0.75*(1-float64(press)/14)
		for j := int(y - r - 6); j < int(y+r+6); j++ {
			for i := int(x - r - 6); i < int(x+r+6); i++ {
				if image.Pt(i, j).In(img.Rect) {
					d := math.Abs(math.Hypot(float64(i)-x, float64(j)-y) - r)
					mix(img.Pix[img.PixOffset(i, j):], yellow, a*max(0, min(1, 3.5-d)))
				}
			}
		}
	}
	size := 1.75
	if press < 5 {
		size = 1.6
	}
	shape := [][2]float64{{0, 0}, {0, 17}, {4, 13.2}, {6.9, 19.8}, {9.6, 18.6}, {6.8, 12.2}, {12, 12}}
	for _, l := range []struct {
		grow, dx, dy float64
		c            color.NRGBA
	}{{2.4, 1.5, 3, color.NRGBA{0, 0, 0, 90}}, {1.5, 0, 0, color.NRGBA{17, 17, 27, 255}}, {0, 0, 0, color.NRGBA{255, 255, 255, 255}}} {
		r := vector.NewRasterizer(60, 60)
		// Eight copies around the arrow make its outline.
		n := 1
		if l.grow > 0 {
			n = 12
		}
		mask := image.NewAlpha(image.Rect(0, 0, 60, 60))
		for q := range n {
			a := 2 * math.Pi * float64(q) / float64(n)
			fx, fy := x-math.Floor(x)+12+l.grow*math.Cos(a)+l.dx, y-math.Floor(y)+12+l.grow*math.Sin(a)+l.dy
			r.Reset(60, 60)
			for i, p := range shape {
				px, py := float32(fx+p[0]*size), float32(fy+p[1]*size)
				if i == 0 {
					r.MoveTo(px, py)
				} else {
					r.LineTo(px, py)
				}
			}
			r.ClosePath()
			r.Draw(mask, mask.Rect, image.Opaque, image.Point{})
		}
		at := image.Pt(int(math.Floor(x))-12, int(math.Floor(y))-12)
		draw.DrawMask(img, image.Rectangle{at, at.Add(image.Pt(60, 60))}, image.NewUniform(l.c), image.Point{}, mask, image.Point{}, draw.Over)
	}
}

func (s *scene) words(img *image.RGBA, t float64) {
	const size = 64
	k := ease((t + 0.05) / 0.4)
	parts := strings.Split(s.caption, "*")
	x := (width - measure(strings.Join(parts, ""), size, true)) / 2
	for i, p := range parts {
		c := ink
		if i%2 == 1 {
			c = s.accent
		}
		text(img, p, size, x, 102+26*(1-k), true, c, k)
		x += measure(p, size, true)
	}
}

// The words of the opening. Each has its own size, as the voices in a raw recording do.
var hookWords = []struct {
	s    string
	size float64
	line int
}{{"Some", 58, 0}, {"voices", 74, 0}, {"are", 44, 0}, {"quiet.", 40, 0}, {"Some", 150, 1}, {"are", 176, 1}, {"LOUD!", 214, 1}}

const levelled = 112.0

// hook shows words at uneven sizes in noise. On the second bar they become level.
func hook(img *image.RGBA, t float64) {
	k := ease((t - 1.8) / 0.4)
	noise(img, t, 1-k)
	for line := range 2 {
		wide := -26.0
		size := func(i int) float64 { return lerp(hookWords[i].size, levelled, k) }
		for i, w := range hookWords {
			if w.line == line {
				wide += measure(w.s, size(i), true) + 26
			}
		}
		x := (width - wide) / 2
		for i, w := range hookWords {
			if w.line != line {
				continue
			}
			var c color.RGBA
			y := lerp(470, 560, k) + float64(line)*lerp(250, 150, k)
			shake := 0.0
			if line == 0 {
				c = mixed(hex(0x7f849c), ink, k)
			} else {
				c = mixed(red, ink, k)
				shake = (1 - k) * 5 * math.Sin(float64(int(t*fps))*2.4+float64(i))
			}
			text(img, w.s, size(i), x+shake, y-shake/2, true, c, ease((t-0.05-0.17*float64(i))/0.1))
			x += measure(w.s, size(i), true) + 26
		}
	}
	brand(img, 190, 92, ease((t-1.9)/0.4))
}

func mixed(a, b color.RGBA, k float64) color.RGBA {
	return color.RGBA{uint8(lerp(float64(a.R), float64(b.R), k)), uint8(lerp(float64(a.G), float64(b.G), k)), uint8(lerp(float64(a.B), float64(b.B), k)), 255}
}

// noise draws coarse grain that changes with each third frame.
func noise(img *image.RGBA, t, alpha float64) {
	if alpha <= 0 {
		return
	}
	seed := uint32(int(t*fps)/3 + 1)
	for y := 0; y < height; y += 4 {
		for x := 0; x < width; x += 4 {
			h := (uint32(x)*374761393 + uint32(y)*668265263) ^ seed*2654435761
			h = (h ^ h>>13) * 1274126177
			if v := float64((h^h>>16)&255) / 255; v > 0.72 {
				fill(img, image.Rect(x, y, x+4, y+4), subtle, alpha*0.16*(v-0.72)/0.28)
			}
		}
	}
}

// A take is the sentence that the film plays, before or after Vocals.
type take struct {
	title, note string
	at          float64 // Start of the sound in the scene.
	top         float64
	from, to    color.RGBA
	bars        []float64 // Peak of each part, from 0 to 1.
}

const (
	bars     = 132
	sentence = 5.14
	paneX    = 160.0
	paneW    = 1600.0
	paneH    = 300.0
)

var takes = [2]take{
	{title: "Before", note: "-30.8 LUFS", at: 0.9, top: 170, from: blue, to: teal},
	{title: "After", note: "-16.1 LUFS", at: 6.4, top: 510, from: mauve, to: peach},
}

// measureTakes reads the peaks from the sound of the film, so both have one scale.
func measureTakes(sound [2][]float32, start float64) {
	for i := range takes {
		tk := &takes[i]
		tk.bars = make([]float64, bars)
		first := (start + tk.at) * 48000
		for b := range tk.bars {
			n := sentence * 48000 / bars
			for _, v := range sound[0][int(first+float64(b)*n):int(first+float64(b+1)*n)] {
				tk.bars[b] = max(tk.bars[b], math.Abs(float64(v)))
			}
		}
	}
}

var said = []struct {
	s  string
	at float64 // When the voice says it, in seconds from the start of the sentence.
}{{"It", 0.1}, {"does", 0.4}, {"seem", 0.85}, {"very", 1.3}, {"quiet", 1.95}, {"if", 2.55}, {"I", 2.65}, {"speak", 2.8}, {"at", 3.05}, {"a", 3.15}, {"normal", 3.3}, {"volume.", 3.65}, {"Yeah,", 4.15}, {"that", 4.35}, {"seems", 4.5}, {"fine.", 4.75}}

func hear(img *image.RGBA, t float64) {
	s := scene{caption: "*Hear it* as recorded", accent: blue}
	if t > 6 {
		s = scene{caption: "*Hear it* after Jive Vocals", accent: pink}
		s.words(img, t-6)
	} else {
		s.words(img, t)
	}
	now := 0
	if t > 6 {
		now = 1
	}
	for i := range takes {
		tk := &takes[i]
		show := ease((t - 0.1 - 0.15*float64(i)) / 0.4)
		if i != now {
			show *= 0.55
		}
		panel(img, tk, show, (t-tk.at)/sentence)
	}
	// The words of the sentence, in time with the voice.
	const size, gap = 40.0, 11.5
	tk := &takes[now]
	wide := -gap
	for _, w := range said {
		wide += measure(w.s, size, true) + gap
	}
	x := (width - wide) / 2
	for _, w := range said {
		k := ease((t - tk.at - w.at + 0.08) / 0.12)
		c := mixed(hex(0x45475a), mixed(subtle, ink, float64(now)), k)
		text(img, w.s, size, x, 930, true, c, ease((t-0.2)/0.4))
		x += measure(w.s, size, true) + gap
	}
}

func panel(img *image.RGBA, tk *take, alpha, played float64) {
	round(img, paneX, tk.top, paneW, paneH, 18, hex(0x181825), 0.86*alpha)
	label := 34.0
	text(img, tk.title, label, paneX+28, tk.top+50, true, tk.from, alpha)
	n := measure(tk.note, label, false)
	text(img, tk.note, label, paneX+paneW-28-n, tk.top+50, false, ink, alpha)
	step := (paneW - 56) / bars
	mid := tk.top + 172
	for b, v := range tk.bars {
		at := (float64(b) + 0.5) / bars
		c, a := hex(0x45475a), alpha
		if at <= played {
			c = mixed(tk.from, tk.to, at)
		}
		h := max(3, v*112)
		round(img, paneX+28+float64(b)*step+1.5, mid-h, step-3, 2*h, (step-3)/2, c, a)
	}
	if played > 0 && played < 1 {
		round(img, paneX+28+played*(paneW-56)-2, tk.top+66, 4, paneH-84, 2, ink, alpha)
	}
}

// round fills a rectangle with round corners and smooth edges.
func round(img *image.RGBA, x, y, w, h, r float64, c color.RGBA, alpha float64) {
	for j := int(y) - 1; j <= int(y+h)+1; j++ {
		for i := int(x) - 1; i <= int(x+w)+1; i++ {
			if !image.Pt(i, j).In(img.Rect) {
				continue
			}
			dx := math.Abs(float64(i)+0.5-(x+w/2)) - w/2 + r
			dy := math.Abs(float64(j)+0.5-(y+h/2)) - h/2 + r
			d := math.Hypot(max(0, dx), max(0, dy)) + min(0, max(dx, dy)) - r
			if d < 0.5 {
				mix(img.Pix[img.PixOffset(i, j):], c, alpha*min(1, 0.5-d))
			}
		}
	}
}

var icon = sync.OnceValue(func() *image.RGBA { return open("internal/desktop/icons/jive-vocals.png") })

func badge(img *image.RGBA, x, y, size int, alpha float64) {
	src := icon()
	scaled := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.CatmullRom.Scale(scaled, scaled.Rect, src, src.Rect, draw.Src, nil)
	draw.DrawMask(img, image.Rect(x, y, x+size, y+size), scaled, image.Point{}, image.NewUniform(color.Alpha{uint8(255 * alpha)}), image.Point{}, draw.Over)
}

func brand(img *image.RGBA, y, size, alpha float64) {
	letters := size * 0.74
	n := size + size*0.28 + measure("Jive Vocals", letters, true)
	x := (width - n) / 2
	badge(img, int(x), int(y), int(size), alpha)
	text(img, "Jive Vocals", letters, x+size*1.28, y+size*0.76, true, ink, alpha)
}

func card(img *image.RGBA, t float64) {
	up := func(at float64) float64 { return ease((t - at) / 0.4) }
	brand(img, 290-20*(1-up(0)), 150, up(0))
	centre(img, "Broadcast-ready podcast voices.", 76, 610+24*(1-up(0.25)), true, yellow, up(0.25))
	centre(img, "Free and open source, for Linux and macOS", 46, 704+24*(1-up(0.5)), false, ink, up(0.5))
	centre(img, "linuxmatters.sh/jive/vocals", 46, 830+24*(1-up(0.75)), true, teal, up(0.75))
}

func (s *scene) paint(t float64) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	if s.draw != nil {
		copy(img.Pix, backs[0].Pix)
		s.draw(img, t)
		return img
	}
	copy(img.Pix, backs[1].Pix)
	s.window(img, t)
	s.words(img, t)
	return img
}

func picture(n int) *image.RGBA {
	start := 0
	for i := range scenes {
		s := &scenes[i]
		length := int(s.seconds * fps)
		if n >= start+length {
			start += length
			continue
		}
		f := n - start
		img := s.paint(float64(f) / fps)
		if i > 0 && f < fade {
			last := scenes[i-1]
			old := last.paint(last.seconds)
			k := ease(float64(f+1) / (fade + 1))
			for p, v := range old.Pix {
				img.Pix[p] = uint8(lerp(float64(v), float64(img.Pix[p]), k) + 0.5)
			}
		}
		return img
	}
	panic("no such frame")
}

func save(path string, img image.Image) {
	f, err := os.Create(path)
	check(err)
	check((&png.Encoder{CompressionLevel: png.BestCompression}).Encode(f, img))
	check(f.Close())
}

func main() {
	args := os.Args[1:]
	if args[0] == "-shrink" {
		src := open(args[1])
		w, err := strconv.Atoi(args[3])
		check(err)
		step := float64(src.Rect.Dx()) / float64(w)
		dst := image.NewRGBA(image.Rect(0, 0, w, int(float64(src.Rect.Dy())/step+0.5)))
		resample(dst, src, 0, 0, step)
		save(args[2], dst)
		return
	}
	load(args[0])
	total := 0
	for _, s := range scenes {
		total += int(s.seconds * fps)
	}
	data, err := os.ReadFile(filepath.Join(args[0], "art/film.wav"))
	check(err)
	data = data[44:]
	var sound [2][]float32
	for i := range total * 48000 / fps {
		for ch := range 2 {
			var v float32
			if p := 4*i + 2*ch; p+2 <= len(data) {
				v = float32(int16(binary.LittleEndian.Uint16(data[p:]))) / 32768
			}
			sound[ch] = append(sound[ch], v)
		}
	}
	start := 0.0
	for i := range scenes[:5] {
		start += scenes[i].seconds
	}
	measureTakes(sound, start)
	if len(args) > 2 {
		for _, a := range args[2:] {
			at, err := strconv.ParseFloat(a, 64)
			check(err)
			save(strings.TrimSuffix(args[1], ".png")+"-"+a+".png", picture(min(total-1, int(at*fps))))
		}
		return
	}
	// Paint many pictures at once, and write them in order.
	slots := make(chan chan *image.RGBA, min(12, runtime.NumCPU()/2))
	go func() {
		for n := range total {
			c := make(chan *image.RGBA, 1)
			slots <- c
			go func() { c <- picture(n) }()
		}
		close(slots)
	}()
	check(encode(args[1], filepath.Join(args[0], "art/film.wav"), slots))
	info, err := os.Stat(args[1])
	check(err)
	fmt.Printf("%s: %.1f s, %d frames, %.2f MB\n", args[1], float64(total)/fps, total, float64(info.Size())/1e6)
}
