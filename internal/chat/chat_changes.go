// Changes 面板（PP-07 Task 4）：chat 域右侧栏，status/diff 只读浏览
// （D-PP7b：不做暂存/提交——写操作走终端页）。
//
// 数据流：面板开 → goroutine 拉 git.Status/Diff → onMain 回填缓存 →
// 重绘；刷新按钮重拉。无自动轮询（首版；文件系统监听后置）。
//
// 状态矩阵（statusChip 颜色/文案，配字母标记不单靠颜色区分）：
//
//	M 修改 → Warning  D 删除 → Danger   ? 未跟踪 → Muted
//	A 新增 → Success  R 重命名 → Muted
package chat

import (
	"github.com/egoist/mygo/ui"

	bizcomponents "sable/internal/business/components"
	"sable/internal/git"
	"sable/internal/icons"
	"sable/internal/theme"
)

// changesState 是面板状态（chat 域；单实例）。
type changesState struct {
	loading     bool
	fromDetails bool
	// staged/changes 分组快照。
	staged   []git.FileStatus
	changes  []git.FileStatus
	statLine string
	branch   string
	// selected 是展开 diff 的文件（空=无）。
	selected    string
	selectedDif string
	// diffIsStaged 配对 selected 的分组。
	diffIsStaged bool
	// notRepo 提示态。
	notRepo bool
	err     string
}

// toggleChanges 开关面板（headerRow 按钮）。
func (ch *Chat) toggleChanges() {
	ch.changes.fromDetails = false
	ch.togglePanel(panelChanges)
	if ch.rightPanel == panelChanges {
		ch.sessionDrawer = false
		ch.toolsOpen = false
		ch.loadChanges()
	}
}

// loadChanges 异步拉 status（goroutine；回填经 onMain）。
func (ch *Chat) loadChanges() {
	root := ch.ProjectRoot()
	ch.changes.loading = true
	ch.changes.err = ""
	ch.launchUIWork(func() {
		if !git.IsRepo(root) {
			ch.onMain(func() {
				ch.changes.notRepo = true
				ch.changes.loading = false
			})
			return
		}
		st, err := git.Status(root)
		if err != nil {
			ch.onMain(func() {
				ch.changes.err = err.Error()
				ch.changes.loading = false
			})
			return
		}
		var staged, unstaged []git.FileStatus
		for _, f := range st {
			if f.Staged {
				staged = append(staged, f)
			} else {
				unstaged = append(unstaged, f)
			}
		}
		branch, _ := git.Branch(root)
		stat, _ := git.StatLine(root)
		ch.onMain(func() {
			ch.changes.staged, ch.changes.changes = staged, unstaged
			ch.changes.branch, ch.changes.statLine = branch, stat
			ch.changes.notRepo = false
			ch.changes.loading = false
		})
	})
}

// loadFileDiff 展开某文件的 diff。
func (ch *Chat) loadFileDiff(path string, staged bool) {
	root := ch.ProjectRoot()
	ch.changes.selected = path
	ch.changes.diffIsStaged = staged
	ch.changes.selectedDif = "（加载中…）"
	ch.launchUIWork(func() {
		var (
			d   string
			err error
		)
		if staged {
			d, err = git.DiffStaged(root, path)
		} else {
			d, err = git.Diff(root, path)
		}
		if err != nil {
			d = "diff 加载失败：" + err.Error()
		}
		ch.onMain(func() {
			if ch.changes.selected == path && ch.changes.diffIsStaged == staged {
				ch.changes.selectedDif = d
				ch.invalidate()
			}
		})
	})
}

// changesPanel 右侧栏主体（chat View 内条件渲染）。
func (ch *Chat) changesPanel(c *ui.Context) {
	if ch.rightPanel != panelChanges {
		return
	}
	ui.Box(c).Width(theme.DetailPanelWidth).Shrink(0).FillHeight().Label("changes-panel-container").Children(func() {
		ui.Column(c).Fill().Children(func() {
			// 头部：分支 + 摘要 + 刷新。
			ui.Box(c).Height(chatHeaderH).FillWidth().Shrink(0).Children(func() {
				ui.Row(c).Fill().AlignItems(ui.Center).Padding(0, theme.Space3).Gap(theme.Space2).Children(func() {
					if ch.changes.fromDetails {
						if ch.detailAction(c, "changes-back", "返回会话详情", icons.ChevronLeft, false, false).Clicked() {
							ch.changes.fromDetails = false
							ch.RestoreDetails()
							ch.RefocusDetailEntry("detail-changes")
						}
					}
					ui.Text(c, "文件变更").FontSize(theme.FontBody).FontWeight(theme.WeightLabel).
						TextColor(ch.pal.Text)
					if ch.changes.branch != "" {
						ui.Text(c, ch.changes.branch).FontSize(theme.FontCaption).TextColor(ch.pal.Muted).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
					}
					ui.Box(c).Grow(1)
					if ch.compactAction(c, "worktree-toggle", "worktree-toggle", "Worktree", false).Clicked() {
						ch.toggleWorktree()
					}
					if ch.iconAction(c, "changes-refresh", "刷新变更", icons.Refresh, false, ch.changes.loading).Tooltip("刷新变更").Clicked() {
						ch.loadChanges()
					}
				})
			})
			ui.Box(c).Height(1).FillWidth().Background(ch.pal.Hairline)
			// 内容。
			ui.Scroll(c.Key("changes-panel")).Scrollbars(false).Fill().MinHeight(0).Grow(1).Children(func() {
				ui.Column(c).FillWidth().Padding(theme.Space3).Gap(theme.Space3).Children(func() {
					ui.Text(c, "显示当前工作目录的 Git 改动，可能包含其他会话的更改。").FontSize(theme.FontCaption).TextColor(ch.pal.Muted).Wrap()
					if ch.changes.notRepo {
						ui.Text(c, "当前工作目录不是 Git 仓库").FontSize(theme.FontCaption).TextColor(ch.pal.Muted)
						return
					}
					if ch.changes.err != "" {
						ui.Text(c, ch.changes.err).FontSize(theme.FontCaption).TextColor(ch.pal.Danger)
						return
					}
					if ch.changes.loading {
						ui.Text(c, "加载中…").FontSize(theme.FontCaption).TextColor(ch.pal.Muted)
					}
					ch.changesGroup(c, "Staged", ch.changes.staged, true)
					ch.changesGroup(c, "Changes", ch.changes.changes, false)
					if len(ch.changes.staged) == 0 && len(ch.changes.changes) == 0 && !ch.changes.loading {
						ui.Text(c, "（无改动）").FontSize(theme.FontCaption).TextColor(ch.pal.Muted)
					}
					// 展开的 diff（接入 Beautiful UI Code Block Diff 模式：双行号 + +/- 符号 + 语义色条）。
					if ch.changes.selected != "" {
						bizcomponents.CodeBlock(c, bizcomponents.CodeBlockProps{
							Model: bizcomponents.CodeBlockModel{
								Key:       "changes-diff-" + ch.changes.selected,
								Filename:  ch.changes.selected,
								Mode:      bizcomponents.CodeBlockModeDiff,
								Unified:   truncateDiff(ch.changes.selectedDif),
								MaxHeight: 360,
								ShowCopy:  true,
							},
							Sound: ch.Sound,
						})
					}
				})
			})
		})
	})
	ui.Box(c).Width(1).FillHeight().Background(ch.pal.Hairline)
}

// changesGroup 一组文件行。
func (ch *Chat) changesGroup(c *ui.Context, title string, files []git.FileStatus, staged bool) {
	ui.Column(c).Gap(theme.Space1).Children(func() {
		ui.Text(c, title).FontSize(theme.FontCaption).FontWeight(theme.WeightLabel).
			TextColor(ch.pal.Muted)
		for i := range files {
			f := files[i]
			ui.Row(c).Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
				code, col := ch.statusChipMeta(f, staged)
				ui.Text(c, code).FontSize(theme.FontCaption).FontWeight(theme.WeightLabel).Font("monospace").
					TextColor(col).Width(theme.IconSmall).Shrink(0)
				row := ui.ButtonBase(c.Key("changes-file-" + title + "-" + f.Path)).Label("changes-file-" + f.Path).
					Grow(1).MinWidth(0).Padding(theme.Space1).Radius(theme.RadiusSmall)
				if row.Hovered() {
					row.Background(ch.pal.Hover)
				}
				if row.Pressed() {
					row.Background(ch.pal.Press)
				}
				row.Children(func() {
					ui.Text(c, f.Path).FontSize(theme.FontCaption).TextColor(ch.pal.Text).SingleLine().Ellipsis("…").Tooltip(f.Path).Grow(1).MinWidth(0)
				})
				if row.Clicked() {
					ch.loadFileDiff(f.Path, staged)
				}
			})
		}
	})
}

// statusChipMeta 返回单字母状态标记与语义色（不依赖品牌色或纯颜色区分）。
func (ch *Chat) statusChipMeta(f git.FileStatus, staged bool) (string, ui.Color) {
	code := f.Y
	if staged || code == "" || code == " " {
		code = f.X
	}
	if code == "" || code == " " {
		code = f.Y
	}
	switch code {
	case "A":
		return "A", ch.pal.Success
	case "M":
		return "M", ch.pal.Warning
	case "D":
		return "D", ch.pal.Danger
	case "R":
		return "R", ch.pal.Muted
	case "?":
		return "?", ch.pal.Muted
	default:
		if code == "" || code == " " {
			code = "•"
		}
		return code, ch.pal.Muted
	}
}

// truncateDiff 大 diff 截断（首版；D-PP7d）。
func truncateDiff(d string) string {
	const max = 8000
	if len(d) <= max {
		return d
	}
	return d[:max] + "\n…（diff 过长已截断）"
}
