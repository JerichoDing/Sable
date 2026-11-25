// Package cdp 是托管浏览器（R-M3.5）：chromedp 驱动本机 Chrome。
// 保持同一 Chrome 实例的页面与登录状态；原生工作面板也显示这份页面。
// headless 模式供自动化。Chrome 缺失时 FindChrome 报错。
package cdp

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	cdpBrowser "github.com/chromedp/cdproto/browser"
	cdproto "github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/chromedp"
)

// Browser 是一个受控 Chrome 实例（多窗口共享一个浏览器进程）。
type Browser struct {
	allocCtx     context.CancelFunc
	browserCtx   context.Context
	bcancel      context.CancelFunc
	headless     bool
	mu           sync.Mutex
	tabs         []*Tab
	pendingTabs  int
	downloadGate chan struct{}
	downloadDirs []string
	downloadSink *downloadSink
	onChanged    func()
}

// FindChrome 定位 Chrome/Chromium 可执行文件（找不到返回错误）。
func FindChrome() (string, error) {
	paths := []string{
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		"/Applications/Chromium.app/Contents/MacOS/Chromium",
		"google-chrome", "chromium", "chromium-browser",
	}
	for _, root := range []string{os.Getenv("LOCALAPPDATA"), os.Getenv("PROGRAMFILES"), os.Getenv("PROGRAMFILES(X86)")} {
		if root != "" {
			paths = append(paths, filepath.Join(root, "Google", "Chrome", "Application", "chrome.exe"), filepath.Join(root, "Chromium", "Application", "chrome.exe"))
		}
	}
	for _, p := range paths {
		if _, err := exec.LookPath(p); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("cdp: 未找到 Chrome/Chromium（托管浏览器需要本机安装）")
}

// Launch 启动受控浏览器（headless=false 为用户可见窗口）。
func Launch(headless bool) (*Browser, error) {
	return LaunchContext(context.Background(), headless)
}

// LaunchContext cancels startup without tying the browser lifetime to one run.
// The allocator creates a private temporary profile; daily Chrome is untouched.
func LaunchContext(ctx context.Context, headless bool) (*Browser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	exe, err := FindChrome()
	if err != nil {
		return nil, err
	}
	// Keep normal browser security defaults in the user-shared window.
	output := &startupOutput{}
	opts := []chromedp.ExecAllocatorOption{chromedp.NoFirstRun, chromedp.NoDefaultBrowserCheck, chromedp.ExecPath(exe), chromedp.CombinedOutput(output)}
	if headless {
		opts = append(opts, chromedp.Headless)
		// Offline headless fixtures use disposable profiles and an isolated
		// HOME. macOS otherwise tries to create a login-keychain entry and
		// waits on an authentication dialog before opening the CDP endpoint.
		// Keep the visible user browser's normal credential storage unchanged.
		if runtime.GOOS == "darwin" {
			opts = append(opts, chromedp.Flag("use-mock-keychain", true))
		}
	} else {
		opts = append(opts, chromedp.VisibleWindow)
	}
	allocCtx, cancel := chromedp.NewExecAllocator(context.Background(), opts...)
	bctx, bcancel := chromedp.NewContext(allocCtx)
	b := &Browser{allocCtx: cancel, browserCtx: bctx, bcancel: bcancel, headless: headless, downloadGate: make(chan struct{}, 1)}
	// 预热浏览器进程。注意：chromedp 的会话绑定首个 Run 的 context，
	// 预热不能用带超时的子 context（其取消会拆掉整个连接）——用
	// browserCtx 本身 + 外层看门狗兜底。
	watch, wcancel := context.WithTimeout(ctx, 15*time.Second)
	defer wcancel()
	done := make(chan error, 1)
	var connected atomic.Bool
	go func() {
		if _, err := chromedp.CallBrowser(bctx, cdpBrowser.GetVersion, cdproto.Empty{}); err != nil {
			done <- err
			return
		}
		connected.Store(true)
		_, err := chromedp.Run(bctx, chromedp.Navigate("about:blank"))
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			b.Close()
			return nil, fmt.Errorf("cdp: 启动 Chrome 失败: %w%s", err, output.diagnostic())
		}
	case <-watch.Done():
		b.Close()
		stage := "连接调试端点"
		if connected.Load() {
			stage = "初始化页面"
		}
		return nil, fmt.Errorf("cdp: 启动 Chrome（%s）: %w%s", stage, watch.Err(), output.diagnostic())
	}
	if err := b.initDownloads(watch); err != nil {
		b.Close()
		return nil, fmt.Errorf("cdp: configure downloads: %w", err)
	}
	output.stop()
	go func() {
		select {
		case <-bctx.Done():
		case <-chromedp.FromContext(bctx).Browser.LostConnection:
		}
		b.Close()
		b.changed()
	}()
	return b, nil
}

// Keep bounded startup diagnostics only. Never retain page/process output once
// the browser is usable, and omit the private DevTools WebSocket endpoint.
type startupOutput struct {
	mu      sync.Mutex
	text    string
	stopped bool
}

func (o *startupOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.stopped {
		o.text += string(p)
		if len(o.text) > 4096 {
			o.text = o.text[len(o.text)-4096:]
		}
	}
	return len(p), nil
}
func (o *startupOutput) stop() { o.mu.Lock(); o.stopped = true; o.text = ""; o.mu.Unlock() }
func (o *startupOutput) diagnostic() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	var lines []string
	for _, line := range strings.Split(o.text, "\n") {
		if strings.Contains(line, "DevTools listening") {
			lines = append(lines, "调试端点已就绪")
			continue
		}
		if line != "" && !strings.Contains(line, "DevTools listening") {
			lines = append(lines, line)
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "\nChrome: " + strings.Join(lines, "\n")
}

// Open 打开一个 URL（当前活动标签导航）。
func (b *Browser) Open(url string) error {
	browserCtx := b.context()
	if browserCtx == nil {
		return fmt.Errorf("cdp: browser closed")
	}
	cctx, ccancel := context.WithTimeout(browserCtx, 30*time.Second)
	defer ccancel()
	_, err := chromedp.Run(cctx, chromedp.Navigate(url))
	return err
}

// context 返回当前浏览器 context（Close 后为 nil）。
func (b *Browser) context() context.Context {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closedLocked() {
		return nil
	}
	return b.browserCtx
}

// Title 返回当前页标题。
func (b *Browser) Title() (string, error) {
	browserCtx := b.context()
	if browserCtx == nil {
		return "", fmt.Errorf("cdp: browser closed")
	}
	cctx, ccancel := context.WithTimeout(browserCtx, 10*time.Second)
	defer ccancel()
	return chromedp.Run(cctx, chromedp.Title())
}

// Headless 报告运行模式。
func (b *Browser) Headless() bool { return b.headless }

// Close 关闭浏览器与底层进程（幂等）。
func (b *Browser) Close() {
	b.mu.Lock()
	bcancel, acancel := b.bcancel, b.allocCtx
	b.bcancel, b.allocCtx = nil, nil
	b.tabs = nil
	dirs := b.downloadDirs
	b.downloadDirs = nil
	b.mu.Unlock()
	if bcancel != nil {
		bcancel()
	}
	if acancel != nil {
		acancel()
	}
	for _, dir := range dirs {
		_ = os.RemoveAll(dir)
	}
}

// Closed includes a crashed/externally closed Chrome, not only host Close.
func (b *Browser) Closed() bool { b.mu.Lock(); defer b.mu.Unlock(); return b.closedLocked() }
func (b *Browser) closedLocked() bool {
	if b.bcancel == nil || b.browserCtx.Err() != nil {
		return true
	}
	native := chromedp.FromContext(b.browserCtx)
	if native != nil && native.Browser != nil {
		select {
		case <-native.Browser.LostConnection:
			return true
		default:
		}
	}
	return false
}
func (b *Browser) SetOnChanged(fn func()) { b.mu.Lock(); b.onChanged = fn; b.mu.Unlock() }
func (b *Browser) changed() {
	b.mu.Lock()
	fn := b.onChanged
	b.mu.Unlock()
	if fn != nil {
		fn()
	}
}
