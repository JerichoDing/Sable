package browser

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

const focusProtectionWindow = 250 * time.Millisecond

// NativeEngine creates real child WebViews of the app window via MyGo.
// It never launches or attaches to an external Chrome/CDP process.
//
// mygo adapter boundary: All github.com/egoist/mygo WebView/Page/Download/Popup
// callbacks are isolated inside NativeEngine and NativeTab. The locked MyGo API
// uses WKWebsiteDataStore.defaultDataStore (no per-workspace cookie partition).
type NativeEngine struct {
	mu              sync.Mutex
	create          func(context.Context, mygo.WebViewOptions) (*mygo.WebView, error)
	tabs            []*NativeTab
	closed          bool
	changed         func()
	popup           func(string, string)
	present         func(string)
	downloadHandler func(DownloadRecord)
	downloadDir     string
	appVersion      string
	uiOwnsFocus     bool
	focusGuardUntil time.Time
	now             func() time.Time
}

func NewNativeEngine(create func(context.Context, mygo.WebViewOptions) (*mygo.WebView, error), present func(string)) *NativeEngine {
	return &NativeEngine{
		create:     create,
		present:    present,
		appVersion: "0.1.0",
		now:        time.Now,
	}
}

func (b *NativeEngine) SetAppVersion(version string) {
	b.mu.Lock()
	if version != "" {
		b.appVersion = version
	}
	b.mu.Unlock()
}

func (b *NativeEngine) SetDownloadDir(dir string) {
	b.mu.Lock()
	b.downloadDir = dir
	b.mu.Unlock()
}

func (b *NativeEngine) SetDownloadHandler(fn func(DownloadRecord)) {
	b.mu.Lock()
	b.downloadHandler = fn
	b.mu.Unlock()
}

func (b *NativeEngine) SetOnChanged(fn func()) {
	b.mu.Lock()
	b.changed = fn
	b.mu.Unlock()
}

func (b *NativeEngine) SetPopupHandler(fn func(string, string)) {
	b.mu.Lock()
	b.popup = fn
	b.mu.Unlock()
}

// SetUIOwnsFocus records whether the main application UI (e.g. chat composer)
// currently holds keyboard focus so automated WebView calls do not steal focus.
func (b *NativeEngine) SetUIOwnsFocus(owns bool) {
	b.mu.Lock()
	b.uiOwnsFocus = owns
	b.mu.Unlock()
}

// ShouldProtectUIFocus returns true when the UI owns focus and an automated
// WebView operation ran within the last 250ms protection window.
func (b *NativeEngine) ShouldProtectUIFocus() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.uiOwnsFocus {
		return false
	}
	now := b.now
	if now == nil {
		now = time.Now
	}
	return now().Before(b.focusGuardUntil)
}

func (b *NativeEngine) armFocusGuard() {
	b.mu.Lock()
	if b.uiOwnsFocus {
		now := b.now
		if now == nil {
			now = time.Now
		}
		b.focusGuardUntil = now().Add(focusProtectionWindow)
	}
	b.mu.Unlock()
}

func (b *NativeEngine) resolveDownloadDir() (string, error) {
	b.mu.Lock()
	override := b.downloadDir
	b.mu.Unlock()
	if override != "" {
		return override, nil
	}
	// mygo adapter boundary: query platform Downloads directory from MyGo App.
	if dir, err := mygo.App.Path(mygo.PathDownloads); err == nil && dir != "" {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Downloads"), nil
}

func (b *NativeEngine) emitDownload(rec DownloadRecord) {
	b.mu.Lock()
	fn := b.downloadHandler
	b.mu.Unlock()
	if fn != nil {
		fn(rec)
	}
}

func (b *NativeEngine) notify() {
	b.mu.Lock()
	fn := b.changed
	b.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (b *NativeEngine) Closed() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.closed
}

func (b *NativeEngine) Tabs() []Tab {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]Tab, 0, len(b.tabs))
	for _, t := range b.tabs {
		if !t.CachedMetadata().Closed {
			out = append(out, t)
		}
	}
	return out
}

func (b *NativeEngine) Close() {
	b.mu.Lock()
	b.closed = true
	tabs := append([]*NativeTab(nil), b.tabs...)
	b.mu.Unlock()
	for _, t := range tabs {
		_ = t.Close()
	}
}

func (b *NativeEngine) NewTabContext(ctx context.Context) (Tab, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if b.Closed() {
		return nil, fmt.Errorf("browser container closed")
	}

	b.mu.Lock()
	ver := b.appVersion
	if ver == "" {
		ver = "0.1.0"
	}
	b.mu.Unlock()

	// mygo adapter boundary: create WKWebView with Safari-compatible UserAgentSuffix.
	// Never add TrustedOrigins or Go bindings to managed browsing pages.
	view, err := b.create(ctx, mygo.WebViewOptions{
		Page: mygo.PageOptions{
			UserAgentSuffix: fmt.Sprintf("Version/17.0 Safari/605.1.15 Sable/%s", ver),
		},
	})
	if err != nil {
		return nil, err
	}

	life, cancel := context.WithCancel(context.Background())
	var nonce [16]byte
	_, _ = rand.Read(nonce[:])
	id := "webview-" + hex.EncodeToString(nonce[:])

	t := &NativeTab{
		b:         b,
		view:      view,
		closeView: view.Destroy,
		ctx:       life,
		cancel:    cancel,
		done:      make(chan struct{}),
		op:        make(chan struct{}, 1),
		wake:      make(chan struct{}, 1),
		meta: TabMetadata{
			ID:         id,
			URL:        "about:blank",
			Generation: 1,
		},
	}

	// mygo adapter boundary: wire native navigation, popup, and download callbacks.
	p := view.Page()
	p.SetWindowOpenHandler(func(req mygo.WindowOpenRequest) *mygo.WindowOptions {
		if err := ValidateNavigationURL(req.URL); err != nil {
			t.fail(err.Error())
			return nil
		}
		b.mu.Lock()
		fn := b.popup
		closed := b.closed
		b.mu.Unlock()
		if fn != nil && !closed && !t.CachedMetadata().Closed {
			go fn(id, req.URL)
		}
		return nil // Never fall back to opening the system external browser.
	})
	p.OnWillNavigate(func(e *mygo.NavigateEvent) {
		if err := ValidateNavigationURL(e.URL); err != nil {
			e.PreventDefault()
			t.fail(err.Error())
			return
		}
		t.mu.Lock()
		t.meta.Loading = true
		t.errMsg = ""
		t.mu.Unlock()
		b.notify()
	})
	p.OnDidNavigate(func(raw string) {
		t.mu.Lock()
		t.meta.URL = raw
		t.meta.Generation++
		t.mu.Unlock()
		t.refreshHistory()
		b.notify()
	})
	p.OnPageTitleUpdated(func(e *mygo.TitleEvent) {
		e.PreventDefault()
		t.mu.Lock()
		t.meta.Title = e.Title
		t.mu.Unlock()
		b.notify()
	})
	p.OnDidFinishLoad(func() {
		t.mu.Lock()
		t.meta.Loading = false
		t.mu.Unlock()
		t.refreshHistory()
		t.signal()
		b.notify()
	})
	p.OnDidFailLoad(func(e *mygo.LoadError) { t.fail(e.Description) })
	p.OnRenderProcessGone(func(reason string) { t.fail("网页进程已退出，请刷新：" + reason) })

	// mygo adapter boundary: unlock downloads with URL validation and collision-free path.
	p.OnWillDownload(func(e *mygo.DownloadEvent) {
		b.handleWillDownload(id, e)
	})
	p.OnDownloadDone(func(d *mygo.Download) {
		b.handleDownloadDone(id, d)
	})

	b.mu.Lock()
	if b.closed || ctx.Err() != nil {
		b.mu.Unlock()
		_ = t.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("browser container closed")
	}
	b.tabs = append(b.tabs, t)
	b.mu.Unlock()

	t.mu.Lock()
	t.meta.Loading = true
	t.mu.Unlock()
	if err = p.LoadURL("about:blank"); err == nil {
		initial, stop := context.WithTimeout(ctx, 30*time.Second)
		err = t.waitLoad(initial)
		stop()
	}
	if err != nil {
		_ = t.Close()
		return nil, err
	}
	b.notify()
	return t, nil
}

func (b *NativeEngine) handleWillDownload(tabID string, e *mygo.DownloadEvent) {
	if e == nil {
		return
	}
	now := time.Now()
	if b.now != nil {
		now = b.now()
	}
	if err := ValidateDownloadURL(e.URL); err != nil {
		e.PreventDefault()
		b.emitDownload(DownloadRecord{
			ID:            newDownloadID(),
			TabID:         tabID,
			URL:           e.URL,
			SuggestedName: e.SuggestedName,
			Status:        "blocked",
			Error:         err.Error(),
			At:            now,
		})
		return
	}
	dir, err := b.resolveDownloadDir()
	if err != nil {
		e.PreventDefault()
		b.emitDownload(DownloadRecord{
			ID:            newDownloadID(),
			TabID:         tabID,
			URL:           e.URL,
			SuggestedName: e.SuggestedName,
			Status:        "failed",
			Error:         err.Error(),
			At:            now,
		})
		return
	}
	targetPath, err := UniqueDownloadPath(dir, e.SuggestedName)
	if err != nil {
		e.PreventDefault()
		b.emitDownload(DownloadRecord{
			ID:            newDownloadID(),
			TabID:         tabID,
			URL:           e.URL,
			SuggestedName: e.SuggestedName,
			Status:        "failed",
			Error:         err.Error(),
			At:            now,
		})
		return
	}
	e.Path = targetPath
	b.emitDownload(DownloadRecord{
		ID:            newDownloadID(),
		TabID:         tabID,
		URL:           e.URL,
		SuggestedName: SanitizeDownloadFilename(e.SuggestedName),
		Path:          targetPath,
		Status:        "started",
		At:            now,
	})
}

func (b *NativeEngine) handleDownloadDone(tabID string, d *mygo.Download) {
	if d == nil {
		return
	}
	now := time.Now()
	if b.now != nil {
		now = b.now()
	}
	rec := DownloadRecord{
		ID:     newDownloadID(),
		TabID:  tabID,
		URL:    d.URL,
		Path:   d.Path,
		Status: "completed",
		At:     now,
	}
	if d.Err != nil {
		rec.Status = "failed"
		rec.Error = d.Err.Error()
	}
	b.emitDownload(rec)
	b.notify()
}

func newDownloadID() string {
	var raw [8]byte
	_, _ = rand.Read(raw[:])
	return "dl-" + hex.EncodeToString(raw[:])
}

type NativeTab struct {
	mu        sync.Mutex
	b         *NativeEngine
	view      *mygo.WebView
	closeView func()
	ctx       context.Context
	cancel    context.CancelFunc
	done      chan struct{}
	once      sync.Once
	op        chan struct{}
	wake      chan struct{}
	meta      TabMetadata
	errMsg    string
}

func (t *NativeTab) ID() string            { t.mu.Lock(); defer t.mu.Unlock(); return t.meta.ID }
func (t *NativeTab) Done() <-chan struct{} { return t.done }

func (t *NativeTab) CachedMetadata() TabMetadata {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.meta
}

func (t *NativeTab) State() PageState {
	t.mu.Lock()
	meta := t.meta
	errMsg := t.errMsg
	t.mu.Unlock()
	return PageState{
		Tab:              meta.ToProtocol(),
		CanBack:          meta.CanGoBack,
		CanForward:       meta.CanGoForward,
		Loading:          meta.Loading,
		Error:            errMsg,
		Retained:         meta.Retained,
		OpenedByAgent:    meta.OpenedByAgent,
		OpenedByPopup:    meta.OpenedByPopup,
		LocalPreviewPath: meta.LocalPreviewPath,
	}
}

func (t *NativeTab) signal() {
	select {
	case t.wake <- struct{}{}:
	default:
	}
}

func (t *NativeTab) fail(msg string) {
	t.mu.Lock()
	t.errMsg = msg
	t.meta.Loading = false
	t.mu.Unlock()
	t.signal()
	if t.b != nil {
		t.b.notify()
	}
}

func (t *NativeTab) refreshHistory() {
	if t.view == nil {
		return
	}
	p := t.view.Page()
	back, forward := p.CanGoBack(), p.CanGoForward()
	t.mu.Lock()
	t.meta.CanGoBack = back
	t.meta.CanGoForward = forward
	t.mu.Unlock()
}

// StopLoading interrupts any active network load immediately.
func (t *NativeTab) StopLoading() {
	if t.view != nil {
		t.view.Page().Stop()
	}
	t.mu.Lock()
	t.meta.Loading = false
	t.mu.Unlock()
	t.signal()
	if t.b != nil {
		t.b.notify()
	}
}

// CapturePage captures a raw PNG of the WKWebView viewport (works in Quiet Mode
// when hosted inside the 1x1 Clip 1280x800 background dock).
// mygo adapter boundary: delegates to mygo.WebView.CapturePage.
func (t *NativeTab) CapturePage() ([]byte, error) {
	if t.CachedMetadata().Closed {
		return nil, fmt.Errorf("tab closed")
	}
	if t.view == nil {
		return nil, fmt.Errorf("native view unavailable")
	}
	return t.view.CapturePage()
}

func (t *NativeTab) Close() error {
	destroy := false
	t.once.Do(func() {
		t.cancel()
		t.mu.Lock()
		t.meta.Closed = true
		t.meta.Loading = false
		t.mu.Unlock()
		close(t.done)
		destroy = true
	})
	// Never dispatch native destruction inside Once: a worker may be waiting
	// for the UI thread while the UI concurrently closes the whole container.
	if destroy {
		if t.closeView != nil {
			t.closeView()
		}
		if t.b != nil {
			t.b.notify()
		}
	}
	return nil
}

func (t *NativeTab) Title() (string, error) { return t.CachedMetadata().Title, nil }
func (t *NativeTab) URL() (string, error)   { return t.CachedMetadata().URL, nil }

func (t *NativeTab) Navigate(raw string) error {
	_, err := t.Execute(context.Background(), "navigate", Operation{URL: raw})
	return err
}

func (t *NativeTab) Activate() error {
	if t.CachedMetadata().Closed {
		return fmt.Errorf("tab closed")
	}
	if t.b != nil && t.b.present != nil {
		t.b.present(t.ID())
	}
	return nil
}

func (t *NativeTab) ExtractText() (string, error) {
	r, err := t.Execute(context.Background(), "extract", Operation{Format: "text"})
	return r.Text, err
}

func (t *NativeTab) Screenshot(path string) error {
	r, err := t.Execute(context.Background(), "screenshot", Operation{})
	if err != nil {
		return err
	}
	return os.WriteFile(path, r.PNG, 0600)
}

func (t *NativeTab) Execute(parent context.Context, action string, args Operation) (Result, error) {
	if err := parent.Err(); err != nil {
		return Result{}, err
	}
	select {
	case t.op <- struct{}{}:
	case <-parent.Done():
		return Result{}, parent.Err()
	case <-t.done:
		return Result{}, fmt.Errorf("tab closed")
	}
	defer func() {
		<-t.op
		if t.b != nil {
			t.b.armFocusGuard()
		}
	}()

	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	stop := context.AfterFunc(t.ctx, cancel)
	defer stop()

	if t.CachedMetadata().Closed {
		return Result{}, fmt.Errorf("tab closed")
	}
	if args.FrameID != "" {
		return Result{}, fmt.Errorf("native browser frame targeting is not supported; operate on the top-level page")
	}

	canonical := NormalizeAction(action)
	p := t.view.Page()
	r := Result{}
	var err error

	switch canonical {
	case "navigate", "back", "forward", "reload":
		if canonical == "navigate" {
			if err = ValidateNavigationURL(args.URL); err != nil {
				return Result{}, err
			}
		}
		if (canonical == "back" && !p.CanGoBack()) || (canonical == "forward" && !p.CanGoForward()) {
			return Result{}, fmt.Errorf("no %s entry", canonical)
		}
		t.mu.Lock()
		t.meta.Loading = true
		t.errMsg = ""
		t.meta.Generation++
		t.mu.Unlock()
		if t.b != nil {
			t.b.notify()
		}
		switch canonical {
		case "navigate":
			err = p.LoadURL(args.URL)
		case "back":
			p.GoBack()
		case "forward":
			p.GoForward()
		case "reload":
			p.Reload()
		}
		if err == nil {
			err = t.waitLoad(ctx)
		}
		if ctx.Err() != nil {
			p.Stop()
		}

	case "stop":
		t.StopLoading()

	case "present":
		err = t.Activate()

	case "screenshot":
		r.PNG, err = t.view.CapturePage()

	case "script":
		if len(args.Script) == 0 {
			return Result{}, fmt.Errorf("script required")
		}
		if len(args.Script) > MaxScriptLength {
			return Result{}, fmt.Errorf("script exceeds %d character limit", MaxScriptLength)
		}
		var val any
		val, err = p.EvalContext(ctx, args.Script)
		if err == nil {
			r.Value, r.Truncated = truncateScriptResult(val)
		}

	case "observe":
		args.MaxElements = clampObserveMaxElements(args.MaxElements)
		gen := t.bumpGeneration()
		var val any
		val, err = t.dom(ctx, "observe", args, gen)
		if err == nil {
			var obs Observation
			if err = remarshal(val, &obs); err == nil {
				t.syncGeneration(obs.Generation)
				r.Observation = &obs
				r.Truncated = obs.Truncated
			}
		}

	case "find":
		args.MaxResults = clampFindMaxResults(args.MaxResults)
		gen := t.bumpGeneration()
		var val any
		val, err = t.dom(ctx, "find", args, gen)
		if err == nil {
			var obs Observation
			if err = remarshal(val, &obs); err == nil {
				t.syncGeneration(obs.Generation)
				r.Observation = &obs
				r.Matched = obs.Elements
				r.Truncated = obs.Truncated
			}
		}

	case "wait_for":
		var waitRes WaitResult
		waitRes, err = t.runWaitLoop(ctx, args)
		if err == nil {
			r.Wait = &waitRes
		}

	case "act":
		_, err = t.dom(ctx, "click", args, t.CachedMetadata().Generation)
		if err == nil {
			if args.WaitKind != "" || args.Kind != "" || args.WaitValue != "" || args.Selector != "" {
				var waitRes WaitResult
				waitRes, err = t.runWaitLoop(ctx, args)
				if err == nil {
					r.Wait = &waitRes
				}
			} else if t.CachedMetadata().Loading {
				err = t.waitLoad(ctx)
			}
		}

	case "click", "fill", "press", "type", "hover", "drag", "upload":
		if (canonical == "press" || canonical == "type") && len(args.Text) > MaxPressTextLength {
			return Result{}, fmt.Errorf("text exceeds %d character limit", MaxPressTextLength)
		}
		var val any
		val, err = t.dom(ctx, canonical, args, t.CachedMetadata().Generation)
		if err == nil {
			r.Value = val
		}

	case "scroll":
		var val any
		val, err = t.dom(ctx, "scroll", args, t.CachedMetadata().Generation)
		if err == nil {
			var sr ScrollResult
			if err = remarshal(val, &sr); err == nil {
				r.ScrollResult = &sr
			}
		}

	case "extract":
		args.MaxChars = clampExtractMaxChars(args.MaxChars)
		var val any
		val, err = t.dom(ctx, "extract", args, t.CachedMetadata().Generation)
		if err == nil {
			var er ExtractResult
			if err = remarshal(val, &er); err == nil {
				r.ExtractResult = &er
				r.Text = er.Text
				r.Truncated = er.Truncated
			}
		}

	case "select_option":
		var val any
		val, err = t.dom(ctx, "select_option", args, t.CachedMetadata().Generation)
		if err == nil {
			var sr SelectOptionResult
			if err = remarshal(val, &sr); err == nil {
				r.SelectResult = &sr
			}
		}

	case "dom_action":
		var val any
		val, err = t.dom(ctx, "dom_action", args, t.CachedMetadata().Generation)
		if err == nil {
			var dr DomActionResult
			if err = remarshal(val, &dr); err == nil {
				r.DomResult = &dr
			}
		}

	default:
		err = fmt.Errorf("内置容器不支持 %s 操作", action)
	}

	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		return Result{}, err
	}
	meta := t.CachedMetadata()
	r.Tab = &meta
	return r, nil
}

func (t *NativeTab) bumpGeneration() uint64 {
	t.mu.Lock()
	t.meta.Generation++
	gen := t.meta.Generation
	t.mu.Unlock()
	return gen
}

func (t *NativeTab) syncGeneration(gen uint64) {
	if gen == 0 {
		return
	}
	t.mu.Lock()
	if gen > t.meta.Generation {
		t.meta.Generation = gen
	}
	t.mu.Unlock()
}

func (t *NativeTab) runWaitLoop(parent context.Context, args Operation) (WaitResult, error) {
	timeout := clampWaitTimeout(args.TimeoutMS)
	waitCtx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	start := time.Now()
	for {
		val, err := t.dom(waitCtx, "wait_for", args, t.CachedMetadata().Generation)
		if err != nil {
			return WaitResult{}, err
		}
		var wr WaitResult
		if err = remarshal(val, &wr); err != nil {
			return WaitResult{}, err
		}
		wr.ElapsedMS = time.Since(start).Milliseconds()
		if wr.Matched {
			return wr, nil
		}
		timer := time.NewTimer(50 * time.Millisecond)
		select {
		case <-waitCtx.Done():
			timer.Stop()
			return WaitResult{}, waitCtx.Err()
		case <-timer.C:
		}
	}
}

func (t *NativeTab) waitLoad(ctx context.Context) error {
	for {
		s := t.State()
		if !s.Loading {
			if s.Error != "" {
				return fmt.Errorf("%s", s.Error)
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.wake:
		}
	}
}

//go:embed native_dom.js
var nativeDOM string

func (t *NativeTab) dom(ctx context.Context, action string, args Operation, generation uint64) (any, error) {
	payload, err := json.Marshal(struct {
		Action     string              `json:"action"`
		Args       Operation           `json:"args"`
		Generation uint64              `json:"generation"`
		Files      []UploadFilePayload `json:"files,omitempty"`
	}{
		Action:     action,
		Args:       args,
		Generation: generation,
		Files:      args.UploadFiles,
	})
	if err != nil {
		return nil, err
	}
	// DOM output is untrusted page data, never host authority.
	// mygo adapter boundary: evaluates injected DOM helper in WKWebView page context.
	return t.view.Page().EvalContext(ctx, "return ("+nativeDOM+")("+string(payload)+")")
}

func truncateScriptResult(val any) (any, bool) {
	if val == nil {
		return nil, false
	}
	raw, err := json.Marshal(val)
	if err != nil || len(raw) <= MaxScriptResultJSON {
		return val, false
	}
	return string(raw[:MaxScriptResultJSON]), true
}

func remarshal(src any, dst any) error {
	raw, err := json.Marshal(src)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}
