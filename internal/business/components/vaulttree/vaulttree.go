// Package vaulttree implements the Beautiful UI Obsidian Vault directory tree,
// active vault switcher, Agent write-permission guard switch (default false),
// and explicit inaccessible-vault error guidance banner.
package vaulttree

import (
	"github.com/egoist/mygo/ui"

	"sable/internal/components"
	"sable/internal/theme"
)

// VaultOption represents a discovered or managed Obsidian Vault.
type VaultOption struct {
	ID       string
	Name     string
	RootPath string
	Managed  bool
	Active   bool
}

// Node represents one file or folder entry in the Vault tree.
type Node struct {
	Path  string
	Name  string
	IsDir bool
	Depth int
}

// Model holds pure display data for vaulttree.
type Model struct {
	Key              string
	ActiveVaultName  string
	ActiveVaultPath  string
	Vaults           []VaultOption
	Nodes            []Node
	ExpandedDirs     map[string]bool
	SelectedPath     string
	AllowAgentWrites bool
	ErrorMessage     string // Non-empty when active vault or target doc is inaccessible
	SwitcherOpen     bool
	Disabled         bool
}

// Props binds callbacks for vault navigation, file CRUD, and write permission toggle.
type Props struct {
	Model              Model
	Sound              *components.AudioService
	OnSelectNode       func(path string, isDir bool)
	OnToggleDir        func(path string, expanded bool)
	OnCreateNote       func(parentDir string)
	OnCreateFolder     func(parentDir string)
	OnDeleteNode       func(path string)
	OnToggleSwitcher   func(open bool)
	OnSwitchVault      func(rootPath string)
	OnOpenLocalFolder  func()
	OnToggleAllowWrite func(allow bool)
}

// View renders the Beautiful UI Obsidian Vault Tree panel.
func View(c *ui.Context, props Props) ui.Element {
	p := theme.PaletteFor(c.Theme())
	m := props.Model
	key := m.Key
	if key == "" {
		key = "vaulttree"
	}

	root := ui.Column(c.Key(key)).FillWidth().FillHeight().Gap(theme.Space2).
		Padding(theme.Space2, theme.Space2).Background(p.Sidebar)

	root.Children(func() {
		// Top bar: Vault name + New Note + New Folder.
		ui.Row(c.Key(key+"-top")).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(theme.Space1).Children(func() {
			title := m.ActiveVaultName
			if title == "" {
				title = "本地文档"
			}
			ui.Text(c, title).FontSize(theme.FontSecondary).FontWeight(theme.WeightLabel).TextColor(p.Text).Grow(1).Basis(0).MinWidth(0)
			if props.OnCreateNote != nil {
				components.Button(c, components.ButtonOptions{
					Key:       key + "-new-note",
					Label:     "+ 笔记",
					AriaLabel: "新建笔记",
					Variant:   components.VariantSoft,
					Size:      components.SizeCompact,
					Disabled:  m.Disabled,
					Sound:     props.Sound,
					OnClick:   func() { props.OnCreateNote("") },
				})
			}
			if props.OnCreateFolder != nil {
				components.Button(c, components.ButtonOptions{
					Key:       key + "-new-dir",
					Label:     "+ 目录",
					AriaLabel: "新建目录",
					Variant:   components.VariantGhost,
					Size:      components.SizeCompact,
					Disabled:  m.Disabled,
					Sound:     props.Sound,
					OnClick:   func() { props.OnCreateFolder("") },
				})
			}
		})

		// Explicit inaccessible vault / permission / symlink error banner.
		if m.ErrorMessage != "" {
			ui.Column(c.Key(key+"-err")).FillWidth().Gap(theme.Space1).
				Padding(theme.Space2, theme.Space2).Radius(theme.RadiusControl).
				Background(p.DangerTint).Border(theme.BorderHairline, p.DangerBorder).Children(func() {
				ui.Text(c, "文档库无法访问").FontSize(theme.FontCaption).FontWeight(theme.WeightLabel).TextColor(p.Danger)
				ui.Text(c, m.ErrorMessage).FontSize(theme.FontCaption).TextColor(p.Danger)
			})
		}

		// File / folder list.
		ui.Column(c.Key(key+"-nodes")).FillWidth().Grow(1).Basis(0).MinWidth(0).Gap(theme.SpaceHalf).Children(func() {
			if len(m.Nodes) == 0 {
				ui.Text(c, "当前文档库为空").FontSize(theme.FontCaption).TextColor(p.Muted).Padding(theme.Space2, theme.Space2)
			}
			for _, node := range m.Nodes {
				node := node
				nk := key + "-n-" + node.Path
				selected := m.SelectedPath == node.Path
				expanded := m.ExpandedDirs[node.Path]
				indent := float32(node.Depth) * theme.Space3

				ui.Row(c.Key(nk+"-row")).FillWidth().AlignItems(ui.Center).Gap(theme.Space1).
					Padding(0, 0, 0, indent).Children(func() {
					prefix := "• "
					if node.IsDir {
						if expanded {
							prefix = "▾ "
						} else {
							prefix = "▸ "
						}
					}
					btn := ui.ButtonBase(c.Key(nk)).Label(node.Name).Grow(1).Basis(0).MinWidth(0).FillWidth().
						Padding(theme.Space1, theme.Space2).Radius(theme.RadiusControl).
						Selected(selected).Disabled(m.Disabled)
					if selected {
						btn.Background(p.AccentTint)
					} else if btn.Hovered() {
						btn.Background(p.Hover)
					}
					textColor := p.Text
					if selected {
						textColor = p.AccentInk
					}
					btn.Children(func() {
						ui.Text(c, prefix+node.Name).FontSize(theme.FontSecondary).TextColor(textColor)
					})
					if btn.Clicked() && !m.Disabled {
						components.EmitAudio(props.Sound, components.EventPress)
						if node.IsDir && props.OnToggleDir != nil {
							props.OnToggleDir(node.Path, !expanded)
						}
						if props.OnSelectNode != nil {
							props.OnSelectNode(node.Path, node.IsDir)
						}
					}
					if props.OnDeleteNode != nil && !m.Disabled {
						components.Button(c, components.ButtonOptions{
							Key:       nk + "-del",
							Label:     "×",
							AriaLabel: "删除 " + node.Name,
							Variant:   components.VariantGhost,
							Size:      components.SizeCompact,
							Sound:     props.Sound,
							OnClick:   func() { props.OnDeleteNode(node.Path) },
						})
					}
				})
			}
		})

		components.Divider(c, false)

		// Footer: Agent write switch (default false) + Vault Switcher.
		ui.Column(c.Key(key+"-footer")).FillWidth().Gap(theme.Space2).Children(func() {
			ui.Row(c.Key(key+"-write")).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				ui.Column(c.Key(key+"-write-lbl")).Gap(theme.SpaceHalf).Grow(1).Basis(0).MinWidth(0).Children(func() {
					ui.Text(c, "允许 Agent 写入").FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).TextColor(p.Text)
					hint := "当前只读保护"
					if m.AllowAgentWrites {
						hint = "写入仍须审批确认"
					}
					ui.Text(c, hint).FontSize(theme.FontCaption).TextColor(p.Muted)
				})
				allow := m.AllowAgentWrites
				components.Switch(c, &allow, components.SwitchOptions{
					Key:       key + "-allow-write",
					Label: "允许 Agent 写入当前文档库",
					Disabled:  m.Disabled,
					Sound:     props.Sound,
					OnChange: func(next bool) {
						if props.OnToggleAllowWrite != nil {
							props.OnToggleAllowWrite(next)
						}
					},
				})
			})

			if props.OnToggleSwitcher != nil {
				components.Button(c, components.ButtonOptions{
					Key:       key + "-switch-btn",
					Label:     "切换文档库",
					AriaLabel: "切换 Obsidian 文档库",
					Variant:   components.VariantNeutral,
					Size:      components.SizeCompact,
					FullWidth: true,
					Selected:  m.SwitcherOpen,
					Disabled:  m.Disabled,
					Sound:     props.Sound,
					OnClick:   func() { props.OnToggleSwitcher(!m.SwitcherOpen) },
				})
			}

			if m.SwitcherOpen {
				ui.Column(c.Key(key+"-switcher")).FillWidth().Gap(theme.Space1).
					Padding(theme.Space2, theme.Space2).Radius(theme.RadiusControl).
					Background(p.Card).Border(theme.BorderHairline, p.Hairline).Children(func() {
					for _, v := range m.Vaults {
						v := v
						variant := components.VariantGhost
						if v.Active {
							variant = components.VariantPrimary
						}
						components.Button(c, components.ButtonOptions{
							Key:       key + "-v-" + v.ID,
							Label:     v.Name,
							AriaLabel: "切换到文档库 " + v.Name,
							Variant:   variant,
							Size:      components.SizeCompact,
							FullWidth: true,
							Selected:  v.Active,
							Disabled:  m.Disabled,
							Sound:     props.Sound,
							OnClick: func() {
								if props.OnSwitchVault != nil {
									props.OnSwitchVault(v.RootPath)
								}
							},
						})
					}
					if props.OnOpenLocalFolder != nil {
						components.Button(c, components.ButtonOptions{
							Key:       key + "-open-dir",
							Label:     "打开本地文件夹…",
							Variant:   components.VariantSoft,
							Size:      components.SizeCompact,
							FullWidth: true,
							Disabled:  m.Disabled,
							Sound:     props.Sound,
							OnClick:   props.OnOpenLocalFolder,
						})
					}
				})
			}
		})
	})
	return root
}
