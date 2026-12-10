// Package term 封装 terminal 插件（官方 Ghostty libghostty-vt，纯原生
// 无 cgo）：多 Tab 终端页（R-M3.1）——独立 shell、工作目录跟随
// projectRoot、明暗主题跟随。创建失败（原生库缺失等）降级为错误
// 占位，不阻塞应用。
package term

import (
	"strconv"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"

	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/theme"
)

// Tab 是一个终端 Tab。
type Tab struct {
	term *terminal.Terminal
	err  error
}

// Page 是终端页状态：Tab 集合与当前激活 Tab。
type Page struct {
	fontFamily string
	fontSize   int
	tabs       []*Tab
	active     int
	dir        string
	command    []string
	track      int // 0=user PTY, 1=Agent read-only output
	agent      *AgentOutputStore
}

// NewPage 建页并开首个 Tab（dir 为工作目录）。
func NewPage(dir string) *Page {
	return NewPageCommand(dir, nil)
}

// NewPageCommand starts a selected local shell without command-string parsing.
func NewPageCommand(dir string, command []string) *Page {
	p := &Page{dir: dir, command: append([]string(nil), command...), agent: NewAgentOutputStore()}
	p.tabs = append(p.tabs, newTabCommand(dir, p.command))
	return p
}

// AgentOutput returns the isolated read-only sink used by Chat to mirror
// sidecar bash results. It never exposes a user PTY.
func (p *Page) AgentOutput() *AgentOutputStore {
	if p.agent == nil {
		p.agent = NewAgentOutputStore()
	}
	return p.agent
}

// SetTrack selects the user PTY (0) or Agent output (1) view. It is exposed
// for tests and App-level routing; changing it does not create or close tabs.
func (p *Page) SetTrack(track int) {
	if track != 1 {
		track = 0
	}
	p.track = track
}

func (p *Page) Track() int { return p.track }

func newTab(dir string) *Tab {
	return newTabCommand(dir, nil)
}

func newTabCommand(dir string, command []string) *Tab {
	t := &Tab{}
	t.term, t.err = terminal.New(terminal.Options{
		Dir:         dir,
		Command:     command,
		OptionAsAlt: true, // macOS Option 作 Meta，开发者习惯
	})
	return t
}

// NewTab 开新 Tab。
func (p *Page) NewTab() {
	tab := newTabCommand(p.dir, p.command)
	if tab.term != nil {
		tab.term.SetFont(terminal.Font{Family: p.fontFamily, Size: float32(p.fontSize)})
	}
	p.tabs = append(p.tabs, tab)
	p.active = len(p.tabs) - 1
}

// CloseTab 关当前 Tab（最后一个不可关——保留空页语义由调用方处理）。
func (p *Page) CloseTab() { p.closeTabAt(p.active) }

func (p *Page) closeTabAt(index int) {
	if len(p.tabs) <= 1 || index < 0 || index >= len(p.tabs) {
		return
	}
	if t := p.tabs[index]; t.term != nil {
		t.term.Close()
	}
	p.tabs = append(p.tabs[:index], p.tabs[index+1:]...)
	if p.active > index {
		p.active--
	}
	if p.active >= len(p.tabs) {
		p.active = len(p.tabs) - 1
	}
}

// Terminal 暴露激活 Tab 的底层终端（测试用）。
func (p *Page) Terminal() *terminal.Terminal {
	if len(p.tabs) == 0 || p.active < 0 || p.active >= len(p.tabs) {
		return nil
	}
	if t := p.tabs[p.active]; t != nil {
		return t.term
	}
	return nil
}

// View 画终端页：Tab 条 + 当前终端。
func (p *Page) View(c *ui.Context) {
	pal := theme.PaletteFor(c.Theme())
	ui.Column(c).Fill().Children(func() {
		// 双轨切换条：用户 PTY 与 Agent 只读输出共用一个页签层，
		// 但执行器和生命周期完全分离。
		ui.Row(c).Shrink(0).Gap(theme.Space1).Padding(theme.Space2, theme.Space3).
			BorderWidth(0, 0, 1, 0).BorderColor(pal.Hairline).Children(func() {
			p.trackButton(c, 0, "用户终端")
			p.trackButton(c, 1, "Agent 输出")
			ui.Box(c).Grow(1)
			if p.track == 1 {
				count := len(p.AgentOutput().Snapshot())
				ui.Text(c, "只读 · "+strconv.Itoa(count)+" 条").FontSize(theme.FontCaption).TextColor(pal.Muted)
			}
		})
		if p.track == 1 {
			p.agentView(c, pal)
			return
		}
		// Selecting and closing are sibling actions, never nested buttons. The
		// tab strip scrolls independently so a large tab count cannot hide New.
		closeIndex := -1
		ui.Row(c).Shrink(0).Gap(theme.Space1).Padding(theme.Space2, theme.Space3).
			BorderWidth(0, 0, 1, 0).BorderColor(pal.Hairline).Children(func() {
			ui.ScrollHorizontal(c.Key("terminal-tabs")).Scrollbars(false).Grow(1).Height(theme.ControlHeightPill).Children(func() {
				for i := range p.tabs {
					i := i
					title := "Shell " + strconv.Itoa(i+1)
					group := ui.Row(c.Key("term-tab-group-" + strconv.Itoa(i))).Shrink(0).Gap(theme.Space1)
					group.Children(func() {
						row := p.tabButton(c, "term-tab-"+strconv.Itoa(i), title, i == p.active)
						if row.Clicked() {
							p.active = i
						}
						if len(p.tabs) > 1 {
							closeButton := p.tabAction(c, "关闭终端 "+title, "", false, icons.Close)
							if !group.Hovered() && !row.FocusVisible() && !closeButton.FocusVisible() {
								closeButton.Opacity(0)
							}
							if closeButton.Clicked() {
								closeIndex = i
							}
						}
					})
				}
			})
			if p.tabAction(c, "term-new", "新终端", false, icons.Plus).Clicked() {
				p.NewTab()
			}
		})
		if closeIndex >= 0 {
			p.closeTabAt(closeIndex)
		}
		p.ViewPane(c)
	})
}

// ViewPane renders the active PTY inside a host-owned tab strip.
func (p *Page) ViewPane(c *ui.Context) {
	pal := theme.PaletteFor(c.Theme())
	if len(p.tabs) == 0 {
		ui.Text(c, "暂无终端，请创建新终端").FontSize(theme.FontBody).TextColor(pal.Muted)
		return
	}
	// 当前终端。
	t := p.tabs[p.active]
	if t.err != nil {
		ui.Column(c).Grow(1).Center().Gap(theme.Space2).Children(func() {
			ui.Text(c, "终端不可用").FontSize(theme.FontTitle).
				FontWeight(theme.WeightLabel).TextColor(pal.Text)
			ui.Text(c, t.err.Error()).FontSize(theme.FontBody).TextColor(pal.Muted)
		})
		return
	}
	terminal.View(c, t.term).Fill().AutoFocus()
}

// tabButton belongs to the independent terminal package (app kit cannot be
// imported here). States: neutral/hover/press/focus and a checkmarked selection.
func (p *Page) tabButton(c *ui.Context, key, label string, selected bool) ui.Element {
	return p.tabAction(c, key, label, selected, nil)
}

func (p *Page) tabAction(c *ui.Context, key, label string, selected bool, icon *ui.SVG) ui.Element {
	pal := theme.PaletteFor(c.Theme())
	b := ui.ButtonBase(c.Key(key)).Height(theme.ControlHeightRow).Shrink(0).
		PaddingX(theme.Space3).Gap(theme.Space1).Radius(theme.RadiusInput).AlignItems(ui.Center).Label(key).Checked(selected)
	bg := ui.Transparent
	if selected {
		bg = pal.Press
	} else if b.Pressed() {
		bg = pal.Press
	} else if b.Hovered() {
		bg = pal.Hover
	}
	if selected {
		b.Background(bg)
	} else {
		b.Background(components.ColorFade(c, b, "term-tab-bg", bg))
	}
	b.Children(func() {
		if selected {
			icon = icons.Check
		}
		if icon != nil {
			ui.Icon(c, icon).Size(theme.IconSmall, theme.IconSmall).Shrink(0).TextColor(pal.Text).Label("term-icon-" + key)
		}
		if label != "" {
			ui.Text(c, label).FontSize(theme.FontSecondary).FontWeight(theme.WeightLabel).TextColor(pal.Text).SingleLine()
		}
	})
	return b
}

func (p *Page) trackButton(c *ui.Context, track int, label string) {
	if p.tabButton(c, "term-track-"+strconv.Itoa(track), label, p.track == track).Clicked() {
		p.SetTrack(track)
	}
}

func (p *Page) agentView(c *ui.Context, pal theme.Palette) {
	entries := p.AgentOutput().RecentSnapshot(80)
	ui.Column(c).Grow(1).Fill().Padding(theme.Space4).Gap(theme.Space2).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, "Agent 命令输出").FontSize(theme.FontTitle).FontWeight(theme.WeightLabel).
				TextColor(pal.Text)
			ui.Box(c).Grow(1)
			ui.Text(c, "sidecar bash · 只读").FontSize(theme.FontCaption).TextColor(pal.Muted)
		})
		if len(entries) == 0 {
			ui.Box(c).Grow(1).FillWidth().Center().Children(func() {
				ui.Text(c, "Agent 尚未执行命令").FontSize(theme.FontBody).TextColor(pal.Muted)
			})
			return
		}
		ui.Scroll(c.Key("agent-output-list")).Scrollbars(false).Grow(1).FillWidth().Gap(theme.Space2).Children(func() {
			for i, entry := range entries {
				p.agentEntry(c, pal, i, entry)
			}
		})
	})
}

func (p *Page) agentEntry(c *ui.Context, pal theme.Palette, index int, entry AgentOutput) {
	status := "已完成"
	statusColor := pal.Success
	switch entry.Status {
	case AgentRunning:
		status, statusColor = "运行中…", pal.Accent
	case AgentFailed:
		status, statusColor = "失败", pal.Danger
	}
	ui.Box(c.Key("agent-output-" + strconv.Itoa(index))).FillWidth().Padding(theme.Space3).
		Radius(theme.RadiusCard).Background(pal.Surface).Children(func() {
		ui.Row(c).Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(theme.Space2, theme.Space2).Shrink(0).Radius(theme.RadiusPill).Background(statusColor)
			ui.Text(c, "Agent · "+status).FontSize(theme.FontSecondary).
				FontWeight(theme.WeightLabel).TextColor(pal.Text)
			ui.Box(c).Grow(1)
			meta := entry.SessionID + " / " + entry.ToolCallID
			ui.Text(c, meta).FontSize(theme.FontCaption).TextColor(pal.Muted).
				SingleLine().Ellipsis("…").Tooltip(meta).Grow(1).MinWidth(0)
		})
		ui.Text(c, entry.Command).FontSize(theme.FontSecondary).TextColor(pal.AccentInk).
			SingleLine().Ellipsis("…").Tooltip(entry.Command).Padding(theme.Space1, 0)
		if entry.Output == "" {
			ui.Text(c, "（暂无输出）").FontSize(theme.FontCaption).TextColor(pal.Muted)
		} else {
			ui.Box(c).FillWidth().MaxHeight(180).Padding(theme.Space2).Radius(theme.RadiusInput).
				Background(pal.CodeBg).Border(theme.BorderHairline, pal.CodeBorder).Children(func() {
				ui.Scroll(c.Key("agent-output-scroll-" + strconv.Itoa(index))).Scrollbars(false).MaxHeight(164).Children(func() {
					ui.Text(c, entry.Output).FontSize(theme.FontCaption).TextColor(pal.Text).Selectable()
				})
			})
		}
		if entry.Truncated {
			ui.Text(c, "输出已截断（Pi SDK 已限制回注大小）").FontSize(theme.FontCaption).TextColor(pal.Muted)
		}
		if entry.Error != "" && entry.Status == AgentFailed {
			ui.Text(c, entry.Error).FontSize(theme.FontCaption).TextColor(pal.Danger).Selectable()
		}
	})
}

// Close 关闭全部终端与其子进程。
func (p *Page) Close() {
	for _, t := range p.tabs {
		if t.term != nil {
			t.term.Close()
		}
	}
}

// SetFont updates existing PTYs without recreating shells and is retained for
// newly opened tabs. Called from the UI thread; unchanged values are a no-op.
func (p *Page) SetFont(family string, size int) {
	size = theme.NormalizeUserFont(size, theme.TerminalFontDefault)
	if p.fontFamily == family && p.fontSize == size {
		return
	}
	p.fontFamily, p.fontSize = family, size
	for _, tab := range p.tabs {
		if tab.term != nil {
			tab.term.SetFont(terminal.Font{Family: family, Size: float32(size)})
		}
	}
}
