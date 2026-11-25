package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"sable/internal/protocol"
	"sable/internal/services/settings"
	"sable/internal/vault"
)

func (a *App) vaultHost() (*vault.Service, *vault.NativeHost) {
	a.vaultMu.Lock()
	defer a.vaultMu.Unlock()
	if a.vaultSvc != nil {
		return a.vaultSvc, a.vaultNativeHost
	}
	dataDir := a.vaultDataDir
	if dataDir == "" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			dataDir = settings.DataRoot(home)
		}
	}
	svc, err := vault.NewService(vault.ServiceOptions{
		DataDir: dataDir,
	})
	if err != nil {
		a.vaultUI.err = "初始化文档库失败：" + err.Error()
		return nil, nil
	}
	// If user previously configured a legacy VaultRoot in settings and vault.json
	// has not been configured yet, bind it on first open (allowWrites stays false).
	if st := svc.Status(); !st.Configured && strings.TrimSpace(a.vaultPathOverride) != "" {
		_, _, _ = svc.SelectCandidate(a.vaultPathOverride)
	}
	host := vault.NewNativeHost(svc)
	a.vaultSvc = svc
	a.vaultNativeHost = host

	// Watch filesystem updates and presentation requests from vault_open tool.
	watchCh, unsubWatch := svc.SubscribeWatch()
	presCh, unsubPres := svc.Presentation().Subscribe()
	a.vaultUnsub = func() {
		unsubWatch()
		unsubPres()
	}
	go func() {
		for range watchCh {
			a.onMain(func() {
				a.refreshVaultTree()
				if a.vaultUI.activePath != "" && !a.vaultUI.dirty {
					a.openVaultDocument(a.vaultUI.activePath, a.vaultUI.activeHeading)
				}
			})
		}
	}()
	go func() {
		for ev := range presCh {
			ev := ev
			a.onMain(func() {
				a.handleVaultPresentation(ev)
			})
		}
	}()
	return svc, host
}

func (a *App) closeVaultServices() {
	if a.vaultUnsub != nil {
		a.vaultUnsub()
		a.vaultUnsub = nil
	}
	if a.vaultSvc != nil {
		_ = a.vaultSvc.Close()
	}
}

func (a *App) handleVaultPresentation(ev vault.PresentationEvent) {
	svc, _ := a.vaultHost()
	if svc == nil {
		return
	}
	path := strings.TrimSpace(ev.Request.RelativePath)
	heading := strings.TrimSpace(ev.Request.Heading)
	if a.nav == "chat" && a.chat != nil {
		a.openConversationDock(a.chat, "vault")
	} else {
		a.navigate("vault")
	}
	if path != "" {
		a.openVaultDocument(path, heading)
	}
	svc.Presentation().Complete(ev.Request.RequestID, vault.PresentationAck{
		RequestID:    ev.Request.RequestID,
		Status:       vault.PresentationOpened,
		Kind:         ev.Request.Kind,
		RelativePath: path,
		Heading:      heading,
	})
	a.invalidate()
}

// vaultAccessForSessions returns the active Obsidian Vault policy injected into new sessions.
func (a *App) vaultAccessForSessions() *protocol.VaultAccess {
	svc, _ := a.vaultHost()
	if svc == nil {
		return nil
	}
	st := svc.Status()
	if !st.Configured || st.Config == nil || !st.Available {
		return nil
	}
	return &protocol.VaultAccess{
		Enabled:      true,
		ActiveRoot:   st.Config.RootPath,
		DisplayName:  st.Config.DisplayName,
		AllowedRoots: []string{st.Config.RootPath},
		AllowWrites:  st.Config.AllowAgentWrites,
		InboxPath:    st.Config.InboxPath,
	}
}

// vaultContextFor builds the lightweight VaultUserContext snapshot sent with
// chat prompts so the Agent knows which active vault/document the user is viewing.
func (a *App) vaultContextFor() *protocol.VaultUserContext {
	svc, _ := a.vaultHost()
	if svc == nil {
		return nil
	}
	st := svc.Status()
	if !st.Configured || st.Config == nil || !st.Available {
		return nil
	}
	kind := "file"
	if a.vaultUI.activePath == "" {
		kind = "folder"
	}
	return &protocol.VaultUserContext{
		VaultName:    st.Config.DisplayName,
		RootPath:     st.Config.RootPath,
		Kind:         kind,
		RelativePath: a.vaultUI.activePath,
		Source:       "user",
	}
}

func formatVaultUserError(err error) string {
	if err == nil {
		return ""
	}
	switch {
	case errors.Is(err, vault.ErrVaultNotConfigured):
		return "尚未选择文档库：请从上方下拉框选择一个 Obsidian 文档库。"
	case errors.Is(err, vault.ErrVaultUnavailable):
		return "当前活跃文档库不可访问（目录不存在或无权限），请重新选择或检查目录权限。"
	case errors.Is(err, vault.ErrSymlinkRejected):
		return "已拦截符号链接访问：为保障安全，禁止越出活跃文档库边界读取或写入。"
	case errors.Is(err, vault.ErrReadOnly):
		return "当前文档库为只读模式（Agent 写入已关闭）：如需修改请先点击「开启写入」。"
	case errors.Is(err, vault.ErrInvalidPath):
		return "文档路径无效或超出当前活跃文档库范围。"
	case errors.Is(err, vault.ErrConflict):
		return "文档在外部已被修改（版本冲突），请重新加载后再保存。"
	case errors.Is(err, vault.ErrTooLarge):
		return "文档体积超过 2 MiB 安全上限，无法在编辑器中打开。"
	default:
		return err.Error()
	}
}

func vaultDocTitle(rel string) string {
	base := filepath.Base(rel)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

func (a *App) ensureVaultLoaded() {
	if a.vaultUI.loaded {
		return
	}
	a.vaultUI.loaded = true
	a.refreshVaultAll()
}

func (a *App) refreshVaultAll() {
	svc, _ := a.vaultHost()
	if svc == nil {
		return
	}
	a.launchWorkspaceIO(func() func() {
		status := svc.Status()
		candidates, _ := svc.DiscoverCandidates()
		var nodes []vault.DirectoryEntry
		var listErr error
		if status.Configured && status.Available {
			page, err := svc.ListDirectory("", "", vault.DefaultDirectoryPageLimit)
			if err != nil {
				listErr = err
			} else {
				nodes = page.Entries
			}
		}
		return func() {
			a.vaultUI.status = status
			a.vaultUI.candidates = candidates
			a.vaultUI.entries = nodes
			if listErr != nil {
				a.vaultUI.err = formatVaultUserError(listErr)
			} else if status.Configured && !status.Available {
				a.vaultUI.err = formatVaultUserError(vault.ErrVaultUnavailable)
				if status.Error != "" {
					a.vaultUI.err += " (" + status.Error + ")"
				}
			} else {
				a.vaultUI.err = ""
			}
			a.invalidate()
		}
	})
}

func (a *App) refreshVaultTree() {
	svc, _ := a.vaultHost()
	if svc == nil {
		return
	}
	a.launchWorkspaceIO(func() func() {
		status := svc.Status()
		if !status.Configured || !status.Available {
			return func() {
				a.vaultUI.status = status
				a.vaultUI.entries = nil
				if status.Configured {
					a.vaultUI.err = formatVaultUserError(vault.ErrVaultUnavailable)
				}
				a.invalidate()
			}
		}
		page, err := svc.ListDirectory("", "", vault.DefaultDirectoryPageLimit)
		return func() {
			a.vaultUI.status = status
			if err != nil {
				a.vaultUI.err = formatVaultUserError(err)
			} else {
				a.vaultUI.entries = page.Entries
			}
			a.invalidate()
		}
	})
}

func (a *App) selectVaultCandidate(rootPath string) {
	svc, _ := a.vaultHost()
	if svc == nil {
		return
	}
	a.launchWorkspaceIO(func() func() {
		_, _, err := svc.SelectCandidate(rootPath)
		return func() {
			if err != nil {
				a.vaultUI.err = formatVaultUserError(err)
			} else {
				a.vaultUI.activePath = ""
				a.vaultUI.activeHeading = ""
				a.vaultUI.content = ""
				a.vaultUI.sha256 = ""
				a.vaultUI.dirty = false
				a.vaultUI.err = ""
				a.refreshVaultAll()
			}
			a.invalidate()
		}
	})
}

func (a *App) toggleVaultAllowWrites() {
	svc, _ := a.vaultHost()
	if svc == nil || a.vaultUI.status.Config == nil {
		return
	}
	next := !a.vaultUI.status.Config.AllowAgentWrites
	a.launchWorkspaceIO(func() func() {
		_, _, err := svc.SetAllowAgentWrites(next)
		return func() {
			if err != nil {
				a.vaultUI.err = formatVaultUserError(err)
			} else {
				a.vaultUI.err = ""
				a.refreshVaultAll()
			}
			a.invalidate()
		}
	})
}

func (a *App) openVaultDocument(rel, heading string) {
	svc, _ := a.vaultHost()
	if svc == nil {
		return
	}
	a.vaultUI.activePath = rel
	a.vaultUI.activeHeading = heading
	a.launchWorkspaceIO(func() func() {
		doc, err := svc.ReadDocument(rel)
		return func() {
			if err != nil {
				a.vaultUI.err = formatVaultUserError(err)
				a.vaultUI.saveState = "error"
			} else {
				a.vaultUI.activePath = doc.RelativePath
				a.vaultUI.content = doc.Content
				a.vaultUI.sha256 = doc.SHA256
				a.vaultUI.dirty = false
				a.vaultUI.saveState = "saved"
				a.vaultUI.err = ""
			}
			a.invalidate()
		}
	})
}

func (a *App) saveActiveVaultDocument() {
	svc, _ := a.vaultHost()
	if svc == nil || a.vaultUI.activePath == "" {
		return
	}
	rel := a.vaultUI.activePath
	content := a.vaultUI.content
	sha := a.vaultUI.sha256
	a.vaultUI.saveState = "saving"
	a.launchWorkspaceIO(func() func() {
		res, err := svc.WriteDocument(vault.WriteDocumentRequest{
			RelativePath:   rel,
			Content:        content,
			ExpectedSHA256: sha,
		})
		return func() {
			if err != nil {
				a.vaultUI.saveState = "error"
				a.vaultUI.err = formatVaultUserError(err)
			} else {
				a.vaultUI.sha256 = res.SHA256
				a.vaultUI.dirty = false
				a.vaultUI.saveState = "saved"
				a.vaultUI.err = ""
				a.vaultUI.lastSaved = time.Now()
			}
			a.invalidate()
		}
	})
}

func (a *App) createUntitledVaultNote() {
	svc, _ := a.vaultHost()
	if svc == nil {
		return
	}
	a.launchWorkspaceIO(func() func() {
		doc, err := svc.CreateUntitled("")
		return func() {
			if err != nil {
				a.vaultUI.err = formatVaultUserError(err)
			} else {
				a.vaultUI.activePath = doc.RelativePath
				a.vaultUI.content = doc.Content
				a.vaultUI.sha256 = doc.SHA256
				a.vaultUI.dirty = false
				a.vaultUI.editMode = true
				a.vaultUI.saveState = "saved"
				a.vaultUI.err = ""
				a.refreshVaultTree()
			}
			a.invalidate()
		}
	})
}

func (a *App) openVaultWikiLink(target, heading string) {
	svc, _ := a.vaultHost()
	if svc == nil {
		return
	}
	src := a.vaultUI.activePath
	a.launchWorkspaceIO(func() func() {
		res, err := svc.ResolveWikiLink(src, target)
		return func() {
			if err != nil {
				a.vaultUI.err = formatVaultUserError(err)
				a.invalidate()
				return
			}
			if res.RelativePath == "" {
				a.vaultUI.err = "未找到 WikiLink 目标文档：" + target
				a.invalidate()
				return
			}
			a.openVaultDocument(res.RelativePath, heading)
		}
	})
}

func (a *App) vaultAddDirectory(ctx context.Context, rootPath string) {
	_ = ctx
	a.selectVaultCandidate(rootPath)
}
