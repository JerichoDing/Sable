package app

import (
	"context"
	"fmt"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/cdp"
	"mygo-pilot/internal/theme"
)

type blockingBrowserTab struct {
	fakeTab
	started chan struct{}
}

func (t *blockingBrowserTab) Execute(ctx context.Context, _ string, _ cdp.Operation) (cdp.Result, error) {
	t.started <- struct{}{}
	<-ctx.Done()
	return cdp.Result{}, ctx.Err()
}

func TestBrowserStopAndCloseCancelPendingWorkWithoutSelectingAnotherTab(t *testing.T) {
	resetBrowserUI()
	a := newDialogTestApp()
	a.nav = "browser"
	tab := &blockingBrowserTab{fakeTab: fakeTab{id: "working", title: "Working"}, started: make(chan struct{}, 2)}
	a.browserOverride = &fakeBrowser{tabs: []TabAPI{tab, &fakeTab{id: "other", title: "Other"}}}
	a.setActiveTab(tab.ID())
	tt := ui.NewTester(a.view, theme.WindowWidth, theme.WindowHeight)
	tt.Frame()
	start := func() {
		t.Helper()
		if err := tt.Click("browser-reload"); err != nil {
			t.Fatal(err)
		}
		select {
		case <-tab.started:
		case <-time.After(5 * time.Second):
			t.Fatal("reload did not start")
		}
		tt.Frame()
	}
	start()
	if err := tt.Click("browser-stop"); err != nil {
		t.Fatal(err)
	}
	waitBrowserUI(t, tt, func() bool { return !browserBusy() && browserStateReadErr() == "操作已停止" })
	start()
	if err := tt.Click("browser-tab-close-working"); err != nil {
		t.Fatal(err)
	}
	waitBrowserUI(t, tt, func() bool { return !browserBusy() && a.activeTabID() == "" })
	if a.activeTab(a.existingBrowser()) != nil {
		t.Fatal("closed tab silently replaced")
	}
	if err := browserStateReadErr(); err != "" {
		t.Fatalf("old canceled operation overwrote close result: %s", err)
	}
}

// A real browser page must render from metadata even when CDP is busy. Any
// synchronous query here would block the window for the command timeout.
type cachedBrowserTab struct{ fakeTab }

func (t *cachedBrowserTab) CachedMetadata() cdp.Metadata {
	return cdp.Metadata{ID: "cached", Title: "Cached title", URL: "https://cached.test/"}
}
func (t *cachedBrowserTab) Title() (string, error) { panic("UI queried Chrome title") }
func (t *cachedBrowserTab) URL() (string, error)   { panic("UI queried Chrome URL") }

func TestBrowserRenderUsesCachedMetadata(t *testing.T) {
	resetBrowserUI()
	a := newDialogTestApp()
	a.nav = "browser"
	a.browserOverride = &fakeBrowser{tabs: []TabAPI{&cachedBrowserTab{fakeTab: fakeTab{id: "cached"}}}}
	tt := ui.NewTester(a.view, theme.WindowWidth, theme.WindowHeight)
	tt.Frame()
	if _, ok := tt.Find("browser-tab-activate-cached"); !ok {
		t.Fatal("cached browser tab was not rendered")
	}
}

// fakeTab 是 TabAPI 测试替身。
type fakeTab struct {
	mu     sync.RWMutex
	id     string
	title  string
	url    string
	closed bool
}

func (f *fakeTab) ID() string {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.id
}
func (f *fakeTab) Navigate(u string) error {
	f.mu.Lock()
	f.url = u
	f.mu.Unlock()
	return nil
}
func (f *fakeTab) Title() (string, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.title, nil
}
func (f *fakeTab) URL() (string, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.url, nil
}
func (f *fakeTab) ExtractText() (string, error) { return "页面文本内容 ABC", nil }
func (f *fakeTab) Screenshot(p string) error    { return nil }
func (f *fakeTab) Activate() error              { return nil }
func (f *fakeTab) Close() error {
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
	return nil
}

// fakeBrowser 是 BrowserAPI 测试替身。
type fakeBrowser struct {
	mu   sync.Mutex
	tabs []TabAPI
}

func (f *fakeBrowser) NewTab() (TabAPI, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t := &fakeTab{id: fmt.Sprintf("f%d", len(f.tabs)+1), title: "新页"}
	f.tabs = append(f.tabs, t)
	return t, nil
}
func (f *fakeBrowser) Tabs() []TabAPI {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]TabAPI{}, f.tabs...)
}
func (f *fakeBrowser) Close() {}

// TestBrowserPageTabs 浏览器页：tab 列表/切换/关闭（PP-08 Task 2）。
func TestBrowserPageTabs(t *testing.T) {
	resetBrowserUI()
	a := newDialogTestApp()
	a.nav = "browser"
	fb := &fakeBrowser{}
	t1, _ := fb.NewTab()
	t1.(*fakeTab).title = "Example"
	t1.(*fakeTab).url = "https://example.com"
	// Inject the fake before any browser action; rendering never launches Chrome.
	a.browserOverride = fb

	tt := ui.NewTester(a.view, theme.WindowWidth, theme.WindowHeight)
	tt.Frame()
	if !tt.HasText("Example") {
		t.Fatal("tab 列表未渲染")
	}
	// 切换按钮存在；关闭生效。
	if _, ok := tt.Find("browser-tab-activate-f1"); !ok {
		t.Fatal("切换按钮缺失")
	}
	if err := tt.Click("browser-tab-close-f1"); err != nil {
		t.Fatalf("关闭失败：%v", err)
	}
	waitBrowserUI(t, tt, func() bool {
		t1.(*fakeTab).mu.RLock()
		closed := t1.(*fakeTab).closed
		t1.(*fakeTab).mu.RUnlock()
		return closed && !browserBusy()
	})
}

// TestBrowserPageOpenAndExtract 打开 + 提取。
func TestBrowserPageOpenAndExtract(t *testing.T) {
	resetBrowserUI()
	a := newDialogTestApp()
	a.nav = "browser"
	fb := &fakeBrowser{}
	a.browserOverride = fb
	tt := ui.NewTester(a.view, theme.WindowWidth, theme.WindowHeight)
	tt.Frame()

	// 地址栏输入 + 打开（自动建 tab）。
	if err := tt.Click("browser-url"); err != nil {
		t.Fatal(err)
	}
	tt.Type("https://example.org")
	if err := tt.Click("browser-open"); err != nil {
		t.Fatalf("打开失败：%v", err)
	}
	// 异步导航（goroutine）。
	waitBrowserUI(t, tt, func() bool {
		tabs := fb.Tabs()
		if len(tabs) == 0 {
			return false
		}
		u, _ := tabs[0].URL()
		return u == "https://example.org" && !browserBusy()
	})

	// 提取。
	if err := tt.Click("browser-extract"); err != nil {
		t.Fatal(err)
	}
	waitBrowserUI(t, tt, func() bool { return tt.HasText("页面文本内容 ABC") && !browserBusy() })
}

func waitBrowserUI(t *testing.T, tt *ui.Tester, condition func() bool) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		tt.Frame()
		if condition() {
			return
		}
		select {
		case <-deadline:
			t.Fatal("browser UI did not settle")
		default:
			runtime.Gosched()
		}
	}
}

func resetBrowserUI() {
	browserDraft = ""
	browserStateWrite(func(v *browserPageState) { *v = browserPageState{} })
}
