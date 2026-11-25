package computer

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

var pngMagic = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

// RawOCRObservation is a raw line returned by Apple Vision in bottom-left
// normalized [0,1] coordinates (relative to regionOfInterest when set).
type RawOCRObservation struct {
	Text       string  `json:"text"`
	Confidence float64 `json:"confidence"`
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
	Width      float64 `json:"width"`
	Height     float64 `json:"height"`
}

// VisionRecognizer runs OCR over in-memory PNG bytes.
type VisionRecognizer interface {
	RecognizePNG(ctx context.Context, pngBytes []byte, region *NormalizedRect) (width, height int, observations []RawOCRObservation, err error)
}

// DriverCaller is the narrow Cua Driver interface needed by VisionService and PreviewManager.
type DriverCaller interface {
	Call(ctx context.Context, tool string, args map[string]any) (CuaCallResult, error)
	Self() SelfIdentity
}

// VisionOptions configures VisionService. Zero values use production defaults.
type VisionOptions struct {
	Driver          DriverCaller
	Recognizer      VisionRecognizer
	PollInterval    time.Duration
	MaxWaitAttempts int
	VisionTimeout   time.Duration
	TempDir         string
}

// VisionService implements computer_read_text: screenshot via Cua Driver +
// in-process Apple Vision OCR + region cropping + waitForText polling + session circuit breaker.
type VisionService struct {
	driver          DriverCaller
	recognizer      VisionRecognizer
	pollInterval    time.Duration
	maxWaitAttempts int
	visionTimeout   time.Duration
	tempDir         string

	mu                sync.Mutex
	visionUnavailable map[string]bool
}

// NewVisionService creates a VisionService backed by the given options.
func NewVisionService(opts VisionOptions) *VisionService {
	rec := opts.Recognizer
	if rec == nil {
		rec = newNativeVisionRecognizer()
	}
	poll := opts.PollInterval
	if poll <= 0 {
		poll = 350 * time.Millisecond
	}
	maxAttempts := opts.MaxWaitAttempts
	if maxAttempts <= 0 {
		maxAttempts = 10
	}
	vTimeout := opts.VisionTimeout
	if vTimeout <= 0 {
		vTimeout = 5 * time.Second
	}
	return &VisionService{
		driver:            opts.Driver,
		recognizer:        rec,
		pollInterval:      poll,
		maxWaitAttempts:   maxAttempts,
		visionTimeout:     vTimeout,
		tempDir:           opts.TempDir,
		visionUnavailable: map[string]bool{},
	}
}

// IsSessionUnavailable reports whether the per-session OCR circuit breaker tripped.
func (v *VisionService) IsSessionUnavailable(sessionID string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.visionUnavailable[sessionID]
}

// ResetSessionCircuit clears the per-session OCR circuit breaker.
func (v *VisionService) ResetSessionCircuit(sessionID string) {
	v.mu.Lock()
	delete(v.visionUnavailable, sessionID)
	v.mu.Unlock()
}

func (v *VisionService) markSessionUnavailable(sessionID string) {
	if sessionID == "" {
		return
	}
	v.mu.Lock()
	v.visionUnavailable[sessionID] = true
	v.mu.Unlock()
}

// ValidateNormalizedRect validates a top-left normalized [0,1] region rectangle.
func ValidateNormalizedRect(r NormalizedRect) error {
	vals := []float64{r.X, r.Y, r.Width, r.Height}
	for _, x := range vals {
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return fmt.Errorf("region coordinates must be finite")
		}
	}
	if r.X < 0 || r.X >= 1 || r.Y < 0 || r.Y >= 1 {
		return fmt.Errorf("region origin must be within [0, 1)")
	}
	if r.Width <= 0 || r.Height <= 0 {
		return fmt.Errorf("region width and height must be positive")
	}
	if r.X+r.Width > 1.0+1e-9 || r.Y+r.Height > 1.0+1e-9 {
		return fmt.Errorf("region exceeds [0, 1] bounds")
	}
	return nil
}

// TopLeftToVisionROI converts a top-left normalized [0,1] rect into Apple Vision's
// bottom-left normalized [0,1] regionOfInterest rect.
func TopLeftToVisionROI(r NormalizedRect) NormalizedRect {
	x := clamp01(r.X)
	w := clamp01(r.Width)
	h := clamp01(r.Height)
	if x+w > 1 {
		w = 1 - x
	}
	topY := clamp01(r.Y)
	if topY+h > 1 {
		h = 1 - topY
	}
	// Bottom-left Y = 1 - (topY + height)
	bottomY := clamp01(1.0 - (topY + h))
	return NormalizedRect{
		X:      x,
		Y:      bottomY,
		Width:  w,
		Height: h,
	}
}

// VisionBoxToScreenshotPixels transforms a Vision bottom-left normalized [0,1]
// observation bounding box into screenshot_pixels_top_left coordinates.
// When region is non-nil, obs coordinates are interpreted as normalized within
// the regionOfInterest (Apple Vision's VNRecognizeTextRequest contract) and
// re-projected onto the full screenshot before converting to top-left pixels.
func VisionBoxToScreenshotPixels(obs RawOCRObservation, imgWidth, imgHeight int, region *NormalizedRect) OCRTextLine {
	fullNormX := obs.X
	fullNormY := obs.Y
	fullNormW := obs.Width
	fullNormH := obs.Height

	if region != nil {
		roi := TopLeftToVisionROI(*region)
		fullNormX = roi.X + obs.X*roi.Width
		fullNormY = roi.Y + obs.Y*roi.Height
		fullNormW = obs.Width * roi.Width
		fullNormH = obs.Height * roi.Height
	}

	fullNormX = clamp01(fullNormX)
	fullNormY = clamp01(fullNormY)
	fullNormW = clamp01(fullNormW)
	fullNormH = clamp01(fullNormH)

	// Top edge in top-left normalized space is 1 - (bottomY + height).
	topNormY := clamp01(1.0 - (fullNormY + fullNormH))

	pxX := clampInt(int(math.Round(fullNormX*float64(imgWidth))), 0, imgWidth)
	pxY := clampInt(int(math.Round(topNormY*float64(imgHeight))), 0, imgHeight)
	pxW := clampInt(int(math.Round(fullNormW*float64(imgWidth))), 0, imgWidth-pxX)
	pxH := clampInt(int(math.Round(fullNormH*float64(imgHeight))), 0, imgHeight-pxY)

	centerX := pxX + pxW/2
	centerY := pxY + pxH/2

	return OCRTextLine{
		Text:       strings.TrimSpace(obs.Text),
		Confidence: obs.Confidence,
		X:          pxX,
		Y:          pxY,
		Width:      pxW,
		Height:     pxH,
		CenterX:    centerX,
		CenterY:    centerY,
	}
}

// NormalizeOCRLines converts raw Vision observations to screenshot_pixels_top_left lines,
// filters confidence >= 0.5, sorts ascending by (y, x), and caps at 200 lines.
func NormalizeOCRLines(observations []RawOCRObservation, imgWidth, imgHeight int, region *NormalizedRect) []OCRTextLine {
	lines := make([]OCRTextLine, 0, len(observations))
	for _, obs := range observations {
		if obs.Confidence < MinOCRConfidence {
			continue
		}
		trimmed := strings.TrimSpace(obs.Text)
		if trimmed == "" {
			continue
		}
		obs.Text = trimmed
		lines = append(lines, VisionBoxToScreenshotPixels(obs, imgWidth, imgHeight, region))
	}
	sort.SliceStable(lines, func(i, j int) bool {
		if lines[i].Y != lines[j].Y {
			return lines[i].Y < lines[j].Y
		}
		if lines[i].X != lines[j].X {
			return lines[i].X < lines[j].X
		}
		return lines[i].Text < lines[j].Text
	})
	if len(lines) > MaxReadTextLines {
		lines = lines[:MaxReadTextLines]
	}
	return lines
}

// ValidatePNGBytes checks PNG magic header and the 16 MiB maximum size.
func ValidatePNGBytes(data []byte) error {
	if len(data) < len(pngMagic) {
		return fmt.Errorf("invalid PNG screenshot: file too small (%d bytes)", len(data))
	}
	if len(data) > MaxOCRImageBytes {
		return fmt.Errorf("invalid PNG screenshot: exceeds 16 MiB limit (%d bytes)", len(data))
	}
	if !bytes.Equal(data[:len(pngMagic)], pngMagic) {
		return fmt.Errorf("invalid PNG screenshot: missing PNG signature")
	}
	return nil
}

// ReadText captures the target window via Cua Driver and runs local Apple Vision OCR.
func (v *VisionService) ReadText(ctx context.Context, sessionID string, req ReadTextRequest) (ReadTextResult, error) {
	if v.driver == nil {
		return ReadTextResult{}, &DriverError{Code: ErrCodeExecutionFailed, Tool: "read_text", Message: "driver unavailable"}
	}
	if err := v.driver.Self().ValidateTargetNotSelf(req.PID, ""); err != nil {
		return ReadTextResult{}, err
	}
	if v.IsSessionUnavailable(sessionID) {
		return ReadTextResult{}, ErrVisionUnavailable
	}
	if req.PID <= 0 || req.WindowID == 0 {
		return ReadTextResult{}, &DriverError{
			Code:    ErrCodeInvalidArgs,
			Tool:    "read_text",
			Message: "pid and windowId must be positive integers",
		}
	}
	if req.Region != nil {
		if err := ValidateNormalizedRect(*req.Region); err != nil {
			return ReadTextResult{}, &DriverError{
				Code:    ErrCodeInvalidArgs,
				Tool:    "read_text",
				Message: err.Error(),
				Err:     err,
			}
		}
	}
	waitTarget := strings.TrimSpace(req.WaitForText)
	if req.WaitForText != "" && (waitTarget == "" || utf8.RuneCountInString(waitTarget) > MaxWaitForTextRunes) {
		return ReadTextResult{}, &DriverError{
			Code:    ErrCodeInvalidArgs,
			Tool:    "read_text",
			Message: fmt.Sprintf("waitForText must be 1..%d characters", MaxWaitForTextRunes),
		}
	}

	timeoutMS := req.TimeoutMS
	if timeoutMS <= 0 {
		timeoutMS = DefaultReadTextTimeoutMS
	}
	if timeoutMS > MaxReadTextTimeoutMS {
		timeoutMS = MaxReadTextTimeoutMS
	}

	if waitTarget == "" {
		res, err := v.readTextOnce(ctx, sessionID, req)
		return res, err
	}

	deadline := time.Now().Add(time.Duration(timeoutMS) * time.Millisecond)
	var lastResult ReadTextResult
	for attempt := 0; attempt < v.maxWaitAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return ReadTextResult{}, classifyContextError("read_text", err)
		}
		res, err := v.readTextOnce(ctx, sessionID, req)
		if err != nil {
			return ReadTextResult{}, err
		}
		lastResult = res
		if hasExactTextMatch(res.Lines, waitTarget) {
			matched := true
			lastResult.Matched = &matched
			return lastResult, nil
		}
		remaining := time.Until(deadline)
		if attempt+1 >= v.maxWaitAttempts || remaining <= 0 {
			break
		}
		sleepDur := v.pollInterval
		if remaining < sleepDur {
			sleepDur = remaining
		}
		timer := time.NewTimer(sleepDur)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ReadTextResult{}, classifyContextError("read_text", ctx.Err())
		case <-timer.C:
		}
	}

	matched := false
	lastResult.Matched = &matched
	return lastResult, nil
}

func hasExactTextMatch(lines []OCRTextLine, target string) bool {
	for _, line := range lines {
		if line.Confidence >= MinWaitForTextConfidence && strings.TrimSpace(line.Text) == target {
			return true
		}
	}
	return false
}

func (v *VisionService) readTextOnce(ctx context.Context, sessionID string, req ReadTextRequest) (ReadTextResult, error) {
	tmpPath, err := v.tempPNGPath()
	if err != nil {
		return ReadTextResult{}, err
	}
	defer os.Remove(tmpPath)

	cuaSession := strings.TrimSpace(req.Session)
	if cuaSession == "" {
		cuaSession = sessionID
	}
	args := map[string]any{
		"pid":                        req.PID,
		"window_id":                  req.WindowID,
		"session":                    cuaSession,
		"include_accessibility_tree": false,
		"max_image_dimension":        1600,
		"screenshot_out_file":        tmpPath,
	}
	callRes, err := v.driver.Call(ctx, "get_window_state", args)
	if err != nil {
		return ReadTextResult{}, err
	}

	if callRes.Data != nil {
		if valid, ok := callRes.Data["screenshot_frame_valid"].(bool); ok && !valid {
			return ReadTextResult{}, &DriverError{
				Code:    ErrCodeExecutionFailed,
				Tool:    "read_text",
				Message: "screenshot_frame_valid is false; capture frame is unverified",
			}
		}
	}
	captureID := callRes.CaptureID
	if captureID == "" && callRes.Data != nil {
		captureID, _ = stringField(callRes.Data, "capture_id", "captureId")
	}
	if captureID == "" {
		return ReadTextResult{}, &DriverError{
			Code:    ErrCodeExecutionFailed,
			Tool:    "read_text",
			Message: "get_window_state did not return a capture_id",
		}
	}

	pngBytes, err := readCapturedPNG(callRes.Data, tmpPath)
	if err != nil {
		return ReadTextResult{}, &DriverError{
			Code:    ErrCodeExecutionFailed,
			Tool:    "read_text",
			Message: err.Error(),
			Err:     err,
		}
	}
	if err := ValidatePNGBytes(pngBytes); err != nil {
		return ReadTextResult{}, &DriverError{
			Code:    ErrCodeExecutionFailed,
			Tool:    "read_text",
			Message: err.Error(),
			Err:     err,
		}
	}

	ocrCtx, cancel := context.WithTimeout(ctx, v.visionTimeout)
	defer cancel()
	width, height, rawObs, err := v.recognizer.RecognizePNG(ocrCtx, pngBytes, req.Region)
	if err != nil {
		if errors.Is(err, ErrVisionUnavailable) || errors.Is(err, context.DeadlineExceeded) {
			v.markSessionUnavailable(sessionID)
			return ReadTextResult{}, fmt.Errorf("%w: %v", ErrVisionUnavailable, err)
		}
		if ctx.Err() != nil {
			return ReadTextResult{}, classifyContextError("read_text", ctx.Err())
		}
		return ReadTextResult{}, &DriverError{
			Code:    ErrCodeExecutionFailed,
			Tool:    "read_text",
			Message: fmt.Sprintf("vision OCR failed: %v", err),
			Err:     err,
		}
	}

	lines := NormalizeOCRLines(rawObs, width, height, req.Region)
	return ReadTextResult{
		CaptureID:       captureID,
		Width:           width,
		Height:          height,
		CoordinateSpace: CoordinateSpaceScreenshotTopLeft,
		Lines:           lines,
	}, nil
}

func (v *VisionService) tempPNGPath() (string, error) {
	dir := v.tempDir
	if dir == "" {
		dir = os.TempDir()
	}
	var rnd [12]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return "", err
	}
	return filepath.Join(dir, "sable-ocr-"+hex.EncodeToString(rnd[:])+".png"), nil
}

func readCapturedPNG(data map[string]any, fallbackPath string) ([]byte, error) {
	if data != nil {
		if outPath, ok := stringField(data, "screenshot_file_path", "screenshotFilePath"); ok {
			b, err := os.ReadFile(outPath)
			if outPath != fallbackPath {
				_ = os.Remove(outPath)
			}
			if err == nil {
				return b, nil
			}
		}
		if b64, ok := stringField(data, "screenshot_base64", "image_base64", "imageBase64"); ok {
			return base64.StdEncoding.DecodeString(b64)
		}
	}
	return os.ReadFile(fallbackPath)
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
