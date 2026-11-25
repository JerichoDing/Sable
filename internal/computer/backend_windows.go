//go:build windows

package computer

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

var user32 = syscall.NewLazyDLL("user32.dll")
var kernel32 = syscall.NewLazyDLL("kernel32.dll")
var dwmapi = syscall.NewLazyDLL("dwmapi.dll")
var shcore = syscall.NewLazyDLL("shcore.dll")
var procEnumWindows = user32.NewProc("EnumWindows")
var procEnumMonitors = user32.NewProc("EnumDisplayMonitors")
var procMonitorInfo = user32.NewProc("GetMonitorInfoW")
var procWindowRect = user32.NewProc("GetWindowRect")
var procWindowPID = user32.NewProc("GetWindowThreadProcessId")
var procDwmAttribute = dwmapi.NewProc("DwmGetWindowAttribute")
var procDPI = user32.NewProc("SetThreadDpiAwarenessContext")
var procForeground = user32.NewProc("GetForegroundWindow")
var procSendInput = user32.NewProc("SendInput")
var procMetrics = user32.NewProc("GetSystemMetrics")
var procSetHook = user32.NewProc("SetWinEventHook")
var procUnhook = user32.NewProc("UnhookWinEvent")
var procGetMessage = user32.NewProc("GetMessageW")
var procPeekMessage = user32.NewProc("PeekMessageW")
var procPostThread = user32.NewProc("PostThreadMessageW")

type winRect struct{ Left, Top, Right, Bottom int32 }

func (r winRect) bounds() Bounds {
	return Bounds{float64(r.Left), float64(r.Top), float64(r.Right - r.Left), float64(r.Bottom - r.Top)}
}

type winMonitorInfo struct {
	Size          uint32
	Monitor, Work winRect
	Flags         uint32
	Device        [32]uint16
}
type winTarget struct {
	Target       Target
	Handle       uintptr
	PID          uint32
	ProcessStart uint64
	DPIX, DPIY   uint32
}
type winState struct {
	Targets                      []winTarget
	Layout, DisplayLayout, Focus string
}
type windowsBackend struct {
	mu          sync.Mutex
	identityMu  sync.Mutex
	generations map[uintptr]uint64
	hookThread  uint32
	hookDone    chan struct{}
	hookErr     error
	heldKeys    map[uint16]bool
	heldUnicode map[uint16]bool
	heldButtons map[string]Point
	closed      bool
}

func NewNative() Backend {
	b := &windowsBackend{generations: map[uintptr]uint64{}, hookDone: make(chan struct{}), heldKeys: map[uint16]bool{}, heldUnicode: map[uint16]bool{}, heldButtons: map[string]Point{}}
	ready := make(chan struct{})
	go b.watchWindows(ready)
	<-ready
	return b
}
func (b *windowsBackend) watchWindows(ready chan struct{}) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(b.hookDone)
	// A generously sized MSG buffer also works on both 32- and 64-bit Windows.
	var message [64]byte
	procPeekMessage.Call(uintptr(unsafe.Pointer(&message[0])), 0, 0, 0, 0)
	thread, _, _ := kernel32.NewProc("GetCurrentThreadId").Call()
	b.hookThread = uint32(thread)
	callback := syscall.NewCallback(func(hook uintptr, event uint32, window uintptr, object, child int32, thread, when uint32) uintptr {
		if event == 0x8001 && object == 0 && child == 0 && window != 0 {
			b.identityMu.Lock()
			b.generations[window]++
			b.identityMu.Unlock()
		}
		return 0
	})
	hook, _, err := procSetHook.Call(0x8001, 0x8001, 0, callback, 0, 0, 0)
	if hook == 0 {
		b.hookErr = fmt.Errorf("window lifecycle observation unavailable: %w", err)
		close(ready)
		return
	}
	close(ready)
	defer procUnhook.Call(hook)
	for {
		r, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&message[0])), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
	}
}
func withPhysicalPixels() (func(), error) {
	runtime.LockOSThread()
	if err := procDPI.Find(); err != nil {
		runtime.UnlockOSThread()
		return nil, fmt.Errorf("per-monitor DPI support requires Windows 10 or later")
	}
	old, _, err := procDPI.Call(^uintptr(3)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2
	if old == 0 {
		runtime.UnlockOSThread()
		return nil, fmt.Errorf("cannot establish physical desktop coordinates: %w", err)
	}
	return func() { procDPI.Call(old); runtime.UnlockOSThread() }, nil
}
func desktopAvailable() bool {
	desktop, _, _ := user32.NewProc("OpenInputDesktop").Call(0, 0, 1)
	if desktop == 0 {
		return false
	}
	defer user32.NewProc("CloseDesktop").Call(desktop)
	var name [256]uint16
	var needed uint32
	ok, _, _ := user32.NewProc("GetUserObjectInformationW").Call(desktop, 2, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)*2), uintptr(unsafe.Pointer(&needed)))
	return ok != 0 && strings.EqualFold(syscall.UTF16ToString(name[:]), "Default")
}
func (b *windowsBackend) Permissions(ctx context.Context) (Permissions, error) {
	if err := ctx.Err(); err != nil {
		return Permissions{}, err
	}
	if b.hookErr != nil {
		return Permissions{Reason: b.hookErr.Error()}, nil
	}
	if err := procDPI.Find(); err != nil {
		return Permissions{Reason: "Windows 10 or later is required"}, nil
	}
	available := desktopAvailable()
	p := Permissions{Supported: true, ScreenCapture: available, Input: available}
	if !available {
		p.Reason = "The secure or locked desktop cannot be controlled"
	}
	return p, nil
}
func (b *windowsBackend) RequestPermission(context.Context, string) error {
	return fmt.Errorf("Windows uses the current interactive desktop; elevated apps and the UAC secure desktop are not bypassed")
}

// Enumeration callbacks are allocated once: syscall.NewCallback slots cannot
// be freed, so allocating a new callback for every screenshot would leak them.
type winEnumeration struct {
	backend *windowsBackend
	targets []winTarget
	err     error
}

var enumerationMu sync.Mutex
var enumerations = map[uintptr]*winEnumeration{}
var enumerationSequence atomic.Uint64

func enumeration(id uintptr) *winEnumeration {
	enumerationMu.Lock()
	defer enumerationMu.Unlock()
	return enumerations[id]
}

var monitorCallback = syscall.NewCallback(func(monitor, dc, rectangle, id uintptr) uintptr {
	e := enumeration(id)
	if e == nil {
		return 0
	}
	info := winMonitorInfo{}
	info.Size = uint32(unsafe.Sizeof(info))
	ok, _, _ := procMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		e.err = fmt.Errorf("cannot read monitor geometry")
		return 0
	}
	var x, y uint32
	if r, _, _ := shcore.NewProc("GetDpiForMonitor").Call(monitor, 0, uintptr(unsafe.Pointer(&x)), uintptr(unsafe.Pointer(&y))); r != 0 {
		e.err = fmt.Errorf("cannot read monitor DPI")
		return 0
	}
	name := syscall.UTF16ToString(info.Device[:])
	e.targets = append(e.targets, winTarget{Target: Target{ID: "display:" + name, Kind: "display", Name: name, Bounds: info.Monitor.bounds()}, Handle: monitor, DPIX: x, DPIY: y})
	return 1
})
var windowCallback = syscall.NewCallback(func(window, id uintptr) uintptr {
	e := enumeration(id)
	if e == nil {
		return 0
	}
	if visible, _, _ := user32.NewProc("IsWindowVisible").Call(window); visible == 0 {
		return 1
	}
	if iconic, _, _ := user32.NewProc("IsIconic").Call(window); iconic != 0 {
		return 1
	}
	var cloaked uint32
	procDwmAttribute.Call(window, 14, uintptr(unsafe.Pointer(&cloaked)), 4)
	if cloaked != 0 {
		return 1
	}
	t, err := e.backend.windowTarget(window)
	if err == nil && t.Target.Bounds.Width > 0 && t.Target.Bounds.Height > 0 {
		e.targets = append(e.targets, t)
	}
	return 1
})

func processIdentity(pid uint32) (uint64, string, error) {
	process, _, err := kernel32.NewProc("OpenProcess").Call(0x1000, 0, uintptr(pid))
	if process == 0 {
		return 0, "", err
	}
	defer syscall.CloseHandle(syscall.Handle(process))
	var created, exited, kernel, user syscall.Filetime
	ok, _, err := kernel32.NewProc("GetProcessTimes").Call(process, uintptr(unsafe.Pointer(&created)), uintptr(unsafe.Pointer(&exited)), uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user)))
	if ok == 0 {
		return 0, "", err
	}
	var path [1024]uint16
	size := uint32(len(path))
	kernel32.NewProc("QueryFullProcessImageNameW").Call(process, 0, uintptr(unsafe.Pointer(&path[0])), uintptr(unsafe.Pointer(&size)))
	return uint64(created.HighDateTime)<<32 | uint64(created.LowDateTime), filepath.Base(syscall.UTF16ToString(path[:])), nil
}
func (b *windowsBackend) windowTarget(window uintptr) (winTarget, error) {
	var t winTarget
	var pid uint32
	procWindowPID.Call(window, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return t, fmt.Errorf("window closed")
	}
	start, app, err := processIdentity(pid)
	if err != nil {
		return t, err
	}
	var rect winRect
	if ok, _, err := procWindowRect.Call(window, uintptr(unsafe.Pointer(&rect))); ok == 0 {
		return t, err
	}
	procDwmAttribute.Call(window, 9, uintptr(unsafe.Pointer(&rect)), unsafe.Sizeof(rect))
	var title [512]uint16
	user32.NewProc("GetWindowTextW").Call(window, uintptr(unsafe.Pointer(&title[0])), uintptr(len(title)))
	name := syscall.UTF16ToString(title[:])
	if name == "" {
		name = app
	}
	b.identityMu.Lock()
	generation := b.generations[window]
	b.identityMu.Unlock()
	id := fmt.Sprintf("window:%x:%d:%x:%d", window, pid, start, generation)
	return winTarget{Target: Target{ID: id, Kind: "window", Name: name, App: app, Bounds: rect.bounds()}, Handle: window, PID: pid, ProcessStart: start}, nil
}
func (b *windowsBackend) state(ctx context.Context) (winState, error) {
	var state winState
	if err := ctx.Err(); err != nil {
		return state, err
	}
	restore, err := withPhysicalPixels()
	if err != nil {
		return state, err
	}
	defer restore()
	e := &winEnumeration{backend: b}
	id := uintptr(enumerationSequence.Add(1))
	enumerationMu.Lock()
	enumerations[id] = e
	enumerationMu.Unlock()
	defer func() { enumerationMu.Lock(); delete(enumerations, id); enumerationMu.Unlock() }()
	if ok, _, err := procEnumMonitors.Call(0, 0, monitorCallback, id); ok == 0 && e.err == nil {
		return state, err
	}
	if e.err != nil {
		return state, e.err
	}
	type geometry struct {
		ID     string
		Bounds Bounds
		X, Y   uint32
	}
	displays := []geometry{}
	for _, t := range e.targets {
		displays = append(displays, geometry{t.Target.ID, t.Target.Bounds, t.DPIX, t.DPIY})
	}
	state.DisplayLayout = hashGeometry(displays)
	if ok, _, err := procEnumWindows.Call(windowCallback, id); ok == 0 {
		return state, err
	}
	state.Targets = e.targets
	all := append([]geometry{}, displays...)
	foreground, _, _ := procForeground.Call()
	for _, t := range e.targets {
		if t.Target.Kind == "window" {
			all = append(all, geometry{ID: t.Target.ID, Bounds: t.Target.Bounds})
			if t.Handle == foreground {
				state.Focus = t.Target.ID
			}
		}
	}
	state.Layout = hashGeometry(all)
	return state, ctx.Err()
}
func hashGeometry(v any) string {
	data, _ := json.Marshal(v)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
func (b *windowsBackend) Targets(ctx context.Context) ([]Target, error) {
	s, err := b.state(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]Target, 0, len(s.Targets))
	for _, t := range s.Targets {
		result = append(result, t.Target)
	}
	return result, nil
}
func (b *windowsBackend) snapshot(ctx context.Context, id string) (Capture, winTarget, error) {
	state, err := b.state(ctx)
	if err != nil {
		return Capture{}, winTarget{}, err
	}
	for _, target := range state.Targets {
		if target.Target.ID == id {
			focus := state.Focus
			if target.Target.Kind == "window" && focus != id {
				focus = ""
			}
			if target.Target.Kind == "display" {
				for _, w := range state.Targets {
					if w.Target.ID == focus && !contains(target.Target.Bounds, Point{w.Target.Bounds.X + w.Target.Bounds.Width/2, w.Target.Bounds.Y + w.Target.Bounds.Height/2}) {
						focus = ""
						break
					}
				}
			}
			return Capture{Target: target.Target, Layout: state.Layout, DisplayLayout: state.DisplayLayout, Focus: focus, Width: int(target.Target.Bounds.Width), Height: int(target.Target.Bounds.Height)}, target, nil
		}
	}
	return Capture{}, winTarget{}, fmt.Errorf("selected desktop target closed or disappeared")
}
func windowAt(p Point) uintptr {
	x, y := uint32(int32(math.Floor(p.X))), uint32(int32(math.Floor(p.Y)))
	var window uintptr
	if unsafe.Sizeof(uintptr(0)) == 8 {
		window, _, _ = user32.NewProc("WindowFromPoint").Call(uintptr(uint64(x) | uint64(y)<<32))
	} else {
		window, _, _ = user32.NewProc("WindowFromPoint").Call(uintptr(x), uintptr(y))
	}
	root, _, _ := user32.NewProc("GetAncestor").Call(window, 2)
	return root
}
func (b *windowsBackend) checkEvent(ctx context.Context, c Capture) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if b.closed {
		return fmt.Errorf("desktop backend closed")
	}
	if !desktopAvailable() {
		return fmt.Errorf("input cannot cross the secure desktop")
	}
	// DPI or monitor changes invalidate the remaining gesture as well.
	state, err := b.state(ctx)
	if err != nil {
		return err
	}
	if state.DisplayLayout != c.DisplayLayout {
		return fmt.Errorf("monitor layout changed during input; capture again")
	}
	return nil
}
func sendInputBytes(kind uint32, fill func([]byte)) error {
	size, offset := 28, 4
	if unsafe.Sizeof(uintptr(0)) == 8 {
		size, offset = 40, 8
	}
	data := make([]byte, size)
	binary.LittleEndian.PutUint32(data, kind)
	fill(data[offset:])
	sent, _, err := procSendInput.Call(1, uintptr(unsafe.Pointer(&data[0])), uintptr(size))
	runtime.KeepAlive(data)
	if sent != 1 {
		return fmt.Errorf("Windows rejected input (integrity/desktop restrictions may apply): %w", err)
	}
	return nil
}
func metric(index int32) int32 { r, _, _ := procMetrics.Call(uintptr(index)); return int32(r) }
func winMouse(flags uint32, p Point, data int32) error {
	vx, vy, width, height := metric(76), metric(77), metric(78), metric(79)
	if width <= 1 || height <= 1 {
		return fmt.Errorf("virtual desktop unavailable")
	}
	x := int32(math.Round((math.Floor(p.X) - float64(vx)) * 65535 / float64(width-1)))
	y := int32(math.Round((math.Floor(p.Y) - float64(vy)) * 65535 / float64(height-1)))
	if x < 0 || x > 65535 || y < 0 || y > 65535 {
		return fmt.Errorf("mouse coordinates outside virtual desktop")
	}
	return sendInputBytes(0, func(v []byte) {
		binary.LittleEndian.PutUint32(v, uint32(x))
		binary.LittleEndian.PutUint32(v[4:], uint32(y))
		binary.LittleEndian.PutUint32(v[8:], uint32(data))
		binary.LittleEndian.PutUint32(v[12:], flags|0x8000|0x4000|1)
	})
}
func winKey(code, scan uint16, flags uint32) error {
	return sendInputBytes(1, func(v []byte) {
		binary.LittleEndian.PutUint16(v, code)
		binary.LittleEndian.PutUint16(v[2:], scan)
		binary.LittleEndian.PutUint32(v[4:], flags)
	})
}
func (b *windowsBackend) mouse(ctx context.Context, c Capture, typ string, button string, p Point) error {
	if err := b.checkEvent(ctx, c); err != nil {
		return err
	}
	var flags uint32
	if typ == "down" {
		flags = map[string]uint32{"left": 2, "right": 8, "middle": 32}[button]
	}
	if typ == "up" {
		flags = map[string]uint32{"left": 4, "right": 16, "middle": 64}[button]
	}
	if err := sendInputBytes(0, func(v []byte) { binary.LittleEndian.PutUint32(v[12:], flags) }); err != nil {
		return err
	}
	if typ == "down" || typ == "drag" {
		b.heldButtons[button] = p
	} else if typ == "up" {
		delete(b.heldButtons, button)
	}
	return nil
}
func (b *windowsBackend) key(ctx context.Context, c Capture, code uint16, up bool) error {
	if err := b.checkEvent(ctx, c); err != nil {
		return err
	}
	flags := uint32(0)
	if up {
		flags = 2
	}
	if code >= 0x21 && code <= 0x2e || code == 0x5b || code == 0x5c {
		flags |= 1
	}
	if err := winKey(code, 0, flags); err != nil {
		return err
	}
	if up {
		delete(b.heldKeys, code)
	} else {
		b.heldKeys[code] = true
	}
	return nil
}
func (b *windowsBackend) Input(ctx context.Context, c Capture, in Input) (err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	defer func() { err = errors.Join(err, b.releaseLocked()) }()
	for key := uintptr(1); key < 255; key++ {
		state, _, _ := user32.NewProc("GetAsyncKeyState").Call(key)
		if state&0x8000 != 0 {
			return fmt.Errorf("release held keyboard/mouse input and observe again")
		}
	}
	restore, err := withPhysicalPixels()
	if err != nil {
		return err
	}
	defer restore()
	if err = b.checkEvent(ctx, c); err != nil {
		return err
	}
	current, target, err := b.snapshot(ctx, c.Target.ID)
	if err != nil {
		return err
	}
	if err = ValidateCapture(c, current, in.Action == "type" || in.Action == "key"); err != nil {
		return err
	}
	if in.Action == "focus" {
		if c.Target.Kind != "window" {
			return fmt.Errorf("focus requires a window target")
		}
		ok, _, e := user32.NewProc("SetForegroundWindow").Call(target.Handle)
		if ok == 0 {
			return fmt.Errorf("Windows could not activate the selected window: %w", e)
		}
		return nil
	}
	if c.Target.Kind == "window" {
		if current.Focus != c.Target.ID {
			return fmt.Errorf("focus the selected window and capture again")
		}
		if in.Action != "type" && in.Action != "key" && windowAt(in.Point) != target.Handle {
			return fmt.Errorf("selected window is obscured at the requested point")
		}
	}
	switch in.Action {
	case "move":
		return b.mouse(ctx, c, "move", in.Button, in.Point)
	case "click":
		for i := 0; i < in.ClickCount; i++ {
			if err = b.mouse(ctx, c, "down", in.Button, in.Point); err != nil {
				return err
			}
			if err = b.mouse(ctx, c, "up", in.Button, in.Point); err != nil {
				return err
			}
		}
	case "drag":
		if err = b.mouse(ctx, c, "down", in.Button, in.Point); err != nil {
			return err
		}
		for i := 1; i <= 20; i++ {
			p := Point{in.Point.X + (in.To.X-in.Point.X)*float64(i)/20, in.Point.Y + (in.To.Y-in.Point.Y)*float64(i)/20}
			if err = b.mouse(ctx, c, "drag", in.Button, p); err != nil {
				return err
			}
			if err = waitInput(ctx, 15*time.Millisecond); err != nil {
				return err
			}
		}
		return b.mouse(ctx, c, "up", in.Button, in.To)
	case "scroll":
		if err = b.mouse(ctx, c, "move", in.Button, in.Point); err != nil {
			return err
		}
		if in.DeltaY != 0 {
			if err = b.checkEvent(ctx, c); err != nil {
				return err
			}
			if err = winMouse(0x0800, in.Point, -int32(in.DeltaY)); err != nil {
				return err
			}
		}
		if in.DeltaX != 0 {
			if err = b.checkEvent(ctx, c); err != nil {
				return err
			}
			return winMouse(0x1000, in.Point, int32(in.DeltaX))
		}
	case "key":
		code, ok := windowsKey(in.Key)
		if !ok {
			return fmt.Errorf("unsupported key; use type for text")
		}
		for _, modifier := range in.Modifiers {
			if err = b.key(ctx, c, windowsModifiers[modifier], false); err != nil {
				return err
			}
		}
		if err = b.key(ctx, c, code, false); err != nil {
			return err
		}
		return b.key(ctx, c, code, true)
	case "type":
		for _, r := range in.Text {
			if err = b.checkEvent(ctx, c); err != nil {
				return err
			}
			state, e := b.state(ctx)
			if e != nil {
				return e
			}
			if state.Focus != c.Focus {
				return fmt.Errorf("focus changed during typing; capture again")
			}
			for _, unit := range utf16.Encode([]rune{r}) {
				if err = b.checkEvent(ctx, c); err != nil {
					return err
				}
				if err = winKey(0, unit, 4); err != nil {
					return err
				}
				b.heldUnicode[unit] = true
				if err = winKey(0, unit, 4|2); err != nil {
					return err
				}
				delete(b.heldUnicode, unit)
			}
		}
	default:
		return fmt.Errorf("unsupported desktop input")
	}
	return nil
}
func (b *windowsBackend) releaseLocked() error {
	var failures []error
	for key := range b.heldKeys {
		flags := uint32(2)
		if key >= 0x21 && key <= 0x2e || key == 0x5b || key == 0x5c {
			flags |= 1
		}
		if err := winKey(key, 0, flags); err != nil {
			failures = append(failures, err)
		} else {
			delete(b.heldKeys, key)
		}
	}
	for unit := range b.heldUnicode {
		if err := winKey(0, unit, 4|2); err != nil {
			failures = append(failures, err)
		} else {
			delete(b.heldUnicode, unit)
		}
	}
	for button := range b.heldButtons {
		flags := map[string]uint32{"left": 4, "right": 16, "middle": 64}[button]
		if err := sendInputBytes(0, func(v []byte) { binary.LittleEndian.PutUint32(v[12:], flags) }); err != nil {
			failures = append(failures, err)
		} else {
			delete(b.heldButtons, button)
		}
	}
	return errors.Join(failures...)
}
func (b *windowsBackend) ReleaseAll() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	restore, err := withPhysicalPixels()
	if err != nil {
		return err
	}
	defer restore()
	return b.releaseLocked()
}
func (b *windowsBackend) Close() error {
	b.mu.Lock()
	b.closed = true
	b.mu.Unlock()
	err := b.ReleaseAll()
	select {
	case <-b.hookDone:
	default:
		procPostThread.Call(uintptr(b.hookThread), 0x0012, 0, 0)
		<-b.hookDone
	}
	return err
}

var windowsModifiers = map[string]uint16{"control": 0x11, "alt": 0x12, "meta": 0x5b, "shift": 0x10}

func windowsKey(key string) (uint16, bool) {
	keys := map[string]uint16{"Enter": 13, "Tab": 9, "Escape": 27, "Backspace": 8, "Delete": 46, "Home": 36, "End": 35, "PageUp": 33, "PageDown": 34, "ArrowLeft": 37, "ArrowUp": 38, "ArrowRight": 39, "ArrowDown": 40, " ": 32}
	if code, ok := keys[key]; ok {
		return code, true
	}
	if len(key) == 1 {
		c := strings.ToUpper(key)[0]
		if c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			return uint16(c), true
		}
	}
	for i := 1; i <= 12; i++ {
		if key == fmt.Sprintf("F%d", i) {
			return uint16(0x6f + i), true
		}
	}
	return 0, false
}

// NativeSupported advertises only implemented platform builds.
const NativeSupported = true
