package app

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestFileImagePreviewBudgetAndErrors(t *testing.T) {
	dir := t.TempDir()
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 4, 3))); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		data []byte
		ok   bool
	}{
		{"valid.png", data.Bytes(), true},
		{"corrupt.png", []byte("invalid image"), false},
		{"large.png", make([]byte, previewImageBytes+1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(dir, tc.name)
			if err := os.WriteFile(path, tc.data, 0600); err != nil {
				t.Fatal(err)
			}
			p := readFilePreview(path)
			if (p.bitmap != nil) != tc.ok || (p.loadErr == "") != tc.ok {
				t.Fatalf("bitmap=%v error=%q", p.bitmap != nil, p.loadErr)
			}
		})
	}
}

// TestFileTreeLoad 验证树加载：目录在前字典序、隐藏目录过滤。
func TestFileTreeLoad(t *testing.T) {
	dir := t.TempDir()
	mkdir := func(p string) { t.Helper(); os.MkdirAll(filepath.Join(dir, p), 0o755) }
	write := func(p, c string) { t.Helper(); os.WriteFile(filepath.Join(dir, p), []byte(c), 0o644) }
	mkdir("zdir")
	mkdir("adir")
	mkdir(".git")
	mkdir("node_modules")
	write("b.txt", "b")
	write("a.txt", "a")

	n := &fileNode{path: dir, name: dir, dir: true}
	n.loadChildren()
	var names []string
	for _, ch := range n.children {
		names = append(names, ch.name)
	}
	want := []string{"adir", "zdir", "a.txt", "b.txt"}
	if len(names) != len(want) {
		t.Fatalf("children %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("children %v, want %v", names, want)
		}
	}
	// 幂等：重复 load 不重复。
	n.loadChildren()
	if len(n.children) != 4 {
		t.Fatalf("reload duplicated: %v", n.children)
	}
}

// TestOpenPreview 验证预览读取：markdown 判定、错误与截断。
func TestOpenPreview(t *testing.T) {
	a := &App{workspaceIOLaunch: func(work func() func()) { work()() }}
	dir := t.TempDir()
	md := filepath.Join(dir, "x.md")
	os.WriteFile(md, []byte("# 标题"), 0o644)
	txt := filepath.Join(dir, "x.txt")
	os.WriteFile(txt, []byte("纯文本"), 0o644)

	a.openPreview(md)
	if a.preview == nil || !a.preview.isMD || a.preview.text != "# 标题" {
		t.Fatalf("md preview: %+v", a.preview)
	}
	a.openPreview(txt)
	if a.preview.isMD || a.preview.text != "纯文本" {
		t.Fatalf("txt preview: %+v", a.preview)
	}
	a.openPreview(filepath.Join(dir, "none.md"))
	if a.preview.loadErr == "" {
		t.Fatal("missing error for nonexistent file")
	}
}
