// Package computer executes host-authorized desktop operations. Agent planning
// remains in the sidecar; grants and native execution belong to the Go host.
package computer

import (
	"context"
	"fmt"
	"math"
	"mygo-pilot/internal/protocol"
)

type Target = protocol.ComputerTarget
type Permissions = protocol.ComputerPermissions
type Bounds = protocol.ComputerBounds

type Capture struct {
	Target Target
	// Layout and Focus are native identities, never supplied by the model.
	Layout, DisplayLayout, Focus string
	Width, Height                int
	PNG                          []byte
}
type Point struct{ X, Y float64 }
type Input struct {
	Action         string
	Point, To      Point
	Button         string
	ClickCount     int
	Text, Key      string
	Modifiers      []string
	DeltaX, DeltaY float64
}

// Backend must revalidate Capture before input and check ctx under its input
// mutex before every native event. Input releases held buttons/keys on all
// paths. ReleaseAll releases only events injected by this backend, not user
// keys. Capture checks the target/layout again after collecting the pixels.
type Backend interface {
	Permissions(context.Context) (Permissions, error)
	RequestPermission(context.Context, string) error
	Targets(context.Context) ([]Target, error)
	Capture(context.Context, string) (Capture, error)
	Input(context.Context, Capture, Input) error
	ReleaseAll() error
	Close() error
}

func ValidateCapture(previous, current Capture, keyboard bool) error {
	if previous.Target.ID != current.Target.ID || previous.Target.Kind != current.Target.Kind || previous.Target.Bounds != current.Target.Bounds || previous.Layout != current.Layout || previous.DisplayLayout != current.DisplayLayout || previous.Width != current.Width || previous.Height != current.Height {
		return fmt.Errorf("desktop target or display layout changed; capture again")
	}
	if keyboard && (current.Focus == "" || current.Focus != previous.Focus) {
		return fmt.Errorf("keyboard focus changed; capture again")
	}
	return nil
}
func imagePoint(c Capture, x, y float64) (Point, error) {
	b := c.Target.Bounds
	if !finite(x) || !finite(y) || c.Width <= 0 || c.Height <= 0 || !finite(b.X) || !finite(b.Y) || !finite(b.Width) || !finite(b.Height) || b.Width <= 0 || b.Height <= 0 || x < 0 || y < 0 || x >= float64(c.Width) || y >= float64(c.Height) {
		return Point{}, fmt.Errorf("coordinates must be inside the referenced screenshot")
	}
	return Point{b.X + x*b.Width/float64(c.Width), b.Y + y*b.Height/float64(c.Height)}, nil
}
func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func contains(r Bounds, p Point) bool {
	return p.X >= r.X && p.Y >= r.Y && p.X < r.X+r.Width && p.Y < r.Y+r.Height
}
