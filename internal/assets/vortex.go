package assets

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
	"sable/internal/theme"
)

// VortexState controls the continuous motion mode of the 3-blade Vortex brand icon.
type VortexState uint8

const (
	// VortexIdle is the resting state; blades smoothly decelerate to a stop.
	VortexIdle VortexState = iota
	// VortexWorking is the active Agent state; blades rotate smoothly with subtle breathing and periodic sheen.
	VortexWorking
)

// VortexOptions configures the native 60fps 3-blade Vortex brand icon component.
type VortexOptions struct {
	Size  float32
	State VortexState
	Label string
}

type vortexLocal struct {
	created  time.Time
	lastTime time.Time
	angle    float64
	scale    float64
	velocity float64

	sheenStart       time.Time
	sheenAccumulator time.Duration
}

func (s *vortexLocal) triggerSheen(now time.Time) {
	s.sheenStart = now
}

// solveBezier evaluates a CSS cubic-bezier(x1, y1, x2, y2) curve at progress u in [0, 1].
func solveBezier(x1, y1, x2, y2, u float64) float64 {
	if u <= 0 {
		return 0
	}
	if u >= 1 {
		return 1
	}
	sample := func(a, b, t float64) float64 {
		return ((1-3*b+3*a)*t*t + (3*b-6*a)*t + 3*a) * t
	}
	slope := func(a, b, t float64) float64 {
		return 3*(1-3*b+3*a)*t*t + 2*(3*b-6*a)*t + 3*a
	}
	t := u
	for i := 0; i < 8; i++ {
		dx := sample(x1, x2, t) - u
		if math.Abs(dx) < 1e-6 {
			break
		}
		d := slope(x1, x2, t)
		if math.Abs(d) < 1e-6 {
			break
		}
		t -= dx / d
	}
	t = math.Min(1, math.Max(0, t))
	return sample(y1, y2, t)
}

func Vortex(c *ui.Context, o VortexOptions) ui.Element {
	if o.Size <= 0 {
		o.Size = theme.IconNav
	}
	e := ui.Box(c).Size(o.Size, o.Size).Shrink(0)
	if o.Label != "" {
		e.Label(o.Label)
	}

	now := c.Now()
	s := ui.Local(e, "vortex-state", func() vortexLocal {
		return vortexLocal{
			created:  now,
			lastTime: now,
			scale:    1.0,
		}
	})

	still := c.Preferences().ReduceMotion
	if still {
		s.velocity, s.scale = 0, 1
		s.sheenStart = time.Time{}
	}

	bgBmp := bitmap("brand/vortex_bg.png")
	rotorBmp := bitmap("brand/vortex_rotor.png")
	pal := theme.PaletteFor(c.Theme())

	return e.Draw(func(p *ui.Painter, r ui.Rect) {
		frameNow := p.Now()
		elapsed := frameNow.Sub(s.lastTime)
		if elapsed < 0 {
			elapsed = 0
		}
		s.lastTime = frameNow

		dt := float64(elapsed) / float64(theme.VortexFrameInterval)
		if dt <= 0 {
			dt = 1.0
		} else if dt > 2.5 {
			dt = 2.5
		}

		moving := false

		if !still {
			targetVelocity := 0.0
			if o.State == VortexWorking {
				targetVelocity = theme.VortexWorkingVelocity
			}
			s.velocity += (targetVelocity - s.velocity) * 0.08 * dt
			if targetVelocity == 0 && math.Abs(s.velocity) < 0.004 {
				s.velocity = 0
			}

			s.angle = math.Mod(s.angle+s.velocity*dt, 360)
			if s.angle < 0 {
				s.angle += 360
			}

			targetScale := 1.0
			if o.State == VortexWorking {
				tSec := float64(frameNow.Sub(s.created).Milliseconds())
				targetScale = 1.0 + math.Sin(tSec*0.0018)*0.022
			}
			s.scale += (targetScale - s.scale) * 0.08 * dt
			if targetScale == 1.0 && math.Abs(s.scale-1.0) < 0.0005 {
				s.scale = 1.0
			}

			if o.State == VortexWorking {
				s.sheenAccumulator += elapsed
				if s.sheenAccumulator >= theme.VortexIdleSheenInterval {
					s.sheenAccumulator = 0
					s.triggerSheen(frameNow)
				}
			} else {
				s.sheenAccumulator = 0
			}

			if o.State == VortexWorking || s.velocity > 0 {
				moving = true
			}
		}

		cx, cy := r.X+r.W*0.5, r.Y+r.H*0.5
		cornerRadius := r.W * theme.VortexSquircleRadiusRatio

		// 0. Dual-layer ambient coral & depth shadow for medium/large icons (matching code_artifact.html .app-icon-shell)
		if r.W >= 28 {

			coralAlpha := float32(0.34)
			darkAlpha := float32(0.32)
			if !pal.Dark {
				coralAlpha = float32(0.38)
				darkAlpha = float32(0.20)
			}
			p.Shadow(r, cornerRadius, 0, r.H*0.085, r.W*0.20, -r.W*0.055, ui.RGBA(252, 79, 74, coralAlpha))
			p.Shadow(r, cornerRadius, 0, r.H*0.042, r.W*0.095, -r.W*0.035, ui.RGBA(0, 0, 0, darkAlpha))
		}

		p.Clip(r, cornerRadius, func() {
			// 1. Coral gradient background squircle
			p.Image(bgBmp, r, ui.Contain)

			// 3. Strictly centered (256, 256) 3-blade obsidian vortex rotor
			rotorTransform := ui.Scaling(float32(s.scale), float32(s.scale)).Then(ui.Rotation(float32(s.angle)))
			p.Transform(rotorTransform, cx, cy, func() {
				p.Image(rotorBmp, r, ui.Contain)
			})

			// 4. Dual-layer sheen sweep (blade-focused 26° specular beam + 118° surface glass sheen)
			if !still && !s.sheenStart.IsZero() {
				sheenElapsed := frameNow.Sub(s.sheenStart)
				if sheenElapsed < theme.VortexSheenDuration {
					rawU := float64(sheenElapsed) / float64(theme.VortexSheenDuration)
					u := solveBezier(0.22, 0.9, 0.32, 1.0, rawU)
					opacity := float32(0.95)
					if u < 0.15 {
						opacity = float32(u/0.15) * 0.95
					} else if u > 0.85 {
						opacity = float32((1.0-u)/0.15) * 0.95
					}

					// 4a. Blade-focused specular beam clipped to the rotor circle (R=190/512)
					rotorRad := r.W * (190.0 / 512.0)
					rotorBox := ui.Rect{X: cx - rotorRad, Y: cy - rotorRad, W: rotorRad * 2, H: rotorRad * 2}
					p.Clip(rotorBox, rotorRad, func() {
						offsetX := float32(-1.10+2.20*u) * r.W
						beamW := r.W * 0.37
						beamRect := ui.Rect{
							X: cx + offsetX - beamW*0.5,
							Y: r.Y - r.H*0.4,
							W: beamW,
							H: r.H * 1.8,
						}
						p.Transform(ui.Rotation(26), cx, cy, func() {
							p.FillGradient(beamRect, ui.LinearGradient{
								Angle: 90,
								Stops: []ui.GradientStop{
									{At: 0.00, Color: pal.VortexSheen.Alpha(0)},
									{At: 0.35, Color: pal.VortexSheen.Alpha(0.18 * opacity)},
									{At: 0.50, Color: pal.VortexSheen.Alpha(0.68 * opacity)},
									{At: 0.65, Color: pal.VortexSheenWarm.Alpha(0.24 * opacity)},
									{At: 1.00, Color: pal.VortexSheen.Alpha(0)},
								},
							}, 0)
						})
					})

					// 4b. Soft glass surface sheen across the entire squircle (118° angle)
					uSurf := solveBezier(0.25, 0.9, 0.32, 1.0, rawU)
					surfOffset := float32(-1.15+2.30*uSurf) * r.W
					surfW := r.W * 0.48
					surfRect := ui.Rect{
						X: cx + surfOffset - surfW*0.5,
						Y: r.Y - r.H*0.4,
						W: surfW,
						H: r.H * 1.8,
					}
					p.Transform(ui.Rotation(28), cx, cy, func() {
						p.FillGradient(surfRect, ui.LinearGradient{
							Angle: 90,
							Stops: []ui.GradientStop{
								{At: 0.00, Color: pal.VortexSheen.Alpha(0)},
								{At: 0.42, Color: pal.VortexSheen.Alpha(0.06 * opacity)},
								{At: 0.50, Color: pal.VortexSheen.Alpha(0.24 * opacity)},
								{At: 0.58, Color: pal.VortexSheen.Alpha(0.06 * opacity)},
								{At: 1.00, Color: pal.VortexSheen.Alpha(0)},
							},
						}, 0)
					})
					moving = true
				} else {
					s.sheenStart = time.Time{}
				}
			}

			// 5. Subtle glass inner rim highlight (intensifies slightly on hover)
			inset := max(float32(0.5), r.W*(1.5/512.0))
			strokeW := max(float32(0.75), r.W*(3.0/512.0))
			rimRect := ui.Rect{X: r.X + inset, Y: r.Y + inset, W: r.W - 2*inset, H: r.H - 2*inset}
			rimColor := pal.VortexRim
			p.Stroke(rimRect, rimColor, max(0, cornerRadius-inset), strokeW)
		})

		if moving {
			p.After(theme.VortexFrameInterval)
		}
	})
}
