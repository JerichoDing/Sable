package chat

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestMentionFilesRefreshAfterWorkspaceChanges(t *testing.T) {
	root := t.TempDir()
	old := filepath.Join(root, "old.txt")
	if err := os.WriteFile(old, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	ch := New("")
	ch.projectRoot = root
	tt := ui.NewTester(ch.ViewCompact, 420, 580)
	tt.Frame()
	if err := tt.Click("消息输入"); err != nil {
		t.Fatal(err)
	}
	tt.Type("@old")
	tt.Frame()
	if _, ok := tt.Find("文件 · old.txt"); !ok {
		t.Fatal("initial workspace file was missing")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	for range "@old" {
		tt.Key(0, ui.KeyBackspace)
	}
	deep := filepath.Join(root, "a", "b", "c")
	if err := os.MkdirAll(deep, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(deep, "new.txt"), []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "node_modules"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "node_modules", "hidden.txt"), []byte("hidden"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(old); err != nil {
		t.Fatal(err)
	}
	tt.Type("@")
	tt.Frame()
	if _, ok := tt.Find("文件 · old.txt"); ok {
		t.Fatal("deleted file remained in the reopened picker")
	}
	if _, ok := tt.Find("文件 · a/b/c/new.txt"); !ok {
		t.Fatal("reopened picker did not discover the new nested file")
	}
	if _, ok := tt.Find("文件 · node_modules/hidden.txt"); ok {
		t.Fatal("dependency directory appeared in file references")
	}
	if err := tt.Click("文件 · a/b/c/new.txt"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ch.input != "" || len(ch.pending) != 1 || ch.pending[0].workspacePath != "a/b/c/new.txt" {
		t.Fatalf("selected file = %q", ch.input)
	}
}

func TestMentionFilesShowErrorAndRetryWithoutLosingDraft(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	ch := New("")
	ch.projectRoot = root
	tt := ui.NewTester(ch.ViewCompact, 420, 580)
	tt.Frame()
	if err := tt.Click("消息输入"); err != nil {
		t.Fatal(err)
	}
	tt.Type("@note")
	tt.Frame()
	if _, ok := tt.Find("重试读取文件引用"); !ok {
		t.Fatal("unreadable workspace did not expose retry")
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "note.txt"), []byte("note"), 0600); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if _, ok := tt.Find("文件 · note.txt"); !ok || ch.input != "@note" || !tt.Focused("消息输入") {
		t.Fatal("retry did not preserve the query and restore focus")
	}
}

func TestMentionFilesRefreshAsynchronouslyAcrossSessionSwitch(t *testing.T) {
	h := managerFixture(t)
	h.manager.UseClient(h.client)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "first.txt"), []byte("first"), 0600); err != nil {
		t.Fatal(err)
	}
	ch := h.manager.Open(root, "first", nil)
	other := h.manager.Open(root, "second", nil)
	h.ready(t, ch)
	h.ready(t, other)
	h.manager.Show(ch)
	tt := ui.NewTester(ch.ViewCompact, 420, 580)
	tt.Frame()
	if err := tt.Click("消息输入"); err != nil {
		t.Fatal(err)
	}
	tt.Type("@")
	tt.Frame()
	if !ch.composer.mentionFiles.loading {
		t.Fatal("workspace scan blocked the UI instead of running asynchronously")
	}
	if _, ok := tt.Find("@bot · Sable（当前助手）"); !ok {
		t.Fatal("Bot candidates disappeared while files were loading")
	}
	h.until(t, func() bool { return !ch.composer.mentionFiles.loading })
	tt.Frame()
	if _, ok := tt.Find("文件 · first.txt"); !ok {
		t.Fatal("file results did not arrive")
	}
	h.manager.Show(other)
	if ch.composer.mentionFiles.active || ch.files != nil {
		t.Fatal("leaving the conversation retained its file scan")
	}
	if err := os.Remove(filepath.Join(root, "first.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "second.txt"), []byte("second"), 0600); err != nil {
		t.Fatal(err)
	}
	h.manager.Show(ch)
	tt.Frame()
	if !ch.composer.mentionFiles.loading {
		t.Fatal("returning did not start a new scan")
	}
	h.manager.Show(other)
	if ch.composer.mentionFiles.active || ch.composer.mentionFiles.loading {
		t.Fatal("switching during a scan did not cancel it")
	}
	if err := os.Remove(filepath.Join(root, "second.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "final.txt"), []byte("final"), 0600); err != nil {
		t.Fatal(err)
	}
	h.manager.Show(ch)
	tt.Frame()
	h.until(t, func() bool { return !ch.composer.mentionFiles.loading })
	tt.Frame()
	if _, ok := tt.Find("文件 · first.txt"); ok {
		t.Fatal("returning to the conversation displayed a stale file")
	}
	if _, ok := tt.Find("文件 · second.txt"); ok {
		t.Fatal("a cancelled scan supplied stale file results")
	}
	if _, ok := tt.Find("文件 · final.txt"); !ok {
		t.Fatal("returning to the conversation did not refresh files")
	}
}
