package app

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"sable/internal/computer"
	"sable/internal/planning"
	"sable/internal/protocol"
)

// TestBeautifulUIPagesThemeResizeAndInteractiveWiring exercises real user
// navigation across all migrated pages in light/dark themes and normal/narrow
// widths, ensuring state/drafts survive theme and viewport transitions and
// newly wired Beautiful UI components respond to accessible clicks.
//
// When BEAUTIFUL_UI_VERIFY_DIR is set, this test also exports light/dark
// normal+narrow screenshots of every migrated page for P4 visual inspection.
func TestBeautifulUIPagesThemeResizeAndInteractiveWiring(t *testing.T) {
	// Seed deterministic fixture data for memory Context Cards & planning/delegation.
	a := newDialogTestApp()
	seedWorkspaceResult(t, &a.memFiles, a.projectRoot, []protocol.MemoryFile{
		{Scope: "global", Name: "user_profile.md", Chars: 320, Rev: "r1"},
		{Scope: "project", Name: "MEMORY.md", Chars: 840, Rev: "r2"},
	})
	seedWorkspaceResult(t, &a.planTodos, a.projectRoot, []planning.Todo{
		{ID: "t-open", Title: "整理组件文档索引", Status: planning.TodoStatusOpen},
		{ID: "t-done", Title: "统一双主题 AA 对比度", Status: planning.TodoStatusCompleted},
	})

	verifyDir := os.Getenv("BEAUTIFUL_UI_VERIFY_DIR")
	if verifyDir != "" {
		if err := os.MkdirAll(verifyDir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	pages := []struct {
		id       string
		setup    func(a *App)
		mustFind string
	}{
		{
			id:       "chat",
			setup:    func(a *App) { a.settingsOpen = false; a.nav = "chat" },
			mustFind: "消息输入",
		},
		{
			id: "settings",
			setup: func(a *App) {
				a.nav = "chat"
				a.settingsOpen = true
				a.settingsTab = "general"
			},
			mustFind: "界面点击音效开关",
		},
		{
			id:       "team",
			setup:    func(a *App) { a.settingsOpen = false; a.nav = "team" },
			mustFind: "刷新团队",
		},
		{
			id:       "files",
			setup:    func(a *App) { a.settingsOpen = false; a.nav = "files" },
			mustFind: "文件",
		},
		{
			id: "memory",
			setup: func(a *App) {
				a.settingsOpen = false
				a.nav = "memory"
				a.memSelScope, a.memSelName = "", ""
			},
			mustFind: "memory-file-user_profile.md",
		},
		{
			id:       "planning",
			setup:    func(a *App) { a.settingsOpen = false; a.nav = "planning" },
			mustFind: "planning-quick-capture",
		},
		{
			id:       "review",
			setup:    func(a *App) { a.settingsOpen = false; a.nav = "review" },
			mustFind: "review-load",
		},
		{
			id: "computer",
			setup: func(a *App) {
				a.settingsOpen = false
				a.nav = "computer"
				a.computerUI.loaded = true
				a.computerUI.permissions = computer.DualPermissions{
					Sable: computer.SablePermissions{Supported: true, ScreenRecording: computer.PermDenied},
				}
			},
			mustFind: "computer-refresh",
		},
		{
			id:       "vault",
			setup:    func(a *App) { a.settingsOpen = false; a.nav = "vault" },
			mustFind: "vault-refresh",
		},
		{
			id: "agent",
			setup: func(a *App) {
				a.settingsOpen = false
				a.nav = "agent"
				a.chat.SetDelegationsForTesting([]protocol.DelegationInfo{
					{ID: "d-run", Status: "running", Title: "代码检查", Role: "explore"},
					{ID: "d-done", Status: "completed", Title: "生成报告", ResultPreview: "已完成"},
				})
			},
			mustFind: "delegation-stop-d-run",
		},
		{
			id:       "channels",
			setup:    func(a *App) { a.settingsOpen = false; a.nav = "channels" },
			mustFind: "渠道页面标题",
		},
	}

	viewports := []struct {
		name string
		w, h int
	}{
		{"normal", 1280, 800},
		{"narrow", 780, 680},
	}

	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if err := tt.Click("消息输入"); err != nil {
		t.Fatalf("focus composer failed: %v", err)
	}
	tt.Type("保留跨主题与缩放草稿")
	tt.Frame()

	for _, pg := range pages {
		for _, dark := range []bool{false, true} {
			modeName := "light"
			if dark {
				modeName = "dark"
			}
			for _, vp := range viewports {
				pg.setup(a)
				tt.SetDark(dark)
				tt.SetSize(vp.w, vp.h)
				tt.Frame()

				if _, ok := tt.Find(pg.mustFind); !ok {
					t.Fatalf("page=%s theme=%s viewport=%s missing accessible element %q", pg.id, modeName, vp.name, pg.mustFind)
				}
				if verifyDir != "" {
					outPath := filepath.Join(verifyDir, fmt.Sprintf("page-%s-%s-%s.png", pg.id, modeName, vp.name))
					f, err := os.Create(outPath)
					if err != nil {
						t.Fatalf("create %s: %v", outPath, err)
					}
					if err := png.Encode(f, tt.Image()); err != nil {
						_ = f.Close()
						t.Fatalf("encode %s: %v", outPath, err)
					}
					_ = f.Close()
				}
			}
		}
	}

	// Verify Context Cards action on memory page selects the clicked memory file.
	a.settingsOpen = false
	a.nav = "memory"
	a.memSelScope, a.memSelName = "", ""
	tt.SetDark(false)
	tt.SetSize(1280, 800)
	tt.Frame()
	if err := tt.Click("memory-file-user_profile.md"); err != nil {
		t.Fatalf("memory card open click failed: %v", err)
	}
	tt.Frame()
	if a.memSelScope != "global" || a.memSelName != "user_profile.md" {
		t.Fatalf("Context Card did not open memory file: %s/%s", a.memSelScope, a.memSelName)
	}

	// Verify switching back to chat preserves composer draft after full tour + resizes.
	if err := tt.Click("工作区工具"); err != nil {
		t.Fatalf("open navigation menu failed: %v", err)
	}
	if err := tt.Click("会话"); err != nil {
		t.Fatalf("nav back to chat failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("消息输入"); err != nil {
		t.Fatalf("refocus composer failed: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	if a.nav != "chat" || tt.Clipboard() != "保留跨主题与缩放草稿" {
		t.Fatalf("chat route/draft lost after tour: nav=%q draft=%q", a.nav, tt.Clipboard())
	}
}
