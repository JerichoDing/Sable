package chat

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/egoist/mygo/ui"
	"sable/internal/business"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/theme"
)

type workspaceContextState struct {
	open, loading, focus    bool
	generation              uint64
	owner, root, query, err string
	paths                   []string
	selected                map[string]bool
	cancel                  context.CancelFunc
}

func workspaceContextFiles(ctx context.Context, root string) ([]string, error) {
	var paths []string
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err != nil {
			return err
		}
		if path == root {
			return nil
		}
		if entry.IsDir() {
			if strings.HasPrefix(entry.Name(), ".") || skipDirs[entry.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() || strings.HasPrefix(entry.Name(), ".") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		paths = append(paths, rel)
		return nil
	})
	return paths, err
}

func workspaceContextVisiblePaths(paths []string, selected map[string]bool, query string) []string {
	matches := business.FilterMentionFiles(paths, query, len(paths))
	visible := slices.Clone(matches[:min(len(matches), 100)])
	for _, path := range matches[min(len(matches), 100):] {
		if selected[path] {
			visible = append(visible, path)
		}
	}
	return visible
}

func (ch *Chat) openWorkspaceContext() {
	s := &ch.composer.workspace
	if s.cancel != nil {
		s.cancel()
	}
	generation := s.generation
	*s = workspaceContextState{open: true, focus: true, generation: generation, owner: ch.currentSessionID(), root: ch.projectRoot, selected: make(map[string]bool)}
	for _, f := range ch.pending {
		if f.workspacePath != "" {
			s.selected[f.workspacePath] = true
		}
	}
	ch.scanWorkspaceContext()
}

// scanWorkspaceContext can be retried without discarding the uncommitted
// selection or query. A new generation fences late results from older scans.
func (ch *Chat) scanWorkspaceContext() {
	s := &ch.composer.workspace
	if !s.open || s.owner != ch.currentSessionID() || s.root != ch.projectRoot {
		return
	}
	if s.cancel != nil {
		s.cancel()
	}
	s.generation++
	generation, root := s.generation, s.root
	s.loading, s.err = true, ""
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	var extra []string
	if ch.ProjectDirectories != nil {
		extra = slices.Clone(ch.ProjectDirectories(root))
	}
	ch.launchUIWork(func() {
		paths, err := projectContextFiles(ctx, root, extra)
		ch.onMain(func() {
			if !s.open || s.generation != generation || s.owner != ch.currentSessionID() || s.root != ch.projectRoot {
				return
			}
			for path := range s.selected {
				if !slices.Contains(paths, path) {
					paths = append(paths, path)
				}
			}
			slices.Sort(paths)
			s.loading, s.paths = false, paths
			cancel()
			s.cancel = nil
			if err != nil {
				s.err = err.Error()
			}
			ch.invalidate()
		})
	})
}

func projectContextFiles(ctx context.Context, root string, extra []string) ([]string, error) {
	var paths []string
	var err error
	if root == "" {
		err = fmt.Errorf("当前会话没有工作目录")
	} else {
		paths, err = workspaceContextFiles(ctx, root)
		for _, dir := range extra {
			if err != nil {
				break
			}
			var files []string
			files, err = workspaceContextFiles(ctx, dir)
			for _, rel := range files {
				paths = append(paths, filepath.Join(dir, rel))
			}
		}
	}
	return paths, err
}

func (ch *Chat) closeWorkspaceContext() {
	s := &ch.composer.workspace
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.open = false
	s.generation++
	ch.composer.plusRefocus = true
}

func (ch *Chat) applyWorkspaceContext() {
	s := &ch.composer.workspace
	if s.loading || s.err != "" || ch.attachmentReadPending() {
		return
	}
	var kept []attachment
	existing := map[string]bool{}
	for _, f := range ch.pending {
		if f.workspacePath == "" || s.selected[f.workspacePath] {
			kept = append(kept, f)
			if f.workspacePath != "" {
				existing[f.workspacePath] = true
			}
		}
	}
	var added []string
	for _, path := range s.paths {
		if s.selected[path] && !existing[path] {
			added = append(added, path)
		}
	}
	root := s.root
	ch.pending = kept
	ch.closeWorkspaceContext()
	ch.composer.plusRefocus = false
	ch.FocusComposer()
	if len(added) == 0 {
		return
	}
	ch.addProjectFiles(root, added)
}

// ReferenceProjectFile attaches an explicitly selected project file to this draft.
func (ch *Chat) ReferenceProjectFile(path string) {
	root := ch.ProjectRoot()
	if filepath.IsAbs(path) {
		if rel, err := filepath.Rel(root, path); err == nil && filepath.IsLocal(rel) {
			path = rel
		}
	}
	if ch.history.only || ch.deleting || ch.attachmentReadPending() {
		ch.composer.notice = "会话当前无法添加上下文"
		return
	}
	for _, f := range ch.pending {
		if f.workspacePath == path {
			ch.FocusComposer()
			return
		}
	}
	ch.addProjectFiles(root, []string{path})
	ch.FocusComposer()
}

func (ch *Chat) addProjectFiles(root string, added []string) {
	var extra []string
	if ch.ProjectDirectories != nil {
		extra = slices.Clone(ch.ProjectDirectories(root))
	}
	ch.loadAttachments(len(added), func(i int, b attachmentBudget) (attachment, string, error) {
		path := added[i]
		dirPath, rel := root, path
		if filepath.IsAbs(path) {
			dirPath = ""
			for _, member := range extra {
				r, e := filepath.Rel(member, path)
				if e == nil && filepath.IsLocal(r) {
					dirPath, rel = member, r
					break
				}
			}
			if dirPath == "" {
				return attachment{}, path, fmt.Errorf("文件不属于当前项目")
			}
		}
		dir, err := os.OpenRoot(dirPath)
		if err != nil {
			return attachment{}, path, err
		}
		defer dir.Close()
		f, err := dir.OpenFile(rel, os.O_RDONLY|syscall.O_NONBLOCK, 0)
		if err != nil {
			return attachment{}, path, err
		}
		defer f.Close()
		name := path
		if filepath.IsAbs(path) {
			name = filepath.Join(filepath.Base(dirPath), rel)
		}
		file, err := b.readOpen(f, name)
		file.workspacePath, file.workspaceRoot = path, dirPath
		return file, path, err
	})
}

func (ch *Chat) workspaceContextDialog(c *ui.Context) {
	s := &ch.composer.workspace
	if !s.open {
		return
	}
	if s.owner != ch.currentSessionID() || s.root != ch.projectRoot {
		ch.closeWorkspaceContext()
		return
	}
	open := true
	components.Modal(c, &open, components.ModalOptions{Key: "workspace-context", Title: "添加上下文", Subtitle: "工作区文件 · 可多选", Width: theme.UserMessageMaxWidth, Sound: ch.Sound,
		OnSave: ch.applyWorkspaceContext, SaveLabel: "完成添加上下文", SaveDisabled: s.loading || s.err != "" || ch.attachmentReadPending(),
	}, func() {
		ui.Text(c, "选择工作区文件，发送时会附带文件内容。支持文本和图片。").FontSize(theme.FontSecondary).TextColor(ch.pal.Muted).Wrap()
		if s.root != "" {
			ui.Text(c, "工作目录："+s.root).FontSize(theme.FontCaption).TextColor(ch.pal.Muted).FillWidth().SingleLine().Ellipsis("…").Tooltip(s.root)
			if group := ch.ActiveSessionGroup(); group != s.root {
				ui.Text(c, "文件来自工作目录；所属项目分组不会改变工作目录。").FontSize(theme.FontCaption).TextColor(ch.pal.Muted).Wrap()
			}
		}
		if ch.attachmentReadPending() {
			ui.Text(c, "等待附件读取完成后应用选择。").FontSize(theme.FontCaption).TextColor(ch.pal.Muted).Wrap()
		}
		field := components.TextInput(c.Key("workspace-query"), &s.query, components.TextFieldOptions{Label: "搜索工作区文件", Placeholder: "搜索文件"}).FillWidth()
		if s.focus {
			field.Focus()
			s.focus = false
		}
		_, h := c.Size()
		ui.Scroll(c.Key("workspace-files")).Scrollbars(false).FillWidth().MaxHeight(min(theme.BrowserPreviewHeight, h/3)).Children(func() {
			if s.loading {
				ui.Text(c, "正在读取工作区文件…").FontSize(theme.FontSecondary).TextColor(ch.pal.Muted)
				return
			}
			if s.err != "" {
				ui.Text(c, "无法读取工作区："+s.err).FontSize(theme.FontSecondary).TextColor(ch.pal.Danger).Wrap()
				if textAction(c.Key("retry-workspace-context"), ch.pal, "重试读取工作区文件", "重试", false, false, false, false).Clicked() {
					s.focus = true
					ch.scanWorkspaceContext()
				}
				return
			}
			paths := workspaceContextVisiblePaths(s.paths, s.selected, s.query)
			if len(paths) == 0 {
				message := "没有可引用的文件"
				if len(s.paths) > 0 && strings.TrimSpace(s.query) != "" {
					message = "没有匹配的文件"
				}
				ui.Text(c, message).FontSize(theme.FontSecondary).TextColor(ch.pal.Muted)
				return
			}
			ordinary := 0
			for _, f := range ch.pending {
				if f.workspacePath == "" {
					ordinary++
				}
			}
			for _, path := range paths {
				selected := s.selected[path]
				row := ui.ButtonBase(c.Key("context-" + path)).Role(ui.RoleCheckBox).Label("选择上下文 " + path).FillWidth().Height(theme.ControlHeightRow).PaddingX(theme.Space2).Gap(theme.Space2).AlignItems(ui.Center).Radius(theme.RadiusSmall).Checked(selected).Disabled(!selected && ordinary+len(s.selected) >= maxAttachments)
				bg := ui.Transparent
				if selected || row.Pressed() {
					bg = ch.pal.Press
				} else if row.Hovered() {
					bg = ch.pal.Hover
				}
				if row.FocusVisible() {
					row.Border(theme.BorderHairline, ch.pal.FocusRing)
				}
				row.Background(bg).Children(func() {
					ui.Icon(c, icons.File).Size(theme.IconBody, theme.IconBody).TextColor(ch.pal.Muted)
					ui.Text(c, path).FontSize(theme.FontSecondary).TextColor(ch.pal.Text).SingleLine().Ellipsis("…").Tooltip(path).Grow(1).MinWidth(0)
					if selected {
						ui.Icon(c, icons.Check).Size(theme.IconBody, theme.IconBody).TextColor(ch.pal.AccentInk)
					}
				})
				if row.Clicked() {
					if selected {
						delete(s.selected, path)
					} else {
						s.selected[path] = true
					}
				}
			}
		})
		if len(s.paths) > 0 {
			ui.Text(c, fmt.Sprintf("最多选择 %d 项；列表显示前 100 个匹配文件及已选文件，可搜索其他文件。", maxAttachments)).FontSize(theme.FontCaption).TextColor(ch.pal.Muted).Wrap()
		}
	})
	if !open && s.open {
		ch.closeWorkspaceContext()
	}
}
