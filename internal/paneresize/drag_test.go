package paneresize

import (
	"github.com/egoist/mygo/ui"
	"testing"
)

func TestMovesAndReleaseBeforeFrameAndAfterLayout(t *testing.T) {
	var d Drag
	width, saves := float32(320), 0
	set := func(w float32) { width = max(320, min(520, w)) }
	commit := func() { saves++ }
	input := func(kind ui.InputKind, origin, x float32) {
		d.Input(ui.InputEvent{Kind: kind, X: x}, ui.Rect{X: origin}, width, set, commit)
	}
	input(ui.InputPointerDown, 800, 4)
	input(ui.InputPointerMove, 800, -36)
	input(ui.InputPointerMove, 800, -76)
	input(ui.InputPointerUp, 800, -76)
	if width != 400 || saves != 1 || d.Held {
		t.Fatalf("coalesced input: %v %d %v", width, saves, d.Held)
	}
	input(ui.InputPointerDown, 720, 4)
	input(ui.InputPointerMove, 720, -36)
	input(ui.InputPointerMove, 680, -36)
	input(ui.InputPointerUp, 640, 4)
	if width != 480 || saves != 2 {
		t.Fatalf("moving layout: %v %d", width, saves)
	}
	input(ui.InputPointerMove, 640, -200)
	if width != 480 {
		t.Fatal("hover after release resized pane")
	}
}
