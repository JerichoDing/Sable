// Package toolchips implements the Beautiful UI Tool Chips business component:
// a compact expandable summary trigger plus structured per-tool chips showing
// name, status (Running/Success/Failed/Cancelled), summary, duration and
// sanitized read-only details. Collapsed state always surfaces failure counts
// so errors are never hidden by folding.
package toolchips

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/theme"
)

// Status describes a tool call execution outcome.
type Status int

const (
	StatusRunning Status = iota
	StatusSuccess
	StatusFailed
	StatusCancelled
)

// ToolItem represents one read-only, already-sanitized tool execution.
type ToolItem struct {
	ID          string
	Name        string // Raw tool name, e.g. "read", "bash", "edit", "web_search"
	DisplayName string // Optional human-readable action label (falls back to HumanActionLabel(Name))
	Summary     string // Short target/argument summary
	Detail      string // Optional sanitized payload/output preview
	SlowHint    string // Optional gentle guidance shown while a running tool takes unusually long
	Status      Status
	Duration    time.Duration // Optional elapsed duration
}

// HumanActionLabel maps technical tool identifiers into concise human-readable
// Chinese action verbs (inspired by EverMe's agentTask.tool.* wording).
// Unknown tool names fall back to their trimmed original name.
func HumanActionLabel(name string) string {
	raw := strings.TrimSpace(name)
	if raw == "" {
		return "执行工具"
	}
	low := strings.ToLower(raw)
	switch low {
	case "read", "read_file", "view_file", "cat":
		return "读取文件"
	case "write", "write_file", "create_file":
		return "写入文件"
	case "edit", "edit_file", "replace", "patch", "apply_patch":
		return "修改文件"
	case "delete", "delete_file", "remove_file", "rm":
		return "删除文件"
	case "move", "move_file", "rename":
		return "移动文件"
	case "bash", "shell", "execute", "run_command", "terminal":
		return "运行命令"
	case "grep", "search", "ripgrep", "grep_search", "search_content":
		return "搜索内容"
	case "glob", "find", "find_files", "list_dir", "ls":
		return "查找文件"
	case "web_search", "search_web":
		return "网页搜索"
	case "web_fetch", "fetch", "fetch_url":
		return "获取网页"
	case "ask_user", "question":
		return "询问确认"
	}
	switch {
	case strings.HasPrefix(low, "browser"):
		return "浏览器操作"
	case strings.HasPrefix(low, "memory"):
		return "读写记忆"
	case strings.HasPrefix(low, "vault"):
		return "访问知识库"
	case strings.HasPrefix(low, "todo"), strings.HasPrefix(low, "plan"), strings.HasPrefix(low, "calendar"), strings.HasPrefix(low, "reminder"):
		return "规划日程"
	case strings.HasPrefix(low, "delegate"), strings.HasPrefix(low, "subagent"):
		return "子任务协作"
	case strings.HasPrefix(low, "computer"), strings.HasPrefix(low, "desktop"), strings.HasPrefix(low, "screen"):
		return "桌面操作"
	case isPascalCaseMcpTool(raw):
		return "MCP 调用"
	default:
		return raw
	}
}

func isPascalCaseMcpTool(name string) bool {
	if len(name) == 0 || name[0] < 'A' || name[0] > 'Z' {
		return false
	}
	for i := 1; i < len(name); i++ {
		ch := name[i]
		if !((ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9')) {
			return false
		}
	}
	return true
}

// Model holds pure display data for a group of tool calls.
type Model struct {
	Key          string
	SummaryTitle string // Optional override; defaults to "N 次工具调用"
	MessageCount int    // Optional companion message count
	Items        []ToolItem
}

// Props binds model, controlled expand state, and optional item selection.
type Props struct {
	Model          Model
	Expanded       *bool
	ExpandedItemID *string // Optional controlled ID of item whose Detail is open
	Sound          *components.AudioService
	OnToggle       func(expanded bool)
	OnSelectItem   func(item ToolItem)
}

// View renders the Beautiful UI Tool Chips summary and expandable detail list.
func View(c *ui.Context, props Props) ui.Element {
	p := theme.PaletteFor(c.Theme())
	m := props.Model
	if len(m.Items) == 0 {
		return ui.Box(c)
	}
	ctx := c
	if m.Key != "" {
		ctx = c.Key(m.Key)
	}
	expanded := false
	if props.Expanded != nil {
		expanded = *props.Expanded
	}

	running, failed, cancelled := 0, 0, 0
	for _, it := range m.Items {
		switch it.Status {
		case StatusRunning:
			running++
		case StatusFailed:
			failed++
		case StatusCancelled:
			cancelled++
		}
	}

	summary := m.SummaryTitle
	if summary == "" {
		summary = fmt.Sprintf("%d 次工具调用", len(m.Items))
		if m.MessageCount > 0 {
			summary = fmt.Sprintf("%s · %d 条消息", summary, m.MessageCount)
		}
	}

	wrap := ui.Column(ctx).FillWidth().Gap(theme.Space1)
	wrap.Children(func() {
		// Summary trigger button.
		trigger := ui.ButtonBase(c.Key("tc-summary")).Role(ui.RoleDisclosure).Expanded(expanded).
			AlignSelf(ui.Start).MinHeight(theme.ControlHeightRow).
			Padding(theme.Space1, theme.Space2).Gap(theme.Space1 + theme.SpaceHalf).
			Radius(theme.RadiusControl).AlignItems(ui.Center).Label(summary)
		bg := p.Canvas
		border := p.LineSoft
		if failed > 0 && !expanded {
			bg = p.DangerTint
			border = p.DangerBorder
		} else if trigger.Pressed() {
			bg = p.Press.Over(p.Canvas)
		} else if trigger.Hovered() {
			bg = p.Hover.Over(p.Canvas)
		}
		trigger.Background(components.ColorFade(c, trigger, "tc-bg", bg)).Border(theme.BorderHairline, border)
		trigger.Children(func() {
			if running > 0 {
				components.Spinner(c, theme.IconXS, true, p.AccentInk)
			} else if failed > 0 {
				ui.Icon(c, icons.AlertCircle).Size(theme.IconXS, theme.IconXS).Shrink(0).TextColor(p.Danger)
			} else {
				ui.Icon(c, icons.Terminal).Size(theme.IconXS, theme.IconXS).Shrink(0).TextColor(p.Muted)
			}
			ui.Text(c, summary).FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).
				TextColor(p.Text).SingleLine().Ellipsis("…")
			if failed > 0 {
				components.Badge(c, components.BadgeOptions{
					Text:    fmt.Sprintf("%d 失败", failed),
					Variant: components.BadgeDanger,
					Pill:    true,
				})
			} else if running > 0 {
				components.Badge(c, components.BadgeOptions{
					Text:    fmt.Sprintf("%d 运行中", running),
					Variant: components.BadgeAccent,
					Pill:    true,
				})
			} else if cancelled > 0 {
				components.Badge(c, components.BadgeOptions{
					Text:    fmt.Sprintf("%d 已取消", cancelled),
					Variant: components.BadgeWarning,
					Pill:    true,
				})
			}
			chev := ui.Icon(c, icons.ChevronRight).Size(theme.IconXS, theme.IconXS).Shrink(0).TextColor(p.Muted)
			angle := float32(0)
			if expanded {
				angle = 90
			}
			chev.Rotate(angle)
		})
		if trigger.Clicked() {
			next := !expanded
			if props.Expanded != nil {
				*props.Expanded = next
			}
			if next {
				components.EmitAudio(props.Sound, components.EventPress)
			} else {
				components.EmitAudio(props.Sound, components.EventRelease)
			}
			if props.OnToggle != nil {
				props.OnToggle(next)
			}
		}

		if !expanded {
			return
		}

		Rows(c, props)
	})
	return wrap
}

// Rows renders the individual calls inside an already-disclosed execution trace.
func Rows(c *ui.Context, props Props) ui.Element {
	p := theme.PaletteFor(c.Theme())
	// Expanded tool rows.
	return ui.Column(c.Key("tc-list")).FillWidth().Padding(theme.Space1, 0, theme.Space1, theme.Space2).
		Gap(theme.Space1).BorderWidth(0, 0, 0, 2).BorderColor(p.Hairline).Children(func() {
		for i, item := range props.Model.Items {
			item := item
			key := item.ID
			if key == "" {
				key = fmt.Sprintf("tool-%d", i)
			}
			detailOpen := props.ExpandedItemID != nil && *props.ExpandedItemID == key && strings.TrimSpace(item.Detail) != ""
			actionLabel := strings.TrimSpace(item.DisplayName)
			if actionLabel == "" {
				actionLabel = HumanActionLabel(item.Name)
			}
			showRawTag := item.Name != "" && !strings.EqualFold(actionLabel, item.Name)
			row := ui.ButtonBase(c.Key(key)).FillWidth().MinHeight(theme.ControlHeightRow).
				Padding(theme.Space1, theme.Space2).Gap(theme.Space2).Radius(theme.RadiusChip).
				AlignItems(ui.Center).Label(item.Name + " " + item.Summary).Tooltip(item.Name)
			if strings.TrimSpace(item.Detail) != "" {
				row.Role(ui.RoleDisclosure).Expanded(detailOpen)
			}
			rowBg := p.Inset
			rowBorder := p.LineSoft
			if item.Status == StatusFailed {
				rowBg = p.DangerTint
				rowBorder = p.DangerBorder
			} else if row.Pressed() {
				rowBg = p.Press.Over(p.Inset)
			} else if row.Hovered() {
				rowBg = p.Hover.Over(p.Inset)
			}
			row.Background(components.ColorFade(c, row, "tc-row-bg", rowBg)).Border(theme.BorderHairline, rowBorder)
			row.Children(func() {
				renderToolStatus(c, item.Status, p)
				ui.Text(c, actionLabel).FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).
					TextColor(p.Text).SingleLine().Shrink(0)
				if showRawTag {
					ui.Text(c, item.Name).FontSize(theme.FontCaption).Font("monospace").
						TextColor(p.Muted).SingleLine().Shrink(0)
				}
				if item.Summary != "" {
					ui.Text(c, item.Summary).FontSize(theme.FontCaption).TextColor(p.Muted).
						Grow(1).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(item.Summary)
				} else {
					ui.Spacer(c)
				}
				if item.Duration > 0 {
					ui.Text(c, formatToolDuration(item.Duration)).
						FontSize(theme.FontCaption).Font("monospace").TextColor(p.Muted).SingleLine().Shrink(0)
				}
				if strings.TrimSpace(item.Detail) != "" {
					chev := ui.Icon(c, icons.ChevronRight).Size(theme.IconXS, theme.IconXS).Shrink(0).TextColor(p.Muted)
					angle := float32(0)
					if detailOpen {
						angle = 90
					}
					chev.Rotate(angle)
				}
			})
			if item.Status == StatusRunning && strings.TrimSpace(item.SlowHint) != "" {
				ui.Row(c.Key(key+"-slow")).FillWidth().Padding(theme.Space1, theme.Space2).
					Radius(theme.RadiusChip).Background(p.WarningTint).Border(theme.BorderHairline, p.WarningBorder).
					AlignItems(ui.Center).Gap(theme.Space1).Label("长耗时提示").Children(func() {
					ui.Icon(c, icons.AlertCircle).Size(theme.IconXS, theme.IconXS).Shrink(0).TextColor(p.Warning)
					ui.Text(c, item.SlowHint).FontSize(theme.FontCaption).TextColor(p.Warning).Wrap()
				})
			}
			if row.Clicked() {
				components.EmitAudio(props.Sound, components.EventPress)
				if props.ExpandedItemID != nil && strings.TrimSpace(item.Detail) != "" {
					if *props.ExpandedItemID == key {
						*props.ExpandedItemID = ""
					} else {
						*props.ExpandedItemID = key
					}
				}
				if props.OnSelectItem != nil {
					props.OnSelectItem(item)
				}
			}
			if detailOpen {
				ui.Scroll(c.Key(key+"-detail")).Scrollbars(false).FillWidth().MaxHeight(theme.ProviderMenuMaxHeight).Padding(theme.Space2).
					Radius(theme.RadiusChip).Background(p.CodeBg).Border(theme.BorderHairline, p.CodeBorder).
					Children(func() {
						ui.Text(c, item.Detail).FontSize(theme.FontCaption).Font("monospace").
							TextColor(p.Text).Wrap().Selectable()
					})
			}
		}
	})
}

func renderToolStatus(c *ui.Context, st Status, p theme.Palette) {
	switch st {
	case StatusRunning:
		components.Spinner(c, theme.IconXS, true, p.AccentInk)
	case StatusFailed:
		ui.Icon(c, icons.AlertCircle).Size(theme.IconXS, theme.IconXS).Shrink(0).TextColor(p.Danger)
	case StatusCancelled:
		ui.Icon(c, icons.Stop).Size(theme.IconXS, theme.IconXS).Shrink(0).TextColor(p.Warning)
	default:
		ui.Icon(c, icons.Check).Size(theme.IconXS, theme.IconXS).Shrink(0).TextColor(p.Success)
	}
}

func formatToolDuration(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	return fmt.Sprintf("%.1fs", d.Seconds())
}
