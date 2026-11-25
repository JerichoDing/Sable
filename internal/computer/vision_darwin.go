//go:build darwin && cgo

package computer

/*
#cgo CFLAGS: -Wno-deprecated-declarations
#cgo LDFLAGS: -framework Vision -framework ImageIO -framework CoreGraphics -framework Foundation
#include <stdlib.h>
#include "vision_darwin.h"
*/
import "C"

import (
	"context"
	"encoding/json"
	"fmt"
	"unsafe"
)

// VisionSupported reports whether in-process Apple Vision OCR is available on this build.
const VisionSupported = true

type darwinVisionRecognizer struct{}

func newNativeVisionRecognizer() VisionRecognizer {
	return darwinVisionRecognizer{}
}

func (darwinVisionRecognizer) RecognizePNG(ctx context.Context, pngBytes []byte, region *NormalizedRect) (int, int, []RawOCRObservation, error) {
	if err := ctx.Err(); err != nil {
		return 0, 0, nil, err
	}
	if len(pngBytes) == 0 {
		return 0, 0, nil, fmt.Errorf("empty PNG input")
	}

	var hasRegion C.int
	var roiX, roiY, roiW, roiH C.double
	if region != nil {
		roi := TopLeftToVisionROI(*region)
		hasRegion = 1
		roiX = C.double(roi.X)
		roiY = C.double(roi.Y)
		roiW = C.double(roi.Width)
		roiH = C.double(roi.Height)
	}

	type ocrResult struct {
		width  int
		height int
		obs    []RawOCRObservation
		err    error
	}
	ch := make(chan ocrResult, 1)
	// Run CGo Vision work in a goroutine so ctx timeout/cancellation unblocks promptly.
	// Keep a private copy of pngBytes so the C pointer stays valid even if ctx cancels early.
	bufCopy := append([]byte(nil), pngBytes...)
	go func() {
		var outJSON *C.char
		var outErr *C.char
		var outW, outH C.int

		ok := C.sable_vision_recognize_png(
			(*C.uchar)(unsafe.Pointer(&bufCopy[0])),
			C.size_t(len(bufCopy)),
			hasRegion,
			roiX, roiY, roiW, roiH,
			&outJSON,
			&outW,
			&outH,
			&outErr,
		)
		if outErr != nil {
			defer C.free(unsafe.Pointer(outErr))
		}
		if outJSON != nil {
			defer C.free(unsafe.Pointer(outJSON))
		}
		if ok == 0 {
			msg := "apple vision OCR failed"
			if outErr != nil {
				msg = C.GoString(outErr)
			}
			ch <- ocrResult{err: fmt.Errorf("%w: %s", ErrVisionUnavailable, msg)}
			return
		}
		var obs []RawOCRObservation
		if outJSON != nil {
			if err := json.Unmarshal([]byte(C.GoString(outJSON)), &obs); err != nil {
				ch <- ocrResult{err: fmt.Errorf("decode vision OCR JSON: %w", err)}
				return
			}
		}
		ch <- ocrResult{width: int(outW), height: int(outH), obs: obs}
	}()

	select {
	case <-ctx.Done():
		return 0, 0, nil, ctx.Err()
	case res := <-ch:
		return res.width, res.height, res.obs, res.err
	}
}
