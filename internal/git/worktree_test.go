package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// setupRepo 复用 git_test.go 的（同包）。

func TestWorktreeListAddRemove(t *testing.T) {
	dir := setupRepo(t)

	// 初始：主 worktree 一条。
	wts, err := WorktreeList(dir)
	if err != nil {
		t.Fatal(err)
	}
	realDir, _ := filepath.EvalSymlinks(dir)
	if len(wts) != 1 || wts[0].Bare || wts[0].Path != realDir {
		t.Fatalf("初始列表：%+v（期望 %s）", wts, realDir)
	}
	if wts[0].Branch != "main" {
		t.Fatalf("主分支：%+v", wts[0])
	}

	// 新建 worktree（新分支 wt-a）。
	wtPath := filepath.Join(t.TempDir(), "wt-a")
	if err := WorktreeAdd(dir, wtPath, "wt-a"); err != nil {
		t.Fatal(err)
	}
	realWt, _ := filepath.EvalSymlinks(wtPath) // Add 后才存在
	wts, err = WorktreeList(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(wts) != 2 {
		t.Fatalf("应 2 个：%+v", wts)
	}
	var wt *Worktree
	for i := range wts {
		if wts[i].Path == realWt {
			wt = &wts[i]
		}
	}
	if wt == nil || wt.Branch != "wt-a" {
		t.Fatalf("新 worktree 记录：%+v", wts)
	}
	// IsRepo 在 worktree 内也成立（.git 是文件）。
	if !IsRepo(wtPath) {
		t.Fatal("worktree 应识别为仓库")
	}

	// worktree 内改文件：主仓 status 不受影响（隔离）。
	if err := os.WriteFile(filepath.Join(wtPath, "wt-only.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	mainSt, err := Status(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range mainSt {
		if strings.HasSuffix(f.Path, "wt-only.txt") {
			t.Fatal("worktree 文件不应出现在主仓 status")
		}
	}

	// 删除（force：含未跟踪文件）。
	if err := WorktreeRemove(dir, wtPath, true); err != nil {
		t.Fatal(err)
	}
	wts, _ = WorktreeList(dir)
	if len(wts) != 1 {
		t.Fatalf("删除后应 1 个：%+v", wts)
	}
}

func TestWorktreeAddDetached(t *testing.T) {
	dir := setupRepo(t)
	// 不传分支：新路径检出 detached HEAD（branch 空）。
	wtPath := filepath.Join(t.TempDir(), "wt-d")
	if err := WorktreeAddDetached(dir, wtPath); err != nil {
		t.Fatal(err)
	}
	wts, _ := WorktreeList(dir)
	for _, w := range wts {
		if w.Path == wtPath && w.Branch != "" {
			t.Fatalf("detached 应无分支：%+v", w)
		}
	}
	_ = WorktreeRemove(dir, wtPath, true)
}

func TestWorktreeRemoveForeign(t *testing.T) {
	dir := setupRepo(t)
	// 删不存在的路径应报错。
	if err := WorktreeRemove(dir, "/nonexistent/path", false); err == nil {
		t.Fatal("应报错")
	}
}
