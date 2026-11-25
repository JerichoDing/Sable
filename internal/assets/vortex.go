package assets

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/theme"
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
	Size        float32
	State       VortexState
	Interactive bool   // Creates an interactive button supporting click/keyboard pulse, hover elevation and spin
	PulseEpoch  uint64 // External click pulse counter (incremented by parent button or Dock click)
	Label       string
	Disabled    bool
	OnClick     func()
}

type vortexLocal struct {
	created          time.Time
	lastTime         time.Time
	angle            float64
	scale            float64
	hoverLift        float64
	velocity         float64
	impulseRemaining float64
	pressStart       time.Time
	rippleStart      time.Time
	sheenStart       time.Time
	sheenAccumulator time.Duration
	wasHovered       bool
	lastPulseEpoch   uint64
}

func (s *vortexLocal) triggerPulse(now time.Time) {
	s.impulseRemaining = math.Min(s.impulseRemaining+120, 360)
	s.pressStart = now
	s.rippleStart = now
	s.sheenStart = now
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

// tactilePressScale reproduces the @keyframes tactile-press spring from code_artifact.html:
// 0% -> 1.0, 28% -> 0.935, 68% -> 1.032, 100% -> 1.0.
func tactilePressScale(u float64) float64 {
	if u <= 0 || u >= 1 {
		return 1
	}
	smooth := func(t float64) float64 { return t * t * (3 - 2*t) }
	switch {
	case u < 0.28:
		return 1.0 + (0.935-1.0)*smooth(u/0.28)
	case u < 0.68:
		return 0.935 + (1.032-0.935)*smooth((u-0.28)/(0.68-0.28))
	default:
		return 1.032 + (1.0-1.032)*smooth((u-0.68)/(1.0-0.68))
	}
}

// Vortex renders the 3-state interactive Vortex brand icon at any DIP size.
// Visual layers (matching code_artifact.html):
// 0. Dual-layer ambient coral glow & depth drop shadow (for display sizes >= 28 DIP)
// 1. Coral radial-gradient background squircle
// 2. Dual inner pulse ripple rings (primary coral wave + trailing specular echo)
// 3. Strictly centered (256, 256) rotating 3-blade obsidian vortex rotor
// 4. Dual-layer sheen sweep (26° high-intensity blade specular beam + 118° soft surface sheen)
// 5. Crisp glass inner rim highlight
func Vortex(c *ui.Context, o VortexOptions) ui.Element {
	if o.Size <= 0 {
		o.Size = theme.IconNav
	}
	var e ui.Element
	if o.Interactive {
		label := o.Label
		if label == "" {
			label = "Sable 旋涡图标"
		}
		e = ui.ButtonBase(c).Padding(0).Radius(o.Size * theme.VortexSquircleRadiusRatio).Label(label).Disabled(o.Disabled).Cursor(ui.CursorPointer)
	} else {
		e = ui.Box(c)
		if o.Label != "" {
			e.Label(o.Label)
		}
	}
	e.Size(o.Size, o.Size).Shrink(0)

	now := c.Now()
	s := ui.Local(e, "vortex-state", func() vortexLocal {
		return vortexLocal{
			created:        now,
			lastTime:       now,
			scale:          1.0,
			lastPulseEpoch: o.PulseEpoch,
		}
	})

	still := c.Preferences().ReduceMotion || o.Disabled
	if still {
		s.velocity = 0
		s.impulseRemaining = 0
		s.scale = 1.0
		s.hoverLift = 0
		s.pressStart = time.Time{}
		s.rippleStart = time.Time{}
		s.sheenStart = time.Time{}
		s.lastPulseEpoch = o.PulseEpoch
	} else {
		if o.PulseEpoch != s.lastPulseEpoch {
			s.lastPulseEpoch = o.PulseEpoch
			s.triggerPulse(now)
		}
		if o.Interactive && e.Clicked() {
			s.triggerPulse(now)
			if o.OnClick != nil {
				o.OnClick()
			}
		}
		hovered := o.Interactive && e.Hovered()
		if hovered && !s.wasHovered {
			s.triggerSheen(now)
		}
		s.wasHovered = hovered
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
		pressScale := 1.0

		if !still {
			targetVelocity := 0.0
			if s.wasHovered {
				targetVelocity = theme.VortexHoverVelocity
			} else if o.State == VortexWorking {
				targetVelocity = theme.VortexWorkingVelocity
			}
			s.velocity += (targetVelocity - s.velocity) * 0.08 * dt
			if targetVelocity == 0 && math.Abs(s.velocity) < 0.004 {
				s.velocity = 0
			}

			targetHover := 0.0
			if s.wasHovered {
				targetHover = 1.0
			}
			s.hoverLift += (targetHover - s.hoverLift) * 0.14 * dt
			if math.Abs(targetHover-s.hoverLift) < 0.005 {
				s.hoverLift = targetHover
			} else {
				moving = true
			}

			pulseStep := 0.0
			if s.impulseRemaining > 0.15 {
				pulseStep = s.impulseRemaining * 0.115 * dt
				s.impulseRemaining -= pulseStep
			} else {
				s.impulseRemaining = 0
			}

			s.angle = math.Mod(s.angle+s.velocity*dt+pulseStep, 360)
			if s.angle < 0 {
				s.angle += 360
			}

			targetScale := 1.0
			if o.State == VortexWorking && !s.wasHovered && s.impulseRemaining == 0 {
				tSec := float64(frameNow.Sub(s.created).Milliseconds())
				targetScale = 1.0 + math.Sin(tSec*0.0018)*0.022
			}
			s.scale += (targetScale - s.scale) * 0.08 * dt
			if targetScale == 1.0 && math.Abs(s.scale-1.0) < 0.0005 {
				s.scale = 1.0
			}

			if !s.pressStart.IsZero() {
				pressElapsed := frameNow.Sub(s.pressStart)
				if pressElapsed < theme.VortexPressDuration {
					u := float64(pressElapsed) / float64(theme.VortexPressDuration)
					pressScale = tactilePressScale(u)
					moving = true
				} else {
					s.pressStart = time.Time{}
				}
			}

			if o.State == VortexWorking && !s.wasHovered && s.impulseRemaining == 0 {
				s.sheenAccumulator += elapsed
				if s.sheenAccumulator >= theme.VortexIdleSheenInterval {
					s.sheenAccumulator = 0
					s.triggerSheen(frameNow)
				}
			} else {
				s.sheenAccumulator = 0
			}

			if o.State == VortexWorking || s.wasHovered || s.velocity > 0 || s.impulseRemaining > 0 {
				moving = true
			}
		}

		cx, cy := r.X+r.W*0.5, r.Y+r.H*0.5
		cornerRadius := r.W * theme.VortexSquircleRadiusRatio
		outerScale := float32(pressScale * (1.0 + 0.042*s.hoverLift))

		drawContent := func() {
			// 0. Dual-layer ambient coral & depth shadow for medium/large icons (matching code_artifact.html .app-icon-shell)
			if r.W >= 28 {
				lift := float32(s.hoverLift)
				coralAlpha := float32(0.34) + 0.18*lift
				darkAlpha := float32(0.32) + 0.14*lift
				if !pal.Dark {
					coralAlpha = float32(0.38) + 0.16*lift
					darkAlpha = float32(0.20) + 0.08*lift
				}
				p.Shadow(r, cornerRadius, 0, r.H*(0.085+0.02*lift), r.W*(0.20+0.04*lift), -r.W*0.055, ui.RGBA(252, 79, 74, coralAlpha))
				p.Shadow(r, cornerRadius, 0, r.H*(0.042+0.015*lift), r.W*(0.095+0.02*lift), -r.W*0.035, ui.RGBA(0, 0, 0, darkAlpha))
			}

			p.Clip(r, cornerRadius, func() {
				// 1. Coral gradient background squircle
				p.Image(bgBmp, r, ui.Contain)

				// 2. Dual inner ripple rings (click pulse)
				if !still && !s.rippleStart.IsZero() {
					rippleElapsed := frameNow.Sub(s.rippleStart)
					if rippleElapsed < theme.VortexRippleDuration {
						rawT := float64(rippleElapsed) / float64(theme.VortexRippleDuration)
						u := solveBezier(0.16, 1.0, 0.3, 1.0, rawT)
						rad := float32(62.0+(198.0-62.0)*u) * (r.W / 512.0)
						sw := max(float32(0.75), float32(9.0+(1.5-9.0)*u)*(r.W/512.0))
						alpha := float32(0.92 * (1.0 - u))
						ringRect := ui.Rect{X: cx - rad, Y: cy - rad, W: rad * 2, H: rad * 2}
						p.Stroke(ringRect, pal.VortexRipple.Alpha(alpha), rad, sw)

						// Secondary trailing inner glow wave
						if rawT > 0.12 {
							u2 := solveBezier(0.16, 1.0, 0.3, 1.0, (rawT-0.12)/0.88)
							rad2 := float32(62.0+(162.0-62.0)*u2) * (r.W / 512.0)
							sw2 := max(float32(0.5), float32(5.0+(1.0-5.0)*u2)*(r.W/512.0))
							alpha2 := float32(0.52 * (1.0 - u2))
							ringRect2 := ui.Rect{X: cx - rad2, Y: cy - rad2, W: rad2 * 2, H: rad2 * 2}
							p.Stroke(ringRect2, pal.VortexSheen.Alpha(alpha2), rad2, sw2)
						}
						moving = true
					} else {
						s.rippleStart = time.Time{}
					}
				}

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
				if s.hoverLift > 0.01 {
					rimColor = pal.VortexSheen.Alpha(0.22 + 0.16*float32(s.hoverLift))
				}
				p.Stroke(rimRect, rimColor, max(0, cornerRadius-inset), strokeW)
			})
		}

		if outerScale != 1.0 {
			p.Transform(ui.Scaling(outerScale, outerScale), cx, cy, drawContent)
		} else {
			drawContent()
		}

		if moving {
			p.After(theme.VortexFrameInterval)
		}
	})
}
