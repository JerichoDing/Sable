package app

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	bizcomponents "sable/internal/business/components"
	"sable/internal/components"
	"sable/internal/theme"
	"sable/internal/vault"
)

type vaultPageState struct {
	loaded        bool
	status        vault.VaultStatus
	candidates    []vault.VaultCandidate
	entries       []vault.DirectoryEntry
	expandedDirs  map[string]bool
	childCache    map[string][]vault.DirectoryEntry
	switcherOpen  bool
	activePath    string
	activeHeading string
	content       string
	sha256        string
	editMode      bool
	dirty         bool
	saveState     bizcomponents.DocEditorSaveState
	lastSaved     time.Time
	err           string
}

// vaultView renders the standalone Obsidian Vault page (Host #1: sidebar route).
func (a *App) vaultView(c *ui.Context) {
	a.ensureVaultLoaded()
	a.pal = theme.PaletteFor(c.Theme())
	ui.Column(c.Key("vault-page")).Fill().
		Padding(topBar(c)+theme.Space2, pagePad, theme.Space4, pagePad).
		Gap(theme.Space3).Children(func() {
		a.vaultHeaderBar(c, false)
		a.vaultBodySplit(c, false)
	})
}

// conversationVaultView renders the right-side Conversation Dock Vault tab (Host #2).
func (a *App) conversationVaultView(c *ui.Context) {
	a.ensureVaultLoaded()
	a.pal = theme.PaletteFor(c.Theme())
	ui.Column(c.Key("dock-vault-page")).Fill().Padding(theme.Space2).Gap(theme.Space2).Children(func() {
		a.vaultHeaderBar(c, true)
		a.vaultBodySplit(c, true)
	})
}

func (a *App) vaultHeaderBar(c *ui.Context, compact bool) {
	st := a.vaultUI.status
	allowWrites := st.Config != nil && st.Config.AllowAgentWrites
	ui.Row(c.Key("vault-hdr")).FillWidth().AlignItems(ui.Center).Gap(theme.Space2).Wrap().Children(func() {
		if !compact {
			ui.Text(c, "文档库").FontSize(theme.FontTitle).FontWeight(theme.WeightLabel).TextColor(a.pal.Text)
		}
		if st.Configured && st.Config != nil {
			badgeText := "只读（默认）"
			badgeVar := components.BadgeNeutral
			if allowWrites {
				badgeText = "允许写入（需审批）"
				badgeVar = components.BadgeWarning
			}
			components.Badge(c, components.BadgeOptions{Text: badgeText, Variant: badgeVar, Pill: true})
			a.namedGhostButton(c, "vault-toggle-writes", map[bool]string{true: "切回只读", false: "开启写入"}[allowWrites], false, a.toggleVaultAllowWrites)
		}
		ui.Box(c).Grow(1)
		a.namedGhostButton(c, "vault-pick-dir", "选择目录", false, a.pickVaultDirectory)
		a.namedGhostButton(c, "vault-refresh", "刷新", false, a.refreshVaultAll)
	})
	if a.vaultUI.err != "" {
		a.settingsError(c, "文档库提示", a.vaultUI.err)
	}
}

func (a *App) pickVaultDirectory() {
	picker := a.workspacePicker
	if picker == nil {
		// mygo adapter boundary: native OS folder chooser for selecting a local Obsidian vault.
		picker = mygo.Dialog.Open
	}
	paths, err := picker(mygo.OpenDialogOptions{
		Parent:      a.win,
		Title:       "选择 Obsidian 文档库目录",
		Directory:   true,
		ButtonLabel: "选择",
	})
	if err != nil || len(paths) == 0 || strings.TrimSpace(paths[0]) == "" {
		return
	}
	a.selectVaultCandidate(paths[0])
}

func (a *App) buildVaultTreeNodes(entries []vault.DirectoryEntry, depth int) []bizcomponents.VaultTreeNode {
	nodes := make([]bizcomponents.VaultTreeNode, 0, len(entries))
	for _, e := range entries {
		isDir := e.Kind == "folder"
		nodes = append(nodes, bizcomponents.VaultTreeNode{
			Path:  e.RelativePath,
			Name:  e.Name,
			IsDir: isDir,
			Depth: depth,
		})
		if isDir && a.vaultUI.expandedDirs[e.RelativePath] {
			if children, ok := a.vaultUI.childCache[e.RelativePath]; ok {
				nodes = append(nodes, a.buildVaultTreeNodes(children, depth+1)...)
			}
		}
	}
	return nodes
}

func (a *App) setVaultDirExpanded(rel string, expanded bool) {
	if a.vaultUI.expandedDirs == nil {
		a.vaultUI.expandedDirs = map[string]bool{}
	}
	if a.vaultUI.childCache == nil {
		a.vaultUI.childCache = map[string][]vault.DirectoryEntry{}
	}
	a.vaultUI.expandedDirs[rel] = expanded
	if !expanded {
		return
	}
	svc, _ := a.vaultHost()
	if svc == nil {
		return
	}
	a.launchWorkspaceIO(func() func() {
		page, err := svc.ListDirectory(rel, "", vault.DefaultDirectoryPageLimit)
		return func() {
			if err != nil {
				a.vaultUI.err = formatVaultUserError(err)
			} else {
				a.vaultUI.childCache[rel] = page.Entries
			}
			a.invalidate()
		}
	})
}

func (a *App) vaultBodySplit(c *ui.Context, compact bool) {
	st := a.vaultUI.status
	opts := make([]bizcomponents.VaultTreeOption, 0, len(a.vaultUI.candidates)+1)
	seenPath := map[string]bool{}
	activeName, activePath := "", ""
	if st.Configured && st.Config != nil {
		activeName = st.Config.DisplayName
		activePath = st.Config.RootPath
		opts = append(opts, bizcomponents.VaultTreeOption{
			ID:       st.Config.RootPath,
			Name:     st.Config.DisplayName,
			RootPath: st.Config.RootPath,
			Active:   true,
		})
		seenPath[st.Config.RootPath] = true
	}
	for _, cand := range a.vaultUI.candidates {
		if seenPath[cand.RootPath] {
			continue
		}
		seenPath[cand.RootPath] = true
		opts = append(opts, bizcomponents.VaultTreeOption{
			ID:       cand.RootPath,
			Name:     cand.DisplayName,
			RootPath: cand.RootPath,
			Managed:  cand.Source == "managed",
			Active:   false,
		})
	}

	treeWidth := float32(240)
	if compact {
		treeWidth = 175
	}
	mode := bizcomponents.DocEditorModeRead
	if a.vaultUI.editMode {
		mode = bizcomponents.DocEditorModeEdit
	}
	saveSt := a.vaultUI.saveState
	if saveSt == "" {
		saveSt = bizcomponents.DocEditorSaveSaved
	}
	if a.vaultUI.dirty && saveSt != bizcomponents.DocEditorSaveSaving {
		saveSt = bizcomponents.DocEditorSaveDirty
	}

	ui.Row(c.Key("vault-split")).Fill().Gap(theme.Space3).AlignItems(ui.Stretch).Children(func() {
		ui.Box(c.Key("vault-tree-pane")).Width(treeWidth).Shrink(0).FillHeight().Children(func() {
			bizcomponents.VaultTree(c, bizcomponents.VaultTreeProps{
				Model: bizcomponents.VaultTreeModel{
					Key:              "vault-tree",
					ActiveVaultName:  activeName,
					ActiveVaultPath:  activePath,
					Vaults:           opts,
					Nodes:            a.buildVaultTreeNodes(a.vaultUI.entries, 0),
					ExpandedDirs:     a.vaultUI.expandedDirs,
					SelectedPath:     a.vaultUI.activePath,
					AllowAgentWrites: st.Config != nil && st.Config.AllowAgentWrites,
					ErrorMessage:     a.vaultUI.err,
					SwitcherOpen:     a.vaultUI.switcherOpen,
				},
				Sound: a.clickAudioService(),
				OnSelectNode: func(rel string, isDir bool) {
					if isDir {
						a.setVaultDirExpanded(rel, !a.vaultUI.expandedDirs[rel])
						return
					}
					a.openVaultDocument(rel, "")
				},
				OnToggleDir: func(rel string, expanded bool) {
					a.setVaultDirExpanded(rel, expanded)
				},
				OnCreateNote: func(parentDir string) {
					a.createUntitledVaultNote()
				},
				OnToggleSwitcher: func(open bool) {
					a.vaultUI.switcherOpen = open
				},
				OnSwitchVault: func(rootPath string) {
					a.vaultUI.switcherOpen = false
					a.selectVaultCandidate(rootPath)
				},
				OnOpenLocalFolder: func() {
					a.pickVaultDirectory()
				},
				OnToggleAllowWrite: func(allow bool) {
					if st.Config != nil && st.Config.AllowAgentWrites != allow {
						a.toggleVaultAllowWrites()
					}
				},
			})
		})

		ui.Box(c.Key("vault-editor-pane")).Grow(1).Basis(0).MinWidth(0).FillHeight().Children(func() {
			if a.vaultUI.activePath == "" {
				ui.Column(c).Fill().Center().Gap(theme.Space2).Children(func() {
					msg := "从左侧目录选择一份 Markdown 文档，或新建笔记。"
					if !st.Configured {
						msg = "尚未绑定活跃文档库，请点击「选择目录」或从发现列表中选择 Obsidian Vault。"
					}
					ui.Text(c, msg).FontSize(theme.FontBody).TextColor(a.pal.Muted).Wrap()
					if st.Configured && st.Available {
						a.namedGhostButton(c, "vault-empty-new", "新建笔记", false, a.createUntitledVaultNote)
					}
				})
				return
			}
			title := vaultDocTitle(a.vaultUI.activePath)
			if a.vaultUI.activeHeading != "" {
				title += " § " + a.vaultUI.activeHeading
			}
			bizcomponents.DocEditor(c, bizcomponents.DocEditorProps{
				Model: bizcomponents.DocEditorModel{
					Key:          "vault-doc-" + filepath.Base(a.vaultUI.activePath),
					Title:        title,
					RelativePath: a.vaultUI.activePath,
					Content:      a.vaultUI.content,
					Mode:         mode,
					SaveState:    saveSt,
					ErrorMessage: a.vaultUI.err,
				},
				Sound: a.clickAudioService(),
				OnModeChange: func(next bizcomponents.DocEditorMode) {
					a.vaultUI.editMode = next == bizcomponents.DocEditorModeEdit
				},
				OnContentChange: func(next string) {
					a.vaultUI.content = next
					a.vaultUI.dirty = true
				},
				OnSaveNow: func() {
					a.saveActiveVaultDocument()
				},
				OnWikiLink: func(target, heading string) {
					a.openVaultWikiLink(target, heading)
				},
			})
		})
	})
}
