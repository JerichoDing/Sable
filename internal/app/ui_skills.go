package app

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"

	"sable/internal/business"
	bizcomponents "sable/internal/business/components"
	"sable/internal/icons"
	"sable/internal/protocol"
	"sable/internal/theme"
)

// State matrix: closed list / new / import / loading / edit / failed. Native
// controls own hover, press and focus; mutations disable all competing actions.
// A read may be cancelled; late responses are discarded by epoch and project.
type skillController struct {
	agentSkills    []protocol.SkillInfo
	skillDraft     skillImportDraft
	skillUI        skillUIState
	skillTree      skillTreeState
	skillLoadEpoch uint64
	skillListErr   string
	skillWrite     business.DraftForm[skillSubmission]
}

// skillTreeState lives outside skillUIState so skillUIState stays comparable.
type skillTreeState struct {
	open         bool
	readOnly     bool
	scope        string
	files        []bizcomponents.SkillTreeEditorFileEntry
	selectedPath string
	content      string
	isText       bool
	revision     string
	dirty        bool
	addingEntry  bool
	newEntryPath string
	err          string
}

type skillUIState struct {
	stale                                               bool // a project-bound form must be reopened even after A → B → A
	mode, kind                                          string
	mcp                                                 capabilityMCPDraft
	id, name, description, content, revision, root, err string
	scope                                               int
	loading, confirmDelete                              bool
	epoch                                               uint64
}

func skillActionKey(sk protocol.SkillInfo) string { return sk.Source + "-" + skillIDForUI(sk) }

func (a *App) skillsSettings(c *ui.Context) {
	headerActions := func() {
		if a.skillUI.mode != "" {
			return
		}
		ui.Row(c).Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
			if a.settingsSoftAction(c, "skill-add", "添加能力", settingsPrimary, a.skillDraft.busy || a.mcpBusy).Clicked() {
				a.beginCapability()
			}
			if a.settingsSoftAction(c, "skill-import", "导入技能", settingsNeutral, a.skillDraft.busy || a.mcpBusy).Clicked() {
				a.beginSkill("import")
			}
			if a.iconButton(c.Key("settings-skills-refresh"), icons.Refresh, theme.IconSmall, a.pal.Muted, "刷新能力列表").Tooltip("刷新能力列表").Disabled(a.skillDraft.busy || a.mcpBusy).Clicked() {
				a.loadSkills()
				a.loadMCP()
			}
		})
	}
	a.settingsSectionWithAction(c, "共享能力", headerActions, func() {
		if a.skillUI.mode != "" {
			a.skillForm(c)
		}
		if a.skillDraft.err != "" {
			a.settingsNote(c, a.skillDraft.err, a.pal.Danger).Label("技能错误")
		} else if a.skillListErr != "" {
			a.settingsNote(c, a.skillListErr, a.pal.Danger).Label("技能错误")
		}
		a.settingsNote(c, "全局或项目级 Skill 与 MCP 能力；变更会在新会话中加载。", a.pal.Muted)
		a.capabilityList(c)
	})
}

func (a *App) skillFormField(c *ui.Context, label, title, placeholder string, value *string, disabled bool) {
	a.settingsGroupedRow(c, func() {
		ui.Column(c).FillWidth().Gap(theme.Space2).Children(func() {
			a.capabilityLabel(c, title)
			a.settingsInput(c, value, label, placeholder, disabled).
				Height(theme.ControlHeightPill).PaddingX(theme.Space2 + theme.SpaceHalf)
		})
	})
}
func (a *App) skillForm(c *ui.Context) {
	s := &a.skillUI
	busy := a.skillDraft.busy || a.mcpBusy || s.loading
	a.settingsCardRows(c, func() {
		if s.mode == "import" {
			a.skillFormField(c, "skill-source", "来源", "本地 Skill 目录或 SKILL.md URL", &a.skillDraft.source, busy)
		} else {
			a.skillFormField(c, "skill-name", "名字", "my-tool", &s.name, busy || s.id != "")
			a.capabilitySelectRow(c, "类型", func() {
				if a.settingsSelect(c.Key("capability-kind"), "能力类型", &s.kind, []string{"MCP 服务", "技能"}, theme.CapabilitySelectWidth, theme.SettingsSegmentHeight, busy || s.id != "") {
					s.err = ""
					a.mcpErr = ""
				}
			})
			a.skillFormField(c, "skill-description", "说明", "", &s.description, busy || a.skillTree.readOnly)
			if s.kind == "MCP 服务" {
				a.capabilityMCPFields(c, busy)
			} else {
				a.capabilityTextArea(c, "skill-content", "技能说明", "", &s.content, busy || a.skillTree.readOnly)
				if s.mode == "edit" && s.id != "" {
					a.settingsGroupedRow(c, func() {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(theme.Space2).Children(func() {
							ui.Text(c, "多文件目录编辑").FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(a.pal.Text).Grow(1)
							label := "展开文件树"
							if a.skillTree.open {
								label = "收起文件树"
							}
							if a.settingsSoftAction(c, "skill-tree-toggle", label, settingsNeutral, busy).Clicked() {
								a.skillTree.open = !a.skillTree.open
								if a.skillTree.open && len(a.skillTree.files) == 0 {
									a.loadSkillTreeFiles()
								}
								a.invalidate()
							}
						})
					})
					if a.skillTree.open {
						a.settingsGroupedRow(c, func() {
							a.renderSkillTreeEditor(c, busy)
						})
					}
				}
			}
		}
		if s.mode == "import" || s.kind == "技能" {
			a.capabilitySelectRow(c, "保存范围", func() {
				if s.mode != "import" && a.skillTree.scope == "default" {
					a.settingsNote(c, "内置（只读）", a.pal.Muted)
					return
				}
				scope := &s.scope
				if s.mode == "import" {
					scope = &a.skillDraft.scope
				}
				selected := "全局"
				if *scope == 1 {
					selected = "当前项目"
				}
				if a.settingsSelect(c.Key("skill-scope"), "skill-scope", &selected, []string{"全局", "当前项目"}, theme.CapabilitySelectWidth, theme.SettingsSegmentHeight, busy || s.id != "") {
					*scope = 0
					if selected == "当前项目" {
						*scope = 1
					}
				}
			})
		}
		if s.loading {
			a.settingsGroupedRow(c, func() { a.settingsNote(c, "正在读取技能…", a.pal.Muted) })
		}
		if s.err != "" {
			a.settingsGroupedRow(c, func() { a.settingsNote(c, s.err, a.pal.Danger).Label("技能编辑错误") })
		}
		a.settingsGroupedRow(c, func() {
			ui.Row(c).FillWidth().Gap(theme.Space2).Children(func() {
				if s.mode == "edit" && s.id != "" && s.kind == "技能" && !a.skillTree.readOnly && a.skillTree.scope != "default" {
					if !s.confirmDelete {
						if a.settingsSoftAction(c, "skill-delete", "删除", settingsDanger, busy).Clicked() {
							s.confirmDelete = true
						}
					} else {
						if a.settingsSoftAction(c, "skill-delete-confirm", "确认删除", settingsDanger, busy).Clicked() {
							a.deleteSkill()
						}
						if a.settingsSoftAction(c, "skill-delete-cancel", "保留", settingsNeutral, busy).Clicked() {
							s.confirmDelete = false
						}
					}
				}
				ui.Box(c).Grow(1)
				cancelLabel := "取消"
				if s.kind == "技能" && a.skillTree.readOnly {
					cancelLabel = "关闭"
				}
				if a.settingsSoftAction(c, "skill-cancel", cancelLabel, settingsNeutral, a.skillDraft.busy || a.mcpBusy).Clicked() {
					a.closeSkill()
				}
				if s.kind == "技能" && a.skillTree.readOnly {
					return
				}
				title, key := "添加能力", "skill-save"
				if s.id != "" {
					title = "保存更改"
				}
				if s.mode == "import" {
					title, key = "安装 Skill", "skill-install"
				}
				if a.skillDraft.busy || a.mcpBusy {
					title = "保存中…"
				}
				if a.settingsSoftAction(c, key, title, settingsPrimary, busy || (s.kind == "技能" && s.mode == "edit" && s.revision == "")).Clicked() {
					if s.mode == "import" {
						a.installSkill()
					} else if s.kind == "MCP 服务" {
						a.saveCapabilityMCP()
					} else {
						a.saveSkill()
					}
				}
			})
		})
	})
}
func (a *App) beginSkill(mode string) {
	epoch := a.skillUI.epoch + 1
	a.skillUI = skillUIState{mode: mode, kind: "技能", root: a.projectRoot, epoch: epoch, mcp: capabilityMCPDraft{transport: "本地命令", env: "{}", headers: "{}"}}
	if a.skillWrite.Busy() {
		a.skillDraft.busy = false
	}
	a.skillWrite.Open(a.skillSubmission())
	a.skillDraft.err = ""
	a.invalidate()
}
func (a *App) closeSkill() {
	if a.skillDraft.busy || a.mcpBusy {
		return
	}
	a.skillUI = skillUIState{epoch: a.skillUI.epoch + 1}
	a.skillTree = skillTreeState{}
	a.skillWrite.Open(skillSubmission{})
	a.skillDraft.err = ""
	a.invalidate()
}
func (a *App) openSkill(sk protocol.SkillInfo) {
	a.beginSkill("edit")
	s := &a.skillUI
	s.id, s.name, s.description = skillIDForUI(sk), sk.Name, sk.Description
	if sk.Source == "project" {
		s.scope = 1
	}
	a.skillTree = skillTreeState{
		scope:    sk.Source,
		readOnly: sk.IsCore || sk.Source == "default",
	}
	client := a.piSkillsClient()
	if client == nil {
		s.err = "sidecar 未连接"
		return
	}
	s.loading = true
	epoch, root := s.epoch, s.root
	pending := a.skillSubmission()
	req := protocol.SkillDocumentRequest{ProjectRoot: root, ID: s.id, Scope: sk.Source}
	a.runCapabilityWork(func() {
		doc, err := client.ReadSkill(context.Background(), req)
		a.onMain(func() {
			if a.skillUI.epoch != epoch || a.projectRoot != root {
				return
			}
			if a.skillSubmission() != pending {
				a.skillUI.loading = false
				return
			}
			a.finishSkillRead(epoch, root, doc, err)
		})
	})
}

// A worker snapshots both the form generation and its literal fields. The
// latter matters even within a still-open form (e.g. edited during a save).
type skillSubmission struct {
	epoch              uint64
	mode, kind, source string
	importScope        int
	save               protocol.SaveSkillRequest
}

func (a *App) skillSubmission() skillSubmission {
	s := &a.skillUI
	scope := "global"
	if s.scope == 1 {
		scope = "project"
	}
	return skillSubmission{epoch: s.epoch, mode: s.mode, kind: s.kind, source: a.skillDraft.source, importScope: a.skillDraft.scope,
		save: protocol.SaveSkillRequest{ProjectRoot: s.root, ID: s.id, Scope: scope, Name: s.name, Description: s.description, Content: s.content, Revision: s.revision}}
}
func (a *App) startSkillWrite() func(error) bool {
	if a.skillDraft.busy || a.mcpBusy {
		return nil
	}
	f := &a.skillWrite
	submitted := a.skillSubmission()
	f.Value = submitted
	ticket, err := f.Start(a.projectRoot, nil)
	if err != nil {
		return nil
	}
	a.skillDraft.busy, a.skillDraft.err = true, ""
	a.skillLoadEpoch++
	a.invalidate()
	return func(err error) bool {
		if !f.Finish(ticket, err) {
			return false
		}
		a.skillDraft.busy = false
		f.Value = a.skillSubmission()
		if err != nil {
			return f.Value == submitted
		}
		if f.Dirty() {
			a.loadSkills() // the write happened; refresh the list, not the newer draft
			return false
		}
		return true
	}
}
func (a *App) saveSkill() {
	s := &a.skillUI
	if a.skillDraft.busy || a.mcpBusy || s.loading {
		return
	}
	if s.kind == "技能" && (a.skillTree.readOnly || a.skillTree.scope == "default") {
		s.err = "内置或核心受保护技能只读，无法修改"
		return
	}
	if s.stale || s.root != a.projectRoot {
		s.err = "项目已切换，请重新打开技能表单"
		return
	}
	req := a.skillSubmission().save
	if err := business.ValidateSkillForm(req); err != nil {
		s.err = err.Error()
		return
	}
	client := a.piSkillsClient()
	if client == nil {
		s.err = "sidecar 未连接"
		return
	}
	finish := a.startSkillWrite()
	if finish == nil {
		return
	}
	epoch := s.epoch
	s.err = ""
	a.runCapabilityWork(func() {
		doc, err := client.SaveSkill(context.Background(), req)
		a.onMain(func() {
			if finish(err) {
				a.finishSkillSave(epoch, req.ProjectRoot, doc, err)
			}
		})
	})
}

type skillDeleteClient interface {
	DeleteSkill(context.Context, protocol.DeleteSkillRequest) error
}

func (a *App) deleteSkill() {
	s := &a.skillUI
	if a.skillDraft.busy || a.mcpBusy || s.loading || s.mode != "edit" || s.id == "" || a.skillTree.readOnly || a.skillTree.scope == "default" {
		return
	}
	if s.stale || s.root != a.projectRoot {
		s.err = "项目已切换，请重新打开技能表单"
		return
	}
	client, ok := any(a.piClient()).(skillDeleteClient)
	if !ok || client == nil {
		s.err = "sidecar 未连接"
		return
	}
	finish := a.startSkillWrite()
	if finish == nil {
		return
	}
	epoch := s.epoch
	scope := "global"
	if s.scope == 1 {
		scope = "project"
	}
	req := protocol.DeleteSkillRequest{ProjectRoot: s.root, ID: s.id, Scope: scope}
	s.err = ""
	a.runCapabilityWork(func() {
		err := client.DeleteSkill(context.Background(), req)
		a.onMain(func() {
			if finish(err) {
				a.finishSkillDelete(epoch, req.ProjectRoot, req.Scope, req.ID, err)
			}
		})
	})
}

func (a *App) finishSkillDelete(epoch uint64, root, scope, id string, err error) {
	if a.skillUI.epoch != epoch || a.projectRoot != root {
		return
	}
	a.skillDraft.busy = false
	if err != nil {
		a.skillUI.err = err.Error()
	} else {
		a.skillLoadEpoch++
		targetKey := scope + "-" + id
		kept := a.agentSkills[:0]
		for _, sk := range a.agentSkills {
			if skillActionKey(sk) != targetKey {
				kept = append(kept, sk)
			}
		}
		a.agentSkills = kept
		a.closeSkill()
		a.loadSkills()
	}
	a.invalidate()
}

func (a *App) finishSkillRead(epoch uint64, root string, doc protocol.SkillDocument, err error) {
	if a.skillUI.epoch != epoch || a.projectRoot != root {
		return
	}
	a.skillUI.loading = false
	if err != nil {
		a.skillUI.err = err.Error()
	} else {
		a.skillUI.name, a.skillUI.description, a.skillUI.content, a.skillUI.revision = doc.Skill.Name, doc.Skill.Description, doc.Content, doc.Revision
	}
	a.invalidate()
}
func (a *App) finishSkillSave(epoch uint64, root string, doc protocol.SkillDocument, err error) {
	if a.skillUI.epoch != epoch || a.projectRoot != root {
		return
	}
	a.skillDraft.busy = false
	if err != nil {
		a.skillUI.err = err.Error()
	} else {
		// Invalidate an older list request before applying the new projection.
		a.skillLoadEpoch++
		found := false
		for i, sk := range a.agentSkills {
			if skillActionKey(sk) == skillActionKey(doc.Skill) {
				a.agentSkills[i] = doc.Skill
				found = true
				break
			}
		}
		if !found {
			a.agentSkills = append(a.agentSkills, doc.Skill)
		}
		a.closeSkill()
	}
	a.invalidate()
}

func (a *App) invalidateSkillRequests() {
	a.skillLoadEpoch++
	a.skillUI.epoch++
	a.skillUI.loading, a.skillDraft.busy = false, false
	a.skillWrite.Open(a.skillSubmission())
}

// A project switch must not leave identically named project skills actionable.
func (a *App) invalidateProjectSkills() {
	a.invalidateSkillRequests()
	a.skillListErr = ""
	if a.skillUI.kind != "MCP 服务" && a.skillUI.mode != "" {
		a.skillUI.stale = true
		a.skillUI.err = "项目已切换，请重新打开技能表单"
	}
	kept := a.agentSkills[:0]
	for _, sk := range a.agentSkills {
		if sk.Source != "project" {
			kept = append(kept, sk)
		}
	}
	a.agentSkills = kept
}

type skillTreeClient interface {
	ListSkillFiles(context.Context, protocol.ListSkillFilesRequest) (protocol.ListSkillFilesResponse, error)
	ReadSkillFile(context.Context, protocol.ReadSkillFileRequest) (protocol.ReadSkillFileResponse, error)
	WriteSkillFile(context.Context, protocol.WriteSkillFileRequest) (protocol.WriteSkillFileResponse, error)
	CreateSkillEntry(context.Context, protocol.CreateSkillEntryRequest) error
	DeleteSkillEntry(context.Context, protocol.DeleteSkillEntryRequest) error
}

func (a *App) skillTreeScope() string {
	if a.skillTree.scope != "" {
		return a.skillTree.scope
	}
	if a.skillUI.scope == 1 {
		return "project"
	}
	return "global"
}

func (a *App) renderSkillTreeEditor(c *ui.Context, busy bool) {
	scopeLabel := "全局"
	switch a.skillTreeScope() {
	case "project":
		scopeLabel = "项目"
	case "default":
		scopeLabel = "内置（只读）"
	}
	bizcomponents.SkillTreeEditor(c.Key("skill-tree-editor"), bizcomponents.SkillTreeEditorProps{
		Model: bizcomponents.SkillTreeEditorModel{
			Key:          "skill-tree-" + a.skillUI.id,
			SkillName:    a.skillUI.name,
			ScopeLabel:   scopeLabel,
			Files:        a.skillTree.files,
			SelectedPath: a.skillTree.selectedPath,
			Content:      a.skillTree.content,
			IsText:       a.skillTree.isText,
			Revision:     a.skillTree.revision,
			Dirty:        a.skillTree.dirty,
			ReadOnly:     a.skillTree.readOnly,
			ErrorMessage: a.skillTree.err,
			NewEntryPath: a.skillTree.newEntryPath,
			AddingEntry:  a.skillTree.addingEntry,
			Disabled:     busy,
		},
		Sound: a.clickAudioService(),
		OnSelectFile: func(relPath string) {
			a.selectSkillTreeFile(relPath)
		},
		OnContentChange: func(content string) {
			a.skillTree.content = content
			a.skillTree.dirty = true
			a.invalidate()
		},
		OnSaveFile: func(relPath, content, rev string) {
			a.saveSkillTreeFile(relPath, content, rev)
		},
		OnStartAddFile: func() {
			if a.skillTree.readOnly {
				return
			}
			a.skillTree.addingEntry = true
			a.skillTree.newEntryPath = ""
			a.invalidate()
		},
		OnNewEntryPath: func(path string) {
			a.skillTree.newEntryPath = path
			a.invalidate()
		},
		OnCommitAddFile: func(relPath string) {
			a.addSkillTreeFile(relPath)
		},
		OnCancelAddFile: func() {
			a.skillTree.addingEntry = false
			a.skillTree.newEntryPath = ""
			a.invalidate()
		},
		OnDeleteFile: func(relPath string) {
			a.deleteSkillTreeFile(relPath)
		},
	})
}

func (a *App) loadSkillTreeFiles() {
	cl, ok := any(a.piClient()).(skillTreeClient)
	if !ok || cl == nil {
		a.skillTree.err = "sidecar 未连接或不支持多文件技能树"
		return
	}
	epoch, root, id, scope := a.skillUI.epoch, a.skillUI.root, a.skillUI.id, a.skillTreeScope()
	a.runCapabilityWork(func() {
		res, err := cl.ListSkillFiles(context.Background(), protocol.ListSkillFilesRequest{
			ProjectRoot: root,
			ID:          id,
			Scope:       scope,
		})
		a.onMain(func() {
			if a.skillUI.epoch != epoch {
				return
			}
			if err != nil {
				a.skillTree.err = err.Error()
				a.invalidate()
				return
			}
			entries := make([]bizcomponents.SkillTreeEditorFileEntry, 0, len(res.Files))
			for _, f := range res.Files {
				entries = append(entries, bizcomponents.SkillTreeEditorFileEntry{
					RelativePath: f.RelativePath,
					Name:         f.Name,
					IsDir:        f.IsDir,
					Size:         f.Size,
				})
			}
			a.skillTree.files = bizcomponents.SkillTreeEditorSortFiles(entries)
			a.skillTree.err = ""
			if a.skillTree.selectedPath == "" && len(a.skillTree.files) > 0 {
				for _, f := range a.skillTree.files {
					if !f.IsDir {
						a.selectSkillTreeFile(f.RelativePath)
						break
					}
				}
			}
			a.invalidate()
		})
	})
}

func (a *App) selectSkillTreeFile(relPath string) {
	cl, ok := any(a.piClient()).(skillTreeClient)
	if !ok || cl == nil {
		return
	}
	epoch, root, id, scope := a.skillUI.epoch, a.skillUI.root, a.skillUI.id, a.skillTreeScope()
	a.skillTree.selectedPath = relPath
	a.skillTree.err = ""
	a.runCapabilityWork(func() {
		res, err := cl.ReadSkillFile(context.Background(), protocol.ReadSkillFileRequest{
			ProjectRoot:  root,
			ID:           id,
			Scope:        scope,
			RelativePath: relPath,
		})
		a.onMain(func() {
			if a.skillUI.epoch != epoch {
				return
			}
			if err != nil {
				a.skillTree.err = err.Error()
			} else {
				a.skillTree.selectedPath = res.RelativePath
				a.skillTree.content = res.Content
				a.skillTree.isText = res.IsText
				a.skillTree.revision = res.Revision
				a.skillTree.dirty = false
				a.skillTree.err = ""
			}
			a.invalidate()
		})
	})
}

func (a *App) saveSkillTreeFile(relPath, content, rev string) {
	if a.skillTree.readOnly {
		a.skillTree.err = "内置核心技能只读，无法修改"
		a.invalidate()
		return
	}
	cl, ok := any(a.piClient()).(skillTreeClient)
	if !ok || cl == nil {
		return
	}
	epoch, root, id, scope := a.skillUI.epoch, a.skillUI.root, a.skillUI.id, a.skillTreeScope()
	a.runCapabilityWork(func() {
		res, err := cl.WriteSkillFile(context.Background(), protocol.WriteSkillFileRequest{
			ProjectRoot:  root,
			ID:           id,
			Scope:        scope,
			RelativePath: relPath,
			Content:      content,
			Revision:     rev,
		})
		a.onMain(func() {
			if a.skillUI.epoch != epoch {
				return
			}
			if err != nil {
				a.skillTree.err = err.Error()
			} else {
				a.skillTree.revision = res.Revision
				a.skillTree.dirty = false
				a.skillTree.err = ""
			}
			a.invalidate()
		})
	})
}

func (a *App) addSkillTreeFile(relPath string) {
	relPath = strings.TrimSpace(relPath)
	if a.skillTree.readOnly || relPath == "" {
		return
	}
	cl, ok := any(a.piClient()).(skillTreeClient)
	if !ok || cl == nil {
		return
	}
	epoch, root, id, scope := a.skillUI.epoch, a.skillUI.root, a.skillUI.id, a.skillTreeScope()
	a.runCapabilityWork(func() {
		err := cl.CreateSkillEntry(context.Background(), protocol.CreateSkillEntryRequest{
			ProjectRoot:  root,
			ID:           id,
			Scope:        scope,
			RelativePath: relPath,
		})
		a.onMain(func() {
			if a.skillUI.epoch != epoch {
				return
			}
			if err != nil {
				a.skillTree.err = err.Error()
			} else {
				a.skillTree.addingEntry = false
				a.skillTree.newEntryPath = ""
				a.skillTree.err = ""
				a.loadSkillTreeFiles()
			}
			a.invalidate()
		})
	})
}

func (a *App) deleteSkillTreeFile(relPath string) {
	if a.skillTree.readOnly {
		a.skillTree.err = "内置核心技能只读，无法删除文件"
		a.invalidate()
		return
	}
	if strings.EqualFold(strings.TrimSpace(relPath), "SKILL.md") {
		a.skillTree.err = "SKILL.md 不可在文件级删除"
		a.invalidate()
		return
	}
	cl, ok := any(a.piClient()).(skillTreeClient)
	if !ok || cl == nil {
		return
	}
	epoch, root, id, scope := a.skillUI.epoch, a.skillUI.root, a.skillUI.id, a.skillTreeScope()
	a.runCapabilityWork(func() {
		err := cl.DeleteSkillEntry(context.Background(), protocol.DeleteSkillEntryRequest{
			ProjectRoot:  root,
			ID:           id,
			Scope:        scope,
			RelativePath: relPath,
		})
		a.onMain(func() {
			if a.skillUI.epoch != epoch {
				return
			}
			if err != nil {
				a.skillTree.err = err.Error()
			} else {
				if a.skillTree.selectedPath == relPath {
					a.skillTree.selectedPath = ""
					a.skillTree.content = ""
				}
				a.skillTree.err = ""
				a.loadSkillTreeFiles()
			}
			a.invalidate()
		})
	})
}
