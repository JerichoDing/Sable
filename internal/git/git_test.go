package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// setupRepo 建真实临时仓库：init + 首提交（fileA）。
func setupRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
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
	write(t, dir, "fileA.txt", "hello\n")
	write(t, dir, "sub/fileB.txt", "world\n")
	run("add", ".")
	run("commit", "-qm", "init")
	return dir
}

func write(t *testing.T, dir, rel, content string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestStatusCleanAndDirty(t *testing.T) {
	dir := setupRepo(t)

	// 干净。
	st, err := Status(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(st) != 0 {
		t.Fatalf("干净仓库应无条目：%v", st)
	}

	// 修改 + 未跟踪 + 删除。
	write(t, dir, "fileA.txt", "changed\n")
	write(t, dir, "new.txt", "n")
	if err := os.Remove(filepath.Join(dir, "sub/fileB.txt")); err != nil {
		t.Fatal(err)
	}
	st, err = Status(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]FileStatus{}
	for _, f := range st {
		got[f.Path] = f
	}
	if len(st) != 3 {
		t.Fatalf("应有 3 条：%v", st)
	}
	// 修改：X=' ' Y='M'。
	if m := got["fileA.txt"]; m.X != " " || m.Y != "M" || m.Staged {
		t.Fatalf("fileA 状态错：%+v", m)
	}
	// 未跟踪：?? 。
	if u := got["new.txt"]; u.X != "?" || u.Y != "?" || u.Staged {
		t.Fatalf("new 状态错：%+v", u)
	}
	// 删除：D。
	if d := got["sub/fileB.txt"]; d.Y != "D" {
		t.Fatalf("fileB 状态错：%+v", d)
	}

	// 暂存 fileA：X='M'。
	run := exec.Command("git", "add", "fileA.txt")
	run.Dir = dir
	run.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	if out, err := run.CombinedOutput(); err != nil {
		t.Fatalf("add: %v %s", err, out)
	}
	st, _ = Status(dir)
	for _, f := range st {
		if f.Path == "fileA.txt" && (!f.Staged || f.X != "M") {
			t.Fatalf("暂存后状态错：%+v", f)
		}
	}
}

func TestDiffAndDiffStaged(t *testing.T) {
	dir := setupRepo(t)
	write(t, dir, "fileA.txt", "hello\nworld\n")

	diff, err := Diff(dir, "fileA.txt")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(diff, "+world") {
		t.Fatalf("unstaged diff 缺新增行：%s", diff)
	}

	// 暂存后 unstaged 空、staged 有。
	add := exec.Command("git", "add", "fileA.txt")
	add.Dir = dir
	add.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	_ = add.Run()
	empty, err := Diff(dir, "fileA.txt")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(empty, "+world") {
		t.Fatalf("暂存后 unstaged 应无 diff：%s", empty)
	}
	staged, err := DiffStaged(dir, "fileA.txt")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(staged, "+world") {
		t.Fatalf("staged diff 缺新增行：%s", staged)
	}
}

func TestBranchAndIsRepo(t *testing.T) {
	dir := setupRepo(t)
	b, err := Branch(dir)
	if err != nil {
		t.Fatal(err)
	}
	if b != "main" {
		t.Fatalf("分支应 main：%s", b)
	}
	if !IsRepo(dir) {
		t.Fatal("IsRepo 应 true")
	}
	// 子目录也识别（向上查找）。
	if !IsRepo(filepath.Join(dir, "sub")) {
		t.Fatal("子目录应识别为仓库")
	}
	// 非仓库。
	if IsRepo(t.TempDir()) {
		t.Fatal("空目录不应是仓库")
	}
}

func TestStatLine(t *testing.T) {
	dir := setupRepo(t)
	write(t, dir, "fileA.txt", "hello\nworld\n")
	write(t, dir, "new.txt", "n")
	line, err := StatLine(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(line, "2") || !strings.Contains(line, "+") {
		t.Fatalf("摘要行：%s", line)
	}
}

func TestNotARepo(t *testing.T) {
	dir := t.TempDir()
	if _, err := Status(dir); err == nil {
		t.Fatal("非仓库应报错")
	}
	if _, err := Branch(dir); err == nil {
		t.Fatal("非仓库应报错")
	}
}
