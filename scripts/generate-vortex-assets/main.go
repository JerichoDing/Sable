// Command generate-vortex-assets renders /Users/jericho/Dev/btw/vortex-icon.svg
// into layered bitmaps for the 60fps native Vortex component, macOS tray templates,
// and full-resolution desktop package icons (PNG, ICNS, ICO).
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"

	"golang.org/x/image/vector"
)

type stop struct {
	pos float64
	col color.NRGBA
}

func hexColor(r, g, b uint8, a float64) color.NRGBA {
	return color.NRGBA{R: r, G: g, B: b, A: uint8(math.Round(a * 255))}
}

func evalStops(stops []stop, t float64) color.NRGBA {
	if t <= stops[0].pos {
		return stops[0].col
	}
	last := stops[len(stops)-1]
	if t >= last.pos {
		return last.col
	}
	for i := 0; i < len(stops)-1; i++ {
		a, b := stops[i], stops[i+1]
		if t >= a.pos && t <= b.pos {
			u := (t - a.pos) / (b.pos - a.pos)
			return color.NRGBA{
				R: uint8(math.Round(float64(a.col.R) + (float64(b.col.R)-float64(a.col.R))*u)),
				G: uint8(math.Round(float64(a.col.G) + (float64(b.col.G)-float64(a.col.G))*u)),
				B: uint8(math.Round(float64(a.col.B) + (float64(b.col.B)-float64(a.col.B))*u)),
				A: uint8(math.Round(float64(a.col.A) + (float64(b.col.A)-float64(a.col.A))*u)),
			}
		}
	}
	return last.col
}

// focalRadial T computes SVG radialGradient parameter t for point (px, py)
// with center (cx, cy), radius r, and focal point (fx, fy).
func focalRadialT(px, py, cx, cy, r, fx, fy float64) float64 {
	dx, dy := px-fx, py-fy
	dfx, dfy := fx-cx, fy-cy
	a := dx*dx + dy*dy
	if a < 1e-12 {
		return 0
	}
	b := 2 * (dx*dfx + dy*dfy)
	c := dfx*dfx + dfy*dfy - r*r
	disc := max(0.0, b*b-4*a*c)
	s := (-b + math.Sqrt(disc)) / (2 * a)
	if s <= 1e-9 {
		return 1
	}
	return math.Min(1, math.Max(0, 1.0/s))
}

type pt struct{ x, y float64 }

func cubicPoint(p0, p1, p2, p3 pt, t float64) pt {
	u := 1 - t
	tt, uu := t*t, u*u
	uuu, ttt := uu*u, tt*t
	return pt{
		x: uuu*p0.x + 3*uu*t*p1.x + 3*u*tt*p2.x + ttt*p3.x,
		y: uuu*p0.y + 3*uu*t*p1.y + 3*u*tt*p2.y + ttt*p3.y,
	}
}

func appendCubic(pts []pt, p1, p2, p3 pt, steps int) []pt {
	p0 := pts[len(pts)-1]
	for i := 1; i <= steps; i++ {
		pts = append(pts, cubicPoint(p0, p1, p2, p3, float64(i)/float64(steps)))
	}
	return pts
}

func appendArcCenterZero(pts []pt, r, startDeg, endDeg float64, steps int) []pt {
	for i := 1; i <= steps; i++ {
		deg := startDeg + (endDeg-startDeg)*float64(i)/float64(steps)
		rad := deg * math.Pi / 180
		pts = append(pts, pt{x: r * math.Cos(rad), y: r * math.Sin(rad)})
	}
	return pts
}

// Blade paths in local coordinates centered at (256, 256) in 512x512 space.
func bladeMainPolygon() []pt {
	// M -53.7 -31.0 A 62 62 0 0 1 53.7 -31.0
	// C 106 -14 152 18 176 76
	// C 172 -46 78 -176 -24 -172
	// C -102 -162 -112 -74 -53.7 -31.0 Z
	pts := []pt{{-53.693575, -31.0}}
	pts = appendArcCenterZero(pts, 62, -150, -30, 48)
	pts = appendCubic(pts, pt{106, -14}, pt{152, 18}, pt{176, 76}, 48)
	pts = appendCubic(pts, pt{172, -46}, pt{78, -176}, pt{-24, -172}, 64)
	pts = appendCubic(pts, pt{-102, -162}, pt{-112, -74}, pt{-53.693575, -31.0}, 48)
	return pts
}

func bladeHighlightPolygon() []pt {
	// M -82 -102 C -24 -156 78 -152 138 -76 C 162 -42 172 6 170 46
	// C 154 2 126 -38 86 -68 C 30 -110 -38 -112 -74 -76 C -90 -62 -96 -86 -82 -102 Z
	pts := []pt{{-82, -102}}
	pts = appendCubic(pts, pt{-24, -156}, pt{78, -152}, pt{138, -76}, 48)
	pts = appendCubic(pts, pt{162, -42}, pt{172, 6}, pt{170, 46}, 32)
	pts = appendCubic(pts, pt{154, 2}, pt{126, -38}, pt{86, -68}, 32)
	pts = appendCubic(pts, pt{30, -110}, pt{-38, -112}, pt{-74, -76}, 32)
	pts = appendCubic(pts, pt{-90, -62}, pt{-96, -86}, pt{-82, -102}, 24)
	return pts
}

func bladeCrestPolyline() []pt {
	// M -80 -108 C -18 -164 86 -156 144 -72 C 166 -40 174 4 172 50
	pts := []pt{{-80, -108}}
	pts = appendCubic(pts, pt{-18, -164}, pt{86, -156}, pt{144, -72}, 48)
	pts = appendCubic(pts, pt{166, -40}, pt{174, 4}, pt{172, 50}, 32)
	return pts
}

func bladeCoralPolyline() []pt {
	// M -52 -32 A 62 62 0 0 1 53.7 -31 C 98 -16 140 12 164 56
	startAngle := math.Atan2(-32, -52) * 180 / math.Pi
	pts := []pt{{-52, -32}}
	pts = appendArcCenterZero(pts, 62, startAngle, -30, 36)
	pts = appendCubic(pts, pt{98, -16}, pt{140, 12}, pt{164, 56}, 36)
	return pts
}

func strokePolylineToAlpha(size int, pts []pt, width float64, scale, deg, tx, ty float64) *image.Alpha {
	z := vector.NewRasterizer(size, size)
	rad := deg * math.Pi / 180
	sin, cos := math.Sincos(rad)
	transform := func(p pt) pt {
		x := p.x + tx
		y := p.y + ty
		rx := x*cos - y*sin
		ry := x*sin + y*cos
		return pt{(256 + rx) * scale, (256 + ry) * scale}
	}
	r := width * 0.5 * scale
	tpts := make([]pt, len(pts))
	for i, p := range pts {
		tpts[i] = transform(p)
	}
	left := make([]pt, len(tpts))
	right := make([]pt, len(tpts))
	for i := range tpts {
		var dx, dy float64
		if i == 0 {
			dx, dy = tpts[1].x-tpts[0].x, tpts[1].y-tpts[0].y
		} else if i == len(tpts)-1 {
			dx, dy = tpts[i].x-tpts[i-1].x, tpts[i].y-tpts[i-1].y
		} else {
			dx, dy = tpts[i+1].x-tpts[i-1].x, tpts[i+1].y-tpts[i-1].y
		}
		l := math.Hypot(dx, dy)
		if l < 1e-9 {
			l = 1
		}
		nx, ny := -dy/l*r, dx/l*r
		left[i] = pt{tpts[i].x + nx, tpts[i].y + ny}
		right[i] = pt{tpts[i].x - nx, tpts[i].y - ny}
	}
	z.MoveTo(float32(left[0].x), float32(left[0].y))
	for i := 1; i < len(left); i++ {
		z.LineTo(float32(left[i].x), float32(left[i].y))
	}
	for i := len(right) - 1; i >= 0; i-- {
		z.LineTo(float32(right[i].x), float32(right[i].y))
	}
	z.ClosePath()
	// Round caps at endpoints
	const capSteps = 24
	for _, c := range []pt{tpts[0], tpts[len(tpts)-1]} {
		for i := 0; i < capSteps; i++ {
			a := float64(i) * 2 * math.Pi / capSteps
			px, py := float32(c.x+r*math.Cos(a)), float32(c.y+r*math.Sin(a))
			if i == 0 {
				z.MoveTo(px, py)
			} else {
				z.LineTo(px, py)
			}
		}
		z.ClosePath()
	}
	dst := image.NewAlpha(image.Rect(0, 0, size, size))
	z.Draw(dst, dst.Bounds(), image.Opaque, image.Point{})
	return dst
}

func fillPolygonToAlpha(size int, pts []pt, scale, deg, tx, ty float64) *image.Alpha {
	z := vector.NewRasterizer(size, size)
	rad := deg * math.Pi / 180
	sin, cos := math.Sincos(rad)
	for i, p := range pts {
		x := p.x + tx
		y := p.y + ty
		rx := x*cos - y*sin
		ry := x*sin + y*cos
		px, py := float32((256+rx)*scale), float32((256+ry)*scale)
		if i == 0 {
			z.MoveTo(px, py)
		} else {
			z.LineTo(px, py)
		}
	}
	z.ClosePath()
	dst := image.NewAlpha(image.Rect(0, 0, size, size))
	z.Draw(dst, dst.Bounds(), image.Opaque, image.Point{})
	return dst
}

func squircleAlpha(size int, inset, rx float64) *image.Alpha {
	scale := float64(size) / 512.0
	x0, y0 := inset*scale, inset*scale
	w := (512 - 2*inset) * scale
	r := rx * scale
	x1, y1 := x0+w, y0+w
	const k = 0.5522847498307936
	pts := []pt{{x0 + r, y0}, {x1 - r, y0}}
	pts = appendCubic(pts, pt{x1 - r*(1-k), y0}, pt{x1, y0 + r*(1-k)}, pt{x1, y0 + r}, 24)
	pts = append(pts, pt{x1, y1 - r})
	pts = appendCubic(pts, pt{x1, y1 - r*(1-k)}, pt{x1 - r*(1-k), y1}, pt{x1 - r, y1}, 24)
	pts = append(pts, pt{x0 + r, y1})
	pts = appendCubic(pts, pt{x0 + r*(1-k), y1}, pt{x0, y1 - r*(1-k)}, pt{x0, y1 - r}, 24)
	pts = append(pts, pt{x0, y0 + r})
	pts = appendCubic(pts, pt{x0, y0 + r*(1-k)}, pt{x0 + r*(1-k), y0}, pt{x0 + r, y0}, 24)

	z := vector.NewRasterizer(size, size)
	for i, p := range pts {
		if i == 0 {
			z.MoveTo(float32(p.x), float32(p.y))
		} else {
			z.LineTo(float32(p.x), float32(p.y))
		}
	}
	z.ClosePath()
	dst := image.NewAlpha(image.Rect(0, 0, size, size))
	z.Draw(dst, dst.Bounds(), image.Opaque, image.Point{})
	return dst
}

func gaussianKernel(sigma float64) []float64 {
	if sigma <= 0.1 {
		return []float64{1}
	}
	radius := int(math.Ceil(sigma * 3))
	k := make([]float64, 2*radius+1)
	var sum float64
	for i := -radius; i <= radius; i++ {
		v := math.Exp(-float64(i*i) / (2 * sigma * sigma))
		k[i+radius] = v
		sum += v
	}
	for i := range k {
		k[i] /= sum
	}
	return k
}

func blurAlpha(src *image.Alpha, sigma float64) *image.Alpha {
	if sigma <= 0.1 {
		return src
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	k := gaussianKernel(sigma)
	rad := len(k) / 2
	tmp := make([]float64, w*h)
	for y := 0; y < h; y++ {
		row := y * w
		for x := 0; x < w; x++ {
			var acc float64
			for i, weight := range k {
				sx := x + i - rad
				if sx >= 0 && sx < w {
					acc += float64(src.Pix[row+sx]) * weight
				}
			}
			tmp[row+x] = acc
		}
	}
	dst := image.NewAlpha(src.Rect)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var acc float64
			for i, weight := range k {
				sy := y + i - rad
				if sy >= 0 && sy < h {
					acc += tmp[sy*w+x] * weight
				}
			}
			dst.Pix[y*w+x] = uint8(math.Min(255, math.Max(0, math.Round(acc))))
		}
	}
	return dst
}

func blurRGBA(src *image.RGBA, sigma float64) *image.RGBA {
	if sigma <= 0.1 {
		return src
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	k := gaussianKernel(sigma)
	rad := len(k) / 2
	tmp := make([][4]float64, w*h)
	for y := 0; y < h; y++ {
		row := y * w
		for x := 0; x < w; x++ {
			var acc [4]float64
			for i, weight := range k {
				sx := x + i - rad
				if sx >= 0 && sx < w {
					idx := (row + sx) * 4
					acc[0] += float64(src.Pix[idx+0]) * weight
					acc[1] += float64(src.Pix[idx+1]) * weight
					acc[2] += float64(src.Pix[idx+2]) * weight
					acc[3] += float64(src.Pix[idx+3]) * weight
				}
			}
			tmp[row+x] = acc
		}
	}
	dst := image.NewRGBA(src.Rect)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var acc [4]float64
			for i, weight := range k {
				sy := y + i - rad
				if sy >= 0 && sy < h {
					v := tmp[sy*w+x]
					acc[0] += v[0] * weight
					acc[1] += v[1] * weight
					acc[2] += v[2] * weight
					acc[3] += v[3] * weight
				}
			}
			idx := (y*w + x) * 4
			for c := 0; c < 4; c++ {
				dst.Pix[idx+c] = uint8(math.Min(255, math.Max(0, math.Round(acc[c]))))
			}
		}
	}
	return dst
}

// blendOver composites premultiplied src over premultiplied dst.
func blendOver(dst, src *image.RGBA) {
	for i := 0; i < len(dst.Pix); i += 4 {
		sa := float64(src.Pix[i+3]) / 255.0
		if sa <= 0 {
			continue
		}
		inv := 1.0 - sa
		for c := 0; c < 4; c++ {
			v := float64(src.Pix[i+c]) + float64(dst.Pix[i+c])*inv
			dst.Pix[i+c] = uint8(math.Min(255, math.Max(0, math.Round(v))))
		}
	}
}

func bboxOf(pts []pt) (minX, minY, maxX, maxY float64) {
	minX, minY = pts[0].x, pts[0].y
	maxX, maxY = minX, minY
	for _, p := range pts[1:] {
		minX = math.Min(minX, p.x)
		minY = math.Min(minY, p.y)
		maxX = math.Max(maxX, p.x)
		maxY = math.Max(maxY, p.y)
	}
	return
}

// shadeLinearGradient fills premultiplied RGBA from an alpha mask using an SVG
// objectBoundingBox linearGradient evaluated in the blade's unrotated local space.
func shadeLinearGradient(mask *image.Alpha, scale, deg float64, minX, minY, maxX, maxY, x1p, y1p, x2p, y2p float64, stops []stop) *image.RGBA {
	w, h := mask.Rect.Dx(), mask.Rect.Dy()
	dst := image.NewRGBA(mask.Rect)
	rad := -deg * math.Pi / 180 // inverse rotation back to blade-0 local space
	sin, cos := math.Sincos(rad)
	bw, bh := maxX-minX, maxY-minY
	gx1, gy1 := x1p, y1p
	gdx, gdy := x2p-gx1, y2p-gy1
	gLen2 := gdx*gdx + gdy*gdy
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			cov := mask.Pix[y*w+x]
			if cov == 0 {
				continue
			}
			// Convert pixel to 512 space centered at (256, 256)
			px := (float64(x)+0.5)/scale - 256.0
			py := (float64(y)+0.5)/scale - 256.0
			// Unrotate to blade-0 local space
			lx := px*cos - py*sin
			ly := px*sin + py*cos
			// Normalize to objectBoundingBox [0,1]x[0,1]
			ux := (lx - minX) / bw
			uy := (ly - minY) / bh
			t := ((ux-gx1)*gdx + (uy-gy1)*gdy) / gLen2
			col := evalStops(stops, t)
			alpha := (float64(cov) / 255.0) * (float64(col.A) / 255.0)
			idx := (y*w + x) * 4
			dst.Pix[idx+0] = uint8(math.Round(float64(col.R) * alpha))
			dst.Pix[idx+1] = uint8(math.Round(float64(col.G) * alpha))
			dst.Pix[idx+2] = uint8(math.Round(float64(col.B) * alpha))
			dst.Pix[idx+3] = uint8(math.Round(255.0 * alpha))
		}
	}
	return dst
}

func shadeSolid(mask *image.Alpha, col color.NRGBA) *image.RGBA {
	w, h := mask.Rect.Dx(), mask.Rect.Dy()
	dst := image.NewRGBA(mask.Rect)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			cov := mask.Pix[y*w+x]
			if cov == 0 {
				continue
			}
			alpha := (float64(cov) / 255.0) * (float64(col.A) / 255.0)
			idx := (y*w + x) * 4
			dst.Pix[idx+0] = uint8(math.Round(float64(col.R) * alpha))
			dst.Pix[idx+1] = uint8(math.Round(float64(col.G) * alpha))
			dst.Pix[idx+2] = uint8(math.Round(float64(col.B) * alpha))
			dst.Pix[idx+3] = uint8(math.Round(255.0 * alpha))
		}
	}
	return dst
}

// renderBackground renders the coral squircle background (without blades or inner rim).
func renderBackground(size int) *image.RGBA {
	clip := squircleAlpha(size, 0, 115)
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	stops := []stop{
		{0.00, hexColor(0xff, 0x7a, 0x75, 1)},
		{0.46, hexColor(0xfc, 0x4f, 0x4a, 1)},
		{1.00, hexColor(0xe5, 0x3d, 0x38, 1)},
	}
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			cov := clip.Pix[y*size+x]
			if cov == 0 {
				continue
			}
			ux := (float64(x) + 0.5) / float64(size)
			uy := (float64(y) + 0.5) / float64(size)
			t := focalRadialT(ux, uy, 0.26, 0.22, 0.86, 0.22, 0.18)
			col := evalStops(stops, t)
			a := float64(cov) / 255.0
			idx := (y*size + x) * 4
			dst.Pix[idx+0] = uint8(math.Round(float64(col.R) * a))
			dst.Pix[idx+1] = uint8(math.Round(float64(col.G) * a))
			dst.Pix[idx+2] = uint8(math.Round(float64(col.B) * a))
			dst.Pix[idx+3] = cov
		}
	}
	return dst
}

// renderRotor renders the 3-blade obsidian vortex with all 4 SVG filters
// (vortex-drop-shadow, blade-overlap-blur, soft-spec-blur, rim-glow) onto a transparent canvas.
func renderRotor(size int, withDropShadow bool) *image.RGBA {
	scale := float64(size) / 512.0
	mainPoly := bladeMainPolygon()
	highPoly := bladeHighlightPolygon()
	crestLine := bladeCrestPolyline()
	coralLine := bladeCoralPolyline()

	mainMinX, mainMinY, mainMaxX, mainMaxY := bboxOf(mainPoly)
	highMinX, highMinY, highMaxX, highMaxY := bboxOf(highPoly)
	crestMinX, crestMinY, crestMaxX, crestMaxY := bboxOf(crestLine)
	coralMinX, coralMinY, coralMaxX, coralMaxY := bboxOf(coralLine)

	obsidianStops := []stop{
		{0.00, hexColor(0x56, 0x59, 0x63, 1)},
		{0.28, hexColor(0x2f, 0x30, 0x36, 1)},
		{0.62, hexColor(0x24, 0x24, 0x28, 1)},
		{1.00, hexColor(0x11, 0x11, 0x14, 1)},
	}
	specStops := []stop{
		{0.00, hexColor(0xff, 0xff, 0xff, 0.46)},
		{0.42, hexColor(0xc6, 0xca, 0xd8, 0.22)},
		{1.00, hexColor(0xff, 0xff, 0xff, 0.00)},
	}
	crestStops := []stop{
		{0.00, hexColor(0xff, 0xff, 0xff, 0.62)},
		{0.55, hexColor(0xd4, 0xd7, 0xe3, 0.24)},
		{1.00, hexColor(0xff, 0xff, 0xff, 0.00)},
	}
	coralStops := []stop{
		{0.00, hexColor(0xff, 0x7c, 0x77, 0.72)},
		{0.55, hexColor(0xfc, 0x4f, 0x4a, 0.48)},
		{1.00, hexColor(0xfc, 0x4f, 0x4a, 0.00)},
	}

	blades := image.NewRGBA(image.Rect(0, 0, size, size))
	for _, deg := range []float64{0, 120, 240} {
		// 1. Blade overlap shadow: translate(4, 7) in blade local coordinates, blur stdDeviation=5
		shadowMask := fillPolygonToAlpha(size, mainPoly, scale, deg, 4, 7)
		shadowMask = blurAlpha(shadowMask, 5.0*scale)
		blendOver(blades, shadeSolid(shadowMask, hexColor(0x0a, 0x0a, 0x0d, 0.46)))

		// 2. Obsidian body
		bodyMask := fillPolygonToAlpha(size, mainPoly, scale, deg, 0, 0)
		blendOver(blades, shadeLinearGradient(bodyMask, scale, deg, mainMinX, mainMinY, mainMaxX, mainMaxY, 0.12, 0.06, 0.86, 0.92, obsidianStops))

		// 3. Specular band: blur stdDeviation=2.8
		specMask := fillPolygonToAlpha(size, highPoly, scale, deg, 0, 0)
		specLayer := shadeLinearGradient(specMask, scale, deg, highMinX, highMinY, highMaxX, highMaxY, 0.0, 0.0, 0.90, 0.85, specStops)
		specLayer = blurRGBA(specLayer, 2.8*scale)
		blendOver(blades, specLayer)

		// 4. Crest rim stroke (width 2.8)
		crestMask := strokePolylineToAlpha(size, crestLine, 2.8, scale, deg, 0, 0)
		blendOver(blades, shadeLinearGradient(crestMask, scale, deg, crestMinX, crestMinY, crestMaxX, crestMaxY, 0.0, 0.0, 1.0, 1.0, crestStops))

		// 5. Coral bounce stroke (width 5, blur stdDeviation=2)
		coralMask := strokePolylineToAlpha(size, coralLine, 5.0, scale, deg, 0, 0)
		coralLayer := shadeLinearGradient(coralMask, scale, deg, coralMinX, coralMinY, coralMaxX, coralMaxY, 0.0, 1.0, 1.0, 0.0, coralStops)
		coralLayer = blurRGBA(coralLayer, 2.0*scale)
		blendOver(blades, coralLayer)
	}

	if !withDropShadow {
		return blades
	}

	// Apply group filter vortex-drop-shadow: dx=10, dy=16, stdDeviation=15, flood=#7c1411, opacity=0.46
	groupAlpha := image.NewAlpha(blades.Rect)
	for i := 0; i < len(groupAlpha.Pix); i++ {
		groupAlpha.Pix[i] = blades.Pix[i*4+3]
	}
	blurredAlpha := blurAlpha(groupAlpha, 15.0*scale)
	dx := int(math.Round(10.0 * scale))
	dy := int(math.Round(16.0 * scale))
	shiftedAlpha := image.NewAlpha(blades.Rect)
	for y := 0; y < size; y++ {
		sy := y - dy
		if sy < 0 || sy >= size {
			continue
		}
		for x := 0; x < size; x++ {
			sx := x - dx
			if sx < 0 || sx >= size {
				continue
			}
			shiftedAlpha.Pix[y*size+x] = blurredAlpha.Pix[sy*size+sx]
		}
	}
	out := shadeSolid(shiftedAlpha, hexColor(0x7c, 0x14, 0x11, 0.46))
	blendOver(out, blades)
	return out
}

func renderFullIcon(size int) *image.RGBA {
	bg := renderBackground(size)
	rotor := renderRotor(size, true)
	clip := squircleAlpha(size, 0, 115)
	for i := 0; i < len(clip.Pix); i++ {
		a := float64(clip.Pix[i]) / 255.0
		for c := 0; c < 4; c++ {
			rotor.Pix[i*4+c] = uint8(math.Round(float64(rotor.Pix[i*4+c]) * a))
		}
	}
	blendOver(bg, rotor)

	// Inner glass rim: x="1.5" y="1.5" width="509" height="509" rx="113.5" stroke="#fff" stroke-opacity=".22" stroke-width="3"
	outerRim := squircleAlpha(size, 0, 115)
	innerRim := squircleAlpha(size, 3.0, 112)
	rimMask := image.NewAlpha(bg.Rect)
	for i := range rimMask.Pix {
		v := int(outerRim.Pix[i]) - int(innerRim.Pix[i])
		if v > 0 {
			rimMask.Pix[i] = uint8(v)
		}
	}
	blendOver(bg, shadeSolid(rimMask, hexColor(0xff, 0xff, 0xff, 0.22)))
	return bg
}

// renderTrayTemplate renders the 3-blade vortex silhouette as a crisp black+alpha
// macOS menu bar template icon at the target pixel size (22, 44, 66).
// Uses 0.90 scale (~15pt visual height inside 22pt menu bar slot) to match native macOS status bar icons.
func renderTrayTemplate(size int) *image.RGBA {
	scale := (float64(size) / 512.0) * 0.90
	mainPoly := bladeMainPolygon()
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	for _, deg := range []float64{0, 120, 240} {
		mask := fillPolygonToAlpha(size, mainPoly, scale, deg, 0, 0)
		blendOver(dst, shadeSolid(mask, hexColor(0x00, 0x00, 0x00, 1.0)))
	}
	return dst
}

// renderMacOSDockIcon wraps the full 512-space squircle icon inside the official
// Apple macOS HIG app icon grid: 824x824 squircle centered in a 1024x1024 canvas
// (50px inset on each side in 512-space -> 412x412 squircle) with an ambient drop shadow.
func renderMacOSDockIcon(size int) *image.RGBA {
	innerSize := int(math.Round(float64(size) * (824.0 / 1024.0)))
	if innerSize < 1 {
		innerSize = 1
	}
	inner := renderFullIcon(innerSize)
	offset := (size - innerSize) / 2

	canvas := image.NewRGBA(image.Rect(0, 0, size, size))
	// Apple HIG squircle drop shadow: dy = 10/512*size, sigma = 13/512*size, alpha = 0.28
	scale := float64(size) / 512.0
	shadowAlpha := image.NewAlpha(canvas.Rect)
	dy := int(math.Round(10.0 * scale))
	for y := 0; y < innerSize; y++ {
		ty := y + offset + dy
		if ty < 0 || ty >= size {
			continue
		}
		for x := 0; x < innerSize; x++ {
			tx := x + offset
			if tx < 0 || tx >= size {
				continue
			}
			shadowAlpha.Pix[ty*size+tx] = inner.Pix[(y*innerSize+x)*4+3]
		}
	}
	shadowBlur := blurAlpha(shadowAlpha, 13.0*scale)
	shadowLayer := shadeSolid(shadowBlur, hexColor(0x00, 0x00, 0x00, 0.28))
	blendOver(canvas, shadowLayer)

	placed := image.NewRGBA(canvas.Rect)
	for y := 0; y < innerSize; y++ {
		ty := y + offset
		if ty < 0 || ty >= size {
			continue
		}
		for x := 0; x < innerSize; x++ {
			tx := x + offset
			if tx < 0 || tx >= size {
				continue
			}
			srcIdx := (y*innerSize + x) * 4
			dstIdx := (ty*size + tx) * 4
			for c := 0; c < 4; c++ {
				placed.Pix[dstIdx+c] = inner.Pix[srcIdx+c]
			}
		}
	}
	blendOver(canvas, placed)
	return canvas
}

func writePNG(path string, img image.Image) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// writeICO encodes a multi-resolution Windows .ico containing 256, 64, 48, 32, 16 PNG entries.
func writeICO(path string, sizes []int) error {
	type entry struct {
		size int
		data []byte
	}
	var entries []entry
	for _, s := range sizes {
		img := renderFullIcon(s)
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			return err
		}
		entries = append(entries, entry{size: s, data: buf.Bytes()})
	}
	var out bytes.Buffer
	// ICONDIR header
	_ = binary.Write(&out, binary.LittleEndian, uint16(0))
	_ = binary.Write(&out, binary.LittleEndian, uint16(1))
	_ = binary.Write(&out, binary.LittleEndian, uint16(len(entries)))

	offset := uint32(6 + 16*len(entries))
	for _, e := range entries {
		w := uint8(e.size)
		if e.size >= 256 {
			w = 0
		}
		out.WriteByte(w)
		out.WriteByte(w)
		out.WriteByte(0)
		out.WriteByte(0)
		_ = binary.Write(&out, binary.LittleEndian, uint16(1))
		_ = binary.Write(&out, binary.LittleEndian, uint16(32))
		_ = binary.Write(&out, binary.LittleEndian, uint32(len(e.data)))
		_ = binary.Write(&out, binary.LittleEndian, offset)
		offset += uint32(len(e.data))
	}
	for _, e := range entries {
		out.Write(e.data)
	}
	return os.WriteFile(path, out.Bytes(), 0o644)
}

func writeICNS(icnsPath string) error {
	chunks := []struct {
		ostype string
		size   int
	}{
		{"icp4", 16},
		{"icp5", 32},
		{"icp6", 64},
		{"ic07", 128},
		{"ic08", 256},
		{"ic09", 512},
		{"ic10", 1024},
		{"ic11", 32},
		{"ic12", 64},
		{"ic13", 256},
		{"ic14", 512},
	}
	cache := map[int][]byte{}
	var body bytes.Buffer
	for _, ch := range chunks {
		data := cache[ch.size]
		if data == nil {
			img := renderMacOSDockIcon(ch.size)
			var buf bytes.Buffer
			if err := png.Encode(&buf, img); err != nil {
				return err
			}
			data = buf.Bytes()
			cache[ch.size] = data
		}
		body.WriteString(ch.ostype)
		_ = binary.Write(&body, binary.BigEndian, uint32(8+len(data)))
		body.Write(data)
	}
	var out bytes.Buffer
	out.WriteString("icns")
	_ = binary.Write(&out, binary.BigEndian, uint32(8+body.Len()))
	out.Write(body.Bytes())
	return os.WriteFile(icnsPath, out.Bytes(), 0o644)
}

func main() {
	// 1. Layered 512x512 assets for the 60fps interactive desktop Vortex component
	bg512 := renderBackground(512)
	rotor512 := renderRotor(512, true)
	full512 := renderFullIcon(512)
	for _, item := range []struct {
		path string
		img  image.Image
	}{
		{"internal/assets/brand/vortex_bg.png", bg512},
		{"internal/assets/brand/vortex_rotor.png", rotor512},
		{"internal/assets/brand/vortex_full.png", full512},
		{"internal/assets/brand/sable-logo-source.png", full512},
		{"internal/assets/models/sable.png", full512},
		{"internal/assets/tray/iconTemplate.png", renderTrayTemplate(22)},
		{"internal/assets/tray/iconTemplate@2x.png", renderTrayTemplate(44)},
		{"internal/assets/tray/iconTemplate@3x.png", renderTrayTemplate(66)},
	} {
		if err := writePNG(item.path, item.img); err != nil {
			panic(err)
		}
		fmt.Println("wrote", item.path)
	}

	// 2. Package icons in resources/ (using Apple macOS HIG 824/1024 squircle grid)
	dock1024 := renderMacOSDockIcon(1024)
	if err := writePNG("resources/icon.png", dock1024); err != nil {
		panic(err)
	}
	fmt.Println("wrote resources/icon.png")

	dock256 := renderMacOSDockIcon(256)
	if err := writePNG("internal/assets/brand/vortex_dock.png", dock256); err != nil {
		panic(err)
	}
	fmt.Println("wrote internal/assets/brand/vortex_dock.png")

	if err := writeICO("resources/icon.ico", []int{256, 64, 48, 32, 16}); err != nil {
		panic(err)
	}
	fmt.Println("wrote resources/icon.ico")

	if err := writeICNS("resources/icon.icns"); err != nil {
		panic(err)
	}
	fmt.Println("wrote resources/icon.icns")
}
