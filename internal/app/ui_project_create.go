package app

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"sable/internal/chat"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/services/settings"
	"sable/internal/team"
	"sable/internal/theme"
)

type projectCreateForm struct {
	repo                               repositoryForm
	importing                          bool
	owner                              *chat.Chat
	source                             *projectCreateForm
	name, base, notice, problem, bound string
	dirs                               []string
	focus, confirm, busy               bool
}

func (a *App) projectName(root string) string {
	if name := a.projects[root].Name; name != "" {
		return name
	}
	return filepath.Base(root)
}

func (a *App) attachDraftProjectSelector(ch *chat.Chat) {
	var open, refocus bool
	var listErr error
	reload := func() {
		listErr = nil
		if a.settingsStore != nil {
			var s settings.Settings
			s, listErr = a.settingsStore.Load()
			if listErr == nil {
				a.projects = s.Projects
				a.projectRoots = s.ProjectRoots
			}
		}
	}
	ch.DraftProjectSelector = func(c *ui.Context) {
		group := ch.ActiveSessionGroup()
		label := "对话"
		if group != "" {
			label = a.projectName(group)
		}
		trigger := ui.ButtonBase(c.Key("draft-project")).Label("对话或选择项目").Tooltip(label).Role(ui.RolePopUpButton).Expanded(open).
			Height(theme.ComposerActionSize).MaxWidth(theme.ComposerModelLabelMax).MinWidth(0).PaddingX(theme.Space3).Gap(theme.Space1).AlignItems(ui.Center).
			Radius(theme.RadiusPill).Border(theme.BorderHairline, a.pal.LineSoft)
		bg := a.pal.Card
		if trigger.Hovered() {
			bg = a.pal.Hover
		}
		if open || trigger.Pressed() {
			bg = a.pal.Press
		}
		trigger.Background(bg).Children(func() {
			ui.Icon(c, icons.Folder).Size(theme.IconSmall, theme.IconSmall).TextColor(a.pal.AccentInk)
			ui.Text(c, label).FontSize(theme.FontSecondary).TextColor(a.pal.Text).SingleLine().Ellipsis("…").MinWidth(0)
			ui.Icon(c, icons.ChevronDown).Size(theme.IconXS, theme.IconXS).TextColor(a.pal.Muted)
		})
		if refocus {
			trigger.Focus()
			refocus = false
		}
		if trigger.Clicked() || trigger.Shortcut(0, ui.KeyDown) {
			open = !open
			if open {
				reload()
			}
		}
		wasOpen := open
		ui.PopoverBase(c.Key("draft-project-options"), trigger, &open, func(panel ui.Element) {
			components.StylePopoverPanel(c, panel).AttachTo(trigger, ui.AnchorBottomEnd, ui.AnchorTopEnd).Width(min(theme.SidebarMaxWidth, cWidth(c)-theme.Space6)).Padding(theme.Space2)
			ui.Text(c, "对话或选择项目").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
			var choices []ui.Element
			choose := func(root, display string) {
				b := ui.ButtonBase(c.Key("project-option-" + root)).Label(display).FillWidth().Checked(root == group).
					Padding(theme.Space2).Gap(theme.Space3).Radius(theme.MenuItemRadius).AlignItems(ui.Center).Justify(ui.Start)
				glyph := icons.Side
				if root != "" {
					glyph = icons.Folder
				}
				if b.Hovered() || b.FocusVisible() {
					b.Background(a.pal.Hover)
				}
				b.Children(func() {
					ui.Icon(c, glyph).Size(theme.IconBody, theme.IconBody).TextColor(a.pal.Muted)
					ui.Column(c).Grow(1).MinWidth(0).Children(func() {
						ui.Text(c, display).FontSize(theme.FontSecondary).TextColor(a.pal.Text).SingleLine().Ellipsis("…")
						if root != "" {
							ui.Text(c, root).FontSize(theme.FontCaption).TextColor(a.pal.Muted).SingleLine().Ellipsis("…")
						}
					})
					if root == group {
						ui.Icon(c, icons.Check).Size(theme.IconSmall, theme.IconSmall).TextColor(a.pal.Muted)
					}
				})
				choices = append(choices, b)
				if root != "" {
					b.Label("选择项目 " + a.projectName(root)).Tooltip(root)
				}
				if b.Clicked() {
					open = false
					a.bindDraftProject(ch, root)
				}
			}
			choose("", "独立对话")
			ui.Scroll(c.Key("project-options")).Scrollbars(false).MaxHeight(theme.SettingsSegmentWidth).FillWidth().Children(func() {
				if listErr != nil {
					ui.Text(c, "项目加载失败："+listErr.Error()).Wrap().TextColor(a.pal.Danger)
					retry := a.settingsAction(c, "reload-projects", "重试加载项目", settingsNeutral, false)
					choices = append(choices, retry)
					if retry.Clicked() {
						reload()
					}
				} else if len(a.projectRoots) == 0 {
					ui.Text(c, "暂无项目").TextColor(a.pal.Muted)
				} else {
					for _, root := range a.projectRoots {
						choose(root, a.projectName(root))
					}
				}
			})
			components.MenuDivider(c)
			create := a.settingsAction(c, "create-workspace-project", "新建项目", settingsQuiet, false).FillWidth()
			choices = append(choices, create)
			if create.Clicked() {
				open = false
				a.beginProjectCreate(ch)
			}
			if open {
				idx := -1
				for i, b := range choices {
					if b.Focused() {
						idx = i
						break
					}
				}
				switch {
				case panel.OverlayShortcut(0, ui.KeyHome):
					idx = 0
				case panel.OverlayShortcut(0, ui.KeyEnd):
					idx = len(choices) - 1
				case panel.OverlayShortcut(0, ui.KeyDown):
					idx = (idx + 1) % len(choices)
				case panel.OverlayShortcut(0, ui.KeyUp):
					if idx <= 0 {
						idx = len(choices) - 1
					} else {
						idx--
					}
				default:
					return
				}
				choices[idx].Focus()
				choices[idx].ScrollIntoView()
			}
		})
		if wasOpen && !open {
			refocus = true
		}
	}
}

func cWidth(c *ui.Context) float32 { w, _ := c.Size(); return w }

func (a *App) bindDraftProject(ch *chat.Chat, group string) {
	a.selectDraftProject(ch, group, func(err error) {
		if err != nil {
			a.showActionError(err)
		}
	})
}

func (a *App) selectDraftProject(ch *chat.Chat, group string, complete func(error)) {
	root := group
	if root == "" {
		root = ch.ProjectRoot()
	}
	ch.SelectDraftProject(root, group, func(err error) {
		if err != nil {
			complete(err)
			return
		}
		if a.chat == ch {
			if a.sessionManager != nil && a.projectRoot != root {
				if a.projectChats[a.projectRoot] == ch {
					delete(a.projectChats, a.projectRoot)
				}
				a.showManagedSession(ch, ch)
			}
			ch.FocusComposer()
		}
		complete(nil)
	})
}

func (a *App) beginProjectCreate(ch *chat.Chat) {
	home, err := os.UserHomeDir()
	if err != nil {
		a.showActionError(err)
		return
	}
	a.projectCreate = &projectCreateForm{owner: ch, base: filepath.Join(home, "Sable Projects"), focus: true}
	a.projectCreate.repo.parent = a.projectCreate.base
	a.checkProjectForm(a.projectCreate)
}

func (f *projectCreateForm) primary() string {
	if len(f.dirs) > 0 {
		return f.dirs[0]
	}
	name := strings.TrimSpace(f.name)
	if name == "" {
		name = "Project"
	}
	return filepath.Join(f.base, name)
}

func projectDirectory(path string) (string, error) {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	real, err = filepath.Abs(real)
	if err != nil {
		return "", err
	}
	dir, err := os.Open(real)
	if err != nil {
		return "", err
	}
	defer dir.Close()
	if _, err = dir.Readdirnames(1); err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return real, nil
}

func pathsOverlap(left, right string) bool {
	rel, err := filepath.Rel(left, right)
	if err == nil && (rel == "." || filepath.IsLocal(rel)) {
		return true
	}
	rel, err = filepath.Rel(right, left)
	return err == nil && (rel == "." || filepath.IsLocal(rel))
}

func (a *App) checkProjectForm(f *projectCreateForm) {
	f.bound, f.problem = "", ""
	name := strings.TrimSpace(f.name)
	switch {
	case name == "":
		f.problem = "请输入项目名称"
	case utf8.RuneCountInString(name) > 80:
		f.problem = "项目名称最多 80 个字符"
	case name == "." || name == ".." || strings.ContainsAny(name, `/\`) || strings.IndexFunc(f.name, unicode.IsControl) >= 0:
		f.problem = "项目名称不能含路径分隔符、控制字符或单独的点"
	}
	if f.problem != "" {
		return
	}
	for i, path := range f.dirs {
		real, err := projectDirectory(path)
		if err != nil {
			f.problem = "目录不可访问：" + path + " · " + err.Error()
			return
		}
		if msg := projectReadError(real, team.ErrForbidden); msg == protectedProjectMessage {
			f.problem = msg
			return
		}
		f.dirs[i] = real
		for _, prior := range f.dirs[:i] {
			if pathsOverlap(prior, real) {
				f.problem = "目录范围重叠：" + real
				return
			}
		}
	}
	for _, root := range a.projectRoots {
		if sameWorkingDirectory(f.primary(), root) {
			f.bound = root
			f.problem = "主目录已绑定项目：" + a.projectName(root)
			return
		}
	}
	if len(f.dirs) == 0 {
		if _, err := os.Lstat(f.primary()); err == nil {
			f.problem = "目录已存在，请选择已有文件夹或更改名称"
		} else if !errors.Is(err, os.ErrNotExist) {
			f.problem = err.Error()
		}
	}
}

func (a *App) pickProjectDirectory(f *projectCreateForm, index int) {
	pick := a.workspacePicker
	if pick == nil {
		pick = mygo.Dialog.Open
	}
	opts := a.workspaceDialogOptions()
	f.busy = true
	a.launchWorkspaceIO(func() func() {
		paths, err := pick(opts)
		return func() {
			f.busy = false
			if a.projectCreate != f {
				return
			}
			if err != nil {
				f.notice = err.Error()
				return
			}
			if len(paths) == 0 {
				return
			}
			path, err := filepath.Abs(paths[0])
			if err != nil {
				f.notice = err.Error()
				return
			}
			if real, e := filepath.EvalSymlinks(path); e == nil {
				path = real
			}
			for j, dir := range f.dirs {
				if j != index && sameWorkingDirectory(dir, path) {
					f.notice = "该目录已添加"
					return
				}
			}
			if index >= 0 {
				f.dirs[index] = path
			} else {
				f.dirs = append(f.dirs, path)
			}
			if strings.TrimSpace(f.name) == "" {
				f.name = filepath.Base(path)
			}
			f.notice = ""
			a.checkProjectForm(f)
			a.invalidate()
		}
	})
}

func (a *App) saveProjectForm(f *projectCreateForm) {
	if f.busy || a.projectCreate != f {
		return
	}
	a.checkProjectForm(f)
	if f.problem != "" {
		return
	}
	if f.owner != nil {
		if err := f.owner.DraftProjectError(); err != nil {
			f.notice = err.Error()
			return
		}
	}
	f.busy = true
	binding := false
	defer func() {
		if !binding {
			f.busy = false
		}
	}()
	root := f.primary()
	auto := len(f.dirs) == 0
	if auto {
		if err := os.MkdirAll(f.base, 0700); err != nil {
			f.notice = err.Error()
			return
		}
		if err := os.Mkdir(root, 0700); err != nil {
			f.notice = err.Error()
			a.checkProjectForm(f)
			return
		}
	}
	definition := settings.ProjectDefinition{Name: strings.TrimSpace(f.name)}
	if len(f.dirs) > 1 {
		definition.AdditionalDirs = slices.Clone(f.dirs[1:])
	}
	var conflict bool
	err := a.persistSettings(func(s *settings.Settings) {
		if slices.Contains(s.ProjectRoots, root) {
			conflict = true
			return
		}
		if s.Projects == nil {
			s.Projects = map[string]settings.ProjectDefinition{}
		}
		s.Projects[root] = definition
		s.ProjectRoots = append(s.ProjectRoots, root)
	})
	if err != nil || conflict {
		if auto {
			if cleanup := os.Remove(root); cleanup != nil {
				f.notice = "创建失败，目录保留在 " + root + "：" + cleanup.Error()
				return
			}
		}
		if err != nil {
			f.notice = err.Error()
		} else {
			f.notice = "主目录已绑定其他项目，请重新打开选择器"
		}
		return
	}
	publish := func() {
		if a.projects == nil {
			a.projects = map[string]settings.ProjectDefinition{}
		}
		a.projects[root] = definition
		if !slices.Contains(a.projectRoots, root) {
			a.projectRoots = append(a.projectRoots, root)
		}
		a.projectCreate = nil
	}
	if f.owner == nil {
		publish()
		a.openProject(root)
		return
	}
	binding = true
	a.selectDraftProject(f.owner, root, func(bindErr error) {
		f.busy = false
		if bindErr == nil {
			publish()
			return
		}
		rollback := a.persistSettings(func(s *settings.Settings) {
			if def, ok := s.Projects[root]; ok && def.Name == definition.Name && slices.Equal(def.AdditionalDirs, definition.AdditionalDirs) {
				delete(s.Projects, root)
				s.ProjectRoots = slices.DeleteFunc(s.ProjectRoots, func(p string) bool { return p == root })
			}
		})
		f.notice = bindErr.Error()
		if rollback != nil {
			f.notice += "；撤销项目登记失败：" + rollback.Error()
		} else if auto {
			if err := os.Remove(root); err != nil {
				f.notice += "；工作目录保留在 " + root
			}
		}
		if f.source != nil {
			f.source.notice = "工作副本已保存在 " + root + "。" + f.notice
			a.projectCreate = f.source
		}
	})
}

func (a *App) projectCreationDialog(c *ui.Context) {
	f := a.projectCreate
	if f == nil {
		return
	}
	w, h := c.Size()
	margin := theme.Space6
	if w <= theme.SettingsNarrowBreakpoint {
		margin = theme.Space3
	}
	open, wasConfirm := true, f.confirm
	closeForm := func() {
		if f.busy {
			return
		}
		if f.name != "" || len(f.dirs) > 0 || f.repo.name != "" || f.repo.remote != "" || f.repo.branch != "" || f.repo.parent != f.base {
			f.confirm = true
		} else {
			a.projectCreate = nil
		}
	}
	ui.DialogBase(c.Key("new-project-dialog"), &open, func(back, panel ui.Element) {
		back.Background(a.pal.SettingsScrim)
		panel.Width(min(theme.ProjectDialogWidth, w-margin*2)).MaxHeight(h-margin*2).Padding(theme.Space4).Gap(theme.Space3).Radius(theme.RadiusCard).Background(a.pal.Card).Border(theme.BorderHairline, a.pal.LineSoft).Label("新建项目表单")
		ui.Text(c, "新建项目").FontSize(theme.FontTitle).FontWeight(theme.WeightBold).TextColor(a.pal.Text)
		ui.Scroll(c.Key("project-fields")).Scrollbars(false).FillWidth().MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Gap(theme.Space2).Children(func() {
				ui.Row(c).FillWidth().Gap(theme.Space2).Children(func() {
					for _, tab := range []string{"本地文件夹", "仓库导入"} {
						repo := tab == "仓库导入"
						if a.settingsAction(c, tab, tab, settingsNeutral, f.busy).Checked(f.importing == repo).Clicked() {
							f.importing = repo
							f.notice = ""
							f.focus = true
							if repo {
								a.checkRepoForm(f)
							} else {
								a.checkProjectForm(f)
							}
						}
					}
				})
				if f.importing {
					a.repositoryFields(c, f)
				} else {
					ui.Text(c, "这台电脑").FontSize(theme.FontSecondary).TextColor(a.pal.Muted)
					field := ui.TextInput(c.Key("project-name"), &f.name).FillWidth().Label("项目名称").Placeholder("项目名称").Disabled(f.busy)
					protectIMEEscape(field)
					if f.focus {
						field.Focus()
						f.focus = false
					}
					if field.Submitted() && !field.Composing() && !f.confirm && !f.busy {
						a.saveProjectForm(f)
					}
					if field.Changed() {
						f.notice = ""
						a.checkProjectForm(f)
					}
					if len(f.dirs) == 0 {
						ui.Text(c, "主目录 · 自动创建\n"+f.primary()).FillWidth().Wrap().TextColor(a.pal.Muted)
						if a.settingsAction(c, "pick-first", "选择已有文件夹", settingsNeutral, f.busy).Clicked() {
							a.pickProjectDirectory(f, -1)
						}
					} else {
						for i, path := range slices.Clone(f.dirs) {
							title := "附加目录"
							if i == 0 {
								title = "主目录"
							}
							ui.Text(c, title+" · "+path).FillWidth().Wrap().TextColor(a.pal.Text)
							ui.Row(c.Key(path)).Gap(theme.Space2).Children(func() {
								if a.settingsAction(c, "replace-dir", "更改", settingsNeutral, f.busy).Clicked() {
									a.pickProjectDirectory(f, i)
								}
								if a.settingsAction(c, "remove-dir", "移除", settingsDanger, f.busy).Clicked() {
									f.dirs = slices.Delete(f.dirs, i, i+1)
									f.notice = ""
									if i == 0 && len(f.dirs) > 0 {
										f.notice = "已将 " + f.dirs[0] + " 设为主目录"
									}
									a.checkProjectForm(f)
								}
							})
						}
						if a.settingsAction(c, "add-dir", "添加目录", settingsNeutral, f.busy).Clicked() {
							a.pickProjectDirectory(f, -1)
						}
					}
				}
				for _, msg := range []string{f.problem, f.notice} {
					if msg != "" {
						ui.Text(c, msg).FillWidth().Wrap().TextColor(a.pal.Danger)
					}
				}
				if f.bound != "" && a.settingsAction(c, "use-existing", "打开已有项目", settingsNeutral, false).Clicked() {
					a.projectCreate = nil
					if f.owner != nil {
						a.bindDraftProject(f.owner, f.bound)
					} else {
						a.openProject(f.bound)
					}
				}
			})
		})
		ui.Row(c).FillWidth().Justify(ui.End).Gap(theme.Space2).Shrink(0).Children(func() {
			if a.settingsAction(c, "cancel-project", "取消", settingsNeutral, f.busy).Clicked() {
				closeForm()
			}
			if a.settingsAction(c, "save-project", "创建项目", settingsPrimary, f.problem != "" || f.busy).Clicked() {
				if f.importing {
					a.importProject(f)
				} else {
					a.saveProjectForm(f)
				}
			}
		})
		if f.confirm {
			components.ConfirmDialog(c, &f.confirm, components.ConfirmDialogOptions{Title: "放弃项目设置？", Summary: "本次编辑的项目名称和目录将被清除。", ConfirmLabel: "放弃", CancelLabel: "继续编辑", Danger: true, OnCancel: func() { f.focus = true }, OnConfirm: func() { a.projectCreate = nil }})
		}
	})
	if !open && !wasConfirm {
		closeForm()
	}
}
