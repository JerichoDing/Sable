package browser

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestPreviewCapturerScalesCachesAndDeduplicates(t *testing.T) {
	eng := newFakeEngine()
	rawTab, err := eng.NewTabContext(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	tab := rawTab.(*fakeTab)
	tab.mu.Lock()
	tab.meta.URL = "https://example.com"
	tab.meta.Generation = 1
	tab.pngSize = [2]int{1280, 800}
	tab.mu.Unlock()

	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	var clockMu sync.Mutex
	cap := NewPreviewCapturer()
	cap.buildBitmap = nil
	cap.now = func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	}

	// 1. First capture scales 1280x800 down to 640x400.
	frame1, err := cap.Capture(context.Background(), tab)
	if err != nil {
		t.Fatal(err)
	}
	if frame1.Width != 640 || frame1.Height != 400 || len(frame1.PNG) == 0 {
		t.Fatalf("unexpected scaled dimensions: %dx%d len=%d", frame1.Width, frame1.Height, len(frame1.PNG))
	}
	if tab.captureCalls.Load() != 1 {
		t.Fatalf("capture calls = %d, want 1", tab.captureCalls.Load())
	}

	// 2. Within 700ms TTL with same (tabId, url, generation) -> cache hit!
	clockMu.Lock()
	now = now.Add(300 * time.Millisecond)
	clockMu.Unlock()
	frame2, err := cap.Capture(context.Background(), tab)
	if err != nil {
		t.Fatal(err)
	}
	if tab.captureCalls.Load() != 1 || frame2.Generation != frame1.Generation {
		t.Fatalf("expected cache hit within 700ms, calls=%d", tab.captureCalls.Load())
	}

	// 3. Bumping generation busts dedup key immediately even within 700ms!
	tab.mu.Lock()
	tab.meta.Generation = 2
	tab.mu.Unlock()
	frame3, err := cap.Capture(context.Background(), tab)
	if err != nil {
		t.Fatal(err)
	}
	if tab.captureCalls.Load() != 2 || frame3.Generation != 2 {
		t.Fatalf("generation bump did not trigger fresh capture: calls=%d gen=%d", tab.captureCalls.Load(), frame3.Generation)
	}

	// 4. Advancing past 700ms TTL triggers fresh capture.
	clockMu.Lock()
	now = now.Add(PreviewCacheTTL + 10*time.Millisecond)
	clockMu.Unlock()
	if _, err := cap.Capture(context.Background(), tab); err != nil {
		t.Fatal(err)
	}
	if tab.captureCalls.Load() != 3 {
		t.Fatalf("TTL expiry did not refresh capture: calls=%d", tab.captureCalls.Load())
	}
}
