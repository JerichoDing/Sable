// 记忆管理页（PP-01 Task 8）：三层记忆的查看/编辑/归档。左列文件列表
// （global+project，超预算红点），右侧 TextArea 编辑器 + 保存/归档；
// 保存冲突出横幅（复用权限横幅视觉族），提供覆盖选项。
//
// 状态矩阵：列表区区分未加载/loading/error/empty/ready，失败保留已知列表；
// 文件读取 loading/error 保留同文件草稿，读取中只读；保存/归档 loading
// 禁用冲突操作，失败保留草稿并可重试；版本 loading/error 禁用恢复，可关闭；
// 所有异步成功/失败回填先验证 App、项目、文件与请求代次。
package app

import (
	"context"
	"errors"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"sable/internal/business"
	"sable/internal/components"
	"sable/internal/memory"
	"sable/internal/protocol"
	"sable/internal/theme"
)

// All fields are owned by this App's UI thread. A worker receives only its
// captured RPC request and ticket, never a mutable draft or a global cache.
type memoryPageState struct {
	memFiles workspaceList[[]protocol.MemoryFile]
	*memoryEditorState
	memEditors     map[string]*memoryEditorState
	memoryOverride memoryAPI
	memFilter      int
	memCreates     map[string]*memoryCreateDraft
}

// Each workspace owns its editor and its in-flight operation guards.
type memoryEditorState struct {
	memSelScope, memSelName                 string
	memDraft                                business.DraftForm[string]
	memRev                                  string
	memVersions                             business.AsyncResource[[]string]
	memPreviewMode, memConflict             bool
	memWarn, memWriteError, memArchiveError string
	memArchive                              business.MutationGuard
	memViewVersion                          string
	memViewContent                          business.AsyncResource[string]
	memOverviewSelected, memOverviewReveal  bool
	memOverviewFocus                        string
	memPending                              *protocol.MemoryFile
	memArchiveConfirm, memBackConfirm       bool
	memRestoreConfirm                       bool
	memChanged                              bool
}

type memoryAPI interface {
	ListMemory(context.Context, protocol.ListMemoryRequest) (protocol.ListMemoryResponse, error)
	ReadMemory(context.Context, protocol.ReadMemoryRequest) (protocol.ReadMemoryResponse, error)
	WriteMemory(context.Context, protocol.WriteMemoryRequest) (protocol.WriteMemoryResponse, error)
	ArchiveMemory(context.Context, protocol.ArchiveMemoryRequest) error
}

func (a *App) memoryClient() memoryAPI {
	if a.memoryOverride != nil {
		return a.memoryOverride
	}
	return a.piClient()
}

const memoryDisconnected = "sidecar 未连接，请连接后重试"

func (a *App) ensureMemoryContext() {
	oldRoot := a.memFiles.Current().Scope
	if a.memoryEditorState == nil {
		a.memoryEditorState = &memoryEditorState{}
	}
	if a.memEditors == nil {
		a.memEditors = make(map[string]*memoryEditorState)
		a.memEditors[oldRoot] = a.memoryEditorState
	}
	if a.memFiles.EnsureScope(a.projectRoot) {
		if draft := a.memCreates[oldRoot]; draft != nil {
			draft.open = false
		}
		a.memPending = nil
		a.memArchiveConfirm, a.memBackConfirm, a.memRestoreConfirm = false, false, false
		a.memEditors[oldRoot] = a.memoryEditorState
		if a.memEditors[a.projectRoot] == nil {
			a.memEditors[a.projectRoot] = &memoryEditorState{}
		}
		a.memoryEditorState = a.memEditors[a.projectRoot]
	}
	a.refreshChangedMemoryEditor()
}

// Re-read clean editors after an external change. Never replace an edit,
// preview, or active mutation; the next save still checks its original rev.
func (a *App) refreshChangedMemoryEditor() {
	e := a.memoryEditorState
	if !e.memChanged || e.memDraft.Busy() || e.memArchive.Busy() {
		return
	}
	e.memChanged = false
	if e.memSelName == "" {
		return
	}
	if e.memDraft.Dirty() || e.memViewVersion != "" || e.memConflict {
		e.memWarn = "记忆已更新；编辑中的内容已保留，保存时会核对版本"
		return
	}
	e.memVersions.Invalidate()
	a.openMemFile(e.memSelScope, e.memSelName)
}

func (a *App) clearMemorySelection() {
	a.memoryEditorState.clear()
}

func (e *memoryEditorState) clear() {
	e.memSelScope, e.memSelName, e.memRev = "", "", ""
	e.memOverviewSelected, e.memOverviewReveal = false, false
	e.memPending = nil
	e.memDraft.Open("")
	e.memVersions.Invalidate()
	e.memArchive.Invalidate()
	e.memPreviewMode, e.memConflict, e.memArchiveConfirm, e.memBackConfirm, e.memRestoreConfirm = false, false, false, false, false
	e.memWarn, e.memWriteError, e.memArchiveError = "", "", ""
	e.memViewVersion = ""
	e.memChanged = false
	e.memViewContent.Invalidate()
}

func (a *App) closeMemoryPreview() {
	a.memViewVersion = ""
	a.memRestoreConfirm = false
	a.memViewContent.Invalidate()
}

func (a *App) memoryIdentity() business.MemoryPolicy {
	return business.MemoryPolicy{Root: a.projectRoot, Scope: a.memSelScope, Name: a.memSelName}
}

func (a *App) memoryWriteBlocked() bool {
	r := a.memVersions.Current()
	return a.memDraft.Busy() || a.memArchive.Busy() || r.Busy || r.Err != "" || a.memSelName == ""
}

func (a *App) memoryHealthBar(c *ui.Context) {
	files := a.memFiles.Current().Data
	if len(files) == 0 {
		return
	}
	summary := business.SummarizeMemory(files)
	ui.Row(c.Key("memory-health-bar")).Shrink(0).
		Padding(theme.Space1, theme.Space2).Gap(theme.Space2).AlignItems(ui.Center).
		Radius(theme.RadiusControl).Background(a.pal.Canvas).Border(theme.BorderHairline, a.pal.LineSoft).
		Label("记忆健康概览").Children(func() {
		ui.Text(c, "已列出 "+itoa(len(files))+" 份 · 全局 "+itoa(summary.Global)+" / 项目 "+itoa(summary.Project)+" / 归档 "+itoa(summary.Archived)+" · "+itoa(summary.TotalChars)+" 字").
			FontSize(theme.FontCaption).TextColor(a.pal.Muted).SingleLine()
		if summary.OverBudget > 0 {
			components.Badge(c, components.BadgeOptions{
				Text:    itoa(summary.OverBudget) + " 项超出预算",
				Variant: components.BadgeWarning,
				Pill:    true,
			})
		} else {
			components.Badge(c, components.BadgeOptions{
				Text:    "预算健康",
				Variant: components.BadgeSuccess,
				Pill:    true,
			})
		}
	})
}

func (a *App) selectedMemoryBudgetLimit() int {
	for _, f := range a.memFiles.Current().Data {
		if f.Scope == a.memSelScope && f.Name == a.memSelName {
			return business.BudgetLimit(f)
		}
	}
	return business.BudgetLimit(protocol.MemoryFile{Scope: a.memSelScope, Name: a.memSelName})
}

// memoryView 画记忆页：左列文件、右侧编辑器（支持编辑/预览双模、预算条与 Cmd+S 保存）。
func (a *App) memoryView(c *ui.Context) {
	a.ensureMemoryContext()
	list, read, preview := a.memFiles.Current(), a.memVersions.Current(), a.memViewContent.Current()
	if a.memSelName != "" && !a.memOverviewSelected && a.memViewVersion == "" && !a.memConflict {
		c.OnShortcut(ui.Cmd, ui.KeyS, func() {
			a.saveMemory(false)
		})
	}
	ui.Column(c).Fill().Padding(topBar(c)+theme.Space2, pagePad, theme.Space4, pagePad).
		Gap(theme.Space3).Children(func() {
		if a.memSelName == "" || a.memOverviewSelected {
			ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.End).Gap(theme.Space3).Wrap().Children(func() {
				ui.Column(c).Grow(1).MinWidth(180).Children(func() {
					a.pageHeading(c, "记忆", "留住值得反复使用的上下文，让每次开始都更轻松。")
				})
				a.memoryHealthBar(c)
				a.memoryCreateButton(c)
			})
		} else {
			width, _ := c.Size()
			ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.Center).Gap(theme.Space2).Children(func() {
				a.memoryBackButton(c)
				ui.Box(c).Grow(1)
				if width-a.frameLayout.sidebar >= theme.NarrowViewportWidth {
					a.memoryHealthBar(c)
				}
			})
		}
		if a.memSelName == "" || a.memOverviewSelected {
			if draft := a.memoryCreation(); draft != nil && !draft.open && draft.err != "" {
				a.settingsError(c, "新建记忆错误", draft.err)
			}
			a.memoryOverview(c, list.Data, list.Loaded, list.Busy, list.Err)
			return
		}
		ui.Row(c).Gap(theme.Space4).FillWidth().Grow(1).MinHeight(0).Label("memory-content-row").Children(func() {
			// 左列最大占内容区 38%，窄窗为编辑器与动作保留多数宽度。
			ui.Column(c).Width(theme.PaneListWidth).MaxWidthPercent(38).FillHeight().Shrink(0).Gap(theme.Space2).Children(func() {
				ui.Row(c).Children(func() {
					ui.Box(c).Grow(1)
					label := "刷新"
					if list.Busy {
						label = "刷新中…"
					}
					a.ghostButton(c, "memory-refresh", label, list.Busy, func() { a.loadMemoryList() }).Disabled(list.Busy)
				})
				ui.Scroll(c.Key("memory-file-list")).Grow(1).Children(func() {
					ui.Column(c).Gap(theme.Space1).Children(func() {
						switch {
						case list.Busy:
							a.memoryNotice(c, "memory-list-loading", "正在加载记忆文件…", false)
						case list.Err != "":
							a.memoryNotice(c, "memory-list-error", "列表加载失败："+list.Err+"；请点击刷新重试", true)
						case len(list.Data) == 0 && !list.Loaded:
							ui.Text(c, "尚未加载记忆文件，请点击刷新。").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
						case len(list.Data) == 0:
							ui.Text(c, "（无记忆文件——Agent 写入后出现）").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
						}
						for i := range list.Data {
							a.memRow(c, list.Data[i])
						}
					})
				})
			})
			// 右侧：编辑器 + 动作。
			ui.Column(c).Basis(0).Grow(1).MinWidth(0).FillHeight().Gap(theme.Space2).Children(func() {
				a.memoryEditorStatus(c)
				// 冲突横幅（警告语义：WarningTint 底 + Warning 左侧色条）。
				if a.memConflict {
					ui.Column(c.Key("memory-conflict")).FillWidth().Shrink(0).Padding(theme.Space2, theme.Space3).
						Radius(theme.RadiusCard).Background(a.pal.WarningTint).
						BorderWidth(0, 0, 0, 2).BorderColor(a.pal.Warning).
						Gap(theme.Space2).
						Label("memory-conflict-banner").Children(func() {
						ui.Text(c, "文件已被其他会话修改").FontSize(theme.FontSecondary).
							FontWeight(theme.WeightLabel).TextColor(a.pal.Warning)
						a.ghostButton(c, "memory-conflict-dismiss", "放弃我的修改", read.Busy || a.memDraft.Busy() || a.memArchive.Busy(), func() {
							a.openMemFile(a.memSelScope, a.memSelName)
						}).Disabled(read.Busy || a.memDraft.Busy() || a.memArchive.Busy()).Shrink(0)
					})
				}
				// 预算警告（保存成功但有 warn 时展示一次）。
				if a.memWarn != "" {
					ui.Text(c, a.memWarn).
						FontSize(theme.FontCaption).TextColor(a.pal.Muted)
				}
				if a.memViewVersion != "" {
					// 历史快照只读预览（恢复 = 快照内容进草稿后走普通保存）。
					ui.Column(c).Grow(1).Gap(theme.Space2).Children(func() {
						ui.Text(c, "历史快照 "+a.memViewVersion).Shrink(0).
							FontSize(theme.FontSecondary).FontWeight(theme.WeightLabel).TextColor(a.pal.AccentInk).
							SingleLine().Ellipsis("…").Tooltip(a.memViewVersion)
						ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(theme.Space2).Children(func() {
							restoreBlocked := a.memoryWriteBlocked() || a.memConflict || !preview.Loaded || preview.Busy || preview.Err != ""
							restore := func() {
								a.memDraft.Value = preview.Data
								a.closeMemoryPreview()
								a.saveMemory(false)
							}
							anchor := a.ghostButton(c, "memory-version-restore", "恢复此版本", restoreBlocked, func() {
								if a.memDraft.Dirty() {
									a.memRestoreConfirm = true
								} else {
									restore()
								}
							}).Disabled(restoreBlocked).Shrink(0)
							components.Popover(c, anchor, &a.memRestoreConfirm, components.PopoverOptions{Key: "memory-restore-confirm", Width: theme.ComposerMenuWidth, Label: "恢复记忆版本确认"}, func(panel ui.Element) {
								panel.AttachTo(anchor, ui.AnchorBottomEnd, ui.AnchorTopEnd).Gap(theme.Space2)
								a.settingsNote(c, "恢复此版本会替换未保存的修改。", a.pal.Muted)
								ui.Row(c).FillWidth().Gap(theme.Space2).Justify(ui.End).Children(func() {
									if a.settingsAction(c, "memory-restore-cancel", "继续编辑", settingsNeutral, restoreBlocked).Label("取消恢复记忆版本").Clicked() {
										a.memRestoreConfirm = false
										anchor.Focus()
									}
									if a.settingsAction(c, "memory-restore-accept", "替换并恢复", settingsDanger, restoreBlocked).Label("确认恢复记忆版本").Clicked() {
										restore()
									}
								})
							})
							a.ghostButton(c, "memory-version-close", "关闭预览", false, a.closeMemoryPreview).Shrink(0)
						})
						switch {
						case preview.Busy:
							a.memoryNotice(c, "memory-version-loading", "正在读取历史快照…", false)
						case preview.Err != "":
							a.memoryNotice(c, "memory-version-error", "快照读取失败，编辑草稿未改变："+preview.Err, true)
							a.ghostButton(c, "memory-version-retry", "重试快照", false, func() { a.openMemVersion(a.memViewVersion) }).Label("memory-version-retry").Shrink(0)
						default:
							ui.Scroll(c.Key("memory-version-view")).Grow(1).Children(func() {
								ui.Text(c, preview.Data).FontSize(theme.FontBody).TextColor(a.pal.Text)
							})
						}
					})
					return
				}
				// 顶部文件信息 + 编辑/预览双模切换 + 字符预算进度条（Proma + EverMe）。
				dirty := a.memDraft.Dirty() && !read.Busy
				curChars := business.MemoryChars(a.memDraft.Value)
				budgetLim := a.selectedMemoryBudgetLimit()
				ui.Column(c.Key("memory-editor-header")).FillWidth().Shrink(0).Gap(theme.Space1).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(theme.Space2).Children(func() {
						ui.Text(c, memScopeLabel(a.memSelScope)+" · "+a.memSelName).
							FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).
							TextColor(a.pal.Text).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
						if dirty {
							components.Badge(c, components.BadgeOptions{Text: "未保存", Variant: components.BadgeAccent, Pill: true})
						}
						if budgetLim > 0 {
							countText := itoa(curChars) + " / " + itoa(budgetLim) + " 字"
							col := a.pal.Muted
							if curChars > budgetLim {
								col = a.pal.Warning
							}
							ui.Text(c, countText).FontSize(theme.FontCaption).TextColor(col).SingleLine().Shrink(0)
						} else {
							ui.Text(c, itoa(curChars)+" 字").FontSize(theme.FontCaption).TextColor(a.pal.Muted).SingleLine().Shrink(0)
						}
						modeIdx := 0
						if a.memPreviewMode {
							modeIdx = 1
						}
						if components.Segmented(c, &modeIdx, components.SegmentedOptions{
							Key:    "memory-mode-switch",
							Labels: []string{"编辑", "预览"},
							Sound:  a.clickAudioService(),
						}) {
							a.memPreviewMode = modeIdx == 1
						}
					})
					if budgetLim > 0 {
						ratio := float32(curChars) / float32(budgetLim)
						if ratio > 1 {
							ratio = 1
						}
						barColor := a.pal.Success
						if curChars > budgetLim {
							barColor = a.pal.Danger
						} else if ratio >= 0.8 {
							barColor = a.pal.Warning
						}
						ui.Box(c.Key("memory-budget-track")).FillWidth().Height(theme.MemoryBudgetBarHeight).
							Radius(theme.RadiusPill).Background(a.pal.Canvas).Clip().Children(func() {
							ui.Box(c).FillHeight().WidthPercent(ratio * 100).Radius(theme.RadiusPill).Background(barColor)
						})
					}
				})
				if a.memPreviewMode {
					mdOpts := &markdown.Options{
						Theme: &markdown.Theme{
							FontSize:     theme.FontBody,
							Text:         a.pal.Text,
							Muted:        a.pal.Muted,
							Link:         a.pal.AccentInk,
							BlockSpacing: theme.ChatParagraphGap / theme.FontBody,
							ItemSpacing:  theme.ChatParagraphGap / theme.FontBody,
							ListIndent:   theme.Space5 / theme.FontBody,
						},
					}
					ui.Scroll(c.Key("memory-markdown-preview")).Grow(1).FillWidth().
						Padding(theme.Space3).Radius(theme.RadiusCard).Background(a.pal.Card).
						Border(theme.BorderHairline, a.pal.Hairline).Label("memory-preview").Children(func() {
						if strings.TrimSpace(a.memDraft.Value) == "" {
							ui.Text(c, "当前文件为空，切换到「编辑」写入 Markdown 内容。").FontSize(theme.FontSecondary).TextColor(a.pal.Muted)
						} else {
							markdown.View(c, a.memDraft.Value, mdOpts)
						}
					})
				} else {
					ui.TextArea(c, &a.memDraft.Value).Grow(1).FillWidth().ReadOnly(read.Busy || a.memArchive.Busy()).Label("memory-editor")
				}
				ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(theme.Space2).Children(func() {
					saveLabel := "保存"
					switch {
					case a.memDraft.Busy():
						saveLabel = "保存中…"
					case a.memConflict:
						saveLabel = "覆盖保存"
					}
					busy := a.memoryWriteBlocked()
					a.ghostButton(c, "memory-save", saveLabel, busy, func() { a.saveMemory(a.memConflict) }).Disabled(busy).Shrink(0)
					if !a.memConflict {
						components.Kbd(c, "⌘S")
					}
					if a.memSelScope == "project" {
						archiveLabel := "归档"
						if a.memArchive.Busy() {
							archiveLabel = "归档中…"
						}
						anchor := a.ghostButton(c, "memory-archive", archiveLabel, busy, func() { a.memArchiveConfirm = true }).Disabled(busy).Shrink(0)
						components.Popover(c, anchor, &a.memArchiveConfirm, components.PopoverOptions{Key: "memory-archive-confirm", Width: theme.ComposerMenuWidth, Label: "归档记忆确认"}, func(panel ui.Element) {
							panel.AttachTo(anchor, ui.AnchorBottomEnd, ui.AnchorTopEnd).Gap(theme.Space2)
							message := "归档此项目记忆？历史内容将保留。"
							if dirty {
								message = "归档会丢弃未保存的修改，历史内容仍会保留。"
							}
							a.settingsNote(c, message, a.pal.Muted)
							ui.Row(c).FillWidth().Gap(theme.Space2).Justify(ui.End).Children(func() {
								if a.settingsAction(c, "memory-archive-cancel", "取消", settingsNeutral, a.memArchive.Busy()).Label("取消归档记忆").Clicked() {
									a.memArchiveConfirm = false
									anchor.Focus()
								}
								if a.settingsAction(c, "memory-archive-confirm", "归档", settingsDanger, a.memArchive.Busy()).Label("确认归档记忆").Clicked() {
									a.archiveMemory()
								}
							})
						})
					}
					ui.Box(c).Grow(1)
					if len(read.Data) > 0 {
						ui.Text(c, "历史版本 "+itoa(len(read.Data))+" 份").
							FontSize(theme.FontCaption).TextColor(a.pal.Muted).SingleLine().Ellipsis("…")
					}
				})
				// 历史版本列表（编辑态；预览态在上方另挂）。
				a.memHistoryList(c)
			})
		})
	})
}

// Keep notices bounded at narrow widths; full server details remain available
// through the tooltip, while operation and recovery action stay visible.
func (a *App) memoryNotice(c *ui.Context, key, text string, failure bool) {
	color := a.pal.Muted
	if failure {
		color = a.pal.Danger
	}
	ui.Text(c, text).Label(key).Tooltip(text).FontSize(theme.FontCaption).TextColor(color).
		SingleLine().Ellipsis("…").Shrink(0)
}

func (a *App) memoryEditorStatus(c *ui.Context) {
	read := a.memVersions.Current()
	if read.Busy {
		a.memoryNotice(c, "memory-read-loading", "正在读取文件…", false)
	} else if read.Err != "" {
		a.memoryNotice(c, "memory-read-error", "读取失败，现有草稿已保留："+read.Err, true)
		a.ghostButton(c, "memory-read-retry", "重试读取", false, func() { a.openMemFile(a.memSelScope, a.memSelName) }).Label("memory-read-retry").Shrink(0)
	}
	if a.memDraft.Busy() {
		a.memoryNotice(c, "memory-write-loading", "正在保存…", false)
	} else if a.memWriteError != "" {
		a.memoryNotice(c, "memory-write-error", "保存失败，草稿已保留；可再次保存："+a.memWriteError, true)
	}
	if a.memArchive.Busy() {
		a.memoryNotice(c, "memory-archive-loading", "正在归档…", false)
	} else if a.memArchiveError != "" {
		a.memoryNotice(c, "memory-archive-error", "归档失败，草稿已保留；可再次归档："+a.memArchiveError, true)
	}
}

// memHistoryList 画历史版本列表（点击进只读预览）。
// The editor keeps the remaining height; history has a bounded, scrollable
// two-row viewport rather than growing with every saved snapshot.
func (a *App) memHistoryList(c *ui.Context) {
	read := a.memVersions.Current()
	if len(read.Data) == 0 || a.memSelName == "" {
		return
	}
	ui.Column(c).Shrink(0).Gap(theme.Space1).Children(func() {
		ui.Text(c, "历史版本").FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(a.pal.Text)
		ui.Scroll(c.Key("memory-history")).Height(2 * theme.ControlHeightRow).Children(func() {
			for _, v := range read.Data {
				version := v
				row := ui.ButtonBase(c.Key("memory-version-" + v)).FillWidth().Shrink(0).
					Height(theme.ControlHeightRow).PaddingX(theme.Space2).Radius(theme.RadiusInput).
					AlignItems(ui.Center).Label("memory-version-row-" + v).Checked(a.memViewVersion == version).Tooltip(v).
					Disabled(read.Busy || a.memArchive.Busy())
				listRowFeedback(c, row, a.pal, a.memViewVersion == version)
				row.Children(func() {
					ui.Text(c, version).FontSize(theme.FontCaption).TextColor(a.pal.Muted).
						Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
				})
				if row.Clicked() {
					a.openMemVersion(version)
				}
			}
		})
	})
}

// openMemVersion 读一份历史快照进预览态。
func (a *App) openMemVersion(version string) {
	a.ensureMemoryContext()
	id := a.memoryIdentity()
	editor := a.memoryEditorState
	if !id.Addressable() || version == "" || a.memVersions.Current().Busy || a.memArchive.Busy() {
		return
	}
	if a.memViewVersion != version {
		a.closeMemoryPreview()
		a.memViewVersion = version
	}
	t, ok := a.memViewContent.StartLoad(version)
	if !ok {
		return
	}
	client := a.memoryClient()
	if client == nil {
		a.memViewContent.FinishError(t, memoryDisconnected)
		a.invalidate()
		return
	}
	req := protocol.ReadMemoryRequest{Name: id.Name, ProjectRoot: id.RequestRoot(), Version: version}
	a.launchWorkspaceIO(func() func() {
		res, err := client.ReadMemory(context.Background(), req)
		return func() {
			if editor.memSelScope == id.Scope && editor.memSelName == id.Name && finishWorkspaceLoad(&editor.memViewContent, t, res.Content, err) {
				a.invalidate()
			}
		}
	})
	a.invalidate()
}

// memRow 画一行文件（点击选中并加载）。
func (a *App) memRow(c *ui.Context, f protocol.MemoryFile) {
	id := business.MemoryPolicy{Root: a.projectRoot, Scope: f.Scope, Name: f.Name}
	selected := a.memoryIdentity() == id
	row := ui.ButtonBase(c.Key("memory-file-"+f.Scope+"-"+f.Name)).FillWidth().
		Padding(theme.Space2, theme.Space3).Radius(theme.RadiusCard).
		AlignItems(ui.Center).Gap(theme.Space2).Shrink(0).Label("memory-file-" + f.Name).Checked(selected).Tooltip(f.Name).Disabled(!id.Addressable())
	listRowFeedback(c, row, a.pal, selected)
	title := a.pal.Text
	if selected {
		title = a.pal.AccentInk
	}
	row.Children(func() {
		// 超预算警示圆点（与顶部预算徽标统一使用 Warning 语义色）。
		if business.IsBudgetOver(f) {
			ui.Box(c).Size(theme.Space2, theme.Space2).Shrink(0).Radius(theme.RadiusPill).Background(a.pal.Warning)
		}
		ui.Column(c).Basis(0).Grow(1).MinWidth(0).Gap(theme.SpaceHalf).Children(func() {
			ui.Text(c, f.Name).FontSize(theme.FontBody).FontWeight(theme.WeightLabel).
				TextColor(title).SingleLine().Ellipsis("…")
			ui.Text(c, memScopeLabel(f.Scope)+" · "+itoa(f.Chars)+" 字符").
				FontSize(theme.FontCaption).TextColor(a.pal.Muted).SingleLine().Ellipsis("…")
		})
		if selected {
			ui.Icon(c, iconCheck).Size(theme.IconSmall, theme.IconSmall).TextColor(a.pal.Text).Shrink(0)
		}
	})
	if row.Clicked() {
		if !selected && a.memDraft.Dirty() {
			target := f
			a.memPending = &target
		} else {
			a.openMemFile(f.Scope, f.Name)
		}
	}
	open := a.memPending != nil && a.memPending.Scope == f.Scope && a.memPending.Name == f.Name
	components.Popover(c, row, &open, components.PopoverOptions{Key: "memory-switch-" + f.Scope + "-" + f.Name, Width: theme.ComposerMenuWidth, Label: "切换记忆确认"}, func(panel ui.Element) {
		panel.AttachTo(row, ui.AnchorTopEnd, ui.AnchorBottomEnd).Gap(theme.Space2)
		a.settingsNote(c, "切换会放弃当前未保存的修改。", a.pal.Muted)
		blocked := a.memDraft.Busy() || a.memArchive.Busy()
		ui.Row(c).FillWidth().Gap(theme.Space2).Justify(ui.End).Children(func() {
			if a.settingsAction(c, "memory-switch-cancel", "继续编辑", settingsNeutral, blocked).Label("取消切换记忆").Clicked() {
				open = false
				row.Focus()
			}
			if a.settingsAction(c, "memory-switch-confirm", "放弃并打开", settingsDanger, blocked).Label("放弃修改并切换记忆").Clicked() {
				a.openMemFile(f.Scope, f.Name)
			}
		})
	})
	if !open && a.memPending != nil && a.memPending.Scope == f.Scope && a.memPending.Name == f.Name {
		a.memPending = nil
	}
}

func memScopeLabel(scope string) string {
	switch scope {
	case "global":
		return "全局"
	case "project":
		return "项目"
	case "archived":
		return "归档"
	default:
		return "未知"
	}
}

func (a *App) projectMemoryChanged(e protocol.Event) {
	if e.MemoryContext != nil {
		return
	}
	a.ensureMemoryContext()
	for root, editor := range a.memEditors {
		if (e.ResourceScope == "global" || root == e.ProjectRoot) && editor.memSelName == e.ResourceName && editor.memSelScope == e.ResourceScope {
			editor.memChanged = true
		}
	}
	a.refreshChangedMemoryEditor()
	if a.nav == "memory" && (e.ResourceScope == "global" || e.ProjectRoot == a.projectRoot) {
		a.refreshMemoryAfterMutation()
	}
}

func (a *App) loadMemoryList()             { a.requestMemoryList(false) }
func (a *App) refreshMemoryAfterMutation() { a.requestMemoryList(true) }
func (a *App) requestMemoryList(replace bool) {
	a.ensureMemoryContext()
	client, root := a.memoryClient(), a.projectRoot
	if client == nil {
		a.memFiles.load(a, replace, nil)
		return
	}
	a.memFiles.load(a, replace, func() ([]protocol.MemoryFile, error) {
		res, err := client.ListMemory(context.Background(), protocol.ListMemoryRequest{ProjectRoot: root})
		return res.Files, err
	})
}

func (a *App) openMemFile(scope, name string) {
	a.ensureMemoryContext()
	editor := a.memoryEditorState
	id := business.MemoryPolicy{Root: a.projectRoot, Scope: scope, Name: name}
	if a.memoryIdentity() != id {
		a.clearMemorySelection()
	} else if a.memDraft.Busy() || a.memArchive.Busy() {
		// Clicking the current row must not unlock a write or archive in flight.
		return
	}
	t, ok := a.memVersions.StartLoad(id.Root)
	if !ok {
		return
	}
	a.memSelScope, a.memSelName = scope, name
	a.memWriteError, a.memArchiveError = "", ""
	a.closeMemoryPreview()
	client := a.memoryClient()
	if client == nil || !id.Addressable() {
		message := memoryDisconnected
		if client != nil {
			message = "当前记忆文件不可读取"
		}
		a.memVersions.FinishError(t, message)
		a.invalidate()
		return
	}
	req := protocol.ReadMemoryRequest{Name: id.Name, ProjectRoot: id.RequestRoot()}
	a.launchWorkspaceIO(func() func() {
		res, err := client.ReadMemory(context.Background(), req)
		return func() {
			if editor.memSelScope != id.Scope || editor.memSelName != id.Name || !finishWorkspaceLoad(&editor.memVersions, t, res.Versions, err) {
				return
			}
			if err == nil {
				editor.memDraft.Open(res.Content)
				editor.memRev, editor.memConflict, editor.memWarn = res.Rev, false, ""
			}
			a.invalidate()
		}
	})
	a.invalidate()
}

func (a *App) saveMemory(overwrite bool) {
	a.ensureMemoryContext()
	if a.memoryWriteBlocked() {
		return
	}
	id := a.memoryIdentity()
	editor := a.memoryEditorState
	var req protocol.WriteMemoryRequest
	t, err := a.memDraft.Start(id.Root, func(content string) error {
		var err error
		req, err = id.WriteRequest(content, a.memRev, a.memConflict, overwrite)
		return err
	})
	a.memArchiveError = ""
	if err != nil {
		a.memWriteError = err.Error()
		a.invalidate()
		return
	}
	a.memWriteError = ""
	client := a.memoryClient()
	if client == nil {
		a.memDraft.Finish(t, errors.New(memoryDisconnected))
		a.memWriteError = memoryDisconnected
		a.invalidate()
		return
	}
	a.launchWorkspaceIO(func() func() {
		res, err := client.WriteMemory(context.Background(), req)
		err = memory.Classify(err)
		return func() {
			if editor.memSelScope != id.Scope || editor.memSelName != id.Name || !editor.memDraft.Finish(t, err) {
				return
			}
			switch {
			case memory.IsRevConflict(err):
				editor.memConflict = true
			case err != nil:
				editor.memWriteError = err.Error()
			default:
				editor.memRev, editor.memWarn, editor.memConflict = res.Rev, res.Warn, false
				if a.projectRoot == id.Root || id.Scope == "global" {
					a.refreshMemoryAfterMutation()
				}
			}
			if a.projectRoot == id.Root && a.memoryEditorState == editor {
				a.refreshChangedMemoryEditor()
			}
			a.invalidate()
		}
	})
	a.invalidate()
}

func (a *App) archiveMemory() {
	a.ensureMemoryContext()
	id := a.memoryIdentity()
	editor := a.memoryEditorState
	if a.memoryWriteBlocked() || id.Scope != "project" || !id.Addressable() {
		return
	}
	t, ok := a.memArchive.Start(id.Root)
	if !ok {
		return
	}
	a.memWriteError, a.memArchiveError = "", ""
	client := a.memoryClient()
	if client == nil {
		a.memArchive.Finish(t)
		a.memArchiveError = memoryDisconnected
		a.invalidate()
		return
	}
	req := protocol.ArchiveMemoryRequest{ProjectRoot: id.Root, Name: id.Name}
	a.launchWorkspaceIO(func() func() {
		err := client.ArchiveMemory(context.Background(), req)
		return func() {
			if editor.memSelScope != id.Scope || editor.memSelName != id.Name || !editor.memArchive.Finish(t) {
				return
			}
			if err != nil {
				editor.memArchiveError = err.Error()
			} else {
				editor.clear()
				if a.projectRoot == id.Root {
					a.refreshMemoryAfterMutation()
				}
			}
			if a.projectRoot == id.Root && a.memoryEditorState == editor {
				a.refreshChangedMemoryEditor()
			}
			a.invalidate()
		}
	})
	a.invalidate()
}

// itoa 是极小整数格式化（避免引入 strconv 到热路径的页面）。
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
