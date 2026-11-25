//go:build darwin && cgo

package computer

/*
#cgo CFLAGS: -Wno-deprecated-declarations
#cgo LDFLAGS: -framework Cocoa -framework CoreGraphics -framework CoreMedia -framework CoreVideo -framework ScreenCaptureKit
#include <stdlib.h>
#include "preview_darwin.h"
*/
import "C"

import (
	"context"
	"fmt"
	"image"
	"sync"
	"sync/atomic"
	"unsafe"
)

// SCStreamSupported reports whether macOS ScreenCaptureKit streaming is compiled in.
const SCStreamSupported = true

type scStreamCallbacks struct {
	onFrame func(*image.RGBA)
	onErr   func(error)
}

var (
	scStreamsMu   sync.RWMutex
	scStreams     = map[uint64]scStreamCallbacks{}
	scNextHandle  atomic.Uint64
)

//export sablePreviewOnFrame
func sablePreviewOnFrame(handleID C.uint64_t, rgbaPtr unsafe.Pointer, width C.int, height C.int) {
	if rgbaPtr == nil || width <= 0 || height <= 0 {
		return
	}
	scStreamsMu.RLock()
	cb, ok := scStreams[uint64(handleID)]
	scStreamsMu.RUnlock()
	if !ok || cb.onFrame == nil {
		return
	}
	w, h := int(width), int(height)
	size := w * h * 4
	pix := make([]byte, size)
	copy(pix, unsafe.Slice((*byte)(rgbaPtr), size))
	img := &image.RGBA{
		Pix:    pix,
		Stride: w * 4,
		Rect:   image.Rect(0, 0, w, h),
	}
	cb.onFrame(img)
}

//export sablePreviewOnError
func sablePreviewOnError(handleID C.uint64_t, errMsg *C.char) {
	scStreamsMu.RLock()
	cb, ok := scStreams[uint64(handleID)]
	scStreamsMu.RUnlock()
	if !ok || cb.onErr == nil {
		return
	}
	msg := "ScreenCaptureKit stream stopped"
	if errMsg != nil {
		msg = C.GoString(errMsg)
	}
	cb.onErr(fmt.Errorf("%s", msg))
}

type darwinSCStream struct {
	mu       sync.Mutex
	handleID uint64
	ptr      unsafe.Pointer
	closed   bool
}

func (s *darwinSCStream) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	ptr := s.ptr
	s.ptr = nil
	id := s.handleID
	s.mu.Unlock()

	scStreamsMu.Lock()
	delete(scStreams, id)
	scStreamsMu.Unlock()

	if ptr != nil {
		C.sable_preview_stream_stop(ptr)
	}
	return nil
}

type darwinStreamStarter struct{}

func newNativeStreamStarter() StreamStarter {
	return darwinStreamStarter{}
}

func (darwinStreamStarter) StartWindowStream(
	ctx context.Context,
	windowID uint64,
	maxDimension int,
	fps int,
	onFrame func(*image.RGBA),
	onErr func(error),
) (PreviewStream, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if windowID == 0 {
		return nil, fmt.Errorf("windowId must be positive")
	}
	id := scNextHandle.Add(1)
	scStreamsMu.Lock()
	scStreams[id] = scStreamCallbacks{onFrame: onFrame, onErr: onErr}
	scStreamsMu.Unlock()

	var outErr *C.char
	ptr := C.sable_preview_stream_start(
		C.uint64_t(id),
		C.uint32_t(windowID),
		C.int(maxDimension),
		C.int(fps),
		&outErr,
	)
	if outErr != nil {
		defer C.free(unsafe.Pointer(outErr))
	}
	if ptr == nil {
		scStreamsMu.Lock()
		delete(scStreams, id)
		scStreamsMu.Unlock()
		msg := "ScreenCaptureKit stream unavailable"
		if outErr != nil {
			msg = C.GoString(outErr)
		}
		return nil, fmt.Errorf("%s", msg)
	}
	return &darwinSCStream{handleID: id, ptr: ptr}, nil
}

func probeSablePermissions(ctx context.Context) SablePermissions {
	bundleID, bundlePath := currentAppBundleInfo()
	if ctx != nil && ctx.Err() != nil {
		return SablePermissions{
			Supported:       true,
			ScreenRecording: PermUnknown,
			BundleID:        bundleID,
			BundlePath:      bundlePath,
		}
	}
	sr := PermDenied
	if C.sable_screen_recording_preflight() != 0 {
		sr = PermGranted
	}
	return SablePermissions{
		Supported:       true,
		ScreenRecording: sr,
		BundleID:        bundleID,
		BundlePath:      bundlePath,
	}
}

// RequestSableScreenRecordingPermission triggers macOS's Screen Recording TCC prompt for Sable.
// Sable NEVER requests Accessibility permission (CuaDriver.app owns input/AX).
func RequestSableScreenRecordingPermission(ctx context.Context) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	C.sable_screen_recording_request()
	return nil
}

func currentAppBundleInfo() (bundleID string, bundlePath string) {
	var cID, cPath *C.char
	C.sable_bundle_info(&cID, &cPath)
	if cID != nil {
		bundleID = C.GoString(cID)
		C.free(unsafe.Pointer(cID))
	}
	if cPath != nil {
		bundlePath = C.GoString(cPath)
		C.free(unsafe.Pointer(cPath))
	}
	return bundleID, bundlePath
}

func nativeWindowAlive(windowID uint64) bool {
	if windowID == 0 {
		return false
	}
	return C.sable_window_alive(C.uint32_t(windowID)) != 0
}
