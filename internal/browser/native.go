package browser

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"mygo-pilot/internal/cdp"
)

// NativeEngine creates real child WebViews of the app window. It never launches
// or attaches to a separately installed browser. The locked MyGo API uses the
// app's WebKit data store; it does not expose per-workspace storage partitions.
type NativeEngine struct {
	mu      sync.Mutex
	create  func(mygo.WebViewOptions) (*mygo.WebView, error)
	tabs    []*NativeTab
	closed  bool
	changed func()
	popup   func(string, string)
	present func(string)
}

func NewNativeEngine(create func(mygo.WebViewOptions) (*mygo.WebView, error), present func(string)) *NativeEngine {
	return &NativeEngine{create: create, present: present}
}
func (b *NativeEngine) SetOnChanged(fn func()) { b.mu.Lock(); b.changed = fn; b.mu.Unlock() }
func (b *NativeEngine) SetPopupHandler(fn func(string, string)) {
	b.mu.Lock()
	b.popup = fn
	b.mu.Unlock()
}
func (b *NativeEngine) notify() {
	b.mu.Lock()
	fn := b.changed
	b.mu.Unlock()
	if fn != nil {
		fn()
	}
}
func (b *NativeEngine) Closed() bool { b.mu.Lock(); defer b.mu.Unlock(); return b.closed }
func (b *NativeEngine) Tabs() []Tab {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := []Tab{}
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
	// Install handlers before loading any remote page. No trusted-origin wildcard
	// or Go bindings are added to this page.
	view, err := b.create(mygo.WebViewOptions{})
	if err != nil {
		return nil, err
	}
	life, cancel := context.WithCancel(context.Background())
	var nonce [16]byte
	_, _ = rand.Read(nonce[:])
	id := "webview-" + hex.EncodeToString(nonce[:])
	t := &NativeTab{b: b, view: view, closeView: view.Destroy, ctx: life, cancel: cancel, done: make(chan struct{}), op: make(chan struct{}, 1), wake: make(chan struct{}, 1), state: PageState{Tab: cdp.Metadata{ID: id, URL: "about:blank", Generation: 1}}}
	p := view.Page()
	p.SetWindowOpenHandler(func(req mygo.WindowOpenRequest) *mygo.WindowOptions {
		if err := nativeURL(req.URL); err != nil {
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
		return nil // Never use MyGo's default external-browser fallback.
	})
	p.OnWillNavigate(func(e *mygo.NavigateEvent) {
		if err := nativeURL(e.URL); err != nil {
			e.PreventDefault()
			t.fail(err.Error())
			return
		}
		t.mu.Lock()
		t.state.Loading = true
		t.state.Error = ""
		t.mu.Unlock()
		b.notify()
	})
	p.OnDidNavigate(func(raw string) {
		t.mu.Lock()
		t.state.Tab.URL = raw
		t.state.Tab.Generation++
		t.mu.Unlock()
		t.refreshHistory()
		b.notify()
	})
	p.OnPageTitleUpdated(func(e *mygo.TitleEvent) {
		e.PreventDefault()
		t.mu.Lock()
		t.state.Tab.Title = e.Title
		t.mu.Unlock()
		b.notify()
	})
	p.OnDidFinishLoad(func() {
		t.mu.Lock()
		t.state.Loading = false
		t.mu.Unlock()
		t.refreshHistory()
		t.signal()
		b.notify()
	})
	p.OnDidFailLoad(func(e *mygo.LoadError) { t.fail(e.Description) })
	p.OnRenderProcessGone(func(reason string) { t.fail("网页进程已退出，请刷新：" + reason) })
	// The current framework cannot cancel an in-progress native download. Do not
	// silently save arbitrary page downloads outside the service's artifact scope.
	p.OnWillDownload(func(e *mygo.DownloadEvent) { e.PreventDefault(); t.fail("内置容器暂不支持文件下载") })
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
	t.state.Loading = true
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
	state     PageState
}

func (t *NativeTab) ID() string                   { t.mu.Lock(); defer t.mu.Unlock(); return t.state.Tab.ID }
func (t *NativeTab) Done() <-chan struct{}        { return t.done }
func (t *NativeTab) State() PageState             { t.mu.Lock(); defer t.mu.Unlock(); return t.state }
func (t *NativeTab) CachedMetadata() cdp.Metadata { return t.State().Tab }
func (t *NativeTab) signal() {
	select {
	case t.wake <- struct{}{}:
	default:
	}
}
func (t *NativeTab) fail(msg string) {
	t.mu.Lock()
	t.state.Error = msg
	t.state.Loading = false
	t.mu.Unlock()
	t.signal()
	t.b.notify()
}
func (t *NativeTab) refreshHistory() {
	back, forward := t.view.Page().CanGoBack(), t.view.Page().CanGoForward()
	t.mu.Lock()
	t.state.CanBack, t.state.CanForward = back, forward
	t.mu.Unlock()
}
func (t *NativeTab) Close() error {
	destroy := false
	t.once.Do(func() {
		t.cancel()
		t.mu.Lock()
		t.state.Tab.Closed = true
		t.state.Loading = false
		t.mu.Unlock()
		close(t.done)
		destroy = true
	})
	// Never dispatch native destruction inside Once: a worker may be waiting
	// for the UI thread while the UI concurrently closes the whole container.
	if destroy {
		t.closeView()
		t.b.notify()
	}
	return nil
}

func (t *NativeTab) Title() (string, error) { return t.CachedMetadata().Title, nil }
func (t *NativeTab) URL() (string, error)   { return t.CachedMetadata().URL, nil }
func (t *NativeTab) Navigate(raw string) error {
	_, err := t.Execute(context.Background(), "navigate", cdp.Operation{URL: raw})
	return err
}
func (t *NativeTab) Activate() error {
	if t.CachedMetadata().Closed {
		return fmt.Errorf("tab closed")
	}
	if t.b.present != nil {
		t.b.present(t.ID())
	}
	return nil
}
func (t *NativeTab) ExtractText() (string, error) {
	r, err := t.Execute(context.Background(), "extract", cdp.Operation{})
	return r.Text, err
}
func (t *NativeTab) Screenshot(path string) error {
	r, err := t.Execute(context.Background(), "screenshot", cdp.Operation{})
	if err != nil {
		return err
	}
	return os.WriteFile(path, r.PNG, 0600)
}
func (t *NativeTab) Download(context.Context, cdp.Operation) (cdp.Download, error) {
	return cdp.Download{}, fmt.Errorf("native browser downloads are not supported by this container yet")
}
func nativeURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (raw != "about:blank" && (u.Scheme != "http" && u.Scheme != "https" || u.Host == "")) || u.User != nil {
		return fmt.Errorf("只支持 HTTP(S) 网址和 about:blank；本地文件请使用预览")
	}
	return nil
}
func (t *NativeTab) Execute(parent context.Context, action string, args cdp.Operation) (cdp.Result, error) {
	if err := parent.Err(); err != nil {
		return cdp.Result{}, err
	}
	select {
	case t.op <- struct{}{}:
	case <-parent.Done():
		return cdp.Result{}, parent.Err()
	case <-t.done:
		return cdp.Result{}, fmt.Errorf("tab closed")
	}
	defer func() { <-t.op }()
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	stop := context.AfterFunc(t.ctx, cancel)
	defer stop()
	if t.CachedMetadata().Closed {
		return cdp.Result{}, fmt.Errorf("tab closed")
	}
	if args.FrameID != "" {
		return cdp.Result{}, fmt.Errorf("native browser frame targeting is not supported; operate on the top-level page")
	}
	p := t.view.Page()
	r := cdp.Result{}
	var err error
	switch action {
	case "navigate", "back", "forward", "reload":
		if action == "navigate" {
			if err = nativeURL(args.URL); err != nil {
				return r, err
			}
		}
		if action == "back" && !p.CanGoBack() || action == "forward" && !p.CanGoForward() {
			return r, fmt.Errorf("no %s entry", action)
		}
		t.mu.Lock()
		t.state.Loading = true
		t.state.Error = ""
		t.mu.Unlock()
		t.b.notify()
		switch action {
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
		p.Stop()
		t.mu.Lock()
		t.state.Loading = false
		t.mu.Unlock()
		t.b.notify()
	case "present":
		err = t.Activate()
	case "screenshot":
		r.PNG, err = t.view.CapturePage()
	case "script":
		if len(args.Script) > 100000 {
			return r, fmt.Errorf("script too large")
		}
		r.Value, err = p.EvalContext(ctx, args.Script)
	case "observe", "find", "wait", "extract", "click", "fill", "select", "scroll":
		for {
			var value any
			value, err = t.dom(ctx, action, args)
			if err != nil {
				break
			}
			if action == "extract" {
				r.Text, _ = value.(string)
			} else if action == "observe" || action == "find" || action == "wait" {
				raw, _ := json.Marshal(value)
				r.Observation = &cdp.Observation{}
				err = json.Unmarshal(raw, r.Observation)
			}
			if err != nil || action != "wait" || len(r.Observation.Elements) > 0 {
				break
			}
			timer := time.NewTimer(50 * time.Millisecond)
			select {
			case <-ctx.Done():
				err = ctx.Err()
			case <-timer.C:
			}
			timer.Stop()
			if err != nil {
				break
			}
		}
	default:
		err = fmt.Errorf("内置容器暂不支持 Agent 的 %s 操作；请在网页中手动操作", action)
	}
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		return cdp.Result{}, err
	}
	r.Tab = t.CachedMetadata()
	return r, nil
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

func (t *NativeTab) dom(ctx context.Context, action string, args cdp.Operation) (any, error) {
	s := t.CachedMetadata()
	payload, _ := json.Marshal(struct {
		Action string        `json:"action"`
		Args   cdp.Operation `json:"args"`
		Key    string        `json:"key"`
	}{action, args, fmt.Sprintf("%s:%d", s.ID, s.Generation)})
	// DOM output is untrusted page data, never host authority. MyGo Eval does not
	// expose an isolated-world API; unlike the legacy CDP adapter, this helper does
	// not promise isolated JavaScript or trusted hardware events.
	return t.view.Page().EvalContext(ctx, "return ("+nativeDOM+")("+string(payload)+")")
}
