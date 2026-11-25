package browser

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"sable/internal/pi"
	"sable/internal/protocol"
	"sable/internal/workspace"
)

func makeTestPNG(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x % 255), G: uint8(y % 255), B: 180, A: 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

var fakeTabSeq atomic.Uint64

type fakeEngine struct {
	mu      sync.Mutex
	tabs    []*fakeTab
	closed  bool
	changed func()
	onExec  func(tab *fakeTab, ctx context.Context, action string, args Operation) (Result, error)
}

func newFakeEngine() *fakeEngine {
	return &fakeEngine{}
}

func (e *fakeEngine) SetOnChanged(fn func()) {
	e.mu.Lock()
	e.changed = fn
	e.mu.Unlock()
}

func (e *fakeEngine) Closed() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.closed
}

func (e *fakeEngine) Close() {
	e.mu.Lock()
	e.closed = true
	tabs := append([]*fakeTab(nil), e.tabs...)
	e.mu.Unlock()
	for _, t := range tabs {
		_ = t.Close()
	}
}

func (e *fakeEngine) Tabs() []Tab {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]Tab, 0, len(e.tabs))
	for _, t := range e.tabs {
		if !t.CachedMetadata().Closed {
			out = append(out, t)
		}
	}
	return out
}

func (e *fakeEngine) NewTabContext(ctx context.Context) (Tab, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil, fmt.Errorf("browser container closed")
	}
	seq := fakeTabSeq.Add(1)
	t := &fakeTab{
		engine: e,
		done:   make(chan struct{}),
		meta: TabMetadata{
			ID:         fmt.Sprintf("fake-tab-%03d", seq),
			URL:        "about:blank",
			Title:      "New Tab",
			Generation: 1,
		},
		pngSize: [2]int{1280, 800},
	}
	e.tabs = append(e.tabs, t)
	return t, nil
}

type fakeTab struct {
	mu           sync.Mutex
	engine       *fakeEngine
	done         chan struct{}
	once         sync.Once
	meta         TabMetadata
	pngSize      [2]int
	captureCalls atomic.Int32
	stopCalls    atomic.Int32
	lastAction   string
	lastArgs     Operation
}

func (t *fakeTab) ID() string            { t.mu.Lock(); defer t.mu.Unlock(); return t.meta.ID }
func (t *fakeTab) Done() <-chan struct{} { return t.done }
func (t *fakeTab) CachedMetadata() TabMetadata {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.meta
}

func (t *fakeTab) Close() error {
	t.once.Do(func() {
		t.mu.Lock()
		t.meta.Closed = true
		t.meta.Loading = false
		t.mu.Unlock()
		close(t.done)
	})
	return nil
}

func (t *fakeTab) StopLoading() {
	t.stopCalls.Add(1)
	t.mu.Lock()
	t.meta.Loading = false
	t.mu.Unlock()
}

func (t *fakeTab) CapturePage() ([]byte, error) {
	t.captureCalls.Add(1)
	if t.CachedMetadata().Closed {
		return nil, fmt.Errorf("tab closed")
	}
	t.mu.Lock()
	w, h := t.pngSize[0], t.pngSize[1]
	t.mu.Unlock()
	return makeTestPNG(w, h), nil
}

func (t *fakeTab) Navigate(raw string) error {
	_, err := t.Execute(context.Background(), "navigate", Operation{URL: raw})
	return err
}
func (t *fakeTab) Title() (string, error) { return t.CachedMetadata().Title, nil }
func (t *fakeTab) URL() (string, error)   { return t.CachedMetadata().URL, nil }
func (t *fakeTab) ExtractText() (string, error) {
	r, err := t.Execute(context.Background(), "extract", Operation{Format: "text"})
	return r.Text, err
}
func (t *fakeTab) Screenshot(path string) error {
	r, err := t.Execute(context.Background(), "screenshot", Operation{})
	if err != nil {
		return err
	}
	return os.WriteFile(path, r.PNG, 0600)
}
func (t *fakeTab) Activate() error { return nil }

func (t *fakeTab) Execute(ctx context.Context, action string, args Operation) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if t.CachedMetadata().Closed {
		return Result{}, fmt.Errorf("tab closed")
	}
	t.mu.Lock()
	t.lastAction = action
	t.lastArgs = args
	t.mu.Unlock()

	t.engine.mu.Lock()
	hook := t.engine.onExec
	t.engine.mu.Unlock()
	if hook != nil {
		return hook(t, ctx, action, args)
	}

	if args.FrameID != "" {
		return Result{}, fmt.Errorf("native browser frame targeting is not supported")
	}

	canonical := NormalizeAction(action)
	switch canonical {
	case "navigate":
		if err := ValidateNavigationURL(args.URL); err != nil {
			return Result{}, err
		}
		t.mu.Lock()
		t.meta.URL = args.URL
		t.meta.Title = "Page: " + args.URL
		t.meta.Generation++
		meta := t.meta
		t.mu.Unlock()
		return Result{Tab: &meta}, nil
	case "back", "forward", "reload", "stop", "present":
		t.mu.Lock()
		if canonical == "reload" {
			t.meta.Generation++
		}
		meta := t.meta
		t.mu.Unlock()
		return Result{Tab: &meta}, nil
	case "observe":
		t.mu.Lock()
		t.meta.Generation++
		gen := t.meta.Generation
		meta := t.meta
		t.mu.Unlock()
		elem := Element{
			Ref:      fmt.Sprintf("g%d-e1", gen),
			Role:     "textbox",
			Name:     "Name",
			Tag:      "input",
			Editable: true,
		}
		return Result{
			Tab: &meta,
			Observation: &Observation{
				Title:      meta.Title,
				URL:        meta.URL,
				Generation: gen,
				Elements:   []Element{elem},
			},
		}, nil
	case "find":
		t.mu.Lock()
		t.meta.Generation++
		gen := t.meta.Generation
		meta := t.meta
		t.mu.Unlock()
		elems := []Element{{
			Ref:  fmt.Sprintf("g%d-e1", gen),
			Role: "button",
			Name: "Submit",
			Tag:  "button",
		}}
		return Result{
			Tab:     &meta,
			Matched: elems,
			Observation: &Observation{
				Title:      meta.Title,
				URL:        meta.URL,
				Generation: gen,
				Elements:   elems,
			},
		}, nil
	case "wait_for":
		meta := t.CachedMetadata()
		if args.Selector == "#never-exists" {
			<-ctx.Done()
			return Result{}, ctx.Err()
		}
		return Result{
			Tab:  &meta,
			Wait: &WaitResult{Matched: true, Kind: args.Kind, Value: args.Value, URL: meta.URL, Count: 1},
		}, nil
	case "act":
		meta := t.CachedMetadata()
		return Result{
			Tab:  &meta,
			Wait: &WaitResult{Matched: true, Kind: args.WaitKind, Value: args.WaitValue, URL: meta.URL, Count: 1},
		}, nil
	case "click", "fill", "press", "type", "hover", "drag", "upload":
		meta := t.CachedMetadata()
		return Result{Tab: &meta, Value: map[string]any{"ok": true, "action": canonical, "uploadCount": len(args.UploadFiles)}}, nil
	case "scroll":
		meta := t.CachedMetadata()
		return Result{
			Tab: &meta,
			ScrollResult: &ScrollResult{
				Target: "window",
				Before: ScrollPosition{ScrollTop: 0, ScrollHeight: 2000, ClientHeight: 800},
				After:  ScrollPosition{ScrollTop: args.DeltaY, ScrollHeight: 2000, ClientHeight: 800},
				Moved:  args.DeltaY != 0 || args.Position == "bottom",
			},
		}, nil
	case "extract":
		meta := t.CachedMetadata()
		fmtName := args.Format
		if fmtName == "" {
			fmtName = "text"
		}
		txt := "extracted:" + meta.URL
		return Result{
			Tab:           &meta,
			Text:          txt,
			ExtractResult: &ExtractResult{Format: fmtName, Text: txt, Chars: len(txt)},
		}, nil
	case "select_option":
		meta := t.CachedMetadata()
		return Result{
			Tab:          &meta,
			SelectResult: &SelectOptionResult{Selector: args.Selector, Selected: []string{args.Value}, Labels: []string{args.Label}},
		}, nil
	case "dom_action":
		meta := t.CachedMetadata()
		act := args.DomAction
		if act == "" {
			act = args.Action
		}
		var preview *string
		if !strings.Contains(args.Selector, "password") {
			v := args.Text
			preview = &v
		}
		return Result{
			Tab: &meta,
			DomResult: &DomActionResult{
				Action:       act,
				Selector:     args.Selector,
				InShadowDOM:  true,
				ValuePreview: preview,
			},
		}, nil
	case "screenshot":
		meta := t.CachedMetadata()
		return Result{Tab: &meta, PNG: makeTestPNG(1280, 800)}, nil
	case "script":
		if len(args.Script) > MaxScriptLength {
			return Result{}, fmt.Errorf("script exceeds %d character limit", MaxScriptLength)
		}
		meta := t.CachedMetadata()
		return Result{Tab: &meta, Value: "eval:" + args.Script}, nil
	default:
		return Result{}, fmt.Errorf("unsupported action: %s", action)
	}
}

func newTestService(t *testing.T, wb *workspace.Workbench) (*Service, *fakeEngine) {
	t.Helper()
	eng := newFakeEngine()
	svc := NewWithFactory(func(context.Context) (Engine, error) {
		if eng.Closed() {
			eng = newFakeEngine()
		}
		return eng, nil
	}, wb)
	// Avoid invoking mygo ui.NewBitmap in headless unit tests unless explicitly tested.
	svc.previewCapturer.buildBitmap = nil
	t.Cleanup(svc.Close)
	return svc, eng
}

func browserCall(s *Service, scope pi.NativeScope, action string, args any) (Result, error) {
	v, err := s.Handle(context.Background(), scope, protocol.NativeCall{
		SessionID:   scope.SessionID,
		ProjectRoot: scope.ProjectRoot,
		RunID:       "test-run",
		Capability:  "browser",
		Action:      action,
		Args:        args,
	})
	if err != nil {
		return Result{}, err
	}
	return v.(Result), nil
}
