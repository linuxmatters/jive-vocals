package desktop

import (
	"image/color"
	"math"

	"github.com/hajimehoshi/ebiten/v2"
)

// A tone is one accent in the three forms Vocals draws it.
type tone struct {
	fill color.RGBA // Graphics and button tints.
	text color.RGBA // Small text on paper or chrome.
	wash color.RGBA // Shading behind ink, such as a selection.
}

// Every colour Vocals chooses for itself. Guigui colours its own widgets.
type palette struct {
	paper, chrome color.RGBA // Workspace. Top bar, waveforms and side panels.
	raised, line  color.RGBA // Hover. Dividers and tracks.
	ink, subtle   color.RGBA
	accent        tone // The primary action and success.
	sync          tone // The keyboard focus.
	end, music    tone // Quit and removal. The current choice.
	warning       tone
	speech, room  tone          // The marked parts of a recording.
	gauge         [5]color.RGBA // From too quiet, through right, to too loud.
	stops         [3]color.RGBA // The gradient of progress.
	loud          [4]color.RGBA // The gradient of the level meter.
	raw           [3]color.RGBA // The sound before Vocals changes it, from quiet to loud.
	heat          [6]color.RGBA // A spectrogram, from silence to loud.
}

// The official Catppuccin colours, named beside each role.
var (
	mocha = catppuccin(palette{
		paper:   rgb(0x1e1e2e),             // Base
		chrome:  rgb(0x181825),             // Mantle
		raised:  rgb(0x313244),             // Surface 0
		line:    rgb(0x45475a),             // Surface 1
		ink:     rgb(0xcdd6f4),             // Text
		subtle:  rgb(0xa6adc8),             // Subtext 0
		accent:  tone{fill: rgb(0xa6e3a1)}, // Green
		sync:    tone{fill: rgb(0x89b4fa)}, // Blue
		end:     tone{fill: rgb(0xf38ba8)}, // Red
		music:   tone{fill: rgb(0xf5c2e7)}, // Pink
		warning: tone{fill: rgb(0xf9e2af)}, // Yellow
		speech:  tone{fill: rgb(0x94e2d5)}, // Teal
		room:    tone{fill: rgb(0xcba6f7)}, // Mauve
		// Sky, Blue, Green, Peach, Red
		gauge: [5]color.RGBA{rgb(0x89dceb), rgb(0x89b4fa), rgb(0xa6e3a1), rgb(0xfab387), rgb(0xf38ba8)},
		stops: [3]color.RGBA{rgb(0xcba6f7), rgb(0xf5c2e7), rgb(0xfab387)}, // Mauve, Pink, Peach
		// Green, Yellow, Peach, Red
		loud: [4]color.RGBA{rgb(0xa6e3a1), rgb(0xf9e2af), rgb(0xfab387), rgb(0xf38ba8)},
		raw:  [3]color.RGBA{rgb(0x89b4fa), rgb(0x74c7ec), rgb(0x94e2d5)}, // Blue, Sapphire, Teal
		// Base, Lavender, Mauve, Maroon, Peach, Yellow
		heat: [6]color.RGBA{rgb(0x1e1e2e), rgb(0x3b3a68), rgb(0x9a6fd0), rgb(0xeba0ac), rgb(0xfab387), rgb(0xf9e2af)},
	})
	latte = catppuccin(palette{
		paper:   rgb(0xeff1f5),
		chrome:  rgb(0xe6e9ef),
		raised:  rgb(0xccd0da),
		line:    rgb(0xbcc0cc),
		ink:     rgb(0x4c4f69),
		subtle:  rgb(0x6c6f85),
		accent:  tone{fill: rgb(0x40a02b)},
		sync:    tone{fill: rgb(0x1e66f5)},
		end:     tone{fill: rgb(0xd20f39)},
		music:   tone{fill: rgb(0xea76cb)},
		warning: tone{fill: rgb(0xdf8e1d)},
		speech:  tone{fill: rgb(0x179299)},
		room:    tone{fill: rgb(0x8839ef)},
		gauge:   [5]color.RGBA{rgb(0x04a5e5), rgb(0x1e66f5), rgb(0x40a02b), rgb(0xfe640b), rgb(0xd20f39)},
		stops:   [3]color.RGBA{rgb(0x8839ef), rgb(0xea76cb), rgb(0xfe640b)},
		loud:    [4]color.RGBA{rgb(0x40a02b), rgb(0xdf8e1d), rgb(0xfe640b), rgb(0xd20f39)},
		raw:     [3]color.RGBA{rgb(0x1e66f5), rgb(0x209fb5), rgb(0x179299)},
		heat:    [6]color.RGBA{rgb(0xeff1f5), rgb(0xc3cbf8), rgb(0xa675f0), rgb(0xd6459a), rgb(0xd20f39), rgb(0x7a0b22)},
	})
	theme = &mocha
)

// Guigui rebuilds and redraws the whole tree when the colour mode changes.
// The root widget calls this before any other widget reads the palette.
func usePalette(mode ebiten.ColorMode) {
	theme = &mocha
	if mode == ebiten.ColorModeLight {
		theme = &latte
	}
}

// Many Latte accents are too pale to read on a light background. Derive
// every shade the same way: darken the official colour until graphics
// reach 3:1 and small text reaches 4.5:1 against chrome, the darker of
// the two backgrounds. Mocha's accents already pass, so they stay official.
func catppuccin(p palette) palette {
	p.subtle = darken(p.subtle, p.chrome, 4.5)
	tones := []*tone{&p.accent, &p.sync, &p.end, &p.music, &p.warning, &p.speech, &p.room}
	for _, t := range tones {
		official := t.fill
		t.fill = darken(official, p.chrome, 3)
		t.text = darken(official, p.chrome, 4.5)
		// Ink keeps 4.5:1 on a quarter of any accent in either flavour.
		t.wash = blend(p.paper, official, 0.25)
	}
	for i := range p.gauge {
		p.gauge[i] = darken(p.gauge[i], p.chrome, 3)
	}
	for i := range p.stops {
		p.stops[i] = darken(p.stops[i], p.line, 3)
	}
	for i := range p.raw {
		p.raw[i] = darken(p.raw[i], p.line, 3)
	}
	for i := range p.loud {
		p.loud[i] = darken(p.loud[i], p.line, 3)
	}
	return p
}

// gradient returns the colour of progress at a place from 0 to 1.
func (p *palette) gradient(at float64) color.RGBA {
	if at < 0.5 {
		return blend(p.stops[0], p.stops[1], 2*at)
	}
	return blend(p.stops[1], p.stops[2], 2*at-1)
}

// loudness returns the colour of the level meter at a level in dB. It turns to
// yellow at -16 dB, as in the terminal.
func (p *palette) loudness(db float64) color.RGBA {
	const loud = -16.0
	if db < loud {
		return blend(p.loud[0], p.loud[1], max(0, 1-(loud-db)/(loud-quietest)))
	}
	at := 2 * (1 - db/loud)
	if at < 1 {
		return blend(p.loud[1], p.loud[2], at)
	}
	return blend(p.loud[2], p.loud[3], min(1, at-1))
}

func rgb(n uint32) color.RGBA {
	return color.RGBA{byte(n >> 16 & 255), byte(n >> 8 & 255), byte(n & 255), 255}
}

func blend(a, b color.RGBA, f float64) color.RGBA {
	mix := func(a, b uint8) uint8 { return uint8(float64(a)*(1-f) + float64(b)*f) }
	return color.RGBA{mix(a.R, b.R), mix(a.G, b.G), mix(a.B, b.B), 255}
}

func luminance(c color.RGBA) float64 {
	linear := func(v uint8) float64 {
		if s := float64(v) / 255; s > 0.04045 {
			return math.Pow((s+0.055)/1.055, 2.4)
		}
		return float64(v) / 255 / 12.92
	}
	return 0.2126*linear(c.R) + 0.7152*linear(c.G) + 0.0722*linear(c.B)
}

// The WCAG 2 contrast ratio between two opaque colours.
func contrast(a, b color.RGBA) float64 {
	hi, lo := luminance(a), luminance(b)
	if hi < lo {
		hi, lo = lo, hi
	}
	return (hi + 0.05) / (lo + 0.05)
}

// Scaling all three channels alike keeps the hue and saturation. A colour
// lighter than its background is left alone, because darkening cannot help.
func darken(c, on color.RGBA, ratio float64) color.RGBA {
	out := c
	for k := 1; k < 255 && luminance(c) < luminance(on) && contrast(out, on) < ratio; k++ {
		out = blend(c, rgb(0), float64(k)/255)
	}
	return out
}
