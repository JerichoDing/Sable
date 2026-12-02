package chat

import (
	"github.com/egoist/mygo/ui"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/theme"
)

// ---------------------------------------------------------------------------
// 会话栏
// ---------------------------------------------------------------------------

func (ch *Chat) sessionColumn(c *ui.Context) {
	ch.sessionColumnWidth(c, sessColWidth)
}

func (ch *Chat) sessionColumnWidth(c *ui.Context, width float32) {
	ch.sessionColumnWithList(c, width, &ch.sessList)
}

func (ch *Chat) sessionColumnWithList(c *ui.Context, width float32, list *ui.ListState) {
	// 帧首快照（同 View 的 msgs）：会话列表刷新经 onMain 派发，
	// 防帧内重入越界。
	sessions := ch.sessions
	list.Key = func(i int) any { return sessions[i].id }
	column := ui.Column(c).FillHeight().MinWidth(0)
	if width > 0 {
		column.Width(width)
	} else {
		column.FillWidth()
	}
	column.Children(func() {
		ui.Row(c).Height(theme.ChatHeaderHeight).Shrink(0).FillWidth().PaddingX(theme.Space2).Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "会话").FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(ch.pal.Text).Grow(1)
			if ch.iconAction(c, "new-session", "新会话", iconChatPlus, false, ch.compacting).Clicked() {
				ch.sessionDrawer = false
				ch.NewSession()
			}
		})
		ui.List(c, list, len(sessions), func(i int) {
			ch.sessionRow(c, sessions[i])
		}).Scrollbars(false).Grow(1).Padding(0, theme.Space2)
	})
}

// sessionExecutionOptions keeps execution preferences separate from view actions.
func (ch *Chat) sessionExecutionOptions(c *ui.Context) {
	plan := ch.planMode
	// 计划模式行：标签左对齐 + 右侧开关（与 ghostRow 同构，替代
	// 框架默认 Toggle 的居中样子）。
	ui.Row(c).FillWidth().Height(theme.ControlHeightPill).AlignItems(ui.Center).
		PaddingX(theme.Space3).Children(func() {
		ui.Text(c, "计划模式（只读）").FontSize(theme.FontSecondary).
			TextColor(ch.pal.Muted).SingleLine()
		ui.Box(c).Grow(1)
		if ui.Toggle(c, &plan, "").Label("计划模式").Disabled(ch.team != nil).Changed() {
			ch.togglePlan()
		}
	})
	efficiency := ch.efficiencyMode
	ui.Row(c).FillWidth().Height(theme.ControlHeightPill).AlignItems(ui.Center).
		PaddingX(theme.Space3).Children(func() {
		ui.Text(c, "效率模式（新会话）").FontSize(theme.FontSecondary).
			TextColor(ch.pal.Muted).SingleLine()
		ui.Box(c).Grow(1)
		if ui.Toggle(c, &efficiency, "").Label("效率模式").Disabled(ch.team != nil).Changed() {
			ch.ToggleEfficiencyMode()
		}
	})
}

func (ch *Chat) sessionViewOptions(c *ui.Context) {
	if ch.OnToggleSplit != nil {
		ch.ghostRow(c, "toggle-split", "并排会话", icons.Split, func() { ch.sessionDrawer, ch.toolsOpen = false, false; ch.OnToggleSplit() })
	}
	if ch.OnFork != nil && len(ch.messages) > 0 {
		ch.ghostRow(c, "fork-split", "分叉到并排栏", icons.Branch, func() { ch.sessionDrawer, ch.toolsOpen = false, false; ch.OnFork() })
	}
}

// ghostRow 是会话栏的次级动作行：透明底、悬停垫 Hover 层（ColorFade
// 120ms），与主按钮同高（ControlHeightPill），文字 Muted/Secondary；
// 保留默认焦点环（可访问性：FocusRing(false) 须有替代焦点指示）。
func (ch *Chat) ghostRow(c *ui.Context, key, label string, icon *ui.SVG, fn func()) {
	b := ui.ButtonBase(c.Key(key)).FillWidth().Height(theme.ControlHeightPill).
		Radius(theme.RadiusInput).AlignItems(ui.Center).Justify(ui.Start).
		PaddingX(theme.Space3).Gap(theme.Space2).Label(label)
	bg := ui.Transparent
	if b.Pressed() {
		bg = ch.pal.Press
	} else if b.Hovered() {
		bg = ch.pal.Hover
	}
	b.Background(components.ColorFade(c, b, "bg", bg))
	b.Children(func() {
		ui.Icon(c, icon).Size(theme.IconBody, theme.IconBody).Shrink(0).TextColor(ch.pal.Muted)
		ui.Text(c, label).FontSize(theme.FontSecondary).TextColor(ch.pal.Muted).SingleLine()
	})
	if b.Clicked() {
		fn()
	}
}
