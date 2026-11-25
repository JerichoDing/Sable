package assets

import (
	"bytes"
	"image"
	"image/png"
	"math"
	"sync"
)

// DockPulseFrameCount is the number of frames in one macOS Dock click pulse cycle (~480ms at 30ms/frame).
const DockPulseFrameCount = 16

var (
	dockBaseOnce   sync.Once
	dockBasePNG    []byte
	dockPulseOnce  sync.Once
	dockPulseCache [DockPulseFrameCount][]byte
)

// DockIcon returns the resting Apple-HIG-proportioned (824/1024 squircle grid) PNG icon for macOS Dock.
func DockIcon() []byte {
	dockBaseOnce.Do(func() {
		data, err := files.ReadFile("brand/vortex_dock.png")
		if err != nil {
			panic(err)
		}
		dockBasePNG = data
	})
	return dockBasePNG
}

// DockPulseFrames returns the pre-rendered 16-frame macOS Dock click animation sequence:
// tactile press spring (1.0 -> 0.935 -> 1.032 -> 1.0) + 120° smooth 3-blade rotation
// + expanding coral inner ripple ring + diagonal specular sheen sweep, returning to DockIcon() on the final frame.
func DockPulseFrames() [][]byte {
	dockPulseOnce.Do(func() {
		bgData, err := files.ReadFile("brand/vortex_bg.png")
		if err != nil {
			panic(err)
		}
		rotorData, err := files.ReadFile("brand/vortex_rotor.png")
		if err != nil {
			panic(err)
		}
		bgImg, err := png.Decode(bytes.NewReader(bgData))
		if err != nil {
			panic(err)
		}
		rotorImg, err := png.Decode(bytes.NewReader(rotorData))
		if err != nil {
			panic(err)
		}
		bgRGBA := toRGBA(bgImg)
		rotorRGBA := toRGBA(rotorImg)

		const canvasSize = 192
		const higRatio = 824.0 / 1024.0

		for i := 0; i < DockPulseFrameCount-1; i++ {
			u := float64(i+1) / float64(DockPulseFrameCount)
			pressScale := tactilePressScale(u)
			rotProgress := solveBezier(0.22, 1.0, 0.36, 1.0, u)
			angleRad := -(rotProgress * 120.0) * math.Pi / 180.0
			sinA, cosA := math.Sincos(angleRad)

			rippleU := solveBezier(0.16, 1.0, 0.3, 1.0, u)
			rippleR := 62.0 + (198.0-62.0)*rippleU
			rippleW := 9.0 + (1.5-9.0)*rippleU
			rippleAlpha := 0.92 * (1.0 - rippleU)

			sheenU := solveBezier(0.22, 0.9, 0.32, 1.0, u)
			sheenCenter := -260.0 + 520.0*sheenU
			sheenOpacity := 0.90
			if sheenU < 0.15 {
				sheenOpacity = (sheenU / 0.15) * 0.90
			} else if sheenU > 0.85 {
				sheenOpacity = ((1.0 - sheenU) / 0.15) * 0.90
			}
			sin26, cos26 := math.Sincos(-26.0 * math.Pi / 180.0)

			dst := image.NewRGBA(image.Rect(0, 0, canvasSize, canvasSize))
			half := float64(canvasSize) * 0.5
			squircleHalf := half * higRatio * pressScale

			for y := 0; y < canvasSize; y++ {
				for x := 0; x < canvasSize; x++ {
					dx := (float64(x) + 0.5) - half
					dy := (float64(y) + 0.5) - half
					// Map into 512x512 icon space [-256, 256]
					ix := (dx / squircleHalf) * 256.0
					iy := (dy / squircleHalf) * 256.0
					if ix < -256 || ix >= 256 || iy < -256 || iy >= 256 {
						continue
					}
					bx := int(math.Min(511, math.Max(0, ix+256.0)))
					by := int(math.Min(511, math.Max(0, iy+256.0)))
					bgIdx := (by*512 + bx) * 4
					bgA := bgRGBA.Pix[bgIdx+3]
					if bgA == 0 {
						continue
					}
					r := float64(bgRGBA.Pix[bgIdx+0])
					g := float64(bgRGBA.Pix[bgIdx+1])
					b := float64(bgRGBA.Pix[bgIdx+2])
					a := float64(bgA) / 255.0

					// Inner coral ripple ring
					dist := math.Hypot(ix, iy)
					ringDist := math.Abs(dist - rippleR)
					if ringDist < rippleW*0.65 && rippleAlpha > 0.01 {
						cov := math.Max(0, 1.0-ringDist/(rippleW*0.65)) * rippleAlpha * a
						inv := 1.0 - cov
						r = 255.0*cov*a + r*inv
						g = 173.0*cov*a + g*inv
						b = 170.0*cov*a + b*inv
					}

					// Rotated 3-blade rotor sample
					rx := ix*cosA - iy*sinA
					ry := ix*sinA + iy*cosA
					if rx >= -256 && rx < 256 && ry >= -256 && ry < 256 {
						rbx := int(math.Min(511, math.Max(0, rx+256.0)))
						rby := int(math.Min(511, math.Max(0, ry+256.0)))
						rIdx := (rby*512 + rbx) * 4
						ra := (float64(rotorRGBA.Pix[rIdx+3]) / 255.0) * a
						if ra > 0 {
							inv := 1.0 - ra
							rr := float64(rotorRGBA.Pix[rIdx+0]) * a
							rg := float64(rotorRGBA.Pix[rIdx+1]) * a
							rb := float64(rotorRGBA.Pix[rIdx+2]) * a

							// Diagonal blade sheen focused on the obsidian blades
							sx := ix*cos26 - iy*sin26
							sDist := math.Abs(sx - sheenCenter)
							if sDist < 85.0 {
								sCov := (1.0 - sDist/85.0)
								sCov = sCov * sCov * sheenOpacity * 0.55 * ra
								rr = math.Min(255.0*a, rr+255.0*sCov)
								rg = math.Min(255.0*a, rg+245.0*sCov)
								rb = math.Min(255.0*a, rb+244.0*sCov)
							}

							r = rr + r*inv
							g = rg + g*inv
							b = rb + b*inv
						}
					}

					dstIdx := (y*canvasSize + x) * 4
					dst.Pix[dstIdx+0] = uint8(math.Min(255, math.Max(0, math.Round(r))))
					dst.Pix[dstIdx+1] = uint8(math.Min(255, math.Max(0, math.Round(g))))
					dst.Pix[dstIdx+2] = uint8(math.Min(255, math.Max(0, math.Round(b))))
					dst.Pix[dstIdx+3] = bgA
				}
			}

			var buf bytes.Buffer
			if err := png.Encode(&buf, dst); err != nil {
				panic(err)
			}
			dockPulseCache[i] = buf.Bytes()
		}
		dockPulseCache[DockPulseFrameCount-1] = DockIcon()
	})
	return dockPulseCache[:]
}

func toRGBA(img image.Image) *image.RGBA {
	if rgba, ok := img.(*image.RGBA); ok {
		return rgba
	}
	b := img.Bounds()
	dst := image.NewRGBA(b)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			dst.Set(x, y, img.At(x, y))
		}
	}
	return dst
}
