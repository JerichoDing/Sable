package app

import (
	"context"
	"fmt"
	"mygo-pilot/internal/chat"
	"mygo-pilot/internal/protocol"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/theme"
)

func TestMusicSidebarGeometryAndRoutes(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, width := range []float32{theme.SidebarMinWidth, theme.SidebarWidth, theme.SidebarMaxWidth} {
			t.Run(fmt.Sprintf("%v/%v", dark, width), func(t *testing.T) {
				a := newDialogTestApp()
				a.chat.AttachClient(nil, t.TempDir(), &sidebarFixtureClient{})
				a.frame.width = width
				tt := ui.NewTester(a.view, 1180, 580)
				tt.SetDark(dark)
				tt.Frame()
				switcher := foundationRect(t, tt, "切换工作区")
				tools := foundationRect(t, tt, "工作区工具")
				search := foundationRect(t, tt, "搜索会话")
				chatNav := foundationRect(t, tt, "会话")
				if switcher.X+switcher.W > tools.X || switcher.Y+switcher.H > search.Y || search.Y+search.H > chatNav.Y || tools.X+tools.W > width {
					t.Fatalf("sidebar vertical stack overlap: switcher=%+v tools=%+v search=%+v chatNav=%+v", switcher, tools, search, chatNav)
				}
				for _, label := range []string{"打开设置", "Agent 状态"} {
					r := foundationRect(t, tt, label)
					foundationInside(t, r, width, 580)
					if r.Y < 580-theme.ControlHeightAccount-theme.Space6 {
						t.Fatalf("footer drifted: %+v", r)
					}
				}
				if err := tt.Click("文件"); err != nil {
					t.Fatal(err)
				}
				if a.nav != "files" {
					t.Fatal("sidebar navItem failed")
				}
				if err := tt.Click("会话"); err != nil {
					t.Fatal(err)
				}
				if a.nav != "chat" {
					t.Fatal("chat navItem failed to return to chat")
				}
				if dir := os.Getenv("SIDEBAR_SNAPSHOT_DIR"); dir != "" && width == theme.SidebarWidth {
					if err := os.MkdirAll(dir, 0755); err != nil {
						t.Fatal(err)
					}
					writeBotIdentityPNG(t, filepath.Join(dir, fmt.Sprintf("sidebar-full-%v.png", dark)), tt.Image())
				}
			})
		}
	}
}

type sidebarFixtureClient struct{ chat.Client }

func (*sidebarFixtureClient) Events() <-chan protocol.Event { return nil }
func (*sidebarFixtureClient) CreateSession(_ context.Context, r protocol.SessionRequest) (protocol.SessionResponse, error) {
	id := r.SessionID
	if id == "" {
		id = "design"
	}
	return protocol.SessionResponse{SessionID: id}, nil
}
func (*sidebarFixtureClient) ListSessions(context.Context, protocol.ListSessionsRequest) (protocol.ListSessionsResponse, error) {
	return protocol.ListSessionsResponse{Sessions: []protocol.SessionInfo{
		{ID: "design", Name: "界面设计", FirstMessage: "对齐左侧边栏的布局与交互"},
		{ID: "code", Name: "代码审查", FirstMessage: "检查窗口尺寸和键盘可访问性"},
		{ID: "docs", Name: "项目文档", FirstMessage: "整理设计规范与实现记录"},
		{ID: "archived", Name: "已完成的讨论", Archived: true},
	}}, nil
}

func TestSidebarArchiveAndStatusInBothLayouts(t *testing.T) {
	for _, rail := range []bool{false, true} {
		t.Run(fmt.Sprint("rail=", rail), func(t *testing.T) {
			a := newDialogTestApp()
			a.chat.AttachClient(nil, t.TempDir(), &sidebarFixtureClient{})
			a.frame.rail, a.sidecarState = rail, statusOnline
			tt := ui.NewTester(a.view, 880, 580)
			tt.Frame()
			side := foundationRect(t, tt, "workspace-sidebar")
			agent := foundationRect(t, tt, "Agent 状态")
			settings := foundationRect(t, tt, "打开设置")
			foundationInside(t, agent, side.W, side.H)
			foundationInside(t, settings, side.W, side.H)
			if _, ok := tt.Find("会话 已完成的讨论"); ok {
				t.Fatal("archived discussion leaked into the main sidebar")
			}
			if rail {
				task := foundationRect(t, tt, "查看后台任务")
				archive := foundationRect(t, tt, "已归档")
				foundationInside(t, task, side.W, side.H)
				foundationInside(t, archive, side.W, side.H)
			} else {
				// In full mygo-music layout, clicking accountRow opens the upward AppKit menu.
				if err := tt.Click("Agent 状态"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if _, ok := tt.Find("查看后台任务"); !ok {
					t.Fatal("accountMenu missing background tasks item")
				}
				if _, ok := tt.Find("已归档"); !ok {
					t.Fatal("accountMenu missing archived sessions item")
				}
				if err := tt.Click("已归档"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if !tt.HasText("已归档的对话") {
					t.Fatal("archived sessions dialog did not open from accountMenu")
				}
				tt.Key(0, ui.KeyEscape)
				tt.Frame()
			}
			if dir := os.Getenv("SIDEBAR_SNAPSHOT_DIR"); dir != "" {
				for _, dark := range []bool{false, true} {
					tt.SetDark(dark)
					tt.Frame()
					writeBotIdentityPNG(t, filepath.Join(dir, fmt.Sprintf("footer-rail-%v-dark-%v.png", rail, dark)), tt.Image())
				}
			}
		})
	}
}
