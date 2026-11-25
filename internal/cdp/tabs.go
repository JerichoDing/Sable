// Tab 语义操作面（PP-08 Task 1）：多 tab（独立 chromedp Target context）
// + navigate/title/url/extract/screenshot。tab 上限 8（D-PP8d）。
//
// chromedp v0.23 泛型 API 适配：Run(ctx, action) 单 action 返回 (T, error)；
// 多步用 Do(ctx, steps...)；截图 CaptureScreenshot() 无参返回 Action[[]byte]；
// 前台激活用 page.BringToFront（tab 会话内命令，不需要 target id 转发）。
package cdp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	cdproto "github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
)

const maxTabs = 8

// Tab 是一个受控标签页（独立 Target）。
type Tab struct {
	id              string
	b               *Browser
	ctx             context.Context
	cancel          context.CancelFunc
	op              chan struct{}
	closed          atomic.Bool
	generation      atomic.Uint64
	metaMu          sync.Mutex
	meta            Metadata
	contexts        map[runtime.ExecutionContextID]string
	world           string // guarded by the operation gate, never the event listener
	worldID         runtime.ExecutionContextID
	worldGeneration uint64
	worldPrefix     string
	// Child documents share this tab's operation gate. OOPIF contexts attach
	// only after their frame is discovered under the owned page's frame tree.
	documentFrame   cdproto.FrameID
	inputRoot       *Tab
	frameParent     *Tab
	frameOOPIF      bool
	frameLoader     cdproto.LoaderID
	frameDocuments  map[cdproto.FrameID]*Tab
	closedSignal    chan struct{}
	metadataUpdates chan struct{}
}

var tabSeq int64

// NewTab 建独立标签（about:blank；WithNewWindow(false) 共享窗口——
// 用户视角是真 tab 而非新窗口）。
func (b *Browser) NewTab() (*Tab, error) {
	return b.NewTabContext(context.Background())
}

func (b *Browser) NewTabContext(ctx context.Context) (*Tab, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	browserCtx := b.context()
	if browserCtx == nil {
		return nil, fmt.Errorf("cdp: browser closed")
	}
	b.mu.Lock()
	if len(b.tabs)+b.pendingTabs >= maxTabs || b.closedLocked() {
		b.mu.Unlock()
		return nil, fmt.Errorf("cdp: tab 上限 %d", maxTabs)
	}
	b.pendingTabs++
	b.mu.Unlock()
	defer func() { b.mu.Lock(); b.pendingTabs--; b.mu.Unlock() }()
	// Agent creation must not steal the user's selected tab. User UI explicitly
	// calls Activate after creating its own tab. Site isolation stays enabled.
	background, newWindow := true, b.headless
	created, err := cdproto.Call(ctx, chromedp.FromContext(browserCtx).Browser, target.CreateTarget, target.CreateTargetParams{URL: "about:blank", Background: &background, NewWindow: &newWindow})
	if err != nil {
		return nil, err
	}
	tctx, tcancel := chromedp.NewContext(browserCtx, chromedp.WithTargetID(created.TargetID))
	t := &Tab{
		id:              fmt.Sprintf("t%d", atomic.AddInt64(&tabSeq, 1)),
		b:               b,
		ctx:             tctx,
		cancel:          tcancel,
		op:              make(chan struct{}, 1),
		contexts:        map[runtime.ExecutionContextID]string{},
		closedSignal:    make(chan struct{}),
		metadataUpdates: make(chan struct{}, 1),
	}
	// 建立 Target 会话：会话绑定首个 Run 的 context——不能用带超时的
	// 子 ctx（取消会拆掉 Target 连接，后续操作全挂；同 Browser 预热
	// 的坑）。看门狗只兜底错误路径，成功路径用 tctx 本身。
	done := make(chan error, 1)
	go func() {
		_, err := chromedp.Run(tctx, chromedp.Navigate("about:blank"))
		done <- err
	}()
	watch, wc := context.WithTimeout(ctx, 15*time.Second)
	defer wc()
	select {
	case err := <-done:
		if err != nil {
			tcancel()
			return nil, fmt.Errorf("cdp: new tab: %w", err)
		}
	case <-watch.Done():
		tcancel()
		return nil, fmt.Errorf("cdp: new tab: %w", watch.Err())
	}
	t.generation.Store(1)
	t.meta = Metadata{ID: t.id, URL: "about:blank"}
	if err := chromedp.Listen(tctx, t.onEvent); err != nil {
		tcancel()
		return nil, err
	}
	// Browser target info keeps native UI metadata current after the user
	// navigates or a page changes its title without an Agent operation.
	if err := chromedp.ListenBrowser(tctx, func(ev any) {
		e, ok := ev.(*target.EventTargetInfoChanged)
		if !ok || e.TargetInfo == nil || e.TargetInfo.TargetID != created.TargetID {
			return
		}
		t.requestMetadata()
	}); err != nil {
		tcancel()
		return nil, err
	}
	detached, err := chromedp.Detached(tctx)
	if err != nil {
		tcancel()
		return nil, err
	}
	go func() {
		select {
		case <-detached:
		case <-tctx.Done():
		}
		t.closed.Store(true)
		b.removeTab(t)
		close(t.closedSignal)
		t.cancel()
	}()
	b.mu.Lock()
	if b.closedLocked() || t.closed.Load() {
		b.mu.Unlock()
		tcancel()
		return nil, fmt.Errorf("cdp: browser closed")
	}
	b.tabs = append(b.tabs, t)
	b.mu.Unlock()
	go t.watchMetadata()
	t.requestMetadata()
	return t, nil
}

// ID 是本地标识（非 CDP target id）。
func (t *Tab) ID() string            { return t.id }
func (t *Tab) Done() <-chan struct{} { return t.closedSignal }

// Navigate does not steal the user's selected tab. Only Activate presents it.
func (t *Tab) Navigate(url string) error {
	_, err := t.Execute(context.Background(), "navigate", Operation{URL: url})
	return err
}

// Title 当前页标题。
func (t *Tab) Title() (string, error) {
	ctx, cancel := context.WithTimeout(t.ctx, 10*time.Second)
	defer cancel()
	return chromedp.Run(ctx, chromedp.Title())
}

// URL 当前页 URL。
func (t *Tab) URL() (string, error) {
	ctx, cancel := context.WithTimeout(t.ctx, 10*time.Second)
	defer cancel()
	return chromedp.Run(ctx, chromedp.Location())
}

// ExtractText 提取 body innerText（D-PP8c：首版无选择器）。
func (t *Tab) ExtractText() (string, error) {
	r, err := t.Execute(context.Background(), "extract", Operation{})
	return r.Text, err
}

// Screenshot 视口截图（非全页，首版）落盘 path。
func (t *Tab) Screenshot(path string) error {
	r, err := t.Execute(context.Background(), "screenshot", Operation{})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, r.PNG, 0o644)
}

// Activate explicitly presents the tab; background operations do not call it.
func (t *Tab) Activate() error {
	_, err := t.Execute(context.Background(), "present", Operation{})
	return err
}

// Close 关闭标签（幂等；从 Browser 注销）。cancel 语义即关 tab
// （chromedp 默认 cancel 关闭其创建的 target）。
func (t *Tab) Close() error {
	if t.closed.CompareAndSwap(false, true) {
		t.b.removeTab(t)
		t.cancel()
	}
	return nil
}

// --- Browser 侧 tab 管理 ---

func (b *Browser) addTab(t *Tab) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.tabs = append(b.tabs, t)
}

func (b *Browser) removeTab(t *Tab) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i, x := range b.tabs {
		if x == t {
			b.tabs = append(b.tabs[:i], b.tabs[i+1:]...)
			return
		}
	}
}

// Tabs 返回当前 tab 列表快照。
func (b *Browser) Tabs() []*Tab {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closedLocked() {
		return nil
	}
	out := make([]*Tab, len(b.tabs))
	copy(out, b.tabs)
	return out
}

func (t *Tab) requestMetadata() {
	if t.metadataUpdates != nil {
		select {
		case t.metadataUpdates <- struct{}{}:
		default:
		}
	}
}
func (t *Tab) watchMetadata() {
	for {
		select {
		case <-t.ctx.Done():
			return
		case <-t.metadataUpdates:
			ctx, cancel := context.WithTimeout(t.ctx, 5*time.Second)
			t.refreshMetadata(ctx)
			cancel()
		}
	}
}

// Runs outside socket listeners and rendering. A navigation cannot apply the
// previous document's title after a newer frame event invalidated its generation.
func (t *Tab) refreshMetadata(ctx context.Context) {
	generation := t.generation.Load()
	m, err := chromedp.Run(ctx, chromedp.Evaluate[struct {
		Title string `json:"title"`
		URL   string `json:"url"`
	}]("({title:document.title,url:location.href})"))
	if err != nil {
		return
	}
	t.metaMu.Lock()
	if generation != t.generation.Load() {
		t.metaMu.Unlock()
		return
	}
	changed := t.meta.Title != m.Title || t.meta.URL != m.URL
	t.meta.Title, t.meta.URL = m.Title, m.URL
	t.metaMu.Unlock()
	if changed {
		t.b.changed()
	}
}
