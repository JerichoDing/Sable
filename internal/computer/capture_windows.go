//go:build windows

package computer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

var gdi32 = syscall.NewLazyDLL("gdi32.dll")

type bitmapHeader struct {
	Size                   uint32
	Width, Height          int32
	Planes, BitCount       uint16
	Compression, SizeImage uint32
	XPels, YPels           int32
	Used, Important        uint32
}

func capturePixels(ctx context.Context, r winRect, window uintptr) (*image.RGBA, error) {
	width, height := int(r.Right-r.Left), int(r.Bottom-r.Top)
	if width <= 0 || height <= 0 || width > 16384 || height > 16384 || int64(width)*int64(height) > 64*1024*1024 {
		return nil, fmt.Errorf("capture dimensions exceed limit")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dc, _, err := user32.NewProc("GetDC").Call(0)
	if dc == 0 {
		return nil, err
	}
	defer user32.NewProc("ReleaseDC").Call(0, dc)
	memory, _, err := gdi32.NewProc("CreateCompatibleDC").Call(dc)
	if memory == 0 {
		return nil, err
	}
	defer gdi32.NewProc("DeleteDC").Call(memory)
	header := bitmapHeader{Size: 40, Width: int32(width), Height: -int32(height), Planes: 1, BitCount: 32}
	var pixels uintptr
	bitmap, _, err := gdi32.NewProc("CreateDIBSection").Call(dc, uintptr(unsafe.Pointer(&header)), 0, uintptr(unsafe.Pointer(&pixels)), 0, 0)
	if bitmap == 0 || pixels == 0 {
		return nil, err
	}
	defer gdi32.NewProc("DeleteObject").Call(bitmap)
	old, _, _ := gdi32.NewProc("SelectObject").Call(memory, bitmap)
	defer gdi32.NewProc("SelectObject").Call(memory, old)
	var ok uintptr
	if window != 0 {
		// Only the disposable helper calls this synchronous API. Capture the
		// selected window itself, never pixels from another window covering it.
		ok, _, err = user32.NewProc("PrintWindow").Call(window, memory, 2)
	} else {
		ok, _, err = gdi32.NewProc("BitBlt").Call(memory, 0, 0, uintptr(width), uintptr(height), dc, uintptr(r.Left), uintptr(r.Top), 0x00CC0020|0x40000000)
	}
	if ok == 0 {
		return nil, fmt.Errorf("native capture failed: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	source := unsafe.Slice((*byte)(unsafe.Pointer(pixels)), width*height*4)
	out := image.NewRGBA(image.Rect(0, 0, width, height))
	for i := 0; i < len(source); i += 4 {
		out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = source[i+2], source[i+1], source[i], 255
	}
	runtime.KeepAlive(header)
	return out, nil
}

type captureWriter struct {
	ctx    context.Context
	buffer bytes.Buffer
}

func (w *captureWriter) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	if w.buffer.Len()+len(p) > 32*1024*1024 {
		return 0, fmt.Errorf("desktop screenshot exceeds 32MiB")
	}
	return w.buffer.Write(p)
}
func encodeCapture(ctx context.Context, img image.Image) ([]byte, error) {
	w := &captureWriter{ctx: ctx}
	if err := png.Encode(w, img); err != nil {
		return nil, err
	}
	return w.buffer.Bytes(), nil
}

const captureHelperFlag = "--mygo-native-window-capture"

type windowCaptureRequest struct {
	Window       uint64
	PID          uint32
	ProcessStart uint64
}

// RunNativeHelper handles only a parent-owned pipe request, before the app's
// single-instance/UI initialization. A hard child timeout also bounds callers
// that launch the helper outside the normal parent lifecycle.
func RunNativeHelper() (bool, int) {
	if len(os.Args) != 2 || os.Args[1] != captureHelperFlag || os.Getenv("MYGO_NATIVE_CAPTURE_HELPER") != "1" {
		return false, 0
	}
	watchdog := time.AfterFunc(5*time.Second, func() { os.Exit(3) })
	defer watchdog.Stop()
	err := runWindowCaptureHelper()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return true, 2
	}
	return true, 0
}
func runWindowCaptureHelper() error {
	if !desktopAvailable() {
		return fmt.Errorf("secure desktop capture denied")
	}
	restore, err := withPhysicalPixels()
	if err != nil {
		return err
	}
	defer restore()
	var request windowCaptureRequest
	decoder := json.NewDecoder(io.LimitReader(os.Stdin, 4096))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&request); err != nil {
		return err
	}
	if request.Window == 0 || uint64(uintptr(request.Window)) != request.Window {
		return fmt.Errorf("invalid window handle")
	}
	window := uintptr(request.Window)
	backend := &windowsBackend{generations: map[uintptr]uint64{}}
	target, err := backend.windowTarget(window)
	if err != nil {
		return err
	}
	if target.PID != request.PID || target.ProcessStart != request.ProcessStart {
		return fmt.Errorf("window process changed")
	}
	var full winRect
	if ok, _, err := procWindowRect.Call(window, uintptr(unsafe.Pointer(&full))); ok == 0 {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	img, err := capturePixels(ctx, full, window)
	if err != nil {
		return err
	}
	visible := target.Target.Bounds
	crop := image.Rect(int(visible.X)-int(full.Left), int(visible.Y)-int(full.Top), int(visible.X+visible.Width)-int(full.Left), int(visible.Y+visible.Height)-int(full.Top))
	if crop.Empty() || !crop.In(img.Bounds()) {
		return fmt.Errorf("window frame changed while capturing")
	}
	cropped := image.NewRGBA(image.Rect(0, 0, crop.Dx(), crop.Dy()))
	draw.Draw(cropped, cropped.Bounds(), img, crop.Min, draw.Src)
	pngBytes, err := encodeCapture(ctx, cropped)
	if err != nil {
		return err
	}
	_, err = os.Stdout.Write(pngBytes)
	return err
}
func captureWindow(ctx context.Context, target winTarget) ([]byte, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	child, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(child, exe, captureHelperFlag)
	cmd.Env = append(os.Environ(), "MYGO_NATIVE_CAPTURE_HELPER=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	request, _ := json.Marshal(windowCaptureRequest{Window: uint64(target.Handle), PID: target.PID, ProcessStart: target.ProcessStart})
	cmd.Stdin = bytes.NewReader(request)
	output := &captureWriter{ctx: child}
	cmd.Stdout = output
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err = cmd.Run(); err != nil {
		if child.Err() != nil {
			return nil, fmt.Errorf("window capture canceled or unresponsive: %w", child.Err())
		}
		return nil, fmt.Errorf("window capture failed: %s", stderr.String())
	}
	return output.buffer.Bytes(), nil
}
func (b *windowsBackend) Capture(ctx context.Context, id string) (Capture, error) {
	if !desktopAvailable() {
		return Capture{}, fmt.Errorf("secure desktop capture denied")
	}
	before, target, err := b.snapshot(ctx, id)
	if err != nil {
		return Capture{}, err
	}
	var data []byte
	if target.Target.Kind == "window" {
		data, err = captureWindow(ctx, target)
	} else {
		restore, e := withPhysicalPixels()
		if e != nil {
			return Capture{}, e
		}
		bounds := target.Target.Bounds
		img, e := capturePixels(ctx, winRect{int32(bounds.X), int32(bounds.Y), int32(bounds.X + bounds.Width), int32(bounds.Y + bounds.Height)}, 0)
		restore()
		if e != nil {
			return Capture{}, e
		}
		data, err = encodeCapture(ctx, img)
	}
	if err != nil {
		return Capture{}, err
	}
	after, _, err := b.snapshot(ctx, id)
	if err != nil {
		return Capture{}, err
	}
	if err = ValidateCapture(before, after, false); err != nil {
		return Capture{}, err
	}
	size, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return Capture{}, err
	}
	if size.Width != before.Width || size.Height != before.Height {
		return Capture{}, fmt.Errorf("window capture dimensions changed")
	}
	before.PNG = data
	return before, nil
}
