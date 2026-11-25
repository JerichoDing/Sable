package chat

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/theme"
)

// setupChangesApp 建带真实临时仓库的 chat 测试环境。
func setupChangesApp(t *testing.T) (*Chat, *ui.Tester, string) {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t",
			"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("1\n"), 0o644)
	run("add", ".")
	run("commit", "-qm", "init")

	ch := New("")
	ch.AttachClient(nil, dir, &fakeClient{prompted: make(chan struct{}, 1)})
	tt := ui.NewTester(ch.View, theme.WindowWidth, theme.WindowHeight)
	tt.Frame()
	return ch, tt, dir
}

// TestChangesPanelToggle 开关与数据加载（PP-07 Task 4）。
func TestChangesPanelToggle(t *testing.T) {
	ch, tt, dir := setupChangesApp(t)
	_ = ch

	// 初始：面板不渲染。
	if _, ok := tt.Find("changes-panel"); ok {
		t.Fatal("面板默认应关")
	}
	// 开。
	if err := tt.Click("changes-toggle"); err != nil {
		t.Fatalf("切换失败：%v", err)
	}
	waitText(t, tt, "无改动", "干净仓库应显示无改动")

	// 改文件 + 刷新 → 列表出现。
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("1\n2\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "b.txt"), []byte("new"), 0o644)
	if err := tt.Click("刷新变更"); err != nil {
		t.Fatalf("刷新失败：%v", err)
	}
	waitText(t, tt, "a.txt", "修改文件未列出")
	waitText(t, tt, "b.txt", "未跟踪文件未列出")

	// 点击文件 → diff 展开。
	if err := tt.Click("changes-file-a.txt"); err != nil {
		t.Fatalf("点击文件失败：%v", err)
	}
	tt.Frame()
	if !tt.HasText("+2") && !tt.HasText("加载中") {
		t.Fatal("diff 未展开")
	}

	// 关。
	if err := tt.Click("changes-toggle"); err != nil {
		t.Fatal("关闭失败")
	}
	tt.Frame()
	if _, ok := tt.Find("changes-panel"); ok {
		t.Fatal("面板应已关闭")
	}
}

// TestChangesPanelNotRepo 非 git 目录态。
func TestChangesPanelNotRepo(t *testing.T) {
	dir := t.TempDir()
	ch := New("")
	ch.AttachClient(nil, dir, &fakeClient{prompted: make(chan struct{}, 1)})
	tt := ui.NewTester(ch.View, theme.WindowWidth, theme.WindowHeight)
	tt.Frame()
	if err := tt.Click("changes-toggle"); err != nil {
		t.Fatal(err)
	}
	waitText(t, tt, "不是 Git 仓库", "非仓库提示缺失")
}

// TestChangesGrouping staged/unstaged 分组。
func TestChangesGrouping(t *testing.T) {
	_, tt, dir := setupChangesApp(t)
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("1\n2\n"), 0o644)
	// 暂存 a.txt；再改 b（未跟踪）。
	add := exec.Command("git", "add", "a.txt")
	add.Dir = dir
	add.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	_ = add.Run()
	os.WriteFile(filepath.Join(dir, "b.txt"), []byte("x"), 0o644)

	if err := tt.Click("changes-toggle"); err != nil {
		t.Fatal(err)
	}
	waitText(t, tt, "Staged", "分组标题缺失")
	waitText(t, tt, "a.txt", "文件行缺失")
}

// waitText 轮询等异步回填后的文本（500ms×40）。
func waitText(t *testing.T, tt *ui.Tester, want, msg string) {
	t.Helper()
	for i := 0; i < 40; i++ {
		tt.Frame()
		if tt.HasText(want) {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("%s（等 %q 超时）", msg, want)
}
