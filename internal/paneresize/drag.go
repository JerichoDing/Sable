// Package paneresize handles a right pane's left edge at input-event time.
package paneresize

import "github.com/egoist/mygo/ui"

// Drag retains the press in window coordinates, so moving the divider's own
// layout or receiving move/up before the next frame cannot lose the movement.
type Drag struct {
	Handle   ui.Handle
	Held     bool
	x, width float32
}

func (d *Drag) Input(ev ui.InputEvent, bounds ui.Rect, width float32, set func(float32), commit func()) bool {
	if ev.Button != 0 {
		return false
	}
	switch ev.Kind {
	case ui.InputPointerDown:
		d.Held, d.x, d.width = true, bounds.X+ev.X, width
		return true
	case ui.InputPointerMove:
		if !d.Held {
			return false
		}
		set(d.width + d.x - bounds.X - ev.X)
		return true
	case ui.InputPointerUp:
		if !d.Held {
			return false
		}
		d.Held = false
		if commit != nil {
			commit()
		}
		return true
	}
	return false
}
