package whale

import (
	"image"
	"image/color"
	"image/draw"
	"math"

	"github.com/egoist/mygo/ui"
	"golang.org/x/image/vector"
	"mygo-pilot/internal/theme"
)

// The texture has a stable identity. A changing SVG per paint would accumulate
// MyGo's SVG picture cache, which is pruned on view builds, not paint-only frames.
// Three polygons and a tiny alpha mask keep memory bounded even at idle forever.
type texture struct {
	character    *character
	paint        theme.CharacterPaint
	base, output *image.RGBA
	mask         *image.Alpha
	bitmap       *ui.Bitmap
	colors       [3]ui.Color
	eye          eyePose
	ready        bool
}
type eyePose struct {
	bounds               ui.Rect
	pair                 theme.WhalePose
	blink, happy, gx, gy float64
}

func (t *texture) image(size int, p theme.Palette, e eyePose, character *character, paint theme.CharacterPaint) *ui.Bitmap {
	colors := [3]ui.Color{paint.Color, p.WhaleBelly, p.WhaleShade}
	changed := t.base == nil || t.base.Rect.Dx() != size || t.colors != colors || t.character != character || t.paint != paint
	if changed {
		r := image.Rect(0, 0, size, size)
		t.base = image.NewRGBA(r)
		t.output = image.NewRGBA(r)
		t.mask = image.NewAlpha(r)
		t.colors = colors
		t.character, t.paint = character, paint
		for i, poly := range [][][2]float32{character.body, character.belly, character.shade} {
			if len(poly) == 0 {
				continue
			}
			z := vector.NewRasterizer(size, size)
			scale := float32(size) / 100
			z.MoveTo(poly[0][0]*scale, poly[0][1]*scale)
			for _, v := range poly[1:] {
				z.LineTo(v[0]*scale, v[1]*scale)
			}
			z.ClosePath()
			c := colors[i]
			if i == 0 && paint.Gradient {
				z.Draw(t.base, r, image.White, image.Point{})
				for y := 0; y < size; y++ {
					for x := 0; x < size; x++ {
						// Source gradient: (18,10) -> (78,92) in the 100-unit box.
						gx, gy := (float64(x)+.5)*100/float64(size)-18, (float64(y)+.5)*100/float64(size)-10
						u := max(0., min(1., (gx*60+gy*82)/(60*60+82*82)))
						a, b, v := paint.Stops[0], paint.Stops[1], u/theme.CharacterGradientMiddle
						if u > theme.CharacterGradientMiddle {
							a, b, v = paint.Stops[1], paint.Stops[2], (u-theme.CharacterGradientMiddle)/(1-theme.CharacterGradientMiddle)
						}
						at := (y*size + x) * 4
						alpha := float64(t.base.Pix[at+3]) / 255
						for j, pair := range [][2]uint8{{a.R, b.R}, {a.G, b.G}, {a.B, b.B}} {
							t.base.Pix[at+j] = uint8(math.Round((float64(pair[0]) + (float64(pair[1])-float64(pair[0]))*v) * alpha))
						}
					}
				}
			} else if i == 2 {
				clear(t.mask.Pix)
				z.Draw(t.mask, r, image.White, image.Point{})
				// Keep the source's floating .07 opacity; quantizing to an
				// 8-bit alpha first shifts solid shade channels by one.
				for pixel, coverage := range t.mask.Pix {
					a := float64(coverage) / 255 * theme.WhaleShadeOpacity * float64(c.A) / 255
					for channel, value := range [4]uint8{c.R, c.G, c.B, 255} {
						at := pixel*4 + channel
						t.base.Pix[at] = uint8(math.Round(float64(value)*a + float64(t.base.Pix[at])*(1-a)))
					}
				}
			} else {
				z.Draw(t.base, r, image.NewUniform(color.NRGBA{c.R, c.G, c.B, c.A}), image.Point{})
			}

		}
	}
	if changed || !t.ready || e != t.eye {
		clear(t.mask.Pix)
		for _, eye := range character.eyes {
			capsule(t.mask, eye, e)
			if e.happy > 0 {
				happyEye(t.mask, eye, e)
			}
		}
		for i, a := range t.mask.Pix {
			keep := uint32(255 - a)
			for c := 0; c < 4; c++ {
				t.output.Pix[i*4+c] = uint8((uint32(t.base.Pix[i*4+c])*keep + 127) / 255)
			}
		}
		if t.bitmap == nil {
			t.bitmap = ui.NewBitmap(t.output)
		} else {
			t.bitmap.Update(t.output)
		}
		t.eye, t.ready = e, true
	}
	return t.bitmap
}

// getBBox() of the source's tilted capsules, before animated transforms.

func eyePoint(size int, eye [5]float64, e eyePose, x, y float64, blink bool) (float32, float32) {
	eyeWidth, eyeHeight := float64(e.bounds.W), float64(e.bounds.H)
	eyeX, eyeY := float64(e.bounds.X)+eyeWidth/2, float64(e.bounds.Y)+eyeHeight/2
	if blink {
		y *= e.blink
	}
	angle := eye[4] * math.Pi / 180
	sin, cos := math.Sincos(angle)
	x, y = x*cos-y*sin+eye[0], x*sin+y*cos+eye[1]
	x = (x-eyeX)*e.pair.SX + eyeX + e.pair.X*eyeWidth + e.gx*theme.WhaleGazeEyesX*eyeWidth
	y = (y-eyeY)*e.pair.SY + eyeY + e.pair.Y*eyeHeight + e.gy*theme.WhaleGazeEyesY*eyeHeight
	return float32(x * float64(size) / 100), float32(y * float64(size) / 100)
}
func capsule(dst *image.Alpha, eye [5]float64, e eyePose) {
	z := vector.NewRasterizer(dst.Rect.Dx(), dst.Rect.Dy())
	pt := func(x, y float64) (float32, float32) { return eyePoint(dst.Rect.Dx(), eye, e, x, y, true) }
	move := func(x, y float64) { a, b := pt(x, y); z.MoveTo(a, b) }
	line := func(x, y float64) { a, b := pt(x, y); z.LineTo(a, b) }
	cube := func(x1, y1, x2, y2, x, y float64) {
		a, b := pt(x1, y1)
		c, d := pt(x2, y2)
		f, g := pt(x, y)
		z.CubeTo(a, b, c, d, f, g)
	}
	r, h := eye[2]/2, eye[3]/2
	// The same cubic approximation used by SVG rounded rectangles.
	const k = .5522847498307936
	move(0, -h)
	cube(r*k, -h, r, -h+r*(1-k), r, -h+r)
	line(r, h-r)
	cube(r, h-r*(1-k), r*k, h, 0, h)
	cube(-r*k, h, -r, h-r*(1-k), -r, h-r)
	line(-r, -h+r)
	cube(-r, -h+r*(1-k), -r*k, -h, 0, -h)
	z.ClosePath()
	z.Draw(dst, dst.Rect, image.White, image.Point{})
}
func happyEye(dst *image.Alpha, eye [5]float64, e eyePose) {
	// Stroke the reference quadratic with round caps. Subdivision is geometric
	// precision (not motion sampling): at 100 units the error is below .01 unit.
	const steps = 64
	w, h := eye[2], eye[3]
	radius := w * .25
	var left, right [steps + 1][2]float64
	for i := 0; i <= steps; i++ {
		u := float64(i) / steps
		x := (2*u - 1) * w * .62
		y := h * (.14*(1-u)*(1-u) - .84*(1-u)*u + .14*u*u)
		dx, dy := w*1.24, h*(-1.12+2.24*u)
		length := math.Hypot(dx, dy)
		nx, ny := -dy/length*radius, dx/length*radius
		left[i] = [2]float64{x + nx, y + ny}
		right[i] = [2]float64{x - nx, y - ny}
	}
	z := vector.NewRasterizer(dst.Rect.Dx(), dst.Rect.Dy())
	add := func(v [2]float64, first bool) {
		x, y := eyePoint(dst.Rect.Dx(), eye, e, v[0], v[1], false)
		if first {
			z.MoveTo(x, y)
		} else {
			z.LineTo(x, y)
		}
	}
	for i, v := range left {
		add(v, i == 0)
	}
	for i := steps; i >= 0; i-- {
		add(right[i], false)
	}
	z.ClosePath()
	// Round caps are separate non-zero winding circles in the same coverage mask.
	for _, center := range [][2]float64{{-w * .62, h * .14}, {w * .62, h * .14}} {
		for i := 0; i < steps; i++ {
			a := -float64(i) * 2 * math.Pi / steps
			add([2]float64{center[0] + radius*math.Cos(a), center[1] + radius*math.Sin(a)}, i == 0)
		}
		z.ClosePath()
	}
	z.DrawOp = draw.Over
	z.Draw(dst, dst.Rect, image.NewUniform(color.Alpha{uint8(math.Round(e.happy * 255))}), image.Point{})
}
