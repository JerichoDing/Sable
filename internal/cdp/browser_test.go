package cdp

import (
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
	"strings"
	"testing"
	"time"
)

// TestBrowserLifecycle headless 全生命周期：启动→导航→标题→关闭（幂等）。
func TestBrowserLifecycle(t *testing.T) {
	if _, err := FindChrome(); err != nil {
		t.Skip(err.Error())
	}
	b, err := Launch(true)
	if err != nil {
		t.Fatalf("launch: %v", err)
	}
	defer b.Close()
	server := browserFixture(t)
	if !b.Headless() {
		t.Fatal("want headless")
	}
	if err := b.Open(server.URL); err != nil {
		t.Fatalf("open: %v", err)
	}
	title, err := b.Title()
	if err != nil {
		t.Fatalf("title: %v", err)
	}
	if !strings.Contains(title, "Example") {
		t.Fatalf("title: %q", title)
	}
	b.Close() // 幂等
	b.Close()
	if err := b.Open(server.URL); err == nil {
		t.Fatal("open after close must fail")
	}
}

func TestExternalBrowserCloseAndUserNavigationMetadata(t *testing.T) {
	b, err := Launch(true)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	tab, err := b.NewTab()
	if err != nil {
		t.Fatal(err)
	}
	server := browserFixture(t)
	changed := make(chan struct{}, 16)
	b.SetOnChanged(func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	})
	// This is the user's navigation path: it bypasses Tab.Execute's metadata refresh.
	if _, err = chromedp.Call(tab.ctx, page.Navigate, page.NavigateParams{URL: server.URL}); err != nil {
		t.Fatal(err)
	}
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	for !strings.Contains(tab.CachedMetadata().Title, "Example") {
		select {
		case <-changed:
		case <-deadline.C:
			t.Fatalf("user navigation metadata: %+v", tab.CachedMetadata())
		}
	}
	// Closing Chrome itself must mark every owned tab closed, not just lose RPCs.
	if err := chromedp.FromContext(b.browserCtx).Browser.Process().Kill(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-tab.Done():
	case <-time.After(5 * time.Second):
		t.Fatalf("external Chrome close did not detach tab; closed=%v browserCtx=%v tabCtx=%v", b.Closed(), b.browserCtx.Err(), tab.ctx.Err())
	}
	if !b.Closed() || !tab.CachedMetadata().Closed || len(b.Tabs()) != 0 {
		t.Fatal("closed browser retained live UI targets")
	}
	if _, err = b.NewTab(); err == nil {
		t.Fatal("closed browser accepted new tab")
	}
}
