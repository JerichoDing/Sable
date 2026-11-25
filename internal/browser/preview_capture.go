package browser

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"golang.org/x/image/draw"
)

const (
	PreviewCacheTTL       = 700 * time.Millisecond
	PreviewCaptureTimeout = 3 * time.Second
	PreviewMaxWidth       = 640
	PreviewMaxHeight      = 400
)

// PreviewFrame is a scaled viewport thumbnail for the Quiet Mode floating card.
type PreviewFrame struct {
	// mygo adapter boundary: ui.Bitmap wraps decoded RGBA pixels for MyGo UI painting.
	Bitmap     *ui.Bitmap
	PNG        []byte
	Width      int
	Height     int
	TabID      string
	URL        string
	Generation uint64
	CapturedAt time.Time
}

type previewCacheEntry struct {
	frame PreviewFrame
}

type previewInflight struct {
	done  chan struct{}
	frame PreviewFrame
	err   error
}

// PreviewCapturer caches and deduplicates on-demand Quiet Mode viewport captures
// with a 700ms TTL, 3s capture timeout, (tabId, url, generation) key dedup, and
// aspect-preserving Catmull-Rom downscaling to max 640x400.
type PreviewCapturer struct {
	mu          sync.Mutex
	cache       map[string]previewCacheEntry
	inflight    map[string]*previewInflight
	now         func() time.Time
	ttl         time.Duration
	timeout     time.Duration
	buildBitmap func(image.Image) *ui.Bitmap
}

func NewPreviewCapturer() *PreviewCapturer {
	return &PreviewCapturer{
		cache:    map[string]previewCacheEntry{},
		inflight: map[string]*previewInflight{},
		now:      time.Now,
		ttl:      PreviewCacheTTL,
		timeout:  PreviewCaptureTimeout,
		// mygo adapter boundary: converts scaled image.Image into *ui.Bitmap.
		buildBitmap: func(img image.Image) *ui.Bitmap {
			return ui.NewBitmap(img)
		},
	}
}

func previewDedupKey(tabID, rawURL string, generation uint64) string {
	return fmt.Sprintf("%s|%s|%d", tabID, rawURL, generation)
}

// Capture returns a cached or freshly captured preview frame for tab.
func (c *PreviewCapturer) Capture(ctx context.Context, tab Tab) (PreviewFrame, error) {
	if tab == nil {
		return PreviewFrame{}, fmt.Errorf("tab unavailable")
	}
	meta := tab.CachedMetadata()
	if meta.Closed {
		return PreviewFrame{}, fmt.Errorf("tab closed")
	}
	key := previewDedupKey(meta.ID, meta.URL, meta.Generation)
	now := c.now()

	c.mu.Lock()
	if entry, ok := c.cache[key]; ok && now.Sub(entry.frame.CapturedAt) < c.ttl {
		c.mu.Unlock()
		return entry.frame, nil
	}
	if call, ok := c.inflight[key]; ok {
		c.mu.Unlock()
		select {
		case <-call.done:
			return call.frame, call.err
		case <-ctx.Done():
			return PreviewFrame{}, ctx.Err()
		}
	}
	call := &previewInflight{done: make(chan struct{})}
	c.inflight[key] = call
	c.mu.Unlock()

	captureCtx, cancel := context.WithTimeout(ctx, c.timeout)
	frame, err := c.captureUncached(captureCtx, tab, meta)
	cancel()

	c.mu.Lock()
	delete(c.inflight, key)
	if err == nil {
		// Replace any stale cache entries for this tab to keep memory bounded.
		for k, v := range c.cache {
			if v.frame.TabID == meta.ID && k != key {
				delete(c.cache, k)
			}
		}
		c.cache[key] = previewCacheEntry{frame: frame}
	}
	call.frame = frame
	call.err = err
	close(call.done)
	c.mu.Unlock()

	return frame, err
}

// Invalidate removes cached preview frames for tabID.
func (c *PreviewCapturer) Invalidate(tabID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, v := range c.cache {
		if v.frame.TabID == tabID {
			delete(c.cache, k)
		}
	}
}

func (c *PreviewCapturer) captureUncached(ctx context.Context, tab Tab, meta TabMetadata) (PreviewFrame, error) {
	type captureOut struct {
		raw []byte
		err error
	}
	ch := make(chan captureOut, 1)
	go func() {
		if capturer, ok := tab.(CaptureTab); ok {
			raw, err := capturer.CapturePage()
			ch <- captureOut{raw: raw, err: err}
			return
		}
		res, err := tab.Execute(ctx, "screenshot", Operation{})
		ch <- captureOut{raw: res.PNG, err: err}
	}()

	var rawPNG []byte
	select {
	case <-ctx.Done():
		return PreviewFrame{}, ctx.Err()
	case out := <-ch:
		if out.err != nil {
			return PreviewFrame{}, out.err
		}
		rawPNG = out.raw
	}

	if len(rawPNG) == 0 {
		return PreviewFrame{}, fmt.Errorf("empty preview screenshot")
	}
	src, err := png.Decode(bytes.NewReader(rawPNG))
	if err != nil {
		return PreviewFrame{}, fmt.Errorf("decode preview png: %w", err)
	}
	scaled := scalePreviewImage(src, PreviewMaxWidth, PreviewMaxHeight)
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, scaled); err != nil {
		return PreviewFrame{}, fmt.Errorf("encode preview png: %w", err)
	}
	var bmp *ui.Bitmap
	if c.buildBitmap != nil {
		bmp = c.buildBitmap(scaled)
	}
	bounds := scaled.Bounds()
	return PreviewFrame{
		Bitmap:     bmp,
		PNG:        encoded.Bytes(),
		Width:      bounds.Dx(),
		Height:     bounds.Dy(),
		TabID:      meta.ID,
		URL:        meta.URL,
		Generation: meta.Generation,
		CapturedAt: c.now(),
	}, nil
}

// scalePreviewImage scales src down to fit within maxW x maxH preserving aspect ratio.
func scalePreviewImage(src image.Image, maxW, maxH int) image.Image {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return src
	}
	if sw <= maxW && sh <= maxH {
		return src
	}
	scaleW := float64(maxW) / float64(sw)
	scaleH := float64(maxH) / float64(sh)
	scale := scaleW
	if scaleH < scale {
		scale = scaleH
	}
	dw := max(1, int(float64(sw)*scale+0.5))
	dh := max(1, int(float64(sh)*scale+0.5))
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)
	return dst
}
