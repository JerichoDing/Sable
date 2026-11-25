package cdp

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// TestTabsLifecycle 多 tab：建→导航→标题/URL→提取→截图→上限→关闭。
func TestTabsLifecycle(t *testing.T) {
	if _, err := FindChrome(); err != nil {
		t.Skip(err.Error())
	}
	b, err := Launch(true)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	server := browserFixture(t)

	// 建两个 tab。
	t1, err := b.NewTab()
	if err != nil {
		t.Fatal(err)
	}
	t2, err := b.NewTab()
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Tabs()) != 2 {
		t.Fatalf("tab 数：%d", len(b.Tabs()))
	}

	// 各自导航（隔离）。
	if err := t1.Navigate(server.URL); err != nil {
		t.Fatal(err)
	}
	if err := t2.Navigate(server.URL + "/?t2"); err != nil {
		t.Fatal(err)
	}
	u1, err := t1.URL()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(u1, server.URL) || strings.Contains(u1, "t2") {
		t.Fatalf("t1 URL 串扰：%s", u1)
	}
	title, err := t1.Title()
	if err != nil || !strings.Contains(title, "Example") {
		t.Fatalf("t1 标题：%q %v", title, err)
	}

	// 提取文本。
	text, err := t1.ExtractText()
	if err != nil {
		t.Fatal(err)
	}
	if len(strings.TrimSpace(text)) < 20 {
		t.Fatalf("提取文本过短：%.80s", text)
	}

	// 截图落盘。
	shot := filepath.Join(t.TempDir(), "s.png")
	if err := t1.Screenshot(shot); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(shot)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() < 1000 {
		t.Fatalf("截图异常：%d", fi.Size())
	}

	// 前台激活（不报错即可）。
	if err := t1.Activate(); err != nil {
		t.Fatalf("activate: %v", err)
	}

	// 关闭 t2 → 列表剩 1；幂等。
	if err := t2.Close(); err != nil {
		t.Fatal(err)
	}
	t2.Close()
	if len(b.Tabs()) != 1 || b.Tabs()[0] != t1 {
		t.Fatalf("关闭后列表：%d", len(b.Tabs()))
	}

	// 关闭后的 tab 操作报错（context 取消）。
	if _, err := t2.Title(); err == nil {
		t.Fatal("closed tab 应报错")
	}
}

// TestTabLimit 上限 8。
func TestTabLimit(t *testing.T) {
	if _, err := FindChrome(); err != nil {
		t.Skip(err.Error())
	}
	b, err := Launch(true)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	// Reservations count while Chrome is creating a target. Concurrent callers
	// must not all pass the limit before any target is appended to the list.
	var wg sync.WaitGroup
	results := make(chan error, maxTabs+3)
	for i := 0; i < maxTabs+3; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := b.NewTab(); results <- err }()
	}
	wg.Wait()
	close(results)
	success := 0
	for err := range results {
		if err == nil {
			success++
		}
	}
	if success != maxTabs || len(b.Tabs()) != maxTabs {
		t.Fatalf("concurrent tab limit: success=%d, tabs=%d", success, len(b.Tabs()))
	}
	if _, err := b.NewTab(); err == nil {
		t.Fatal("超上限应报错")
	}
}
