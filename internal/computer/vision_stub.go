//go:build !darwin || !cgo

package computer

import "context"

// VisionSupported reports whether in-process Apple Vision OCR is available on this build.
const VisionSupported = false

type stubVisionRecognizer struct{}

func newNativeVisionRecognizer() VisionRecognizer {
	return stubVisionRecognizer{}
}

func (stubVisionRecognizer) RecognizePNG(context.Context, []byte, *NormalizedRect) (int, int, []RawOCRObservation, error) {
	return 0, 0, nil, ErrVisionUnavailable
}
