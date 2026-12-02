package app

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"sable/internal/chat"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/team"
	"sable/internal/theme"
)

type workingFolderState struct {
	open, form, busy, picking, loaded, refocus bool
	path, name, err, actor, formFocus          string
	source, created                            team.Bot
	epoch                                      uint64
	scroll                                     ui.ScrollState
}

func (a *App) attachWorkingFolder(ch *chat.Chat) {
	s := &workingFolderState{}
	ch.OnWorkingFolderClosed = func() { s.open, s.form, s.formFocus = false, false, ""; s.epoch++ }
	ch.WorkingFolder = func(c *ui.Context, anchor ui.Element) {
		anchor.Role(ui.RolePopUpButton).Expanded(s.open)
		if s.refocus {
			anchor.Focus().ScrollIntoView()
			s.refocus = false
		}
		if anchor.Clicked() {
			s.open = !s.open
		}
		ui.PopoverBase(c.Key("working-folder-menu"), anchor, &s.open, func(panel ui.Element) {
			w, h := c.Size()
			popoverSurface(c, panel).Width(min(theme.ComposerMenuWidth, w-theme.Space6)).MaxHeight(h - theme.Space6).
				Padding(theme.Space2).Gap(theme.Space1).Label("工作目录菜单")
			root := ch.ProjectRoot()
			a.settingsNote(c, root, a.pal.Muted).SingleLine().Ellipsis("…").Tooltip(root)
			if a.workingFolderMenuAction(c, "folder-reveal", "在文件管理器中打开", icons.Folder).Clicked() {
				c.Services().OpenURL((&url.URL{Scheme: "file", Path: filepath.ToSlash(root)}).String())
				s.open = false
				s.refocus = true
			}
			if a.workingFolderMenuAction(c, "folder-copy-path", "复制工作目录路径", icons.Copy).Clicked() {
				c.Services().WriteClipboard(root)
				s.open = false
				s.refocus = true
			}
			label := "在其他目录打开新会话"
			if ch.IsTeam() {
				label = "在其他目录创建 Bot"
			}
			if a.workingFolderMenuAction(c, "folder-new-context", label, icons.Plus).Clicked() {
				a.openWorkingFolderForm(ch, s)
			}
		})
	}
}

// Menu rows share kit hover/press and native focus. The form retains its own
// draft per Chat; Back precedes the enclosing detail/drawer Escape handler.
func (a *App) workingFolderMenuAction(c *ui.Context, key, label string, icon *ui.SVG) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Label(label).FillWidth().MinHeight(theme.ControlHeightRow).Padding(theme.Space2).
		Gap(theme.Space2).Radius(theme.RadiusInput).AlignItems(ui.Center)
	listRowFeedback(c, b, a.pal, false)
	b.Children(func() {
		ui.Icon(c, icon).Size(theme.IconBody, theme.IconBody).TextColor(a.pal.Muted)
		ui.Text(c, label).FontSize(theme.FontSecondary).TextColor(a.pal.Text).Wrap().Grow(1).MinWidth(0)
	})
	return b
}

func (a *App) openWorkingFolderForm(ch *chat.Chat, s *workingFolderState) {
	s.open, s.form = false, true
	s.epoch++
	if s.path == "" {
		s.path = ch.ProjectRoot()
	}
	ch.SetDetailContent(func(c *ui.Context) { a.workingFolderForm(c, ch, s) }, func() { s.form = false; s.epoch++ })
	if ch.IsTeam() && !s.loaded && !s.busy {
		a.loadWorkingFolderBot(ch, s, "")
	}
}

func (a *App) loadWorkingFolderBot(ch *chat.Chat, s *workingFolderState, focus string) {
	if s.busy {
		return
	}
	s.busy, s.err = true, ""
	epoch := s.epoch
	// The initiating control may be disabled or removed while loading. Keep
	// Escape inside this form, then hand focus back only if it is still open.
	s.formFocus = "folder-back"
	teamID, botID := ch.TeamIdentity()
	a.launchWorkspaceIO(func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		var bot team.Bot
		actor := ""
		var err error
		if a.teamRuntime == nil {
			err = fmt.Errorf("团队存储尚未就绪")
		} else {
			var store *team.Store
			store, err = a.teamRuntime.Repository(ctx)
			if err == nil {
				bot, err = store.Bot(ctx, teamID, botID)
			}
			if err == nil {
				var bots []team.Bot
				bots, err = store.Bots(ctx, teamID)
				for _, b := range bots {
					if b.Role == "main" {
						actor = b.ID
						break
					}
				}
			}
		}
		return func() {
			s.busy = false
			if err != nil {
				s.err = teamMessage(err)
			} else {
				s.source, s.actor, s.loaded = bot, actor, true
				if s.name == "" {
					s.name = suggestedBotName(bot.Name, " 新工作区")
				}
			}
			if s.form && s.epoch == epoch {
				s.formFocus = focus
				if err != nil && !s.loaded {
					s.formFocus = "folder-retry"
				}
			}
			a.invalidate()
		}
	})
}

func (a *App) backWorkingFolder(ch *chat.Chat, s *workingFolderState) {
	ch.ClearDetailContent()
	s.form, s.open, s.refocus = false, true, true
	s.formFocus = ""
	s.epoch++
}

func (a *App) workingFolderForm(c *ui.Context, ch *chat.Chat, s *workingFolderState) {
	root := ui.Column(c.Key("working-folder-form")).Fill().MinHeight(0).Gap(theme.Space3).Label("工作目录表单")
	root.Children(func() {
		ui.Row(c).FillWidth().Shrink(0).PaddingX(theme.Space3).Children(func() {
			back := components.AutoFocusOnce(a.settingsAction(c, "folder-back", "返回工作目录菜单", settingsNeutral, false).Label("返回工作目录菜单"))
			s.restoreFormFocus("folder-back", back)
			if back.Clicked() {
				a.backWorkingFolder(ch, s)
			}
		})
		ui.Scroll(c.Key("body")).Scrollbars(false).TrackScroll(&s.scroll).FillWidth().Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Padding(theme.Space3).Gap(theme.Space3).Children(func() {
				if ch.IsTeam() {
					a.settingsNote(c, "当前 Bot 的会话与记忆保留在原目录。新 Bot 默认为普通成员，复制已保存的配置和能力引用；不复制历史、记忆或定时任务。", a.pal.Muted)
				} else {
					a.settingsNote(c, "在所选目录打开新会话，原会话和输入内容会保留。", a.pal.Muted)
				}
				if s.err != "" {
					a.settingsNote(c, s.err, a.pal.Danger).Label("工作目录错误").Wrap()
				}
				if s.busy && s.loaded {
					a.settingsNote(c, "正在处理 Bot 配置…", a.pal.Muted)
				}
				if s.created.ID != "" {
					a.settingsNote(c, "已创建 "+s.created.Name+" · "+s.created.ProjectRoot, a.pal.Text).Wrap()
					open := a.settingsAction(c, "folder-open-created", "打开新 Bot 会话", settingsPrimary, a.teamUI.busy).Label("打开新 Bot 会话")
					if !a.teamUI.busy {
						s.restoreFormFocus("folder-open-created", open)
					}
					a.teamRecordRefocus("folder-open-created", open)
					if open.Clicked() {
						a.openWorkingFolderBot(ch, s)
					}
					if a.settingsAction(c, "folder-another", "创建另一个 Bot", settingsNeutral, s.busy).Clicked() {
						s.created = team.Bot{}
						s.loaded = false
						s.name = ""
						a.loadWorkingFolderBot(ch, s, "folder-name")
					}
					return
				}
				if ch.IsTeam() && !s.loaded {
					if s.busy {
						a.settingsNote(c, "正在读取 Bot 配置…", a.pal.Muted)
					} else {
						retry := a.settingsAction(c, "folder-retry", "重新读取配置", settingsNeutral, false)
						s.restoreFormFocus("folder-retry", retry)
						if retry.Clicked() {
							a.loadWorkingFolderBot(ch, s, "folder-name")
						}
					}
					return
				}
				ui.Column(c).FillWidth().Gap(theme.Space3).Disabled(s.busy || s.picking).Children(func() {
					if ch.IsTeam() {
						name := a.teamField(c, "新 Bot 名称", &s.name, "")
						reload := a.settingsAction(c, "folder-reload-source", "重新读取原 Bot 配置", settingsNeutral, false)
						if !s.busy && !s.picking {
							s.restoreFormFocus("folder-name", name)
							s.restoreFormFocus("folder-reload-source", reload)
						}
						if reload.Clicked() {
							a.loadWorkingFolderBot(ch, s, "folder-reload-source")
						}
					}
					a.teamField(c, "新工作目录", &s.path, "输入绝对目录路径")
					choose := a.settingsAction(c, "folder-choose", "选择文件夹…", settingsNeutral, a.workspacePicking).Label("选择新的工作目录")
					if !s.busy && !s.picking && !a.workspacePicking {
						s.restoreFormFocus("folder-choose", choose)
					}
					if choose.Clicked() {
						a.chooseWorkingFolder(ch, s)
					}
					if len(a.projectRoots) > 0 {
						a.settingsNote(c, "已有工作目录", a.pal.Muted)
						for _, path := range a.projectRoots {
							b := ui.ButtonBase(c.Key(path)).Label("使用工作目录 " + path).Tooltip(path).FillWidth().MinHeight(theme.ControlHeightRow).Padding(theme.Space2).Radius(theme.RadiusInput).Checked(path == s.path)
							listRowFeedback(c, b, a.pal, path == s.path)
							b.Children(func() { ui.Text(c, path).FontSize(theme.FontSecondary).TextColor(a.pal.Text).Wrap().MinWidth(0) })
							if b.Clicked() {
								s.path, s.err = path, ""
							}
						}
					}
					label := "打开新会话"
					if ch.IsTeam() {
						label = "创建独立 Bot"
					}
					apply := a.settingsAction(c, "folder-apply", label, settingsPrimary, strings.TrimSpace(s.path) == "" || ch.IsTeam() && (s.actor == "" || strings.TrimSpace(s.name) == "")).Label(label)
					if !s.busy && !s.picking {
						s.restoreFormFocus("folder-apply", apply)
					}
					a.teamRecordRefocus("folder-apply", apply)
					if apply.Clicked() {
						a.applyWorkingFolder(ch, s)
					}
				})
			})
		})
	})
	if root.FocusWithin() && root.OverlayShortcut(0, ui.KeyEscape) {
		a.backWorkingFolder(ch, s)
	}
}

func (a *App) chooseWorkingFolder(ch *chat.Chat, s *workingFolderState) {
	if s.picking || a.workspacePicking {
		return
	}
	s.picking, a.workspacePicking = true, true
	epoch := s.epoch
	pick := a.workspacePicker
	if pick == nil {
		pick = mygo.Dialog.Open
	}
	opts := mygo.OpenDialogOptions{Parent: a.win, Title: "选择新的工作目录", Directory: true, DefaultPath: expandHome(s.path), ButtonLabel: "选择"}
	a.launchWorkspaceIO(func() func() {
		paths, err := pick(opts)
		return func() {
			s.picking, a.workspacePicking = false, false
			if s.epoch == epoch && s.form {
				// The native sheet disables its trigger while open. Restore a
				// focus target inside this form so the next Escape returns one
				// level instead of being stranded on the panel's splitter.
				s.formFocus = "folder-choose"
				if err != nil {
					s.err = "选择文件夹失败：" + err.Error()
				} else if len(paths) > 0 {
					s.path, s.err = paths[0], ""
				}
			}
			a.invalidate()
		}
	})
}

func workingDirectory(path string) (string, error) {
	path = expandHome(strings.TrimSpace(path))
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("请输入绝对目录路径")
	}
	path = filepath.Clean(path)
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("工作目录不可用：%s", path)
	}
	return path, nil
}

func (a *App) folderReturnOrigin() *teamRecordReturn {
	return &teamRecordReturn{page: a.teamRouteSnapshot(), parents: a.teamUI.routes.Parents(), focus: "folder-open-created", label: "返回原会话详情"}
}

func (a *App) openWorkingFolderBot(ch *chat.Chat, s *workingFolderState) {
	origin := a.folderReturnOrigin()
	a.openTeamBotThen(s.created, func(view *chat.Chat) { origin.view = view; a.teamUI.recordReturn = origin })
}

func (a *App) applyWorkingFolder(ch *chat.Chat, s *workingFolderState) {
	if ch.IsTeam() {
		if message := botNameError(s.name); message != "" {
			s.err = message
			return
		}
	}
	path, err := workingDirectory(s.path)
	if err != nil {
		s.err = err.Error()
		return
	}
	if sameWorkingDirectory(path, ch.ProjectRoot()) {
		s.err = "请选择与当前会话不同的工作目录"
		return
	}
	if !ch.IsTeam() {
		if a.sessionManager == nil {
			s.err = "会话管理尚未就绪"
			return
		}
		origin := a.folderReturnOrigin()
		origin.focus = "folder-apply"
		if err := a.ensureProjectRoot(path); err != nil {
			s.err = err.Error()
			return
		}
		view := a.sessionManager.Open(path, "", nil)
		a.showExistingOrManagedSession(view)
		if a.chat == view {
			origin.view = view
			a.teamUI.recordReturn = origin
		}
		return
	}
	if s.busy || !s.loaded || s.created.ID != "" {
		return
	}
	s.busy, s.err = true, ""
	epoch := s.epoch
	bot, actor, name, id := s.source, s.actor, strings.TrimSpace(s.name), rand.Text()
	a.launchWorkspaceIO(func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		store, err := a.teamRuntime.Repository(ctx)
		created := bot
		created.ID, created.Name, created.Role, created.ProjectRoot = id, name, "member", path
		created.Revision, created.Contexts, created.RunState, created.RunContext = 1, 0, "", ""
		if err == nil {
			err = store.CopyBotToDirectory(ctx, bot.Team, actor, bot.ID, bot.Revision, id, name, path)
		}
		return func() {
			s.busy = false
			if err != nil {
				s.err = teamMessage(err)
			} else {
				s.created = created
				if a.teamUI.teamID == bot.Team {
					a.refreshTeamAfterRun()
				}
			}
			if s.form && s.epoch == epoch {
				s.formFocus = "folder-apply"
				if err == nil {
					s.formFocus = "folder-open-created"
				}
			}
			a.invalidate()
		}
	})
}

// Native pickers may canonicalize an alias (for example /tmp on macOS).
// Compare filesystem identity as well as spelling before creating a context.
func sameWorkingDirectory(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	left, leftErr := os.Stat(a)
	right, rightErr := os.Stat(b)
	return leftErr == nil && rightErr == nil && os.SameFile(left, right)
}

func (s *workingFolderState) restoreFormFocus(key string, control ui.Element) {
	if s.formFocus == key {
		control.Focus().ScrollIntoView()
		s.formFocus = ""
	}
}
