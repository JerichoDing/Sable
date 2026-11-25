//go:build darwin && cgo

package computer

/*
#cgo CFLAGS: -Wno-deprecated-declarations
#cgo LDFLAGS: -framework Cocoa -framework ApplicationServices -framework ImageIO -framework ScreenCaptureKit
#include "native_darwin.h"
*/
import "C"

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"
)

type macBackend struct {
	mu          sync.Mutex
	heldKeys    map[uint16]int
	heldButtons map[int]Point
	closed      bool
}

func NewNative() Backend {
	return &macBackend{heldKeys: map[uint16]int{}, heldButtons: map[int]Point{}}
}
func (b *macBackend) Permissions(ctx context.Context) (Permissions, error) {
	if err := ctx.Err(); err != nil {
		return Permissions{}, err
	}
	p := int(C.pilot_desktop_permissions())
	return Permissions{Supported: true, ScreenCapture: p&1 != 0, Input: p&2 != 0}, nil
}
func (b *macBackend) RequestPermission(ctx context.Context, kind string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	input := 0
	if kind == "input" {
		input = 1
	} else if kind != "screen" {
		return fmt.Errorf("unknown desktop permission")
	}
	C.pilot_desktop_request(C.int(input))
	return ctx.Err()
}

type macState struct {
	Targets []Target        `json:"targets"`
	Layout  json.RawMessage `json:"layout"`
	Focus   string          `json:"focus"`
}

func readMacState(ctx context.Context) (macState, error) {
	var state macState
	if err := ctx.Err(); err != nil {
		return state, err
	}
	raw := C.pilot_desktop_state()
	if raw == nil {
		return state, fmt.Errorf("cannot enumerate desktop targets")
	}
	defer C.free(unsafe.Pointer(raw))
	err := json.Unmarshal([]byte(C.GoString(raw)), &state)
	return state, err
}
func (b *macBackend) Targets(ctx context.Context) ([]Target, error) {
	s, err := readMacState(ctx)
	return s.Targets, err
}
func macSnapshot(ctx context.Context, id string) (Capture, error) {
	state, err := readMacState(ctx)
	if err != nil {
		return Capture{}, err
	}
	for _, target := range state.Targets {
		if target.ID == id {
			hash := sha256.Sum256(state.Layout)
			focus := state.Focus
			if target.Kind == "window" && focus != id {
				focus = ""
			}
			if target.Kind == "display" {
				for _, w := range state.Targets {
					if w.ID == focus && !contains(target.Bounds, Point{w.Bounds.X + w.Bounds.Width/2, w.Bounds.Y + w.Bounds.Height/2}) {
						focus = ""
						break
					}
				}
			}
			return Capture{Target: target, Layout: hex.EncodeToString(hash[:]), DisplayLayout: fmt.Sprint(uint64(C.pilot_desktop_display_signature())), Focus: focus}, nil
		}
	}
	return Capture{}, fmt.Errorf("selected desktop target closed or disappeared")
}
func nativeID(id string) (uint32, error) {
	parts := strings.Split(id, ":")
	if len(parts) < 2 {
		return 0, fmt.Errorf("invalid native target")
	}
	n, err := strconv.ParseUint(parts[1], 10, 32)
	return uint32(n), err
}
func (b *macBackend) Capture(ctx context.Context, id string) (Capture, error) {
	p, err := b.Permissions(ctx)
	if err != nil {
		return Capture{}, err
	}
	if !p.ScreenCapture {
		return Capture{}, fmt.Errorf("screen recording permission is required")
	}
	before, err := macSnapshot(ctx, id)
	if err != nil {
		return Capture{}, err
	}
	number, err := nativeID(id)
	if err != nil {
		return Capture{}, err
	}
	window := 0
	if before.Target.Kind == "window" {
		window = 1
	}
	token := C.pilot_desktop_cancel_new()
	if token == nil {
		return Capture{}, fmt.Errorf("cannot allocate screenshot cancellation")
	}
	canceled := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { C.pilot_desktop_cancel_set(token); close(canceled) })
	defer func() {
		if !stop() {
			<-canceled
		}
		C.free(unsafe.Pointer(token))
	}()
	var data *C.uchar
	var size C.size_t
	var width, height C.int
	if C.pilot_desktop_capture(C.int(window), C.uint32_t(number), token, &data, &size, &width, &height) == 0 {
		return Capture{}, fmt.Errorf("screen capture unavailable or protected by macOS")
	}
	defer C.free(unsafe.Pointer(data))
	after, err := macSnapshot(ctx, id)
	if err != nil {
		return Capture{}, err
	}
	if err = ValidateCapture(before, after, false); err != nil {
		return Capture{}, err
	}
	before.Width, before.Height = int(width), int(height)
	before.PNG = C.GoBytes(unsafe.Pointer(data), C.int(size))
	if err = ctx.Err(); err != nil {
		return Capture{}, err
	}
	return before, nil
}

func (b *macBackend) check(ctx context.Context, c Capture, keyboard bool, point *Point) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if b.closed {
		return fmt.Errorf("desktop backend closed")
	}
	if int(C.pilot_desktop_permissions())&3 != 3 {
		return fmt.Errorf("macOS desktop permissions were revoked")
	}
	current, err := macSnapshot(ctx, c.Target.ID)
	if err != nil {
		return err
	}
	current.Width, current.Height = c.Width, c.Height
	if err = ValidateCapture(c, current, keyboard); err != nil {
		return err
	}
	if c.Target.Kind == "window" {
		if current.Focus != c.Target.ID {
			return fmt.Errorf("bring the selected window to the foreground and capture again")
		}
		if point != nil {
			id, _ := nativeID(c.Target.ID)
			if uint32(C.pilot_desktop_window_at(C.double(point.X), C.double(point.Y))) != id {
				return fmt.Errorf("selected window is obscured at the requested point")
			}
		}
	}
	if point != nil && !contains(c.Target.Bounds, *point) {
		return fmt.Errorf("input is outside the selected target")
	}
	return nil
}
func (b *macBackend) mouse(ctx context.Context, c Capture, typ, button, count int, p Point) error {
	if err := b.checkEvent(ctx, c); err != nil {
		return err
	}
	if C.pilot_desktop_mouse(C.int(typ), C.int(button), C.int(count), C.double(p.X), C.double(p.Y)) == 0 {
		return fmt.Errorf("cannot create mouse event")
	}
	if typ == 1 || typ == 3 {
		b.heldButtons[button] = p
	} else if typ == 2 {
		delete(b.heldButtons, button)
	}
	return nil
}
func (b *macBackend) key(ctx context.Context, c Capture, code uint16, down bool, mods int) error {
	if err := b.checkEvent(ctx, c); err != nil {
		return err
	}
	value := 0
	if down {
		value = 1
	}
	if C.pilot_desktop_key(C.uint16_t(code), C.int(value), C.int(mods)) == 0 {
		return fmt.Errorf("cannot create keyboard event")
	}
	if down {
		b.heldKeys[code] = mods
	} else {
		delete(b.heldKeys, code)
	}
	return nil
}
func (b *macBackend) Input(ctx context.Context, c Capture, in Input) (err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	defer func() { err = errors.Join(err, b.releaseLocked()) }()
	if C.pilot_desktop_input_held() != 0 {
		return fmt.Errorf("release held keyboard/mouse input and observe again")
	}
	if in.Action == "focus" {
		if err = b.checkEvent(ctx, c); err != nil {
			return err
		}
		current, err := macSnapshot(ctx, c.Target.ID)
		if err != nil {
			return err
		}
		current.Width, current.Height = c.Width, c.Height
		if err = ValidateCapture(c, current, false); err != nil {
			return err
		}
		if c.Target.Kind != "window" {
			return fmt.Errorf("focus requires a window target")
		}
		id, err := nativeID(c.Target.ID)
		if err != nil {
			return err
		}
		if C.pilot_desktop_focus(C.uint32_t(id)) == 0 {
			return fmt.Errorf("cannot uniquely activate selected window; bring it forward manually")
		}
		for i := 0; i < 50; i++ {
			if uint32(C.pilot_desktop_front_window()) == id {
				return nil
			}
			if err = waitInput(ctx, 10*time.Millisecond); err != nil {
				return err
			}
		}
		return fmt.Errorf("selected window did not become foreground; capture again")
	}
	var point *Point
	if in.Action != "type" && in.Action != "key" {
		point = &in.Point
	}
	if err = b.check(ctx, c, in.Action == "type" || in.Action == "key", point); err != nil {
		return err
	}
	button := map[string]int{"left": 0, "right": 1, "middle": 2}[in.Button]
	switch in.Action {
	case "move":
		return b.mouse(ctx, c, 0, button, 1, in.Point)
	case "click":
		if err = b.mouse(ctx, c, 0, button, 1, in.Point); err != nil {
			return err
		}
		for count := 1; count <= in.ClickCount; count++ {
			if err = b.mouse(ctx, c, 1, button, count, in.Point); err != nil {
				return err
			}
			if err = b.mouse(ctx, c, 2, button, count, in.Point); err != nil {
				return err
			}
		}
	case "drag":
		if err = b.mouse(ctx, c, 1, button, 1, in.Point); err != nil {
			return err
		}
		for i := 1; i <= 20; i++ {
			p := Point{in.Point.X + (in.To.X-in.Point.X)*float64(i)/20, in.Point.Y + (in.To.Y-in.Point.Y)*float64(i)/20}
			if err = b.mouse(ctx, c, 3, button, 1, p); err != nil {
				return err
			}
			if err = waitInput(ctx, 15*time.Millisecond); err != nil {
				return err
			}
		}
		return b.mouse(ctx, c, 2, button, 1, in.To)
	case "scroll":
		if err = b.mouse(ctx, c, 0, button, 1, in.Point); err != nil {
			return err
		}
		if err = b.checkEvent(ctx, c); err != nil {
			return err
		}
		if C.pilot_desktop_scroll(C.int(in.DeltaX), C.int(in.DeltaY)) == 0 {
			return fmt.Errorf("cannot create scroll event")
		}
	case "type":
		// Unicode events leave the user's clipboard untouched. One rune at a time
		// keeps surrogate pairs together and checks cancellation between events.
		expectedFocus, _ := nativeID(c.Focus)
		for _, r := range in.Text {
			if uint32(C.pilot_desktop_front_window()) != expectedFocus {
				return fmt.Errorf("keyboard focus changed during typing; capture again")
			}
			if err = b.checkEvent(ctx, c); err != nil {
				return err
			}
			units := utf16.Encode([]rune{r})
			p := (*C.uint16_t)(unsafe.Pointer(&units[0]))
			if C.pilot_desktop_text(p, C.size_t(len(units)), 1) == 0 {
				return fmt.Errorf("cannot create text event")
			}
			b.heldKeys[0] = 0
			if C.pilot_desktop_text(p, C.size_t(len(units)), 0) == 0 {
				return fmt.Errorf("cannot release text event")
			}
			delete(b.heldKeys, 0)
		}
	case "key":
		key := in.Key
		if len(key) == 1 {
			key = strings.ToLower(key)
		}
		code, ok := macKeys[key]
		if !ok {
			return fmt.Errorf("unsupported key; use type for text")
		}
		mods := 0
		for _, modifier := range in.Modifiers {
			m := macModifiers[modifier]
			mods |= m.flag
			if err = b.key(ctx, c, m.code, true, mods); err != nil {
				return err
			}
		}
		if err = b.key(ctx, c, code, true, mods); err != nil {
			return err
		}
		return b.key(ctx, c, code, false, mods)
	default:
		return fmt.Errorf("unsupported desktop input")
	}
	return nil
}
func (b *macBackend) releaseLocked() error {
	if len(b.heldKeys) == 0 && len(b.heldButtons) == 0 {
		return nil
	}
	if int(C.pilot_desktop_permissions())&2 == 0 {
		return fmt.Errorf("input permission revoked while releasing keys; restore permission and stop again")
	}
	var err error
	for code := range b.heldKeys {
		if C.pilot_desktop_key(C.uint16_t(code), 0, 0) != 0 {
			delete(b.heldKeys, code)
		} else {
			err = fmt.Errorf("could not release keyboard input")
		}
	}
	for button, p := range b.heldButtons {
		if C.pilot_desktop_mouse(2, C.int(button), 1, C.double(p.X), C.double(p.Y)) != 0 {
			delete(b.heldButtons, button)
		} else {
			err = fmt.Errorf("could not release mouse input")
		}
	}
	return err
}
func (b *macBackend) ReleaseAll() error { b.mu.Lock(); defer b.mu.Unlock(); return b.releaseLocked() }
func (b *macBackend) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed = true
	return b.releaseLocked()
}

var macModifiers = map[string]struct {
	code uint16
	flag int
}{"control": {59, 1}, "alt": {58, 2}, "meta": {55, 4}, "shift": {56, 8}}
var macKeys = map[string]uint16{"a": 0, "s": 1, "d": 2, "f": 3, "h": 4, "g": 5, "z": 6, "x": 7, "c": 8, "v": 9, "b": 11, "q": 12, "w": 13, "e": 14, "r": 15, "y": 16, "t": 17, "1": 18, "2": 19, "3": 20, "4": 21, "6": 22, "5": 23, "=": 24, "9": 25, "7": 26, "-": 27, "8": 28, "0": 29, "]": 30, "o": 31, "u": 32, "[": 33, "i": 34, "p": 35, "Enter": 36, "l": 37, "j": 38, "'": 39, "k": 40, ";": 41, "\\": 42, ",": 43, "/": 44, "n": 45, "m": 46, ".": 47, "Tab": 48, " ": 49, "Backspace": 51, "Escape": 53, "Home": 115, "PageUp": 116, "Delete": 117, "End": 119, "PageDown": 121, "ArrowLeft": 123, "ArrowRight": 124, "ArrowDown": 125, "ArrowUp": 126, "F1": 122, "F2": 120, "F3": 99, "F4": 118, "F5": 96, "F6": 97, "F7": 98, "F8": 100, "F9": 101, "F10": 109, "F11": 103, "F12": 111}

func (b *macBackend) checkEvent(ctx context.Context, c Capture) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if b.closed {
		return fmt.Errorf("desktop backend closed")
	}
	if int(C.pilot_desktop_permissions())&3 != 3 {
		return fmt.Errorf("macOS desktop permissions were revoked")
	}
	if current := fmt.Sprint(uint64(C.pilot_desktop_display_signature())); current != c.DisplayLayout {
		return fmt.Errorf("display layout changed during input; capture again")
	}
	return nil
}

// NativeSupported advertises only implemented platform builds.
const NativeSupported = true
