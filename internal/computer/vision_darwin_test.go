//go:build darwin && cgo

package computer

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
)

// Crisp 5x7 pixel glyphs for uppercase ASCII test strings so Apple Vision can
// run end-to-end on real darwin builds without requiring CGo inside *_test.go.
var bitmapGlyphs5x7 = map[rune][]string{
	'A': {"00100", "01010", "10001", "11111", "10001", "10001", "10001"},
	'B': {"11110", "10001", "10001", "11110", "10001", "10001", "11110"},
	'E': {"11111", "10000", "10000", "11110", "10000", "10000", "11111"},
	'H': {"10001", "10001", "10001", "11111", "10001", "10001", "10001"},
	'L': {"10000", "10000", "10000", "10000", "10000", "10000", "11111"},
	'O': {"01110", "10001", "10001", "10001", "10001", "10001", "01110"},
	'S': {"01111", "10000", "10000", "01110", "00001", "00001", "11110"},
	' ': {"00000", "00000", "00000", "00000", "00000", "00000", "00000"},
}

func renderBitmapTextPNG(t *testing.T, w, h int, text string, startX, startY, scale int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	white := color.RGBA{255, 255, 255, 255}
	black := color.RGBA{0, 0, 0, 255}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, white)
		}
	}
	cursorX := startX
	for _, r := range text {
		glyph, ok := bitmapGlyphs5x7[r]
		if !ok {
			cursorX += 6 * scale
			continue
		}
		for gy, row := range glyph {
			for gx, ch := range row {
				if ch != '1' {
					continue
				}
				for dy := 0; dy < scale; dy++ {
					for dx := 0; dx < scale; dx++ {
						px, py := cursorX+gx*scale+dx, startY+gy*scale+dy
						if px >= 0 && px < w && py >= 0 && py < h {
							img.SetRGBA(px, py, black)
						}
					}
				}
			}
		}
		cursorX += 6 * scale
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestDarwinAppleVisionOCRAndRegionTransformLive(t *testing.T) {
	// Render "HELLO SABLE" in the lower-right quadrant of an 800x400 image:
	// startX=430, startY=260, scale=5 -> text spans roughly x=[430..760], y=[260..295].
	pngBytes := renderBitmapTextPNG(t, 800, 400, "HELLO SABLE", 430, 260, 5)

	rec := newNativeVisionRecognizer()
	w, h, rawFull, err := rec.RecognizePNG(context.Background(), pngBytes, nil)
	if err != nil {
		t.Fatalf("full-image Apple Vision OCR failed: %v", err)
	}
	if w != 800 || h != 400 {
		t.Fatalf("unexpected dimensions: %dx%d", w, h)
	}
	fullLines := NormalizeOCRLines(rawFull, w, h, nil)
	if len(fullLines) == 0 {
		t.Fatalf("expected OCR to detect HELLO SABLE, got 0 lines")
	}
	var fullHit *OCRTextLine
	for i := range fullLines {
		if strings.Contains(strings.ToUpper(fullLines[i].Text), "HELLO") {
			fullHit = &fullLines[i]
			break
		}
	}
	if fullHit == nil {
		t.Fatalf("did not find HELLO in full-image OCR: %+v", fullLines)
	}
	if fullHit.CenterX < 420 || fullHit.CenterX > 780 || fullHit.CenterY < 245 || fullHit.CenterY > 315 {
		t.Fatalf("full-image bounding box out of expected quadrant: %+v", *fullHit)
	}

	// Test region cropping to the lower-right quadrant {x:0.5, y:0.5, w:0.5, h:0.5}.
	region := &NormalizedRect{X: 0.5, Y: 0.5, Width: 0.5, Height: 0.5}
	_, _, rawROI, err := rec.RecognizePNG(context.Background(), pngBytes, region)
	if err != nil {
		t.Fatalf("region Apple Vision OCR failed: %v", err)
	}
	roiLines := NormalizeOCRLines(rawROI, w, h, region)
	var roiHit *OCRTextLine
	for i := range roiLines {
		if strings.Contains(strings.ToUpper(roiLines[i].Text), "HELLO") {
			roiHit = &roiLines[i]
			break
		}
	}
	if roiHit == nil {
		t.Fatalf("did not find HELLO in region OCR (raw=%+v, normalized=%+v)", rawROI, roiLines)
	}
	dx := roiHit.CenterX - fullHit.CenterX
	if dx < 0 {
		dx = -dx
	}
	dy := roiHit.CenterY - fullHit.CenterY
	if dy < 0 {
		dy = -dy
	}
	if dx > 25 || dy > 25 {
		t.Fatalf("region OCR pixel coordinates diverged from full-image OCR: full=%+v roi=%+v rawROI=%+v", *fullHit, *roiHit, rawROI)
	}
}
