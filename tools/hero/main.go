// Command hero draws the animated banners of the README, one for each theme. A
// line crosses one real recording and leaves the polished sound behind it. The
// words of the panel are outlines, because an image cannot load a font. Run it
// from the tools folder:
//
//	go run ./hero ../pages BEFORE AFTER START FROM TO
//
// START is in seconds, and FROM and TO are the loudness of the whole files.
package main

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"math/cmplx"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"text/template"

	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/font/opentype"
)

const (
	loop   = 13.0 // Seconds.
	begin  = 1.0  // The line starts.
	finish = 6.0  // The line reaches the end.
	fade   = 12.5 // The raw sound returns.

	left, top, width, height = 36.0, 126.0, 768.0, 86.0 // The panel.

	bars, pitch, thick = 96, 8.0, 5.4
	seconds            = 12.0
	rate               = 32000
	counts             = 14 // Values that the loudness shows.
)

// The colours of the panel come from internal/desktop/palette.go.
type look struct {
	Name                       string
	Top, Bottom, Edge          string // Banner.
	Title, Text, Glint         string
	Paper, Line, Ink, Subtle   string // Panel.
	Raw, Voice                 [3]string
	Before, After, Star, Light string
	Heat                       [6]string
	Shade                      float64
}

var looks = []look{
	{
		Name: "dark", Top: "#181c25", Bottom: "#13171f", Edge: "#202632",
		Title: "#f0f1f3", Text: "#c2c7d0", Glint: "#ffd166",
		Paper: "#1e1e2e", Line: "#45475a", Ink: "#cdd6f4", Subtle: "#a6adc8",
		Raw:    [3]string{"#89b4fa", "#74c7ec", "#94e2d5"},
		Voice:  [3]string{"#cba6f7", "#f5c2e7", "#fab387"},
		Before: "#89b4fa", After: "#f5c2e7", Star: "#f9e2af", Light: "#ffffff",
		Heat:  [6]string{"#1e1e2e", "#3b3a68", "#9a6fd0", "#eba0ac", "#fab387", "#f9e2af"},
		Shade: 0.38,
	},
	{
		Name: "light", Top: "#ffffff", Bottom: "#ffffff", Edge: "#e7eaf0",
		Title: "#2d3138", Text: "#4b515c", Glint: "#f0a800",
		Paper: "#eff1f5", Line: "#bcc0cc", Ink: "#4c4f69", Subtle: "#6c6f85",
		Raw:    [3]string{"#1e66f5", "#209fb5", "#179299"},
		Voice:  [3]string{"#8839ef", "#d35ab4", "#fe640b"},
		Before: "#1a56cc", After: "#a8327f", Star: "#df8e1d", Light: "#4c4f69",
		Heat:  [6]string{"#eff1f5", "#c3cbf8", "#a675f0", "#d6459a", "#d20f39", "#7a0b22"},
		Shade: 0.34,
	},
}

func hex(s string) (c [3]float64) {
	v, err := strconv.ParseUint(s[1:], 16, 32)
	if err != nil {
		log.Fatal(err)
	}
	return [3]float64{float64(v >> 16), float64(v >> 8 & 255), float64(v & 255)}
}

type sound struct {
	Loud, Peak string // SVG paths.
	Image      map[string]string
}

func read(path string, start float64) []float64 {
	// The window of the first column starts before the passage.
	out, err := exec.Command("ffmpeg", "-v", "error", "-ss", fmt.Sprint(start-0.05), "-t", fmt.Sprint(seconds+0.1),
		"-i", path, "-ac", "1", "-ar", fmt.Sprint(rate), "-f", "f32le", "-").Output()
	if err != nil {
		log.Fatal(path, err)
	}
	samples := make([]float64, len(out)/4)
	for i := range samples {
		samples[i] = float64(math.Float32frombits(binary.LittleEndian.Uint32(out[4*i:])))
	}
	return samples
}

func fft(a []complex128) {
	n := len(a)
	if n == 1 {
		return
	}
	even, odd := make([]complex128, n/2), make([]complex128, n/2)
	for i := range even {
		even[i], odd[i] = a[2*i], a[2*i+1]
	}
	fft(even)
	fft(odd)
	for k := range even {
		t := cmplx.Rect(1, -2*math.Pi*float64(k)/float64(n)) * odd[k]
		a[k], a[k+n/2] = even[k]+t, even[k]-t
	}
}

func load(path string, start float64) sound {
	samples := read(path, start)
	skip := int(0.05 * rate)
	var loud, peak strings.Builder
	size := int(seconds * rate / bars)
	// The scale of the window: the square root of the amplitude.
	room := height/2 - 5
	for i := range bars {
		sum, most := 0.0, 0.0
		for _, v := range samples[skip+i*size : skip+(i+1)*size] {
			sum += v * v
			most = max(most, math.Abs(v))
		}
		x := (float64(i) + 0.5) * pitch
		draw := func(b *strings.Builder, level float64) {
			half := max(math.Sqrt(min(1, level))*room-thick/2, 0.05)
			fmt.Fprintf(b, "M%g %.1fv%.1f", x, height/2-half, 2*half)
		}
		draw(&loud, 1.25*math.Sqrt(sum/float64(size)))
		draw(&peak, most)
	}

	const columns, rows, window = 384, 43, 2048
	picture := map[string]*image.RGBA{}
	for _, l := range looks {
		picture[l.Name] = image.NewRGBA(image.Rect(0, 0, columns, rows))
	}
	for x := range columns {
		centre := skip + int((float64(x)+0.5)*seconds*rate/columns)
		data := make([]complex128, window)
		for i := range data {
			at := centre - window/2 + i
			if at >= 0 && at < len(samples) {
				data[i] = complex(samples[at]*(0.5-0.5*math.Cos(2*math.Pi*float64(i)/window)), 0)
			}
		}
		fft(data)
		for y := range rows {
			// A logarithmic scale from 80 Hz to 14 kHz.
			from := 80 * math.Pow(175, float64(rows-1-y)/rows)
			to := 80 * math.Pow(175, float64(rows-y)/rows)
			power, n := 0.0, 0.0
			for k := int(from * window / rate); k <= int(to*window/rate); k++ {
				v := cmplx.Abs(data[k]) * 4 / window
				power += v * v
				n++
			}
			db := 10 * math.Log10(power/n+1e-12)
			level := 5 * max(0, min(1, (db+88)/70))
			for _, l := range looks {
				i := min(int(level), 4)
				a, b, paper := hex(l.Heat[i]), hex(l.Heat[i+1]), hex(l.Paper)
				var c [3]uint8
				for j := range c {
					heat := a[j] + (b[j]-a[j])*(level-float64(i))
					c[j] = uint8(paper[j] + (heat-paper[j])*l.Shade)
				}
				picture[l.Name].SetRGBA(x, y, color.RGBA{c[0], c[1], c[2], 255})
			}
		}
	}
	s := sound{Loud: loud.String(), Peak: peak.String(), Image: map[string]string{}}
	for name, p := range picture {
		var b bytes.Buffer
		if err := png.Encode(&b, p); err != nil {
			log.Fatal(err)
		}
		cmd := exec.Command("ffmpeg", "-v", "error", "-f", "png_pipe", "-i", "-", "-c:v", "libwebp", "-quality", "70", "-f", "webp", "-")
		cmd.Stdin = &b
		out, err := cmd.Output()
		if err != nil {
			log.Fatal(err)
		}
		s.Image[name] = "data:image/webp;base64," + base64.StdEncoding.EncodeToString(out)
	}
	return s
}

type face struct{ *font.Face }

func open(path string, weight float32) face {
	b, err := os.ReadFile(path)
	if err != nil {
		log.Fatal(err)
	}
	f, err := font.ParseTTF(bytes.NewReader(b))
	if err != nil {
		log.Fatal(err)
	}
	f.SetVariations([]font.Variation{{Tag: opentype.MustNewTag("wght"), Value: weight}})
	return face{f}
}

// draw returns a text as an SVG path from the origin, and its width.
func (f face) draw(text string, size float64) (string, float64) {
	var b strings.Builder
	unit, x := size/float64(f.Upem()), 0.0
	for _, r := range text {
		glyph, ok := f.NominalGlyph(r)
		if !ok {
			log.Fatalf("no glyph for %q", r)
		}
		if outline, ok := f.GlyphDataOutline(glyph); ok {
			started := false
			for _, s := range outline.Segments {
				if s.Op == opentype.SegmentOpMoveTo && started {
					b.WriteByte('Z')
				}
				started = true
				b.WriteByte("MLQC"[s.Op])
				for i, p := range s.ArgsSlice() {
					if i > 0 {
						b.WriteByte(' ')
					}
					fmt.Fprintf(&b, "%.1f %.1f", x+float64(p.X)*unit, -float64(p.Y)*unit)
				}
			}
			if started {
				b.WriteByte('Z')
			}
		}
		x += float64(f.HorizontalAdvance(glyph)) * unit
	}
	return b.String(), x
}

type glyph struct {
	ID string
	X  float64
}

type count struct {
	Glyphs   []glyph
	From, To float64
}

type word struct {
	Path  string
	Width float64
}

func main() {
	if len(os.Args) != 7 {
		log.Fatal("arguments: DIR BEFORE AFTER START FROM TO")
	}
	number := func(i int) float64 {
		v, err := strconv.ParseFloat(os.Args[i], 64)
		if err != nil {
			log.Fatal(err)
		}
		return v
	}
	start, from, to := number(4), number(5), number(6)
	raw, voice := load(os.Args[2], start), load(os.Args[3], start)

	bold := open("../internal/desktop/fonts/WorkSans.ttf", 600)
	code := open("../internal/desktop/fonts/FiraCode.ttf", 650)
	digits := map[string]string{}
	const size = 30.0
	_, advance := code.draw("0", size)
	name := func(r rune) string {
		switch r {
		case '-':
			return "minus"
		case '.':
			return "point"
		}
		return "n" + string(r)
	}
	var values []count
	for i := range counts {
		v := from + (to-from)*float64(i)/(counts-1)
		text := fmt.Sprintf("%.1f", v)
		c := count{From: begin + (finish-begin)*float64(i)/(counts-1)}
		c.To = begin + (finish-begin)*float64(i+1)/(counts-1)
		for j, r := range text {
			digits[name(r)], _ = code.draw(string(r), size)
			c.Glyphs = append(c.Glyphs, glyph{name(r), float64(j) * advance})
		}
		values = append(values, c)
	}
	values[0].From, values[counts-1].To = 0, loop-0.25
	label := func(text string, size float64) word {
		path, w := bold.draw(text, size)
		return word{path, w}
	}

	icon, err := os.ReadFile("../pages/icon.svg")
	if err != nil {
		log.Fatal(err)
	}
	inner := string(icon[bytes.Index(icon, []byte("<rect")):bytes.Index(icon, []byte("</svg>"))])

	t := template.Must(template.New("hero").Funcs(template.FuncMap{
		"at":  func(s float64) string { return fmt.Sprintf("%.2f%%", 100*s/loop) },
		"n":   func(v float64) string { return strconv.FormatFloat(math.Round(v*10)/10, 'f', -1, 64) },
		"add": func(a, b float64) float64 { return a + b },
		"sub": func(a, b float64) float64 { return a - b },
		"mul": func(a float64, b int) float64 { return a * float64(b) },
	}).Parse(banner))
	for _, l := range looks {
		var b bytes.Buffer
		if err := t.Execute(&b, map[string]any{
			"L": l, "Raw": raw, "Voice": voice, "RawImage": raw.Image[l.Name], "VoiceImage": voice.Image[l.Name],
			"Digits": digits, "Counts": values, "Last": counts - 1, "Icon": inner,
			"Before": label("Before", 12.5), "After": label("After", 12.5), "Unit": label("LUFS", 13), "Loudness": label("Loudness", 12.5),
			"NumberWidth": 5 * advance, "Stars": []int{0, 1, 2, 3, 4},
			"Loop": loop, "Begin": begin, "Finish": finish, "Fade": fade,
			"X": left, "Y": top, "W": width, "H": height, "Thick": thick,
		}); err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(os.Args[1], "hero-"+l.Name+".svg"), b.Bytes(), 0o644); err != nil {
			log.Fatal(err)
		}
	}
}

const banner = `<svg xmlns="http://www.w3.org/2000/svg" width="840" height="248" viewBox="0 0 840 248" role="img" aria-labelledby="title description">
  <title id="title">Jive Vocals</title>
  <desc id="description">Raw microphone recordings into broadcast-ready audio. A line crosses a quiet, uneven recording and leaves an even, louder voice behind it.</desc>
  <defs>
    <linearGradient id="background" x2="1" y2="1"><stop stop-color="{{.L.Top}}"/><stop offset="1" stop-color="{{.L.Bottom}}"/></linearGradient>
    <linearGradient id="accent"><stop stop-color="#feb81e" stop-opacity="0"/><stop offset=".08" stop-color="#feb81e"/><stop offset=".92" stop-color="#feb81e"/><stop offset="1" stop-color="#feb81e" stop-opacity="0"/></linearGradient>
{{- define "tones"}}<stop stop-color="{{index . 2}}"/><stop offset=".25" stop-color="{{index . 1}}"/><stop offset=".5" stop-color="{{index . 0}}"/><stop offset=".75" stop-color="{{index . 1}}"/><stop offset="1" stop-color="{{index . 2}}"/>{{end}}
    <linearGradient id="blue" gradientUnits="userSpaceOnUse" x2="0" y2="{{.H}}">{{template "tones" .L.Raw}}</linearGradient>
    <linearGradient id="pink" gradientUnits="userSpaceOnUse" x2="0" y2="{{.H}}">{{template "tones" .L.Voice}}</linearGradient>
    <linearGradient id="trail"><stop stop-color="{{.L.After}}" stop-opacity="0"/><stop offset="1" stop-color="{{.L.After}}" stop-opacity=".3"/></linearGradient>
    <clipPath id="frame"><rect x=".5" y=".5" width="839" height="247" rx="14"/></clipPath>
    <clipPath id="panel"><rect width="{{.W}}" height="{{.H}}" rx="10"/></clipPath>
    <clipPath id="edge"><rect width="{{.W}}" height="{{.H}}"/></clipPath>
    <path id="star" d="M0 -9.500L2.790 -3.840 9.040 -2.940 4.520 1.470 5.580 7.690 0 4.750 -5.580 7.690 -4.520 1.470 -9.040 -2.940 -2.790 -3.840Z" stroke-linejoin="round"/>
{{- range $id, $path := .Digits}}
    <path id="{{$id}}" d="{{$path}}"/>
{{- end}}
  </defs>
  <style>
    /* Without animation, show half of the sound before and half after. */
    .slide { transform: translateX(-384px); }
    .hold, .beam { transform: translateX(384px); }
    .count { opacity: 0; }
    .last { opacity: 1; }
    .full { transform-box: fill-box; transform-origin: center; }
    @media (prefers-reduced-motion: no-preference) {
      .slide { animation: slide {{.Loop}}s linear infinite; }
      .hold { animation: hold {{.Loop}}s linear infinite; }
      .beam { animation: beam {{.Loop}}s linear infinite; }
      .show { animation: show {{.Loop}}s linear infinite; }
      .count { animation: {{.Loop}}s step-end infinite; }
      .full { animation: {{.Loop}}s ease-out infinite; }
{{- range $i, $c := .Counts}}
      .c{{$i}} { animation-name: c{{$i}}; }
{{- end}}
{{- range .Stars}}
      .s{{.}} { animation-name: s{{.}}; }
{{- end}}
    }
    @keyframes slide { 0%, {{at .Begin}} { transform: translateX(-{{.W}}px); } {{at .Finish}}, 100% { transform: translateX(0); } }
    @keyframes hold { 0%, {{at .Begin}} { transform: translateX({{.W}}px); } {{at .Finish}}, 100% { transform: translateX(0); } }
    @keyframes beam { 0%, {{at (sub .Begin 0.3)}} { transform: translateX(0); opacity: 0; } {{at .Begin}} { transform: translateX(0); opacity: 1; } {{at .Finish}} { transform: translateX({{.W}}px); opacity: 1; } {{at (add .Finish 0.4)}}, 100% { transform: translateX({{.W}}px); opacity: 0; } }
    @keyframes show { 0%, {{at .Fade}} { opacity: 1; } 100% { opacity: 0; } }
{{- range $i, $c := .Counts}}
    @keyframes c{{$i}} { 0% { opacity: {{if $i}}0{{else}}1{{end}}; } {{if $i}}{{at $c.From}} { opacity: 1; } {{end}}{{at $c.To}} { opacity: 0; }{{if not $i}} {{at (sub $.Loop 0.25)}} { opacity: 1; }{{end}} 100% { opacity: {{if $i}}0{{else}}1{{end}}; } }
{{- end}}
{{- range .Stars}}{{$t := add $.Finish (mul 0.14 .)}}
    @keyframes s{{.}} { 0%, {{at $t}} { opacity: 0; transform: scale(.3); } {{at (add $t 0.2)}} { opacity: 1; transform: scale(1.25); } {{at (add $t 0.4)}}, {{at $.Fade}} { opacity: 1; transform: scale(1); } 100% { opacity: 0; transform: scale(1); } }
{{- end}}
  </style>
  <g clip-path="url(#frame)">
    <rect width="840" height="248" fill="url(#background)"/>
    <rect width="840" height="3" fill="url(#accent)" opacity=".75"/>
    <g transform="translate(36 34) scale(1.125)">
      {{.Icon}}</g>
    <g font-family="Work Sans, -apple-system, BlinkMacSystemFont, Segoe UI, Roboto, sans-serif">
      <text x="128" y="58" font-size="30" font-weight="700" letter-spacing="-.6" fill="{{.L.Title}}">Jive Vocals</text>
      <text x="128" y="83" font-size="15.5" fill="{{.L.Text}}">Raw microphone recordings into broadcast-ready audio.</text>
      <text x="128" y="104" font-size="15.5" fill="{{.L.Text}}">No configuration, and no surprises</text>
    </g>
{{- $unit := sub 804 .Unit.Width}}{{$number := sub $unit (add .NumberWidth 8)}}
    <g transform="translate({{n $number}} 74)" fill="{{.L.Ink}}">
{{- range $i, $c := .Counts}}
      <g class="count c{{$i}}{{if eq $i $.Last}} last{{end}}">{{range .Glyphs}}<use href="#{{.ID}}" x="{{n .X}}"/>{{end}}</g>
{{- end}}
    </g>
    <path transform="translate({{n $unit}} 74)" d="{{.Unit.Path}}" fill="{{.L.Subtle}}"/>
    <path transform="translate({{n (sub 804 .Loudness.Width)}} 43)" d="{{.Loudness.Path}}" fill="{{.L.Subtle}}"/>
{{- range .Stars}}
    <g transform="translate({{n (add 703 (mul 23 .))}} 97)"><use href="#star" fill="none" stroke="{{$.L.Line}}" stroke-width="1.500"/></g>
{{- end}}
{{- range .Stars}}
    <g transform="translate({{n (add 703 (mul 23 .))}} 97)"><use class="full s{{.}}" href="#star" fill="{{$.L.Star}}"/></g>
{{- end}}
    <g transform="translate({{.X}} {{.Y}})">
      <g clip-path="url(#panel)" fill="none" stroke-linecap="round" stroke-width="{{.Thick}}">
        <rect width="{{.W}}" height="{{.H}}" fill="{{.L.Paper}}"/>
        <image width="{{.W}}" height="{{.H}}" preserveAspectRatio="none" href="{{.RawImage}}"/>
        <path d="{{.Raw.Peak}}" stroke="url(#blue)" opacity=".42"/>
        <path d="{{.Raw.Loud}}" stroke="url(#blue)"/>
        <g transform="translate({{n (sub .W (add .Before.Width 24))}} 8)"><rect width="{{n (add .Before.Width 16)}}" height="20" rx="6" fill="{{.L.Paper}}" fill-opacity=".86"/><path transform="translate(8 14.500)" d="{{.Before.Path}}" fill="{{.L.Before}}"/></g>
        <g class="show">
          <g class="slide"><g clip-path="url(#edge)"><g class="hold">
            <rect width="{{.W}}" height="{{.H}}" fill="{{.L.Paper}}"/>
            <image width="{{.W}}" height="{{.H}}" preserveAspectRatio="none" href="{{.VoiceImage}}"/>
            <path d="{{.Voice.Peak}}" stroke="url(#pink)" opacity=".42"/>
            <path d="{{.Voice.Loud}}" stroke="url(#pink)"/>
            <g transform="translate(8 8)"><rect width="{{n (add .After.Width 16)}}" height="20" rx="6" fill="{{.L.Paper}}" fill-opacity=".86"/><path transform="translate(8 14.500)" d="{{.After.Path}}" fill="{{.L.After}}"/></g>
          </g></g></g>
          <g class="beam"><rect x="-56" width="56" height="{{.H}}" fill="url(#trail)"/><rect x="-1" width="2" height="{{.H}}" fill="{{.L.Light}}"/></g>
        </g>
      </g>
      <rect width="{{.W}}" height="{{.H}}" rx="10" fill="none" stroke="{{.L.Line}}" stroke-opacity=".6"/>
    </g>
  </g>
  <rect x=".5" y=".5" width="839" height="247" rx="14" fill="none" stroke="{{.L.Edge}}"/>
</svg>
`
