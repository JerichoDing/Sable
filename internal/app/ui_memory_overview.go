package app

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"

	"sable/internal/business"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/protocol"
	"sable/internal/theme"
)

type memoryCreateDraft struct {
	open               bool
	scope              int
	name, content, err string
	save               business.MutationGuard
}

func (a *App) memoryCreation() *memoryCreateDraft {
	return a.memCreates[a.projectRoot]
}

func (a *App) newMemoryCreation() *memoryCreateDraft {
	if a.memCreates == nil {
		a.memCreates = make(map[string]*memoryCreateDraft)
	}
	if a.memCreates[a.projectRoot] == nil {
		a.memCreates[a.projectRoot] = &memoryCreateDraft{scope: 1}
	}
	return a.memCreates[a.projectRoot]
}

func (a *App) loadMemoryOnEntry() {
	if a.workspacePromptTitle() != "" {
		return
	}
	a.ensureMemoryContext()
	list := a.memFiles.Current()
	if !list.Loaded && !list.Busy && list.Err == "" && a.memoryClient() != nil {
		a.loadMemoryList()
	}
}

// The list API exposes names and character counts, not excerpts or update dates.
// Show only that real metadata until a file is opened and read.
func (a *App) memoryOverview(c *ui.Context, files []protocol.MemoryFile, loaded, busy bool, err string) {
	visible := 0
	for _, file := range files {
		if a.memFilter == 1 && file.Scope != "project" || a.memFilter == 2 && file.Scope != "global" {
			continue
		}
		visible++
	}
	ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.Center).Gap(theme.Space2).Children(func() {
		if segmented(c, &a.memFilter, "全部记忆", "项目记忆", "全局记忆") && a.memOverviewSelected &&
			(a.memFilter == 1 && a.memSelScope != "project" || a.memFilter == 2 && a.memSelScope != "global") {
			a.clearMemorySelection()
		}
		ui.Box(c).Grow(1)
		if loaded {
			ui.Text(c, itoa(visible)+" 条记忆").FontSize(theme.FontCaption).TextColor(a.pal.Muted).SingleLine()
		}
		label := "刷新"
		if busy {
			label = "刷新中…"
		}
		a.ghostButton(c, "memory-refresh", label, busy, a.loadMemoryList)
	})
	if err != "" {
		a.memoryNotice(c, "memory-list-error", "列表加载失败："+err+"；请点击刷新重试", true)
	}
	if busy && !loaded {
		a.memoryNotice(c, "memory-list-loading", "正在加载记忆文件…", false)
	}
	if !loaded && !busy && err == "" {
		ui.Text(c, "尚未加载记忆文件，请点击刷新。").FontSize(theme.FontSecondary).TextColor(a.pal.Muted)
	}
	ui.Scroll(c.Key("memory-overview")).Scrollbars(false).FillWidth().Grow(1).MinHeight(0).Children(func() {
		width, _ := c.Size()
		available := max(theme.TeamCardMinWidth, width-a.frameLayout.sidebar-2*pagePad-theme.SidebarResizeWidth-theme.Space2)
		columns := min(3, max(1, int((available+theme.Space3)/(theme.TeamCardMinWidth+theme.Space3))))
		cardWidth := (available - float32(columns-1)*theme.Space3) / float32(columns)
		count := 0
		ui.Row(c).FillWidth().Wrap().Gap(theme.Space3).AlignItems(ui.Start).Children(func() {
			for _, file := range files {
				file := file
				if a.memFilter == 1 && file.Scope != "project" || a.memFilter == 2 && file.Scope != "global" {
					continue
				}
				count++
				id := business.MemoryPolicy{Root: a.projectRoot, Scope: file.Scope, Name: file.Name}
				card := ui.ButtonBase(c.Key("memory-card-" + file.Scope + "-" + file.Name)).Width(cardWidth).Shrink(0).
					Padding(theme.Space3).Gap(theme.Space2).Radius(theme.RadiusCard).AlignItems(ui.Start).
					Label("memory-file-" + file.Name).Description(memScopeLabel(file.Scope) + "记忆").Disabled(!id.Addressable())
				selected := a.memOverviewSelected && a.memSelScope == file.Scope && a.memSelName == file.Name
				card.AccessSelected(selected).Expanded(selected)
				if a.memOverviewFocus == file.Scope+"\x00"+file.Name {
					card.Focus().ScrollIntoView()
					a.memOverviewFocus = ""
				}
				bg, border := a.pal.Card, a.pal.Hairline
				if selected {
					bg, border = a.pal.AccentTint, a.pal.AccentBorder
				}
				if card.Hovered() {
					bg = a.pal.Hover.Over(bg)
				}
				if card.Pressed() {
					bg = a.pal.Press.Over(bg)
				}
				if card.FocusVisible() {
					border = a.pal.FocusRing
				}
				card.Background(components.ColorFade(c, card, "background", bg)).Border(theme.BorderHairline, border)
				card.Children(func() {
					ui.Column(c).FillWidth().Gap(theme.Space2).Children(func() {
						ui.Icon(c, icons.Memory).Size(theme.IconNav, theme.IconNav).TextColor(a.pal.AccentInk)
						ui.Text(c, file.Name).FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(a.pal.Text).FillWidth().SingleLine().Ellipsis("…").Tooltip(file.Name)
						ui.Text(c, memScopeLabel(file.Scope)+"记忆 · "+itoa(file.Chars)+" 字符").FontSize(theme.FontCaption).TextColor(a.pal.Muted).FillWidth().SingleLine()
						if business.IsBudgetOver(file) {
							ui.Text(c, "超出预算").FontSize(theme.FontCaption).TextColor(a.pal.Warning)
						}
					})
				})
				if card.Clicked() {
					if selected {
						a.memOverviewFocus = file.Scope + "\x00" + file.Name
						a.clearMemorySelection()
					} else {
						a.openMemFile(file.Scope, file.Name)
						a.memOverviewSelected, a.memOverviewReveal = true, true
					}
				}
			}
		})
		if a.memOverviewSelected && a.memSelName != "" {
			a.memoryOverviewDetail(c)
		}
		if loaded && count == 0 {
			ui.Text(c, "这里还没有记忆，可以新建一条。").FontSize(theme.FontSecondary).TextColor(a.pal.Muted).Wrap()
		}
	})
}

// Preview uses the same revision-checked read as the editor; it never fabricates excerpts.
func (a *App) memoryOverviewDetail(c *ui.Context) {
	read := a.memVersions.Current()
	ui.Column(c.Key("memory-inline-detail")).Label("记忆详情").FillWidth().Shrink(0).
		Padding(theme.Space3).Gap(theme.Space2).Radius(theme.RadiusCard).Background(a.pal.Card).
		Border(theme.BorderHairline, a.pal.Hairline).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(theme.Space2).Children(func() {
			title := ui.Text(c, a.memSelName).FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(a.pal.Text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
			if a.memOverviewReveal {
				title.ScrollIntoView()
				a.memOverviewReveal = false
			}
			a.ghostButton(c, "memory-inline-close", "收起", read.Busy, func() {
				a.memOverviewFocus = a.memSelScope + "\x00" + a.memSelName
				a.clearMemorySelection()
			}).Label("收起记忆详情")
		})
		ui.Text(c, memScopeLabel(a.memSelScope)+"记忆").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
		switch {
		case read.Busy:
			a.memoryNotice(c, "memory-inline-loading", "正在读取记忆…", false)
		case read.Err != "":
			a.memoryNotice(c, "memory-read-error", "读取失败："+read.Err, true)
			a.ghostButton(c, "memory-inline-retry", "重试", false, func() { a.openMemFile(a.memSelScope, a.memSelName); a.memOverviewSelected = true }).Label("重试读取记忆")
		case read.Loaded:
			ui.Scroll(c.Key("memory-inline-content")).Scrollbars(false).FillWidth().MaxHeight(theme.BotMemoryListHeight).Children(func() {
				ui.Text(c, a.memDraft.Value).FontSize(theme.FontSecondary).TextColor(a.pal.Text).Wrap().Selectable()
			})
			ui.Row(c).FillWidth().Justify(ui.Start).Children(func() {
				a.ghostButton(c, "memory-inline-edit", "编辑", false, func() { a.memOverviewSelected = false }).Label("编辑记忆")
			})
		}
	})
}

func (a *App) memoryBackButton(c *ui.Context) {
	blocked := a.memDraft.Busy() || a.memArchive.Busy() || a.memVersions.Current().Busy
	anchor := a.ghostButton(c, "memory-back", "返回记忆列表", blocked, func() {
		if a.memDraft.Dirty() {
			a.memBackConfirm = true
		} else {
			a.clearMemorySelection()
		}
	}).Label("返回记忆列表")
	components.Popover(c, anchor, &a.memBackConfirm, components.PopoverOptions{Key: "memory-back-confirm", Width: theme.ComposerMenuWidth, Label: "放弃记忆修改确认"}, func(panel ui.Element) {
		panel.AttachTo(anchor, ui.AnchorBottomStart, ui.AnchorTopStart).Gap(theme.Space2)
		a.settingsNote(c, "返回会放弃未保存的修改。", a.pal.Muted)
		ui.Row(c).FillWidth().Gap(theme.Space2).Justify(ui.End).Children(func() {
			if a.settingsAction(c, "memory-back-cancel", "继续编辑", settingsNeutral, blocked).Label("继续编辑记忆").Clicked() {
				a.memBackConfirm = false
				anchor.Focus()
			}
			if a.settingsAction(c, "memory-back-discard", "放弃修改", settingsDanger, blocked).Label("放弃记忆修改").Clicked() {
				a.clearMemorySelection()
			}
		})
	})
}

func (a *App) memoryCreateButton(c *ui.Context) {
	anchor := a.settingsAction(c, "memory-create", "新建记忆", settingsPrimary, false).Label("新建记忆")
	if anchor.Clicked() {
		draft := a.newMemoryCreation()
		draft.open = !draft.open
	}
	draft := a.memoryCreation()
	if draft == nil || !draft.open {
		return
	}
	components.Popover(c, anchor, &draft.open, components.PopoverOptions{Key: "memory-create-popover", Width: theme.QuickCaptureWidth, Label: "新建记忆表单"}, func(panel ui.Element) {
		panel.AttachTo(anchor, ui.AnchorBottomEnd, ui.AnchorTopEnd).Gap(theme.Space2)
		ui.Text(c, "新建记忆").FontSize(theme.FontSecondary).FontWeight(theme.WeightLabel).TextColor(a.pal.Text)
		ui.Column(c).FillWidth().Gap(theme.Space2).Disabled(draft.save.Busy()).Children(func() {
			name := ui.TextInput(c, &draft.name).Label("记忆文件名").Placeholder("文件名：字母、数字、下划线或连字符").FillWidth().AutoFocus()
			protectIMEEscape(name)
			segmented(c, &draft.scope, "全局记忆", "项目记忆")
			body := ui.TextArea(c, &draft.content).Label("记忆内容").Placeholder("输入需要保留的内容").FillWidth().Height(theme.CapabilityEditorHeight)
			protectIMEEscape(body)
		})
		if draft.err != "" {
			a.settingsError(c, "新建记忆错误", draft.err)
		}
		if draft.save.Busy() {
			ui.Text(c, "正在保存记忆…").Label("记忆保存中").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
		}
		ui.Row(c).FillWidth().Gap(theme.Space2).Justify(ui.End).Children(func() {
			if a.settingsAction(c, "memory-create-cancel", "取消", settingsNeutral, draft.save.Busy()).Label("取消新建记忆").Clicked() {
				delete(a.memCreates, a.projectRoot)
				anchor.Focus()
			}
			if a.settingsAction(c, "memory-create-save", "保存", settingsPrimary, draft.save.Busy()).Label("保存新记忆").Clicked() {
				a.createMemory(draft)
			}
		})
	})
	// Outside click and Escape suspend the draft; the explicit cancel discards it.
	if draft.save.Busy() {
		draft.open = true
	}
}

func (a *App) createMemory(d *memoryCreateDraft) {
	if d == nil || a.memoryCreation() != d || d.save.Busy() {
		return
	}
	name := strings.TrimSpace(d.name)
	base := strings.TrimSuffix(name, ".md")
	if base == "" {
		d.err = "请填写记忆文件名。"
		return
	}
	for _, r := range base {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			d.err = "文件名仅支持英文字母、数字、下划线和连字符。"
			return
		}
	}
	if strings.TrimSpace(d.content) == "" {
		d.err = "请填写记忆内容。"
		return
	}
	client, root := a.memoryClient(), a.projectRoot
	if client == nil {
		d.err = memoryDisconnected
		return
	}
	if d.scope == 1 && root == "" {
		d.err = "请先选择项目文件夹。"
		return
	}
	ticket, ok := d.save.Start(root)
	if !ok {
		return
	}
	d.err = ""
	project := ""
	if d.scope == 1 {
		project = root
	}
	req := protocol.WriteMemoryRequest{ProjectRoot: project, Name: base + ".md", Content: d.content, CreateOnly: true}
	a.launchWorkspaceIO(func() func() {
		res, err := client.WriteMemory(context.Background(), req)
		return func() {
			if a.memCreates[root] != d || !d.save.Finish(ticket) {
				return
			}
			if err != nil {
				d.err = err.Error()
			} else {
				delete(a.memCreates, root)
				if a.projectRoot == root {
					a.memWarn = res.Warn
					a.refreshMemoryAfterMutation()
				} else if project == "" {
					// Global memory is visible from every workspace.
					a.refreshMemoryAfterMutation()
				}
			}
			a.invalidate()
		}
	})
}
