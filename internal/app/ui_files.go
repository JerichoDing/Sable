// 文件栏（R-M2.2）：项目树（懒加载目录）+ 文件预览（markdown/
// 文本/图片）。纯 Go 侧，不经
// sidecar。
package app

import (
	"bytes"
	"image"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	bizcomponents "sable/internal/business/components"
	"sable/internal/icons"
	"sable/internal/theme"
)

// fileNode 是项目树节点（目录懒加载：children 为 nil 表示未展开）。
type fileNode struct {
	path       string
	name       string
	dir        bool
	children   []fileNode
	loaded     bool
	loadErr    error
	loading    bool
	generation uint64
}

// hidden 是树里隐藏的目录名。
var hiddenDirs = map[string]bool{
	".git": true, "node_modules": true, "build": true, "dist": true,
	".mygo": true, "sidecar/dist": true,
}

// loadChildren 读一层目录（目录在前、字典序）。
func (n *fileNode) loadChildren() {
	if n.loaded {
		return
	}
	n.loaded = true
	entries, err := os.ReadDir(n.path)
	n.loadErr = err
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".DS_Store") {
			continue
		}
		if e.IsDir() && hiddenDirs[name] {
			continue
		}
		if e.IsDir() && n.name == "sidecar" && name == "dist" {
			continue
		}
		child := fileNode{path: filepath.Join(n.path, name), name: name, dir: e.IsDir()}
		n.children = append(n.children, child)
	}
	sort.SliceStable(n.children, func(i, j int) bool {
		if n.children[i].dir != n.children[j].dir {
			return n.children[i].dir // 目录在前
		}
		return n.children[i].name < n.children[j].name
	})
}

// filesView 画文件页：左树 + 右预览。
func (a *App) filesView(c *ui.Context) {
	a.pal = theme.PaletteFor(c.Theme())
	if a.fileRoot == nil {
		root := &fileNode{path: a.projectRoot, name: filepath.Base(a.projectRoot), dir: true}
		a.loadFileChildren(root)
		a.fileRoot = root
	}
	w, _ := c.Size()
	narrow := w <= theme.NavigationOverlayBreakpoint
	pad := float32(pagePad)
	if narrow {
		pad = theme.Space3
	}
	root := ui.Column(c).Fill().Padding(topBar(c)+theme.Space2, pad, theme.Space4, pad).Gap(theme.Space3)
	root.Children(func() {
		ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.End).Gap(theme.Space2).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Children(func() { a.pageHeading(c, "文件", "浏览当前工作区中的文件和目录。") })
			if a.chat != nil {
				a.ghostButton(c, "files-new-session", "新建会话", false, a.newIndependentSession).Label("从文件页新建会话")
			}
		})
		ui.Row(c).FillWidth().Grow(1).MinHeight(0).Gap(theme.Space3).Children(func() {
			if !narrow || a.preview == nil {
				a.fileTree(c, a.fileRoot)
			}
			if narrow && a.preview == nil {
				return
			}
			ui.Column(c).Basis(0).Grow(1).MinWidth(0).FillHeight().Radius(theme.RadiusCard).
				Background(a.pal.Card).Border(theme.BorderHairline, a.pal.Hairline).Children(func() {
				if narrow {
					a.ghostButton(c, "back-to-files", "返回文件列表", false, func() { a.preview = nil; a.previewPath = "" })
				}
				a.filePreview(c)
			})
		})
	})
	if narrow && a.preview != nil && root.FocusWithin() && root.OverlayShortcut(0, ui.KeyEscape) {
		a.preview = nil
		a.previewPath = ""
	}
}

// fileTree 递归画树（Outline 的手动版：目录展开态在节点上）。
func (a *App) fileTree(c *ui.Context, n *fileNode) {
	tree := ui.Column(c).FillWidth().FillHeight().Padding(theme.Space2).
		Radius(theme.RadiusCard).Background(a.pal.Card).Border(theme.BorderHairline, a.pal.Hairline)
	if w, _ := c.Size(); w > theme.NavigationOverlayBreakpoint {
		tree.Width(theme.PaneListWidth).MaxWidthPercent(38).Shrink(0)
	}
	tree.Children(func() {
		search := ui.TextInput(c.Key("files-query"), &a.filesQuery).Label("搜索项目文件").Placeholder("按名称或路径搜索").FillWidth()
		protectIMEEscape(search)
		header := ui.Row(c.Key("file-tree-heading")).FillWidth().AlignItems(ui.Center).Gap(theme.Space1)
		header.Children(func() {
			ui.Text(c, n.name).FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(a.pal.Text).
				SingleLine().Ellipsis("…").Tooltip(n.path).Grow(1).MinWidth(0).Padding(0, theme.Space2)
			if n.loaded && n.loadErr == nil {
				ui.Text(c, itoa(len(n.children))+" 项").FontSize(theme.FontCaption).TextColor(a.pal.Muted).Shrink(0)
			}
			refresh := a.iconButton(c.Key("files-refresh"), icons.Refresh, theme.IconSmall, a.pal.Muted, "刷新文件列表")
			if !header.Hovered() && !refresh.FocusVisible() {
				refresh.Opacity(0)
			}
			if refresh.Clicked() {
				a.refreshFileTree(n)
			}
		})
		if q := strings.TrimSpace(a.filesQuery); q != "" {
			s := &a.filesPageSearch
			if q != s.query || n.path != s.scope {
				a.loadFileSearch(s, []string{n.path}, q, n.path, false, math.MaxInt)
			}
			if s.loading {
				ui.Text(c, "正在搜索…")
			} else {
				ui.Text(c, itoa(len(s.matches))+" 个文件").FontSize(theme.FontCaption)
				if s.err != "" {
					ui.Text(c, "部分文件无法读取："+s.err).Wrap().TextColor(a.pal.Danger)
				}
				if len(s.matches) == 0 {
					a.ghostButton(c, "clear-files-query", "清除搜索", false, func() { a.filesQuery = ""; search.Focus() })
				}
				ui.Scroll(c.Key("file-search-results")).Scrollbars(false).Grow(1).FillWidth().Children(func() {
					for _, match := range s.matches {
						a.ghostButton(c, match.relative, match.relative, false, func() { a.openPreview(filepath.Join(match.root, match.relative)) })
					}
				})
			}
		} else {
			ui.Scroll(c.Key("file-tree-scroll")).Disabled(n.loading).Scrollbars(false).Grow(1).MinHeight(0).Children(func() { a.fileTreeLevel(c, n, 0) })
		}
	})
}

func (a *App) fileTreeLevel(c *ui.Context, n *fileNode, depth int) {
	if n.loading {
		ui.Text(c, "正在读取…").FontSize(theme.FontCaption).TextColor(a.pal.Muted).Padding(0, theme.Space2)
		if !n.loaded {
			return
		}
	}
	if n.loadErr != nil {
		ui.Text(c, "读取失败："+n.loadErr.Error()).Label("文件树读取错误").FontSize(theme.FontCaption).TextColor(a.pal.Danger).Wrap().Padding(0, theme.Space2)
		return
	}
	if n.loaded && len(n.children) == 0 {
		ui.Text(c, "此目录为空").FontSize(theme.FontCaption).TextColor(a.pal.Muted).Wrap().Padding(0, theme.Space2)
		return
	}
	openFolder := a.openFolderPreview
	if width, _ := c.Size(); width <= theme.NavigationOverlayBreakpoint {
		openFolder = nil
	}
	for i := range n.children {
		child := &n.children[i]
		a.fileTreeRow(c, child, depth, a.previewPath, a.openPreview, openFolder)
	}
}

// fileTreeRow 是树的一行（会话行同款反馈律）：选中垫 Press 层
// （选中态规范层）、悬停垫 Hover 层，均 ColorFade 120ms 过渡；
// 紧凑列表行档（ControlHeightRow）；文字选中态转 Accent；保留
// 默认焦点环（可访问性）。
func (a *App) fileTreeRow(c *ui.Context, n *fileNode, depth int, selected string, open func(string), openFolder func(string)) {
	active := selected == n.path
	row := ui.ButtonBase(c.Key("file-" + n.path)).FillWidth().Height(theme.ControlHeightRow).
		PaddingX(theme.Space2).Radius(theme.RadiusInput).AlignItems(ui.Center).Shrink(0).
		Label("file-" + n.path).Checked(active).Tooltip(n.path)
	if n.dir {
		row.Expanded(n.loaded || n.loading)
	}
	listRowFeedback(c, row, a.pal, active)
	accent := a.pal.Text
	weight := theme.WeightRegular
	if active {
		accent = a.pal.AccentInk
		weight = theme.WeightLabel
	}
	indent := theme.Space2 + float32(depth)*theme.Space3
	row.Children(func() {
		ui.Box(c).Width(indent).Shrink(0)
		glyph := icons.FileText
		if n.dir {
			glyph = icons.Folder
			if row.Hovered() || row.FocusVisible() {
				glyph = icons.ChevronRight
				if n.loaded || n.loading {
					glyph = icons.ChevronDown
				}
			}
		}
		ui.Icon(c, glyph).Size(theme.IconSmall, theme.IconSmall).Margin(0, theme.Space2, 0, 0).Shrink(0).TextColor(a.pal.Muted)
		ui.Text(c, n.name).FontSize(theme.FontBody).FontWeight(weight).TextColor(accent).
			Basis(0).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
		if active {
			ui.Icon(c, iconCheck).Size(theme.IconSmall, theme.IconSmall).TextColor(a.pal.AccentInk).Shrink(0)
		}
	})
	if row.Clicked() {
		if n.dir {
			if openFolder != nil {
				openFolder(n.path)
			}
			if n.loaded || n.loading {
				// A second activation collapses the directory; retain no stale
				// children so the next expansion observes filesystem changes.
				a.collapseFileNode(n)
			} else {
				a.loadFileChildren(n)
			}
		} else {
			open(n.path)
		}
	}
	if n.dir && n.loading {
		ui.Text(c, "正在读取…").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
	}
	if n.dir && n.loaded {
		for i := range n.children {
			a.fileTreeRow(c, &n.children[i], depth+1, selected, open, openFolder)
		}
		if n.loadErr != nil {
			ui.Column(c.Key("file-error-"+n.path)).FillWidth().Padding(0, 0, 0, indent+theme.Space3).Gap(theme.Space1).Children(func() {
				ui.Text(c, "读取失败："+n.loadErr.Error()).FontSize(theme.FontCaption).TextColor(a.pal.Danger).Wrap()
				a.ghostButton(c, "file-retry-"+n.path, "重试", false, func() {
					a.collapseFileNode(n)
					a.loadFileChildren(n)
					row.Focus()
				}).Label("重试读取目录 " + n.path)
			})
		} else if len(n.children) == 0 {
			ui.Text(c, "此目录为空").Label("空目录 "+n.path).FontSize(theme.FontCaption).TextColor(a.pal.Muted).Wrap().Padding(0, 0, 0, indent+theme.Space3)
		}
	}
}

// previewData 是当前预览内容。
type previewData struct {
	path        string
	text        string // 文本/markdown 内容（读入的）
	isMD        bool
	source      bool
	tooBig      bool
	unsupported string
	loadErr     string
	loading     bool
	isDir       bool
	bitmap      *ui.Bitmap
}

// Match the existing attachment decoder budget; preview never sends bytes to Pi.
const previewImageBytes = 5 * 1024 * 1024
const previewImagePixels = 24_000_000

// openPreview 读文件并切换预览。
func (a *App) openPreview(path string) {
	a.previewPath = path
	a.preview = a.beginFilePreview(path)
	a.invalidate()
}

// A directory is selected without reading it as a regular file. Expansion
// still uses the lazy tree loader and its existing cancellation guard.
func (a *App) openFolderPreview(path string) {
	a.previewPath = path
	a.preview = &previewData{path: path, isDir: true}
	a.invalidate()
}

// Bound both memory and rendered content. Devices, pipes and binary files
// cannot be meaningfully displayed by the text/Markdown preview.
func readFilePreview(path string) *previewData {
	p := &previewData{path: path}
	info, err := os.Stat(path)
	if err != nil {
		p.loadErr = err.Error()
		return p
	}
	if !info.Mode().IsRegular() {
		p.unsupported = "只支持预览普通文件"
		return p
	}
	f, err := os.Open(path)
	if err != nil {
		p.loadErr = err.Error()
		return p
	}
	defer f.Close()
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		data, err := io.ReadAll(io.LimitReader(f, previewImageBytes+1))
		if err != nil {
			p.loadErr = err.Error()
			return p
		}
		if len(data) > previewImageBytes {
			p.unsupported = "图片不能超过 5 MB"
			return p
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > previewImagePixels {
			p.unsupported = "图片损坏或超过 2400 万像素"
			return p
		}
		p.bitmap, err = ui.DecodeBitmap(data)
		if err != nil {
			p.loadErr = "无法解码图片：" + err.Error()
		}
		return p
	}
	data, err := io.ReadAll(io.LimitReader(f, 1024*1024+1))
	if err != nil {
		p.loadErr = err.Error()
		return p
	}
	if bytes.IndexByte(data, 0) >= 0 {
		p.unsupported = "此文件不是可预览的文本文件"
		return p
	}
	if len(data) > 1024*1024 {
		p.tooBig = true
		data = data[:64*1024]
	}
	p.text, p.isMD = string(data), isMarkdown(path)
	return p
}

func isMarkdown(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".markdown":
		return true
	}
	return false
}

// filePreview 画预览区。
func (a *App) filePreview(c *ui.Context) {
	a.filePreviewFor(c, a.preview, &a.fileMD)
}

func (a *App) filePreviewFor(c *ui.Context, p *previewData, md *markdown.Options) {
	if p == nil {
		ui.Column(c).Fill().Center().Children(func() {
			ui.Text(c, "选择左侧文件预览").FontSize(theme.FontBody).TextColor(a.pal.Muted)
		})
		return
	}
	w, _ := c.Size()
	padY, padX := theme.Space4, theme.Space5
	if w < theme.NarrowViewportWidth {
		padY, padX = theme.Space3, theme.Space3
	}
	ui.Column(c).Fill().Padding(padY, padX).Gap(theme.Space2).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(theme.Space2).Children(func() {
			name := ui.Text(c, filepath.Base(p.path)).FontSize(theme.FontTitle).FontWeight(theme.WeightLabel).
				TextColor(a.pal.Text).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
			if name.Truncated() {
				name.Tooltip(filepath.Base(p.path))
			}
			if !p.isDir && p.unsupported == "" {
				refresh := a.iconButton(c.Key("file-preview-refresh"), icons.Refresh, theme.IconSmall, a.pal.Muted, "刷新文件预览").Disabled(p.loading)
				if refresh.Clicked() {
					a.reloadFilePreview(p)
				}
			}
		})
		path := ui.Text(c, p.path).FontSize(theme.FontCaption).TextColor(a.pal.Muted).SingleLine().Ellipsis("…").Shrink(0)
		if path.Truncated() {
			path.Tooltip(p.path)
		}
		if p.isDir {
			ui.Column(c).FillWidth().Grow(1).Center().Gap(theme.Space2).Children(func() {
				ui.Icon(c, icons.Folder).Size(theme.IconNav, theme.IconNav).TextColor(a.pal.Muted)
				ui.Text(c, "文件夹").FontSize(theme.FontSecondary).TextColor(a.pal.Muted)
			})
			return
		}
		if p.loading {
			bizcomponents.Loading(c, bizcomponents.LoadingProps{
				Model: bizcomponents.LoadingModel{Key: "file-preview-loading", Mode: bizcomponents.LoadingModeDrive, Status: bizcomponents.LoadingStatusRunning, Label: "正在读取…"},
				Sound: a.clickAudioService(),
			})
			return
		}
		if p.unsupported != "" {
			ui.Text(c, "此文件超出预览范围 · "+p.unsupported).Wrap().TextColor(a.pal.Muted)
			a.ghostButton(c, "locate-preview", "在文件管理器中显示", false, func() { mygo.Shell.ShowItemInFolder(p.path) })
			return
		}
		if p.loadErr != "" {
			ui.Text(c, "读取失败："+p.loadErr).Label("文件预览错误").FontSize(theme.FontBody).TextColor(a.pal.Danger).Wrap()
			return
		}
		ui.Row(c).FillWidth().Wrap().Gap(theme.Space1).Children(func() {
			if p.isMD {
				label := "查看源码"
				if p.source {
					label = "查看预览"
				}
				a.ghostButton(c, "file-source", label, false, func() { p.source = !p.source })
			}
			if a.nav == "files" && a.chat != nil {
				a.ghostButton(c, "cite-file", "引用到当前会话", false, func() {
					a.chat.ReferenceProjectFile(p.path)
					a.navigation.Push(a.currentRoute())
					a.nav = "chat"
					a.invalidate()
				})
			}
		})
		if p.tooBig {
			ui.Text(c, "文件超过 1MB，仅显示前 64KB。").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
		}
		if p.bitmap != nil {
			ui.Image(c, p.bitmap).FillWidth().Grow(1).MinHeight(0).Fit(ui.Contain).Label("文件图片预览")
			return
		}
		ui.Scroll(c.Key("file-preview-scroll")).Scrollbars(false).Grow(1).MinHeight(0).FillWidth().Children(func() {
			if p.isMD && !p.source {
				md.EnableFrontmatter()
				markdown.View(c.Key(p.path), p.text, md)
			} else {
				bizcomponents.CodeBlock(c, bizcomponents.CodeBlockProps{
					Model: bizcomponents.CodeBlockModel{
						Key:      "file-code-" + p.path,
						Filename: filepath.Base(p.path),
						Language: strings.TrimPrefix(filepath.Ext(p.path), "."),
						Mode:     bizcomponents.CodeBlockModeCode,
						Source:   p.text,
						ShowCopy: true,
					},
					Sound: a.clickAudioService(),
				})
			}
		})
	})
}

// File system permission dialogs and network mounts can block even open(2).
// Never perform these operations on the native event thread.
func (a *App) launchWorkspaceIO(work func() func()) {
	if a.workspaceIOLaunch != nil {
		a.workspaceIOLaunch(work)
		return
	}
	if a.win == nil {
		// Headless callers have no event dispatcher; retain single-owner state.
		work()()
		return
	}
	go func() { a.onMain(work()) }()
}
func (a *App) refreshFileTree(root *fileNode) {
	expanded := map[string]bool{}
	var collect func(*fileNode)
	collect = func(n *fileNode) {
		if !n.dir || !(n.loaded || n.loading) {
			return
		}
		expanded[n.path] = true
		for i := range n.children {
			collect(&n.children[i])
		}
	}
	collect(root)
	root.generation++
	generation := root.generation
	root.loading = true
	path, name, selected := root.path, root.name, a.previewPath
	a.launchWorkspaceIO(func() func() {
		fresh := fileNode{path: path, name: name, dir: true}
		var read func(*fileNode)
		read = func(n *fileNode) {
			n.loadChildren()
			for i := range n.children {
				ch := &n.children[i]
				if ch.dir && expanded[ch.path] {
					read(ch)
				}
			}
		}
		read(&fresh)
		parent := selected
		if rel, err := filepath.Rel(path, parent); parent != "" && err == nil && filepath.IsLocal(rel) {
			for parent != path {
				if _, err := os.Stat(parent); !os.IsNotExist(err) {
					break
				}
				parent = filepath.Dir(parent)
			}
		}
		return func() {
			if root.generation != generation {
				return
			}
			root.loaded, root.loading, root.children, root.loadErr = true, false, fresh.children, fresh.loadErr
			if a.fileRoot == root && selected == a.previewPath && selected != parent {
				a.openFolderPreview(parent)
			}
			a.invalidate()
		}
	})
}

func (a *App) collapseFileNode(n *fileNode) {
	n.generation++
	n.loaded = false
	n.loading = false
	n.children = nil
	n.loadErr = nil
}
func (a *App) loadFileChildren(n *fileNode) {
	if n.loaded || n.loading {
		return
	}
	n.loading = true
	n.generation++
	generation := n.generation
	snapshot := fileNode{path: n.path, name: n.name, dir: true}
	a.launchWorkspaceIO(func() func() {
		snapshot.loadChildren()
		return func() {
			if n.generation != generation {
				return
			}
			n.loading = false
			n.loaded = true
			n.children = snapshot.children
			n.loadErr = snapshot.loadErr
			a.invalidate()
		}
	})
}
func (a *App) beginFilePreview(path string) *previewData {
	p := &previewData{path: path}
	a.reloadFilePreview(p)
	return p
}

func (a *App) reloadFilePreview(p *previewData) {
	if p.loading || p.isDir {
		return
	}
	p.loading = true
	path := p.path
	a.launchWorkspaceIO(func() func() {
		result := readFilePreview(path)
		return func() { *p = *result; a.invalidate() }
	})
}
