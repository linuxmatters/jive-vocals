package desktop

import (
	"bytes"
	_ "embed"
	"image"
	"image/color"
	"image/png"
	"math"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

//go:embed icons/jive-vocals.png
var appPNG []byte

var appIcon *ebiten.Image

func setAppIcon() error {
	img, err := png.Decode(bytes.NewReader(appPNG))
	if err != nil {
		return err
	}
	ebiten.SetWindowIcon([]image.Image{img})
	appIcon = ebiten.NewImageFromImage(img)
	return nil
}

func drawAppIcon(dst *ebiten.Image, centre image.Point, size int) {
	scale := float64(size) / float64(appIcon.Bounds().Dx())
	op := ebiten.DrawImageOptions{Filter: ebiten.FilterLinear}
	op.GeoM.Scale(scale, scale)
	op.GeoM.Translate(float64(centre.X-size/2), float64(centre.Y-size/2))
	dst.DrawImage(appIcon, &op)
}

//go:embed icons/toolbar.otf
var iconFont []byte

var (
	iconSource *text.GoTextFaceSource
	iconImages = make(map[iconKey]*ebiten.Image)
	iconGlyphs = map[string]string{
		"remove":   "\uf2ed",
		"check":    "\uf00c",
		"cancel":   "\uf00d",
		"folder":   "\uf07c",
		"audio":    "\uf1c7",
		"help":     "\uf059",
		"language": "\uf0ac",
	}
)

type iconKey struct {
	name string
	clr  color.RGBA
	size int
}

func iconImage(name string, clr color.RGBA, size int) *ebiten.Image {
	key := iconKey{name, clr, size}
	if img := iconImages[key]; img != nil {
		return img
	}
	img := ebiten.NewImage(size, size)
	if glyph := iconGlyphs[name]; glyph != "" {
		drawGlyph(img, glyph, clr)
	} else {
		drawSymbol(img, name, clr)
	}
	iconImages[key] = img
	return img
}

func drawGlyph(img *ebiten.Image, glyph string, clr color.RGBA) {
	if iconSource == nil {
		src, err := text.NewGoTextFaceSource(bytes.NewReader(iconFont))
		if err != nil {
			panic(err)
		}
		iconSource = src
	}

	size := img.Bounds().Dx()
	face := &text.GoTextFace{Source: iconSource, Size: float64(size * 4 / 5)}
	var op text.DrawOptions
	op.PrimaryAlign, op.SecondaryAlign = text.AlignCenter, text.AlignCenter
	op.GeoM.Translate(float64(size/2), float64(size/2))
	op.ColorScale.ScaleWithColor(clr)
	text.Draw(img, glyph, face, &op)
}

// Draw symbols missing from the toolbar font on a 20-unit grid.
func drawSymbol(img *ebiten.Image, name string, clr color.RGBA) {
	s := float32(img.Bounds().Dx()) / 20
	op := &vector.DrawPathOptions{AntiAlias: true}
	op.ColorScale.ScaleWithColor(clr)
	stroke := &vector.StrokeOptions{Width: 2 * s, LineCap: vector.LineCapRound, LineJoin: vector.LineJoinRound}
	var p vector.Path
	switch name {
	case "measure": // A dial with its needle.
		p.Arc(10*s, 12*s, 8*s, math.Pi, 2*math.Pi, vector.Clockwise)
		p.MoveTo(10*s, 12*s)
		p.LineTo(14*s, 7.5*s)
		p.MoveTo(5*s, 17*s)
		p.LineTo(15*s, 17*s)
	case "auto": // A wand with yellow sparks.
		var sparks vector.Path
		for _, at := range [][3]float32{{14, 6, 3.5}, {5, 5, 2}, {16, 15, 2}} {
			x, y, r := at[0], at[1], at[2]
			sparks.MoveTo((x-r)*s, y*s)
			sparks.LineTo((x+r)*s, y*s)
			sparks.MoveTo(x*s, (y-r)*s)
			sparks.LineTo(x*s, (y+r)*s)
		}
		stroke.Width = 1.6 * s
		yellow := &vector.DrawPathOptions{AntiAlias: true}
		yellow.ColorScale.ScaleWithColor(theme.warning.fill)
		if clr != theme.ink && clr != theme.subtle { // On the main action, where yellow is too pale.
			yellow = op
		}
		vector.StrokePath(img, &sparks, stroke, yellow)
		p.MoveTo(3*s, 17*s)
		p.LineTo(11*s, 9*s)
	case "copy": // Two sheets.
		stroke.Width = 1.8 * s
		p.MoveTo(5*s, 13*s)
		p.LineTo(3*s, 13*s)
		p.LineTo(3*s, 3*s)
		p.LineTo(13*s, 3*s)
		p.LineTo(13*s, 5*s)
		p.MoveTo(7.5*s, 7.5*s)
		p.LineTo(17*s, 7.5*s)
		p.LineTo(17*s, 17*s)
		p.LineTo(7.5*s, 17*s)
		p.Close()
	case "quit":
		p.Arc(10*s, 11*s, 7*s, -math.Pi/3, 4*math.Pi/3, vector.Clockwise)
		p.MoveTo(10*s, 2*s)
		p.LineTo(10*s, 10*s)
	case "add":
		p.MoveTo(10*s, 3*s)
		p.LineTo(10*s, 17*s)
		p.MoveTo(3*s, 10*s)
		p.LineTo(17*s, 10*s)
	}
	vector.StrokePath(img, &p, stroke, op)
}
