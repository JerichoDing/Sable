// R-M3.5 CDP spike：验证 chromedp 在本机（真实 Chrome）的可用性。
// Chrome 缺失时 skip。
package cdp

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

func chromePath(t *testing.T) string {
	t.Helper()
	for _, p := range []string{
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		"google-chrome", "chromium",
	} {
		if _, err := exec.LookPath(p); err == nil {
			return p
		}
	}
	t.Skip("no Chrome/Chromium found")
	return ""
}

// TestSpikeHeadless：headless 启动 → 打开 example.com → 标题 + 截图。
func TestSpikeHeadless(t *testing.T) {
	exe := chromePath(t)
	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.ExecPath(exe),
		chromedp.Headless,
	)
	ctx, cancel := chromedp.NewExecAllocator(context.Background(), opts...)
	defer cancel()
	bctx, bcancel := chromedp.NewContext(ctx)
	defer bcancel()
	cctx, ccancel := context.WithTimeout(bctx, 40*time.Second)
	defer ccancel()

	if _, err := chromedp.Run(cctx, chromedp.Navigate("https://example.com")); err != nil {
		t.Fatalf("navigate: %v", err)
	}
	title, err := chromedp.Run(cctx, chromedp.Title())
	if err != nil {
		t.Fatalf("title: %v", err)
	}
	if title == "" {
		t.Fatal("empty title")
	}
	shot, err := chromedp.Run(cctx, chromedp.FullScreenshot(80))
	if err != nil {
		t.Fatalf("screenshot: %v", err)
	}
	if err := os.WriteFile("/tmp/cdp-spike.png", shot, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("title=%q screenshot=%dB → /tmp/cdp-spike.png", title, len(shot))
}
