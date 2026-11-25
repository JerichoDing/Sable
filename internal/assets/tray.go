package assets

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"sync"

	"golang.org/x/image/vector"
	"mygo-pilot/internal/theme"
)

// TrayBadge represents the status indicator dot drawn on the macOS menu bar icon.
type TrayBadge uint8

const (
	// TrayBadgeNone draws no status dot (pure template silhouette).
	TrayBadgeNone TrayBadge = iota
	// TrayBadgeCompleted draws a green dot (#22C55E) when an Agent run has completed.
	TrayBadgeCompleted
	// TrayBadgeAction draws a red dot (#EF4444) when user action/confirmation is required.
	TrayBadgeAction
	// TrayBadgeError draws an amber/orange dot (#F59E0B) when an Agent run or connection failed.
	TrayBadgeError
	// TrayBadgeOffline draws a neutral gray dot (#8E8E93) when the Agent sidecar is offline/connecting.
	TrayBadgeOffline
	trayBadgeCount
)

const trayCanvasSize = 44 // @2x Retina macOS menu bar icon size (22x22 pt)

type trayPt struct{ x, y float64 }

var (
	trayBladeOnce sync.Once
	trayBladePoly []trayPt
	trayCacheMu   sync.Mutex
	trayFrameMemo [theme.TrayRotationSteps][2][trayBadgeCount][]byte
)

func initTrayBladePoly() {
	trayBladeOnce.Do(func() {
		cubic := func(p0, p1, p2, p3 trayPt, t float64) trayPt {
			u := 1 - t
			tt, uu := t*t, u*u
			return trayPt{
				x: uu*u*p0.x + 3*uu*t*p1.x + 3*u*tt*p2.x + tt*t*p3.x,
				y: uu*u*p0.y + 3*uu*t*p1.y + 3*u*tt*p2.y + tt*t*p3.y,
			}
		}
		pts := []trayPt{{-53.693575, -31.0}}
		for i := 1; i <= 36; i++ {
			deg := -150.0 + 120.0*float64(i)/36.0
			rad := deg * math.Pi / 180.0
			pts = append(pts, trayPt{x: 62.0 * math.Cos(rad), y: 62.0 * math.Sin(rad)})
		}
		for _, seg := range [][3]trayPt{
			{{106, -14}, {152, 18}, {176, 76}},
			{{172, -46}, {78, -176}, {-24, -172}},
			{{-102, -162}, {-112, -74}, {-53.693575, -31.0}},
		} {
			p0 := pts[len(pts)-1]
			for i := 1; i <= 36; i++ {
				pts = append(pts, cubic(p0, seg[0], seg[1], seg[2], float64(i)/36.0))
			}
		}
		trayBladePoly = pts
	})
}

func trayBadgeColor(b TrayBadge) color.NRGBA {
	switch b {
	case TrayBadgeCompleted:
		return color.NRGBA{R: 0x22, G: 0xC5, B: 0x5E, A: 0xFF} // Green
	case TrayBadgeAction:
		return color.NRGBA{R: 0xEF, G: 0x44, B: 0x44, A: 0xFF} // Red
	case TrayBadgeError:
		return color.NRGBA{R: 0xF5, G: 0x9E, B: 0x0B, A: 0xFF} // Amber/Orange
	case TrayBadgeOffline:
		return color.NRGBA{R: 0x8E, G: 0x8E, B: 0x93, A: 0xFF} // Gray
	default:
		return color.NRGBA{}
	}
}

// TrayFrame returns the 44x44 (@2x Retina) PNG icon bytes and template flag for
// the given rotation step (0..29 across the 120° symmetric cycle), menu bar appearance,
// and status badge dot.
// When badge == TrayBadgeNone, isTemplate is true so macOS natively tints the silhouette.
// When a colored badge dot is active, isTemplate is false so macOS preserves the dot's color
// while the vortex silhouette adapts to the dark/light menu bar appearance.
func TrayFrame(step int, dark bool, badge TrayBadge) (pngBytes []byte, isTemplate bool) {
	if badge >= trayBadgeCount {
		badge = TrayBadgeNone
	}
	normStep := ((step % theme.TrayRotationSteps) + theme.TrayRotationSteps) % theme.TrayRotationSteps
	darkIdx := 0
	if dark {
		darkIdx = 1
	}
	isTemplate = badge == TrayBadgeNone
	if isTemplate {
		darkIdx = 0 // Template frames are monochrome black+alpha regardless of dark flag.
	}

	trayCacheMu.Lock()
	cached := trayFrameMemo[normStep][darkIdx][badge]
	trayCacheMu.Unlock()
	if cached != nil {
		return cached, isTemplate
	}

	initTrayBladePoly()
	angleDeg := float64(normStep) * (120.0 / float64(theme.TrayRotationSteps))
	// 0.90 scale (~15pt glyph diameter in a 22pt menu bar item) matches native macOS menu bar icons.
	scale := (float64(trayCanvasSize) / 512.0) * 0.90

	z := vector.NewRasterizer(trayCanvasSize, trayCanvasSize)
	for _, baseDeg := range []float64{0, 120, 240} {
		rad := (baseDeg + angleDeg) * math.Pi / 180.0
		sin, cos := math.Sincos(rad)
		for i, p := range trayBladePoly {
			rx := p.x*cos - p.y*sin
			ry := p.x*sin + p.y*cos
			px := float32(float64(trayCanvasSize)*0.5 + rx*scale)
			py := float32(float64(trayCanvasSize)*0.5 + ry*scale)
			if i == 0 {
				z.MoveTo(px, py)
			} else {
				z.LineTo(px, py)
			}
		}
		z.ClosePath()
	}
	mask := image.NewAlpha(image.Rect(0, 0, trayCanvasSize, trayCanvasSize))
	z.Draw(mask, mask.Bounds(), image.Opaque, image.Point{})

	fg := color.NRGBA{R: 0x00, G: 0x00, B: 0x00, A: 0xFF}
	if !isTemplate {
		if dark {
			fg = color.NRGBA{R: 0xF5, G: 0xF5, B: 0xF7, A: 0xF2}
		} else {
			fg = color.NRGBA{R: 0x18, G: 0x18, B: 0x1D, A: 0xEB}
		}
	}

	img := image.NewRGBA(image.Rect(0, 0, trayCanvasSize, trayCanvasSize))
	for y := 0; y < trayCanvasSize; y++ {
		for x := 0; x < trayCanvasSize; x++ {
			cov := mask.Pix[y*trayCanvasSize+x]
			if cov == 0 {
				continue
			}
			a := (float64(cov) / 255.0) * (float64(fg.A) / 255.0)
			idx := (y*trayCanvasSize + x) * 4
			img.Pix[idx+0] = uint8(math.Round(float64(fg.R) * a))
			img.Pix[idx+1] = uint8(math.Round(float64(fg.G) * a))
			img.Pix[idx+2] = uint8(math.Round(float64(fg.B) * a))
			img.Pix[idx+3] = uint8(math.Round(255.0 * a))
		}
	}

	if !isTemplate {
		dotCol := trayBadgeColor(badge)
		const (
			dotCX      = 34.0
			dotCY      = 34.0
			dotRadius  = 5.2
			ringRadius = 7.2
		)
		for y := 0; y < trayCanvasSize; y++ {
			for x := 0; x < trayCanvasSize; x++ {
				dx := (float64(x) + 0.5) - dotCX
				dy := (float64(y) + 0.5) - dotCY
				dist := math.Hypot(dx, dy)
				idx := (y*trayCanvasSize + x) * 4

				// Carve out a crisp separation ring around the status dot.
				if dist < ringRadius+0.8 {
					keep := math.Min(1.0, math.Max(0.0, dist-(ringRadius-0.6)))
					for c := 0; c < 4; c++ {
						img.Pix[idx+c] = uint8(math.Round(float64(img.Pix[idx+c]) * keep))
					}
				}
				// Composite anti-aliased colored status dot.
				if dist < dotRadius+0.8 {
					cov := math.Min(1.0, math.Max(0.0, (dotRadius+0.5)-dist))
					inv := 1.0 - cov
					img.Pix[idx+0] = uint8(math.Round(float64(dotCol.R)*cov + float64(img.Pix[idx+0])*inv))
					img.Pix[idx+1] = uint8(math.Round(float64(dotCol.G)*cov + float64(img.Pix[idx+1])*inv))
					img.Pix[idx+2] = uint8(math.Round(float64(dotCol.B)*cov + float64(img.Pix[idx+2])*inv))
					img.Pix[idx+3] = uint8(math.Round(255.0*cov + float64(img.Pix[idx+3])*inv))
				}
			}
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}
	encoded := buf.Bytes()

	trayCacheMu.Lock()
	trayFrameMemo[normStep][darkIdx][badge] = encoded
	trayCacheMu.Unlock()
	return encoded, isTemplate
}
