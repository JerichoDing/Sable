package computer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

func makeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type fakeDriverCaller struct {
	self SelfIdentity
	fn   func(ctx context.Context, tool string, args map[string]any) (CuaCallResult, error)
}

func (f *fakeDriverCaller) Call(ctx context.Context, tool string, args map[string]any) (CuaCallResult, error) {
	return f.fn(ctx, tool, args)
}

func (f *fakeDriverCaller) Self() SelfIdentity {
	return f.self
}

type fakeRecognizer struct {
	fn func(ctx context.Context, pngBytes []byte, region *NormalizedRect) (int, int, []RawOCRObservation, error)
}

func (f *fakeRecognizer) RecognizePNG(ctx context.Context, pngBytes []byte, region *NormalizedRect) (int, int, []RawOCRObservation, error) {
	return f.fn(ctx, pngBytes, region)
}

func TestVisionCoordinateTransformAndRegionCropping(t *testing.T) {
	// Full image: 1000x800.
	// Vision bottom-left box at x=0.1, y=0.7, w=0.2, h=0.1 -> top edge in bottom-left is 0.8
	// -> top-left Y = (1.0 - 0.8) * 800 = 160, X = 100, W = 200, H = 80, center=(200, 200).
	line := VisionBoxToScreenshotPixels(RawOCRObservation{
		Text:       " 发送 ",
		Confidence: 0.95,
		X:          0.1,
		Y:          0.7,
		Width:      0.2,
		Height:     0.1,
	}, 1000, 800, nil)

	if line.Text != "发送" || line.X != 100 || line.Y != 160 || line.Width != 200 || line.Height != 80 || line.CenterX != 200 || line.CenterY != 200 {
		t.Fatalf("full-image transform mismatch: %+v", line)
	}

	// Region cropping: top-left region {x: 0.5, y: 0.5, width: 0.5, height: 0.5} (bottom-right quadrant).
	// In Vision bottom-left ROI: x=0.5, y=0.0, w=0.5, h=0.5.
	region := &NormalizedRect{X: 0.5, Y: 0.5, Width: 0.5, Height: 0.5}
	roi := TopLeftToVisionROI(*region)
	if roi.X != 0.5 || roi.Y != 0.0 || roi.Width != 0.5 || roi.Height != 0.5 {
		t.Fatalf("TopLeftToVisionROI mismatch: %+v", roi)
	}

	// Observation centered in ROI: (0.2, 0.4, 0.4, 0.2) in ROI-local bottom-left space
	// -> full-image bottom-left: x=0.6, y=0.2, w=0.2, h=0.1
	// -> top-left normalized top = 1 - (0.2 + 0.1) = 0.7
	// -> on 1000x800: X=600, Y=560, W=200, H=80, center=(700, 600).
	cropped := VisionBoxToScreenshotPixels(RawOCRObservation{
		Text:       "Confirm",
		Confidence: 0.99,
		X:          0.2,
		Y:          0.4,
		Width:      0.4,
		Height:     0.2,
	}, 1000, 800, region)

	if cropped.X != 600 || cropped.Y != 560 || cropped.Width != 200 || cropped.Height != 80 || cropped.CenterX != 700 || cropped.CenterY != 600 {
		t.Fatalf("region-cropped transform mismatch: %+v", cropped)
	}
}

func TestVisionNormalizeFilterSortAndCap(t *testing.T) {
	obs := make([]RawOCRObservation, 0, 210)
	// Add low-confidence line (must be filtered out).
	obs = append(obs, RawOCRObservation{Text: "noise", Confidence: 0.49, X: 0.1, Y: 0.9, Width: 0.1, Height: 0.05})
	// Add blank line (must be filtered out).
	obs = append(obs, RawOCRObservation{Text: "   ", Confidence: 0.99, X: 0.1, Y: 0.9, Width: 0.1, Height: 0.05})
	// Add 205 valid lines in reverse order to test sorting and 200-line cap.
	for i := 204; i >= 0; i-- {
		// Higher Vision Y means smaller top-left Y.
		obs = append(obs, RawOCRObservation{
			Text:       fmt.Sprintf("line-%03d", i),
			Confidence: 0.85,
			X:          float64(i%10) * 0.05,
			Y:          1.0 - float64(i+1)*0.004,
			Width:      0.05,
			Height:     0.003,
		})
	}
	lines := NormalizeOCRLines(obs, 1000, 1000, nil)
	if len(lines) != MaxReadTextLines {
		t.Fatalf("expected %d lines after cap, got %d", MaxReadTextLines, len(lines))
	}
	for i := 1; i < len(lines); i++ {
		prev, cur := lines[i-1], lines[i]
		if prev.Y > cur.Y || (prev.Y == cur.Y && prev.X > cur.X) {
			t.Fatalf("lines not sorted by (y, x) at index %d: %+v vs %+v", i, prev, cur)
		}
	}
}

func TestVisionReadTextWaitForTextCaptureIDAndCircuitBreaker(t *testing.T) {
	pngBytes := makeTestPNG(t, 640, 480)
	var captureSeq atomic.Int32

	driver := &fakeDriverCaller{
		self: SelfIdentity{PID: 7777},
		fn: func(ctx context.Context, tool string, args map[string]any) (CuaCallResult, error) {
			if tool != "get_window_state" {
				return CuaCallResult{}, fmt.Errorf("unexpected tool %s", tool)
			}
			outFile, _ := args["screenshot_out_file"].(string)
			if err := os.WriteFile(outFile, pngBytes, 0o600); err != nil {
				return CuaCallResult{}, err
			}
			n := captureSeq.Add(1)
			cid := fmt.Sprintf("cap-%d", n)
			return CuaCallResult{
				Tool:      tool,
				CaptureID: cid,
				Data: map[string]any{
					"capture_id":             cid,
					"screenshot_frame_valid": true,
					"screenshot_file_path":   outFile,
				},
			}, nil
		},
	}

	var ocrCalls atomic.Int32
	rec := &fakeRecognizer{
		fn: func(ctx context.Context, b []byte, region *NormalizedRect) (int, int, []RawOCRObservation, error) {
			n := ocrCalls.Add(1)
			// Attempt 1: low confidence match (<0.8) must NOT satisfy waitForText.
			if n == 1 {
				return 640, 480, []RawOCRObservation{
					{Text: "发送成功", Confidence: 0.72, X: 0.1, Y: 0.5, Width: 0.2, Height: 0.05},
				}, nil
			}
			// Attempt 2: exact match with confidence >= 0.8 succeeds!
			return 640, 480, []RawOCRObservation{
				{Text: " 发送成功 ", Confidence: 0.91, X: 0.1, Y: 0.5, Width: 0.2, Height: 0.05},
			}, nil
		},
	}

	vs := NewVisionService(VisionOptions{
		Driver:       driver,
		Recognizer:   rec,
		PollInterval: 5 * time.Millisecond,
		TempDir:      t.TempDir(),
	})

	// 1. Self-target PID blocked.
	if _, err := vs.ReadText(context.Background(), "s1", ReadTextRequest{PID: 7777, WindowID: 1}); !errors.Is(err, ErrSelfTarget) {
		t.Fatalf("expected ErrSelfTarget, got %v", err)
	}

	// 2. waitForText polls until exact match with confidence >= 0.8 and binds latest captureId.
	res, err := vs.ReadText(context.Background(), "s1", ReadTextRequest{
		PID:         1001,
		WindowID:    55,
		Session:     "s1",
		WaitForText: "发送成功",
		TimeoutMS:   2000,
	})
	if err != nil {
		t.Fatalf("ReadText waitForText failed: %v", err)
	}
	if res.Matched == nil || !*res.Matched {
		t.Fatalf("expected matched=true, got %+v", res.Matched)
	}
	if res.CaptureID != "cap-2" || res.CoordinateSpace != CoordinateSpaceScreenshotTopLeft || res.Width != 640 || res.Height != 480 {
		t.Fatalf("unexpected result metadata: %+v", res)
	}
	if len(res.Lines) != 1 || res.Lines[0].Text != "发送成功" {
		t.Fatalf("unexpected lines: %+v", res.Lines)
	}

	// 3. Timeout / max attempts returns matched=false bound to latest captureId.
	rec.fn = func(ctx context.Context, b []byte, region *NormalizedRect) (int, int, []RawOCRObservation, error) {
		return 640, 480, []RawOCRObservation{
			{Text: "Still Loading", Confidence: 0.95, X: 0.1, Y: 0.5, Width: 0.2, Height: 0.05},
		}, nil
	}
	vsShort := NewVisionService(VisionOptions{
		Driver:          driver,
		Recognizer:      rec,
		PollInterval:    2 * time.Millisecond,
		MaxWaitAttempts: 3,
		TempDir:         t.TempDir(),
	})
	res, err = vsShort.ReadText(context.Background(), "s1", ReadTextRequest{
		PID:         1001,
		WindowID:    55,
		WaitForText: "Never Appears",
		TimeoutMS:   5000,
	})
	if err != nil {
		t.Fatalf("ReadText unmatched returned err: %v", err)
	}
	if res.Matched == nil || *res.Matched {
		t.Fatalf("expected matched=false, got %+v", res.Matched)
	}

	// 4. Circuit breaker trips on ErrVisionUnavailable for that session only.
	rec.fn = func(ctx context.Context, b []byte, region *NormalizedRect) (int, int, []RawOCRObservation, error) {
		return 0, 0, nil, ErrVisionUnavailable
	}
	if _, err := vs.ReadText(context.Background(), "s-trip", ReadTextRequest{PID: 1001, WindowID: 55}); !errors.Is(err, ErrVisionUnavailable) {
		t.Fatalf("expected ErrVisionUnavailable, got %v", err)
	}
	if !vs.IsSessionUnavailable("s-trip") {
		t.Fatal("expected session circuit breaker to be tripped")
	}
	// Subsequent call short-circuits without calling driver again.
	beforeCap := captureSeq.Load()
	if _, err := vs.ReadText(context.Background(), "s-trip", ReadTextRequest{PID: 1001, WindowID: 55}); !errors.Is(err, ErrVisionUnavailable) {
		t.Fatalf("expected immediate circuit breaker error, got %v", err)
	}
	if captureSeq.Load() != beforeCap {
		t.Fatal("circuit breaker failed to short-circuit before driver capture")
	}
}

func TestValidatePNGBytes(t *testing.T) {
	if err := ValidatePNGBytes([]byte("not a png")); err == nil {
		t.Fatal("expected invalid PNG magic error")
	}
	if err := ValidatePNGBytes(makeTestPNG(t, 16, 16)); err != nil {
		t.Fatalf("valid PNG rejected: %v", err)
	}
}
