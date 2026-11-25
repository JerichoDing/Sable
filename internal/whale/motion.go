package whale

import (
	"math"
	"time"

	"mygo-pilot/internal/theme"
)

type State string

const (
	Idle      State = "idle"
	Thinking  State = "thinking"
	Searching State = "searching"
	Working   State = "working"
	Sending   State = "sending"
	Orbit     State = "orbit"
	Waiting   State = "waiting"
	Alert     State = "alert"
	Done      State = "done"
)

type Motion uint8

const (
	Normal Motion = iota
	Quiet
	Lively
)

// MotionPreference normalizes persisted values; unknown or absent settings
// retain the reference's normal default.
func MotionPreference(value string) Motion {
	switch value {
	case "quiet":
		return Quiet
	case "lively":
		return Lively
	default:
		return Normal
	}
}

func (m Motion) Preference() string {
	switch m {
	case Quiet:
		return "quiet"
	case Lively:
		return "lively"
	default:
		return "normal"
	}
}

func valid(s State) State {
	switch s {
	case Thinking, Searching, Working, Sending, Orbit, Waiting, Alert, Done:
		return s
	}
	return Idle
}

var rest = theme.WhalePose{SX: 1, SY: 1}

// CSS timing functions ease each keyframe interval (not the whole cycle).
func bezier(t, x1, y1, x2, y2 float64) float64 {
	if t <= 0 {
		return 0
	}
	if t >= 1 {
		return 1
	}
	f := func(u, a, b float64) float64 { v := 1 - u; return 3*v*v*u*a + 3*v*u*u*b + u*u*u }
	lo, hi := 0.0, 1.0
	for i := 0; i < 24; i++ {
		m := (lo + hi) / 2
		if f(m, x1, x2) < t {
			lo = m
		} else {
			hi = m
		}
	}
	return f((lo+hi)/2, y1, y2)
}
func ease(t float64, c theme.WhaleCurve) float64 {
	switch c {
	case theme.WhaleEaseInOut:
		return bezier(t, .42, 0, .58, 1)
	case theme.WhaleStandard:
		return bezier(t, .4, 0, .2, 1)
	case theme.WhaleHopCurve:
		return bezier(t, .3, .7, .4, 1)
	}
	return t
}
func mix(a, b, t float64) float64 { return a + (b-a)*t }
func blend(a, b theme.WhalePose, t float64) theme.WhalePose {
	return theme.WhalePose{X: mix(a.X, b.X, t), Y: mix(a.Y, b.Y, t), Rotate: mix(a.Rotate, b.Rotate, t), SX: mix(a.SX, b.SX, t), SY: mix(a.SY, b.SY, t)}
}
func sample(track theme.WhaleTrack, elapsed time.Duration, repeats int) (theme.WhalePose, bool) {
	if elapsed < 0 {
		elapsed = 0
	}
	if repeats > 0 && elapsed >= track.Duration*time.Duration(repeats) {
		return rest, false
	}
	at := float64(elapsed%track.Duration) / float64(track.Duration)
	frames := track.Frames
	for i := 1; i < len(frames); i++ {
		if at <= frames[i].At {
			a, b := frames[i-1], frames[i]
			return blend(a.Pose, b.Pose, ease((at-a.At)/(b.At-a.At), track.Curve)), true
		}
	}
	return frames[len(frames)-1].Pose, true
}

type frame struct {
	body, pair     theme.WhalePose
	blink, originY float64
	moving         bool
	next           time.Duration
}

// trackWake finds the next change in a repeating keyframe track. Identical
// adjacent poses need no intermediate paints, but must wake at the boundary
// so the next moving interval starts on time.
func trackWake(track theme.WhaleTrack, elapsed time.Duration) (bool, time.Duration) {
	if elapsed < 0 {
		elapsed = 0
	}
	at := elapsed % track.Duration
	for i := 1; i < len(track.Frames); i++ {
		end := time.Duration(float64(track.Duration) * track.Frames[i].At)
		if at < end {
			if track.Frames[i-1].Pose != track.Frames[i].Pose {
				return true, 0
			}
			return false, end - at
		}
	}
	return false, track.Duration - at
}

func pose(state State, elapsed time.Duration, live bool, motion Motion, id string) frame {
	f := frame{body: rest, pair: rest, blink: 1, originY: 1}
	body := func(t theme.WhaleTrack, n int) { f.body, f.moving = sample(t, elapsed, n) }
	pair := func(t theme.WhaleTrack) { f.pair, _ = sample(t, elapsed, 0) }
	switch state {
	case Thinking:
		body(theme.WhalePonder, 0)
		pair(theme.WhaleSquint)
	case Searching:
		body(theme.WhaleSeek, 0)
		pair(theme.WhaleScan)
	case Working:
		body(theme.WhaleBob, 0)
		b, _ := sample(theme.WhaleBlink, elapsed, 0)
		f.blink = b.SY
	case Sending:
		body(theme.WhaleDash, 0)
	case Orbit, Waiting:
		body(theme.WhaleSway, 0)
		pair(theme.WhaleRoll)
		f.originY = .5
	case Alert:
		n := 2
		if motion == Lively {
			n = 0
		}
		body(theme.WhaleHop, n)
	case Done:
		body(theme.WhaleDone, 1)
	}
	if live && motion == Lively && (state == Idle || state == Alert) {
		blinkAt := elapsed + time.Duration(hash(id)%5000)*time.Millisecond
		b, _ := sample(theme.WhaleBlinkIdle, blinkAt, 0)
		f.blink = b.SY
		blinkMoving, blinkNext := trackWake(theme.WhaleBlinkIdle, blinkAt)
		f.moving = f.moving || blinkMoving
		f.next = blinkNext
		if state == Idle {
			t := elapsed + time.Duration(hash(id+":when")%9000)*time.Millisecond
			var track theme.WhaleTrack
			fidget := hash(id+":fidget") % 4
			switch fidget {
			case 0:
				track = theme.WhaleFidgetHop
			case 1:
				track = theme.WhaleFidgetSway
			case 2:
				track = theme.WhaleFidgetStretch
			case 3:
				track = theme.WhaleFidgetLook
			}
			if fidget == 3 {
				f.pair, _ = sample(track, t, 0)
			} else {
				f.body, _ = sample(track, t, 0)
			}
			moving, next := trackWake(track, t)
			f.moving = f.moving || moving
			if next > 0 && (f.next == 0 || next < f.next) {
				f.next = next
			}
		}
	}
	return f
}

// JS FNV-1a hashes UTF-16 code units, including surrogate pairs.
func hash(s string) uint32 {
	h := uint32(2166136261)
	for _, r := range s {
		if r > 0xffff {
			r -= 0x10000
			h = (h ^ uint32(0xd800+(r>>10))) * 16777619
			r = 0xdc00 + (r & 1023)
		}
		h = (h ^ uint32(r)) * 16777619
	}
	return h
}
func clamp(v float64) float64 { return math.Max(-1, math.Min(1, v)) }

// A retargetable CSS transition, sampled from the current presentation value.
// Pointer motion can retarget before the previous transition has finished.
type transition struct {
	from, to float64
	at       time.Time
}

func (t *transition) value(now time.Time, d time.Duration, curve [4]float64) (float64, bool) {
	if t.at.IsZero() || t.from == t.to {
		return t.to, false
	}
	u := float64(now.Sub(t.at)) / float64(d)
	if u >= 1 {
		return t.to, false
	}
	return mix(t.from, t.to, bezier(max(0, u), curve[0], curve[1], curve[2], curve[3])), true
}
func (t *transition) step(target float64, now time.Time, d time.Duration, curve [4]float64) (float64, bool) {
	v, moving := t.value(now, d, curve)
	if target != t.to {
		t.from, t.to, t.at = v, target, now
		moving = true
	}
	return v, moving
}
