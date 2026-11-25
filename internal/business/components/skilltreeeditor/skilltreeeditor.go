// Package skilltreeeditor implements the Beautiful UI two-pane multi-file
// Skill Editor: left file tree with SKILL.md pinned first + file CRUD, and
// right text editor with optimistic revision save and read-only default guard.
package skilltreeeditor

import (
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"

	"sable/internal/components"
	"sable/internal/theme"
)

// FileEntry describes a file or directory inside a skill folder.
type FileEntry struct {
	RelativePath string
	Name         string
	IsDir        bool
	Size         int64
}

// Model holds pure display data for skilltreeeditor.
type Model struct {
	Key          string
	SkillName    string
	ScopeLabel   string
	Files        []FileEntry
	SelectedPath string
	Content      string
	IsText       bool
	Revision     string
	Dirty        bool
	ReadOnly     bool
	ErrorMessage string
	NewEntryPath string
	AddingEntry  bool
	Disabled     bool
}

// Props binds callbacks for file tree navigation and optimistic save.
type Props struct {
	Model           Model
	Sound           *components.AudioService
	OnSelectFile    func(relativePath string)
	OnContentChange func(content string)
	OnSaveFile      func(relativePath, content, revision string)
	OnStartAddFile  func()
	OnNewEntryPath  func(string)
	OnCommitAddFile func(relativePath string)
	OnCancelAddFile func()
	OnDeleteFile    func(relativePath string)
	OnOpenFolder    func()
}

// SortFiles pins SKILL.md first, then sorts alphabetically by RelativePath.
func SortFiles(in []FileEntry) []FileEntry {
	out := append([]FileEntry(nil), in...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].RelativePath == "SKILL.md" {
			return true
		}
		if out[j].RelativePath == "SKILL.md" {
			return false
		}
		return out[i].RelativePath < out[j].RelativePath
	})
	return out
}

// View renders the Beautiful UI two-pane Skill Tree Editor.
func View(c *ui.Context, props Props) ui.Element {
	p := theme.PaletteFor(c.Theme())
	m := props.Model
	key := m.Key
	if key == "" {
		key = "skilltree"
	}

	root := ui.Column(c.Key(key)).FillWidth().FillHeight().Gap(theme.Space2).
		Padding(theme.Space3, theme.Space3).Radius(theme.RadiusCard).
		Background(p.Card).Border(theme.BorderHairline, p.Hairline)

	root.Children(func() {
		// Top header bar.
		ui.Row(c.Key(key+"-hdr")).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(theme.Space2).Children(func() {
			ui.Row(c.Key(key+"-title")).AlignItems(ui.Center).Gap(theme.Space2).Children(func() {
				ui.Text(c, m.SkillName).FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(p.Text)
				if m.ScopeLabel != "" {
					components.Badge(c, components.BadgeOptions{Text: m.ScopeLabel, Variant: components.BadgeNeutral, Pill: true})
				}
				if m.ReadOnly {
					components.Badge(c, components.BadgeOptions{Text: "只读", Variant: components.BadgeSecondary, Pill: true})
				}
				if m.Dirty {
					components.Badge(c, components.BadgeOptions{Text: "未保存", Variant: components.BadgeWarning, Pill: true})
				}
			})
			ui.Row(c.Key(key+"-acts")).AlignItems(ui.Center).Gap(theme.Space1).Children(func() {
				if props.OnOpenFolder != nil {
					components.Button(c, components.ButtonOptions{
						Key:      key + "-open-dir",
						Label:    "打开目录",
						Variant:  components.VariantGhost,
						Size:     components.SizeCompact,
						Disabled: m.Disabled,
						Sound:    props.Sound,
						OnClick:  props.OnOpenFolder,
					})
				}
				if props.OnSaveFile != nil && !m.ReadOnly {
					components.Button(c, components.ButtonOptions{
						Key:       key + "-save",
						Label:     "保存文件",
						AriaLabel: "保存当前 Skill 文件",
						Variant:   components.VariantPrimary,
						Size:      components.SizeCompact,
						Disabled:  m.Disabled || m.SelectedPath == "" || !m.IsText,
						Sound:     props.Sound,
						OnClick:   func() { props.OnSaveFile(m.SelectedPath, m.Content, m.Revision) },
					})
				}
			})
		})

		if m.ErrorMessage != "" {
			ui.Row(c.Key(key+"-err")).FillWidth().Padding(theme.Space2, theme.Space3).Radius(theme.RadiusControl).
				Background(p.DangerTint).Border(theme.BorderHairline, p.DangerBorder).Children(func() {
				ui.Text(c, m.ErrorMessage).FontSize(theme.FontCaption).TextColor(p.Danger)
			})
		}

		// Two-pane body.
		ui.Row(c.Key(key+"-body")).FillWidth().Grow(1).Basis(0).MinWidth(0).Gap(theme.Space3).Children(func() {
			// Left pane: file tree.
			ui.Column(c.Key(key+"-tree")).Width(theme.Space6 * 7).FillHeight().Gap(theme.Space1).
				Padding(theme.Space2, theme.Space2).Radius(theme.RadiusControl).
				Background(p.Inset).Border(theme.BorderHairline, p.LineSoft).Children(func() {
				ui.Row(c.Key(key+"-tree-hdr")).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
					ui.Text(c, "文件").FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).TextColor(p.Muted)
					if props.OnStartAddFile != nil && !m.ReadOnly {
						components.Button(c, components.ButtonOptions{
							Key:       key + "-add-file",
							Label:     "+ 新建",
							AriaLabel: "新建 Skill 文件",
							Variant:   components.VariantGhost,
							Size:      components.SizeCompact,
							Disabled:  m.Disabled,
							Sound:     props.Sound,
							OnClick:   props.OnStartAddFile,
						})
					}
				})

				if m.AddingEntry {
					draft := m.NewEntryPath
					components.TextInput(c, &draft, components.TextFieldOptions{
						Key:         key + "-new-path",
						Placeholder: "如 references/guide.md",
						Label:   "新文件相对路径",
						Disabled:    m.Disabled,
						OnChange: func(v string) {
							if props.OnNewEntryPath != nil {
								props.OnNewEntryPath(v)
							}
						},
						OnSubmit: func(v string) {
							if trimmed := strings.TrimSpace(v); trimmed != "" && props.OnCommitAddFile != nil {
								props.OnCommitAddFile(trimmed)
							}
						},
					})
					ui.Row(c.Key(key+"-add-acts")).FillWidth().Gap(theme.Space1).Justify(ui.End).Children(func() {
						components.Button(c, components.ButtonOptions{
							Key:      key + "-add-cancel",
							Label:    "取消",
							Variant:  components.VariantGhost,
							Size:     components.SizeCompact,
							Sound:    props.Sound,
							OnClick:  props.OnCancelAddFile,
						})
						components.Button(c, components.ButtonOptions{
							Key:      key + "-add-ok",
							Label:    "创建",
							Variant:  components.VariantPrimary,
							Size:     components.SizeCompact,
							Disabled: strings.TrimSpace(draft) == "",
							Sound:    props.Sound,
							OnClick: func() {
								if trimmed := strings.TrimSpace(draft); trimmed != "" && props.OnCommitAddFile != nil {
									props.OnCommitAddFile(trimmed)
								}
							},
						})
					})
				}

				for _, f := range SortFiles(m.Files) {
					f := f
					fk := key + "-f-" + f.RelativePath
					selected := m.SelectedPath == f.RelativePath
					ui.Row(c.Key(fk+"-row")).FillWidth().AlignItems(ui.Center).Gap(theme.Space1).Children(func() {
						variant := components.VariantGhost
						if selected {
							variant = components.VariantPrimary
						}
						components.Button(c, components.ButtonOptions{
							Key:       fk,
							Label:     f.RelativePath,
							AriaLabel: "打开文件 " + f.RelativePath,
							Variant:   variant,
							Size:      components.SizeCompact,
							FullWidth: true,
							Selected:  selected,
							Disabled:  m.Disabled || f.IsDir,
							Sound:     props.Sound,
							OnClick: func() {
								if props.OnSelectFile != nil {
									props.OnSelectFile(f.RelativePath)
								}
							},
						})
						if props.OnDeleteFile != nil && !m.ReadOnly && f.RelativePath != "SKILL.md" {
							components.Button(c, components.ButtonOptions{
								Key:       fk + "-del",
								Label:     "×",
								AriaLabel: "删除文件 " + f.RelativePath,
								Variant:   components.VariantGhost,
								Size:      components.SizeCompact,
								Disabled:  m.Disabled,
								Sound:     props.Sound,
								OnClick:   func() { props.OnDeleteFile(f.RelativePath) },
							})
						}
					})
				}
			})

			// Right pane: text editor.
			ui.Column(c.Key(key+"-pane")).Grow(1).Basis(0).MinWidth(0).FillHeight().Gap(theme.Space1).Children(func() {
				if m.SelectedPath == "" {
					ui.Text(c, "请选择左侧文件").FontSize(theme.FontSecondary).TextColor(p.Muted)
				} else if !m.IsText {
					ui.Text(c, "二进制文件不支持内联编辑").FontSize(theme.FontSecondary).TextColor(p.Muted)
				} else {
					content := m.Content
					components.TextArea(c, &content, components.TextFieldOptions{
						Key:         key + "-text",
						Placeholder: "编辑 Skill 文件…",
						Label:   "Skill 文件内容",
						Disabled:    m.Disabled || m.ReadOnly,
						OnChange: func(next string) {
							if props.OnContentChange != nil {
								props.OnContentChange(next)
							}
						},
					})
				}
			})
		})
	})
	return root
}
