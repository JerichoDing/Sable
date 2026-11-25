// Package whale provides the native DS Bot whale, shared by app and chat.
// Artwork and motion are adapted from DS Bot at 8e0013e0 (Apache-2.0).
// Copyright 2026 Fei2411 and the DS Bot contributors.
package whale

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/theme"
)

// Options contains presentation only. State never starts agent work. Live enables
// idle fidgets at Lively; transcript callers use the zero-value Idle/Live=false.
// Pokeable creates a keyboard-accessible button; do not nest it inside a button.
// Pet enables the reference's row-avatar hover response. Gaze follows the pointer.
type Options struct {
	Look                                Look
	Size                                float32
	State                               State
	Motion                              Motion
	Live, Gaze, Pet, Pokeable, Disabled bool
	ID, Label                           string
}

type local struct {
	gazeX, gazeY, petX, petY, petRotate, petSX, petSY, closeEye, happyEye transition
	pointerX, pointerY                                                    float32
	pointerSeen                                                           bool

	state                            State
	started, settled, poked, hovered time.Time
	over                             bool
	texture                          texture
}

// View's state matrix: idle/state motion; hover=pet when requested; click or
// Enter/Space=poke; focus=native button ring; disabled=still, no interactions;
// selected belongs to the enclosing control. ReduceMotion freezes all layers.
// Local state is owned by the element, with no global timers or goroutines.
func View(c *ui.Context, o Options) ui.Element {
	if o.Pokeable && o.Label == "" {
		o.Label = "逗逗角色"
	}
	if o.Size <= 0 {
		o.Size = theme.BotAvatarSize
	}
	var e ui.Element
	if o.Pokeable {
		e = ui.ButtonBase(c).Padding(0).Label(o.Label).Disabled(o.Disabled)
	} else {
		e = ui.Box(c)
	}
	e.Size(o.Size, o.Size).Shrink(0)
	if o.Label != "" {
		e.Label(o.Label)
	}
	s := ui.Local(e, "whale", func() local { return local{state: valid(o.State), started: c.Now()} })
	state := valid(o.State)
	if s.state != state {
		if state == Idle && s.state != Idle && s.state != Alert {
			s.settled = c.Now()
		} else {
			s.settled = time.Time{}
		}
		s.state = state
		s.started = c.Now()
	}
	still := c.Preferences().ReduceMotion || o.Disabled
	if still || o.Motion == Quiet {
		// A poke already in flight must not resume if motion is turned back on.
		s.poked = time.Time{}
	}
	if o.Pokeable && e.Clicked() && !still && o.Motion != Quiet {
		s.poked = c.Now()
	}
	over := o.Pet && o.Live && e.Hovered() && !still && o.Motion != Quiet && (state == Idle || state == Alert)
	if over != s.over {
		s.over = over
		s.hovered = c.Now()
	}
	pal := theme.PaletteFor(c.Theme())
	look, _ := NormalizeLook(o.Look)
	character := characterFor(look.Shape)
	paint := pal.CharacterPaint(look.Color)
	return e.Draw(func(p *ui.Painter, r ui.Rect) {
		now := p.Now()
		f := frame{body: rest, pair: rest, blink: 1, originY: 1}
		if !still {
			drawState, elapsed := state, now.Sub(s.started)
			if state == Idle && !s.settled.IsZero() && now.Sub(s.settled) < theme.WhaleSettle {
				drawState, elapsed = Done, now.Sub(s.settled)
			}
			f = pose(drawState, elapsed, o.Live, o.Motion, o.ID)
			if drawState == Working {
				switch look.Shape {
				case "star", "plus", "hex":
					f.body, f.moving = sample(theme.CharacterWorkingWiggle, elapsed, 0)
					f.originY = .5
				case "square", "twin", "bean", "egg", "arch":
					f.body, f.moving = sample(theme.CharacterWorkingSquash, elapsed, 0)
				}
			}
			if !s.poked.IsZero() && now.Sub(s.poked) < theme.WhalePoke.Duration {
				f.body, _ = sample(theme.WhalePoke, now.Sub(s.poked), 1)
				f.originY = .6
				f.moving = true
			}
		}
		gx, gy, happy := 0.0, 0.0, 0.0
		pet := rest
		if !still && o.Motion != Quiet {
			out := theme.WhaleEaseOut
			back := theme.WhalePetEase
			step := func(t *transition, target float64, d time.Duration, curve [4]float64) float64 {
				v, moving := t.step(target, now, d, curve)
				f.moving = f.moving || moving
				return v
			}
			if o.Gaze {
				x, y, _ := e.PointerPosition()
				targetX, targetY := s.gazeX.to, s.gazeY.to
				if s.pointerSeen && (x != s.pointerX || y != s.pointerY) {
					targetX = math.Round(clamp(float64((x-r.W/2)/theme.WhaleGazeDistance))*100) / 100
					targetY = math.Round(clamp(float64((y-r.H/2)/theme.WhaleGazeDistance))*100) / 100
					wx, wy := e.LocalToWindow(x, y)
					ww, wh := c.Size()
					if wx < 0 || wy < 0 || wx >= ww || wy >= wh {
						targetX, targetY = 0, 0
					}
				}
				s.pointerSeen = true
				s.pointerX, s.pointerY = x, y
				gx = step(&s.gazeX, targetX, theme.WhaleGazeTransition, out)
				gy = step(&s.gazeY, targetY, theme.WhaleGazeTransition, out)
				// The native pointer API is local to the element. Poll only
				// explicit large gaze surfaces; transcript marks never poll.
				f.moving = true
			}
			target := rest
			petting := over && (s.poked.IsZero() || now.Sub(s.poked) >= theme.WhalePoke.Duration)
			if petting {
				target = theme.WhalePetRest
			}
			pet.X = step(&s.petX, target.X, theme.WhalePetTransition, back)
			pet.Y = step(&s.petY, target.Y, theme.WhalePetTransition, back)
			pet.Rotate = step(&s.petRotate, target.Rotate, theme.WhalePetTransition, back)
			// Scale transitions store the offset from identity.
			pet.SX = 1 + step(&s.petSX, target.SX-1, theme.WhalePetScaleTransition, out)
			pet.SY = 1 + step(&s.petSY, target.SY-1, theme.WhalePetScaleTransition, out)
			eyeTarget := 0.0
			if over {
				eyeTarget = 1
			}
			closed := step(&s.closeEye, eyeTarget, theme.WhaleHappyTransition, theme.WhaleEaseIn)
			happyTarget := eyeTarget
			if over && now.Sub(s.hovered) < theme.WhaleHappyDelay {
				happyTarget = 0
				f.moving = true
			}
			happy = step(&s.happyEye, happyTarget, theme.WhaleHappyFade, out)
			if over {
				f.blink = 1
			}
			f.blink *= 1 - closed
			if petting {
				t := now.Sub(s.hovered)
				if t >= theme.WhalePetDelay {
					u := float64((t-theme.WhalePetDelay)%theme.WhalePetCycle) / float64(theme.WhalePetCycle)
					if u > .5 {
						u = 1 - u
					}
					u = ease(u*2, theme.WhaleEaseInOut)
					pet = blend(pet, theme.WhalePetNuzzle, u)
				}
				f.body = rest
				f.moving = true
			}
		} else {
			// Reduced motion must not resume a stale hover/gaze transition.
			s.gazeX, s.gazeY = transition{}, transition{}
			s.petX, s.petY, s.petRotate = transition{}, transition{}, transition{}
			s.petSX, s.petSY, s.closeEye, s.happyEye = transition{}, transition{}, transition{}, transition{}
		}

		pixels := max(1, int(math.Round(float64(r.W*p.Scale()))))
		bitmap := s.texture.image(pixels, pal, eyePose{pair: f.pair, blink: f.blink, happy: happy, gx: gx, gy: gy, bounds: character.eyeBounds}, character, paint)

		// Exact source fill-box (measured with SVG getBBox). Artwork coordinates,
		// deliberately not rounded to layout tokens: percentages are relative to it.
		scale := r.W / 100
		bounds := character.bounds
		ox, oy := r.X+(bounds.X+bounds.W/2)*scale, r.Y+(bounds.Y+bounds.H*float32(f.originY))*scale
		b := f.body
		transform := ui.Scaling(float32(b.SX), float32(b.SY)).Then(ui.Rotation(float32(b.Rotate))).Then(ui.Translation(float32(b.X)*bounds.W*scale, float32(b.Y)*bounds.H*scale))
		extra := ui.Scaling(float32(pet.SX), float32(pet.SY)).Then(ui.Rotation(float32(pet.Rotate))).Then(ui.Translation(float32(pet.X+gx*theme.WhaleGazeBodyX)*bounds.W*scale, float32(pet.Y+gy*theme.WhaleGazeBodyY)*bounds.H*scale))
		p.Transform(transform.Then(extra), ox, oy, func() { p.Image(bitmap, r, ui.Contain) })
		if f.moving {
			p.After(theme.WhaleFrameInterval)
		} else if f.next > 0 {
			p.After(f.next)
		}
	})
}
