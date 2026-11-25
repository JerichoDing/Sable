package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/business"
	"mygo-pilot/internal/icons"
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/theme"
)

type connectorPreset struct {
	id, name, category, url, docs, description string
	oauth, featured                            bool
}

// Official endpoints, verified 2026-11-12. Provenance and client constraints are
// recorded in docs/connector-catalog.md. Adding a tile must add a real connection.
var connectorPresets = []connectorPreset{
	{"notion", "Notion", "文档与文件", "https://mcp.notion.com/mcp", "https://developers.notion.com/guides/mcp/get-started-with-mcp", "搜索、读取和整理 Notion 工作区内容。", true, true},
	{"linear", "Linear", "工作", "https://mcp.linear.app/mcp", "https://linear.app/docs/mcp", "查找和管理问题、项目与评论。", true, true},
	{"sentry", "Sentry", "开发", "https://mcp.sentry.dev/mcp", "https://mcp.sentry.dev/", "搜索错误、排查性能问题并管理项目。", true, false},
	{"deepwiki", "DeepWiki", "文档与文件", "https://mcp.deepwiki.com/mcp", "https://docs.devin.ai/work-with-devin/deepwiki-mcp", "阅读公开代码仓库文档，查询仓库结构与实现。", false, false},
	{"context7", "Context7", "文档与文件", "https://mcp.context7.com/mcp/oauth", "https://context7.com/docs/resources/all-clients", "查询软件库的最新文档和代码示例。", true, false},
	{"microsoft-learn", "Microsoft Learn", "文档与文件", "https://learn.microsoft.com/api/mcp", "https://learn.microsoft.com/en-us/training/support/mcp-developer-reference", "搜索 Microsoft 官方文档和代码示例。", false, false},
}
var connectorCategories = []string{"全部", "开发", "文档与文件", "工作"}

func (a *App) connectorCatalog(c *ui.Context) {
	query := strings.ToLower(strings.TrimSpace(a.connectorUI.query))
	ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).Children(func() {
		for _, category := range connectorCategories {
			selected := a.connectorUI.category == category || (a.connectorUI.category == "" && category == "全部")
			button := a.connectorCategory(c, category, selected)
			if button.Clicked() {
				a.connectorUI.category = category
			}
		}
	})
	if a.connectorUI.category == "" || a.connectorUI.category == "全部" {
		if query == "" {
			a.connectorCatalogGroup(c, "推荐", "featured", func(p connectorPreset) bool { return p.featured })
		}
	}
	matches := 0
	for _, category := range connectorCategories[1:] {
		if a.connectorUI.category != "" && a.connectorUI.category != "全部" && a.connectorUI.category != category {
			continue
		}
		matches += a.connectorCatalogGroup(c, category, category, func(p connectorPreset) bool {
			return p.category == category && (query == "" || strings.Contains(strings.ToLower(p.name+" "+p.description), query))
		})
	}
	if matches == 0 {
		ui.Text(c, "没有匹配的连接器").FontSize(theme.FontSecondary).TextColor(a.pal.Muted).PaddingY(theme.Space4)
	}
}

// Category states: neutral default, inverse selected ink/surface, neutral hover and press scale,
// selected surface switches immediately with its foreground, native keyboard focus. No disabled category.
func (a *App) connectorCategory(c *ui.Context, title string, selected bool) ui.Element {
	b := ui.ButtonBase(c.Key("connector-category-" + title)).Label("连接器分类：" + title).
		Checked(selected).Height(theme.SettingsActionHeight).PaddingX(theme.Space3).
		Radius(theme.RadiusInput).AlignItems(ui.Center).Justify(ui.Center).Shrink(0)
	bg, fg := ui.Transparent, a.pal.Muted
	if selected {
		bg, fg = a.pal.Text, a.pal.Bg
	}
	listRowFeedback(c, b, a.pal, false)
	if selected {
		b.Background(bg)
	}
	b.Children(func() { ui.Text(c, title).FontSize(theme.FontSecondary).TextColor(fg).SingleLine() })
	return b
}

func (a *App) connectorCatalogGroup(c *ui.Context, title, key string, include func(connectorPreset) bool) int {
	var entries []connectorPreset
	for _, p := range connectorPresets {
		if include(p) {
			entries = append(entries, p)
		}
	}
	if len(entries) == 0 {
		return 0
	}
	ui.Column(c.Key("catalog-" + key)).FillWidth().Gap(theme.Space4).Children(func() {
		ui.Text(c, title).FontSize(theme.FontSecondary).FontWeight(theme.WeightLabel).TextColor(a.pal.Text)
		w, _ := c.Size()
		cols := 2
		if w < theme.ConnectorTwoColMinWidth {
			cols = 1
		}
		for start := 0; start < len(entries); start += cols {
			ui.Row(c).FillWidth().Gap(theme.ConnectorGridGap).AlignItems(ui.Start).Children(func() {
				for _, p := range entries[start:min(start+cols, len(entries))] {
					ui.Column(c.Key(key + "-" + p.id)).Grow(1).Basis(0).MinWidth(0).Children(func() { a.connectorCatalogTile(c, p, key) })
				}
				if cols == 2 && start+1 == len(entries) {
					ui.Box(c).Grow(1).Basis(0)
				}
			})
		}
	})
	return len(entries)
}
func (a *App) connectorForPreset(p connectorPreset) *protocol.McpServerInfo {
	// Configuration is authoritative even when a status refresh has not returned.
	// Match the endpoint rather than the name: users can rename a catalog service.
	for _, sc := range a.mcpConfig {
		if (sc.Type != "http" && sc.Type != "sse") || strings.TrimRight(sc.URL, "/") != strings.TrimRight(p.url, "/") {
			continue
		}
		for i := range a.mcpServers {
			if a.mcpServers[i].Name == sc.Name {
				return &a.mcpServers[i]
			}
		}
		status := "disconnected"
		if sc.Disabled {
			status = "disabled"
		}
		return &protocol.McpServerInfo{Name: sc.Name, Status: status, Config: &protocol.McpServerConfigData{
			Type: sc.Type, URL: sc.URL, OAuth: sc.OAuth, Disabled: sc.Disabled, Headers: sc.Headers, Env: sc.Env,
		}}
	}
	return nil
}
func (a *App) connectorCatalogTile(c *ui.Context, p connectorPreset, section string) {
	ui.Row(c).FillWidth().MinHeight(theme.ConnectorTileHeight).Gap(theme.Space3).AlignItems(ui.Center).Children(func() {
		title := ui.ButtonBase(c.Key("catalog-open-" + p.id)).Label("连接器详情：" + p.name).Grow(1).Basis(0).MinWidth(0).Gap(theme.Space3).AlignItems(ui.Center).Justify(ui.Start).Radius(theme.RadiusInput)
		a.restoreConnectorFocus("catalog-open-"+p.id, title)
		listRowFeedback(c, title, a.pal, false)
		title.Children(func() {
			ui.Box(c).Size(theme.ConnectorMarkSize, theme.ConnectorMarkSize).Shrink(0).Radius(theme.RadiusCard).Background(a.pal.Card).Border(theme.BorderHairline, a.pal.Hairline).Center().Children(func() {
				ui.Icon(c, icons.Connector(p.id)).Size(theme.ConnectorGlyphSize, theme.ConnectorGlyphSize).TextColor(a.pal.Muted)
			})
			ui.Text(c, p.name).FontSize(theme.FontBody).TextColor(a.pal.Text).SingleLine().Ellipsis("…").Tooltip(p.name).MinWidth(0)
		})
		if title.Clicked() {
			a.connectorUI.catalogDetail = p.id
		}
		label := "连接"
		if sv := a.connectorForPreset(p); sv != nil {
			label = business.MCPServerStatus(*sv).Action
		}
		if a.mcpBusy && a.connectorUI.connecting == p.id {
			label = "连接中…"
		}
		if a.settingsSoftAction(c, "catalog-connect-"+section+"-"+p.id, label, settingsNeutral, a.mcpBusy).Label(label + " " + p.name).Clicked() {
			if sv := a.connectorForPreset(p); sv != nil {
				a.connectorUI.catalogDetail = p.id
				if business.MCPServerStatus(*sv).NeedsAuth {
					a.connectorUI.expanded = sv.Name
				}
			} else {
				a.connectCatalogPreset(p)
			}
		}
	})
}
func (a *App) connectorCatalogDetail(c *ui.Context, p connectorPreset) {
	ui.Row(c).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
		if a.iconButton(c, icons.ChevronLeft, theme.IconSmall, a.pal.Text, "返回连接器目录").Clicked() {
			a.connectorUI.catalogDetail = ""
			a.connectorUI.refocus = "catalog-open-" + p.id
		}
		ui.Text(c, p.name).FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(a.pal.Text).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
	})
	ui.Column(c).FillWidth().Padding(theme.Space3).Gap(theme.Space4).Background(a.pal.Card).Radius(theme.RadiusCard).Border(theme.BorderHairline, a.pal.Hairline).Children(func() {
		a.connectorHeading(c, p.name, p.description, nil)
		ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).Children(func() {
			if a.settingsAction(c, "查看连接器官方说明", "官方说明", settingsNeutral, false).Clicked() {
				c.Services().OpenURL(p.docs)
			}
			if a.connectorForPreset(p) == nil {
				label := "连接"
				if a.mcpBusy && a.connectorUI.connecting == p.id {
					label = "连接中…"
				}
				if a.settingsAction(c, "连接此服务", label, settingsNeutral, a.mcpBusy).Clicked() {
					a.connectCatalogPreset(p)
				}
			}
		})
	})
	if sv := a.connectorForPreset(p); sv != nil {
		a.connectorServer(c, *sv)
	}
}
func (a *App) connectCatalogPreset(p connectorPreset) {
	if a.mcpBusy {
		return
	}
	if sv := a.connectorForPreset(p); sv != nil {
		a.connectorUI.catalogDetail = p.id
		return
	}
	next, name := a.connectorPresetConfig(p)
	a.connectorUI.connecting = p.id
	a.pushMCPConfig(next, func() {
		a.connectorUI.catalogDetail = p.id
		a.connectorUI.expanded = name
		if sv := a.connectorForPreset(p); sv != nil && business.MCPServerStatus(*sv).NeedsAuth {
			a.updateMCPConnection(name)
		}
	})
}

func (a *App) connectorPresetConfig(p connectorPreset) ([]protocol.McpServerConfig, string) {
	name := p.id
	for suffix := 2; ; suffix++ {
		exists := false
		for _, sc := range a.mcpConfig {
			if sc.Name == name {
				exists = true
				break
			}
		}
		if !exists {
			break
		}
		name = fmt.Sprintf("%s-%d", p.id, suffix)
	}
	sc := protocol.McpServerConfig{Name: name, Type: "http", URL: p.url}
	if p.oauth {
		sc.OAuth = &protocol.OAuthMeta{}
	}
	next := append(append([]protocol.McpServerConfig(nil), a.mcpConfig...), sc)
	return next, name
}
