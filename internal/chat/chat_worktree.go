// Worktree 管理与会话绑定（PP-07 Task 5）。
//
// 交互：Changes 面板头部「Worktree」按钮开 Modal——列表（路径/分支/
// 主仓标记）、创建表单（名称→分支名 wt-<name>、路径 <repo>/../<name>）、
// 「新会话绑定」按钮（对该 worktree 开新会话：projectRoot 切路径）。
//
// 绑定语义（D-PP7c）：仅新会话——已存在会话不切 cwd；绑定即
// NewSession 用 worktree 路径作 projectRoot（attachedDirs/边界机制
// 原样生效，PP-04 回归保证不串扰）。
package chat

import (
	"context"
	"path/filepath"
	"strings"

	"mygo-pilot/internal/git"
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/theme"

	"github.com/egoist/mygo/ui"
)

// worktreeState 是 Modal 状态。
type worktreeState struct {
	open bool
	list []git.Worktree
	err  string
	// 创建表单草稿。
	draftName string
	creating  bool
	// repo 根（主 worktree 路径；面板打开时解析）。
	repoRoot string
}

// toggleWorktree 开关 Modal（刷新列表）。
func (ch *Chat) toggleWorktree() {
	ch.wtree.open = !ch.wtree.open
	if ch.wtree.open {
		ch.loadWorktrees()
	}
}

// loadWorktrees 拉 worktree 列表（repoRoot 经主仓 worktree[0]）。
func (ch *Chat) loadWorktrees() {
	root := ch.ProjectRoot()
	ch.wtree.err = ""
	ch.launchUIWork(func() {
		wts, err := git.WorktreeList(root)
		if err != nil {
			ch.onMain(func() { ch.wtree.err = err.Error() })
			return
		}
		var repoRoot string
		if len(wts) > 0 {
			repoRoot = wts[0].Path
		}
		ch.onMain(func() {
			ch.wtree.list = wts
			ch.wtree.repoRoot = repoRoot
		})
	})
}

// createWorktree 按草稿创建（分支 wt-<name>；路径 repoRoot/../<name>）。
func (ch *Chat) createWorktree() {
	name := strings.TrimSpace(ch.wtree.draftName)
	if name == "" || ch.wtree.repoRoot == "" || ch.wtree.creating {
		return
	}
	root := ch.wtree.repoRoot
	branch := "wt-" + name
	path := filepath.Join(filepath.Dir(root), name)
	ch.wtree.creating = true
	ch.launchUIWork(func() {
		err := git.WorktreeAdd(root, path, branch)
		ch.onMain(func() {
			ch.wtree.creating = false
			if err != nil {
				ch.wtree.err = err.Error()
				return
			}
			ch.wtree.draftName = ""
			ch.loadWorktrees()
		})
	})
}

// NewSessionIn 在指定 worktree 开新会话（绑定入口）。
func (ch *Chat) NewSessionIn(root string) {
	if ch.manager != nil {
		target := ch.manager.Open(root, "", ch)
		if ch.manager.OnSelect != nil {
			ch.manager.OnSelect(ch, target)
		}
		return
	}
	if ch.streaming() || ch.compacting {
		return
	}
	ch.mu.RLock()
	c := ch.client
	ch.mu.RUnlock()
	if c == nil {
		return
	}
	res, err := c.CreateSession(context.Background(), protocol.SessionRequest{
		ProjectRoot: root, ProjectTrusted: ch.trustFor(root),
		Model:        ch.model,
		ReadOnly:     ch.planMode,
		AttachedDirs: ch.attachedDirs,
	})
	if err != nil {
		ch.setErr(err)
		return
	}
	ch.mu.Lock()
	ch.bindSessionLocked(res)
	ch.projectRoot = root // 绑定：后续会话域操作以 worktree 为根
	ch.mu.Unlock()
	ch.messages = nil
	ch.pilotOpen = ""
	ch.markCurrent(res.SessionID, true)
	ch.wtree.open = false
	ch.invalidate()
}

// worktreeModal 是管理 Modal（叠加层）。
func (ch *Chat) worktreeModal(c *ui.Context) {
	if !ch.wtree.open {
		return
	}
	// 使用框架 Modal 统一提供遮罩、Esc 关闭和焦点范围；点遮罩只关闭
	// worktree 面板，不触发任何工作区变更。
	open := true
	ch.dialog(c, "worktree-dialog", &open, 520, func() {
		ui.Text(c, "Worktrees").FontSize(theme.FontSecondary).FontWeight(theme.WeightLabel).
			TextColor(ch.pal.Text)
		if ch.wtree.err != "" {
			ui.Text(c, ch.wtree.err).FontSize(theme.FontCaption).TextColor(ch.pal.Danger)
		}
		// 列表。
		ui.Scroll(c.Key("worktree-list")).MaxHeight(220).FillWidth().Children(func() {
			ui.Column(c).Gap(theme.Space1).Children(func() {
				for i := range ch.wtree.list {
					wt := ch.wtree.list[i]
					name := filepath.Base(wt.Path)
					ui.Row(c).Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
						ui.Text(c, name).FontSize(theme.FontSecondary).TextColor(ch.pal.Text).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
						if wt.Path == ch.wtree.repoRoot {
							ui.Text(c, "主仓").FontSize(theme.FontCaption).TextColor(ch.pal.Muted)
						} else if wt.Branch != "" {
							ui.Text(c, wt.Branch).FontSize(theme.FontCaption).TextColor(ch.pal.Muted).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
						}
						ui.Box(c).Grow(1)
						if wt.Path != ch.wtree.repoRoot {
							if textAction(c.Key("worktree-session-"+name), ch.pal, "worktree-session-"+name, "新会话", false, ch.streaming() || ch.compacting || ch.wtree.creating, false, false).Clicked() {
								ch.NewSessionIn(wt.Path)
							}
						}
					})
				}
			})
		})
		// 创建表单。
		ui.Row(c).Gap(theme.Space2).Children(func() {
			ui.TextInput(c, &ch.wtree.draftName).Placeholder("名称（分支 wt-<名称>）").
				Grow(1).MinWidth(0).Label("worktree-name").Disabled(ch.wtree.creating)
			if textAction(c.Key("worktree-create"), ch.pal, "worktree-create", "创建", false, ch.wtree.creating || strings.TrimSpace(ch.wtree.draftName) == "" || ch.wtree.repoRoot == "", true, false).Clicked() {
				ch.createWorktree()
			}
		})
		if ch.wtree.creating {
			ui.Text(c, "创建中…").FontSize(theme.FontCaption).TextColor(ch.pal.Muted)
		}
		ui.Row(c).Children(func() {
			ui.Box(c).Grow(1)
			if textAction(c.Key("worktree-close"), ch.pal, "worktree-close", "关闭", false, false, false, false).Clicked() {
				ch.wtree.open = false
			}
		})
	})
	if !open {
		ch.wtree.open = false
	}
}
