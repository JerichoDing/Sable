package chat

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/theme"
)

// TestWorktreeModalListAndCreate 列表/创建/绑定按钮（PP-07 Task 5）。
func TestWorktreeModalListAndCreate(t *testing.T) {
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
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("1"), 0o644)
	run("add", ".")
	run("commit", "-qm", "i")

	fake := &fakeClient{prompted: make(chan struct{}, 1)}
	ch := New("")
	ch.AttachClient(nil, dir, fake)
	tt := ui.NewTester(ch.View, theme.WindowWidth, theme.WindowHeight)
	tt.Frame()

	// 开面板 + Modal。
	if err := tt.Click("changes-toggle"); err != nil {
		t.Fatal(err)
	}
	waitText(t, tt, "无改动", "面板应加载")
	if err := tt.Click("worktree-toggle"); err != nil {
		t.Fatalf("worktree 入口失败：%v", err)
	}
	waitText(t, tt, "Worktrees", "Modal 未开")
	waitText(t, tt, "主仓", "主仓标记缺失")

	// 创建表单：输入名称 → 创建 → 列表出现新 worktree。
	tt.Find("worktree-name")
	if err := tt.Click("worktree-name"); err != nil {
		t.Fatalf("聚焦输入失败：%v", err)
	}
	tt.Type("feature-x")
	if err := tt.Click("worktree-create"); err != nil {
		t.Fatalf("创建失败：%v", err)
	}
	waitText(t, tt, "wt-feature-x", "新 worktree 未出现")

	// 绑定：点新会话按钮 → projectRoot 切换 + CreateSession 收到 worktree 路径。
	before := len(fake.createdRoots()) // AttachClient 的初始会话
	if err := tt.Click("worktree-session-feature-x"); err != nil {
		t.Fatalf("绑定按钮失败：%v", err)
	}
	// NewSessionIn 同步调 CreateSession（fake 立即返回）。
	roots := fake.createdRoots()
	if len(roots) != before+1 || !strings.HasSuffix(roots[len(roots)-1], "feature-x") {
		t.Fatalf("CreateSession 根：%v", roots)
	}
	if ch.ProjectRoot() != roots[len(roots)-1] {
		t.Fatalf("projectRoot 未切换：%s vs %s", ch.ProjectRoot(), roots[len(roots)-1])
	}
}

// fakeClient 增补：记录 CreateSession 的 projectRoot（绑定断言）。
func (f *fakeClient) createdRoots() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.created))
	copy(out, f.created)
	return out
}
