package chat

import (
	"os"
	"path/filepath"
	"testing"
)

// TestFileIndexBuildAndComplete 索引扫描（两层/忽略隐藏与依赖目录）
// 与前缀补全。
func TestFileIndexBuildAndComplete(t *testing.T) {
	dir := t.TempDir()
	mkdir := func(p string) { os.MkdirAll(filepath.Join(dir, p), 0o755) }
	write := func(p, c string) { os.WriteFile(filepath.Join(dir, p), []byte(c), 0o644) }
	mkdir("internal/app")
	mkdir("internal/chat")
	mkdir(".git")
	mkdir("node_modules")
	write("README.md", "r")
	write("internal/app/app.go", "a")
	write("internal/chat/chat.go", "c")

	idx := buildFileIndex(dir)
	if len(idx.paths) != 3 {
		t.Fatalf("paths: %v", idx.paths)
	}
	got := idx.complete("internal/", 6)
	if len(got) != 2 {
		t.Fatalf("internal/: %v", got)
	}
	if g := idx.complete("READ", 6); len(g) != 1 || g[0] != "README.md" {
		t.Fatalf("READ: %v", g)
	}
	if g := idx.complete("zzz", 6); len(g) != 0 {
		t.Fatalf("zzz: %v", g)
	}
	// 大小写不敏感。
	if g := idx.complete("readme", 6); len(g) != 1 {
		t.Fatalf("readme: %v", g)
	}
}
