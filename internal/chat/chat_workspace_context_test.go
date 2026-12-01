package chat

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"sable/internal/protocol"
)

func TestWorkspaceContextSelectionAndSend(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(map[bool]string{false: "light", true: "dark"}[dark], func(t *testing.T) {
			root := t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, "a/b/c"), 0700); err != nil {
				t.Fatal(err)
			}
			for name, body := range map[string]string{"one.txt": "内容一", "a/b/c/two.md": "内容二"} {
				if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			ch := New("")
			ch.projectRoot = root
			f := &imagePromptClient{newFakeClient(), make(chan protocol.PromptRequest, 1)}
			ch.client, ch.sessionID, ch.input = f, "session", "保留草稿"
			tt := ui.NewTester(ch.ViewCompact, 420, 700)
			tt.SetDark(dark)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.Frame()
			open := func() {
				t.Helper()
				if err := tt.Click("添加"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if err := tt.Click("添加工作区上下文"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			open()
			if err := tt.Click("选择上下文 one.txt"); err != nil {
				t.Fatal(err)
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if len(ch.pending) != 0 || ch.input != "保留草稿" || !tt.Focused("添加") {
				t.Fatal("cancel changed draft or lost focus")
			}
			open()
			for _, name := range []string{"one.txt", "a/b/c/two.md"} {
				if err := tt.Click("选择上下文 " + name); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			if err := tt.Click("完成添加上下文"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if len(ch.pending) != 2 || ch.input != "保留草稿" || !tt.Focused("消息输入") {
				t.Fatalf("pending=%+v draft=%q", ch.pending, ch.input)
			}
			open()
			if err := tt.Click("选择上下文 one.txt"); err != nil {
				t.Fatal(err)
			}
			if err := tt.Click("完成添加上下文"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if len(ch.pending) != 1 || ch.pending[0].workspacePath != "a/b/c/two.md" || !tt.Focused("消息输入") {
				t.Fatalf("pending=%+v", ch.pending)
			}
			ch.send()
			select {
			case req := <-f.requests:
				if !strings.Contains(req.Text, "保留草稿") || !strings.Contains(req.Text, "内容二") || strings.Contains(req.Text, "内容一") {
					t.Fatalf("prompt=%q", req.Text)
				}
			case <-time.After(time.Second):
				t.Fatal("no prompt")
			}
		})
	}
}

func TestWorkspaceContextKeyboardSelectionExposesCheckedState(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "notes.md"), []byte("notes"), 0600); err != nil {
		t.Fatal(err)
	}
	ch := New("")
	ch.projectRoot, ch.sessionID = root, "session"
	ch.openWorkspaceContext()
	tt := ui.NewTester(ch.ViewCompact, 420, 700)
	tt.Frame()
	label := "选择上下文 notes.md"
	item, ok := tt.AccessByRole(ui.RoleCheckBox, label)
	if !ok || item.Checked {
		t.Fatalf("unselected file is not exposed as a checkbox: %+v", item)
	}
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	item, ok = tt.AccessByRole(ui.RoleCheckBox, label)
	if !ok || !item.Checked || !tt.Focused(label) {
		t.Fatal("selecting a file did not expose its checked state and focus")
	}
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	item, ok = tt.AccessByRole(ui.RoleCheckBox, label)
	if !ok || item.Checked || ch.composer.workspace.selected["notes.md"] {
		t.Fatal("Space did not deselect the focused file")
	}
}

func TestWorkspaceContextReadStaysWithItsDraftWhenSwitching(t *testing.T) {
	h := managerFixture(t)
	root := t.TempDir()
	origin, other := h.manager.Open(root, "origin", nil), h.manager.Open(root, "other", nil)
	origin.input, other.input = "原草稿", "另一份草稿"
	h.manager.Show(origin)
	started, release := make(chan struct{}), make(chan struct{})
	origin.loadAttachments(1, func(_ int, _ attachmentBudget) (attachment, string, error) {
		close(started)
		<-release
		return attachment{name: "context.txt", workspacePath: "context.txt", content: "内容", size: len("内容")}, "context.txt", nil
	})
	<-started
	h.manager.Show(other)
	close(release)
	h.until(t, func() bool { return origin.composer.loading == 0 })
	if len(origin.pending) != 1 || origin.pending[0].workspacePath != "context.txt" || origin.input != "原草稿" {
		t.Fatal("context did not stay with the originating draft")
	}
	if len(other.pending) != 0 || other.input != "另一份草稿" || origin.composer.refocus {
		t.Fatal("late context read changed another conversation or requested focus")
	}
}

func TestWorkspaceContextWaitsForOverlappingAttachmentRead(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"old.txt", "new.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ch := New("")
	ch.projectRoot, ch.sessionID, ch.input = root, "session", "保留草稿"
	ch.pending = []attachment{{name: "old.txt", workspacePath: "old.txt", content: "old.txt", size: 7}}
	ch.openWorkspaceContext()
	tt := ui.NewTester(ch.ViewCompact, 420, 700)
	tt.Frame()
	if err := tt.Click("选择上下文 old.txt"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("选择上下文 new.txt"); err != nil {
		t.Fatal(err)
	}
	ch.composer.loading = 1
	tt.Frame()
	button, ok := tt.Access("完成添加上下文")
	if !ok || !button.Disabled || !tt.HasText("等待附件读取完成后应用选择。") {
		t.Fatal("pending attachment read was not shown in the context selector")
	}
	if err := tt.Click("完成添加上下文"); err != nil {
		t.Fatal(err)
	}
	ch.applyWorkspaceContext()
	if !ch.composer.workspace.open || len(ch.pending) != 1 || ch.pending[0].workspacePath != "old.txt" || !ch.composer.workspace.selected["new.txt"] {
		t.Fatal("overlapping read changed the uncommitted selection or draft")
	}
	ch.composer.loading = 0
	tt.Frame()
	if err := tt.Click("完成添加上下文"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ch.composer.workspace.open || len(ch.pending) != 1 || ch.pending[0].workspacePath != "new.txt" || ch.input != "保留草稿" {
		t.Fatal("selection was not applied after attachment read completed")
	}
}

func TestWorkspaceContextKeepsSelectedFilesVisible(t *testing.T) {
	var paths []string
	for i := 0; i < 120; i++ {
		paths = append(paths, fmt.Sprintf("%03d.txt", i))
	}
	visible := workspaceContextVisiblePaths(paths, map[string]bool{"119.txt": true}, "")
	if len(visible) != 101 || !slices.Contains(visible, "119.txt") || visible[0] != "000.txt" {
		t.Fatalf("selected file missing or list order changed: %v", visible)
	}
	if got := workspaceContextVisiblePaths(paths, map[string]bool{"119.txt": true}, "119"); len(got) != 1 || got[0] != "119.txt" {
		t.Fatalf("search: %v", got)
	}
}

func TestWorkspaceContextDistinguishesSameNamedFiles(t *testing.T) {
	root := t.TempDir()
	for path, content := range map[string]string{"first/README.md": "first content", "second/README.md": "second content"} {
		full := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ch := New("")
	ch.projectRoot, ch.sessionID, ch.input = root, "session", "查看文件"
	f := &imagePromptClient{newFakeClient(), make(chan protocol.PromptRequest, 1)}
	ch.client = f
	ch.openWorkspaceContext()
	ch.composer.workspace.selected["first/README.md"] = true
	ch.composer.workspace.selected["second/README.md"] = true
	ch.applyWorkspaceContext()
	tt := ui.NewTester(ch.ViewCompact, 420, 700)
	tt.Frame()
	for _, path := range []string{"first/README.md", "second/README.md"} {
		if _, ok := tt.Find("移除附件 " + path); !ok {
			t.Fatalf("missing distinct attachment %q", path)
		}
	}
	if err := tt.Click("移除附件 first/README.md"); err != nil {
		t.Fatal(err)
	}
	ch.send()
	select {
	case req := <-f.requests:
		if strings.Contains(req.Text, "first content") || !strings.Contains(req.Text, "second/README.md") || !strings.Contains(req.Text, "second content") || req.Presentation == nil || len(req.Presentation.Attachments) != 1 || req.Presentation.Attachments[0].Name != "second/README.md" {
			t.Fatalf("context lost its identity: %+v", req)
		}
	case <-time.After(time.Second):
		t.Fatal("no prompt")
	}
}

func TestWorkspaceContextSkipsSymlinksAndConfinesRead(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "link.txt")); err != nil {
		t.Fatal(err)
	}
	paths, err := workspaceContextFiles(context.Background(), root)
	if err != nil || len(paths) != 0 {
		t.Fatalf("paths=%v err=%v", paths, err)
	}
	ch := New("")
	ch.projectRoot = root
	ch.openWorkspaceContext()
	// A file can be replaced after indexing; the rooted open must still reject it.
	ch.composer.workspace.paths = []string{"link.txt"}
	ch.composer.workspace.selected["link.txt"] = true
	ch.applyWorkspaceContext()
	if len(ch.pending) != 0 || !strings.Contains(ch.composer.notice, "link.txt") {
		t.Fatalf("pending=%+v notice=%q", ch.pending, ch.composer.notice)
	}
}

func TestWorkspaceContextNarrowAndEmpty(t *testing.T) {
	for _, dark := range []bool{false, true} {
		ch := New("")
		ch.projectRoot = t.TempDir()
		tt := ui.NewTester(ch.ViewCompact, 320, 580)
		tt.SetDark(dark)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		tt.Frame()
		ch.openWorkspaceContext()
		tt.Frame()
		if !tt.HasText("没有可引用的文件") {
			t.Fatal("empty workspace has no empty state")
		}
		for _, label := range []string{"搜索工作区文件", "取消添加上下文", "完成添加上下文"} {
			auditInside(t, tt, label, 320, 580)
		}
		ch.composer.loading = 1
		tt.Frame()
		if !tt.HasText("等待附件读取完成后应用选择。") {
			t.Fatal("attachment wait notice is missing")
		}
		for _, label := range []string{"搜索工作区文件", "取消添加上下文", "完成添加上下文"} {
			auditInside(t, tt, label, 320, 580)
		}
		if err := tt.Click("取消添加上下文"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if ch.composer.workspace.open || !tt.Focused("添加") {
			t.Fatal("cancel did not restore focus")
		}
	}
}

func TestWorkspaceContextRetryPreservesSelectionAndQuery(t *testing.T) {
	for _, dark := range []bool{false, true} {
		root := filepath.Join(t.TempDir(), "workspace")
		ch := New("")
		ch.projectRoot, ch.sessionID, ch.input = root, "session", "保留草稿"
		ch.pending = []attachment{{name: "old.txt", workspacePath: "old.txt", content: "旧内容", size: len("旧内容")}}
		ch.openWorkspaceContext()
		tt := ui.NewTester(ch.ViewCompact, 320, 580)
		tt.SetDark(dark)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		tt.Frame()
		if _, ok := tt.Find("重试读取工作区文件"); !ok {
			t.Fatal("failed workspace scan has no retry")
		}
		for _, label := range []string{"重试读取工作区文件", "搜索工作区文件", "取消添加上下文", "完成添加上下文"} {
			auditInside(t, tt, label, 320, 580)
		}
		if err := tt.Click("搜索工作区文件"); err != nil {
			t.Fatal(err)
		}
		tt.Type("new")
		if err := os.Mkdir(root, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "new.txt"), []byte("新内容"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click("重试读取工作区文件"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if ch.composer.workspace.err != "" || ch.composer.workspace.query != "new" || !ch.composer.workspace.selected["old.txt"] || !tt.Focused("搜索工作区文件") {
			t.Fatal("retry discarded the query, selection, or focus")
		}
		if err := tt.Click("选择上下文 new.txt"); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click("完成添加上下文"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if len(ch.pending) != 2 || ch.pending[0].workspacePath != "old.txt" || ch.pending[1].workspacePath != "new.txt" || ch.input != "保留草稿" {
			t.Fatalf("retry changed the draft or attachment selection: %+v", ch.pending)
		}
	}
}

func TestWorkspaceContextSearchNoMatchDoesNotClaimEmptyWorkspace(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("content"), 0600); err != nil {
		t.Fatal(err)
	}
	ch := New("")
	ch.projectRoot, ch.sessionID = root, "session"
	ch.openWorkspaceContext()
	tt := ui.NewTester(ch.ViewCompact, 420, 700)
	tt.Frame()
	if err := tt.Click("搜索工作区文件"); err != nil {
		t.Fatal(err)
	}
	tt.Type("unmatched")
	tt.Frame()
	if !tt.HasText("没有匹配的文件") || tt.HasText("没有可引用的文件") {
		t.Fatal("search result was presented as an empty workspace")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if _, ok := tt.Find("选择上下文 notes.txt"); !ok {
		t.Fatal("clearing search did not restore the file")
	}
}
