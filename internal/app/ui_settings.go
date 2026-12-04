// 设置内容行（设置弹窗 ui_settings_dialog.go 的内容区拼装）：
// 默认模型（链渠道页）、外观、数据目录、sidecar 路径、开机自启。
// 持久化经 internal/services/settings。
package app

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"sable/internal/appenv"
	"sable/internal/services/settings"
	"sable/internal/theme"
)

// settingsRow 是「标签 + 值 + 尾部操作」的行。
func (a *App) settingsRow(c *ui.Context, label, value string, tail func()) {
	a.indexSettingsRow(label)
	content := func() {
		row := ui.Row(c).FillWidth().Gap(theme.Space3).AlignItems(ui.Center)
		if a.settingsJump == label && label != enterPreference && label != volumePreference {
			a.focusSetting(label, row.TabStop(true))
		}
		row.Children(func() {
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(theme.SpaceHalf).Children(func() {
				ui.Text(c, label).FontSize(theme.FontSecondary).FontWeight(theme.WeightRegular).FixedLineHeight(theme.MenuLineHeight).TextColor(a.pal.Text)
				if value != "" {
					hint := ui.Text(c, value).FontSize(theme.FontCaption).FixedLineHeight(theme.MenuLineHeight).TextColor(a.pal.Muted)
					if a.settingsGrouped {
						hint.Wrap()
					} else {
						hint.SingleLine().Ellipsis("…").Tooltip(value)
					}
				}
			})
			if tail != nil {
				ui.Row(c).Shrink(0).Gap(theme.Space2).AlignItems(ui.Center).Children(tail)
			}
		})
	}
	if a.settingsGrouped {
		a.settingsGroupedRow(c, content)
	} else {
		content()
	}
}

// dataDirRows 列数据目录与「在 Finder 中打开」。
func (a *App) dataDirRows(c *ui.Context) {
	home, _ := os.UserHomeDir()
	root := appenv.DataRoot(home)
	dirs := []struct{ label, path string }{
		{"会话数据（Sable）", filepath.Join(root, "agent", "sessions")},
		{"应用设置", settings.AppConfigDir(home)},
	}
	for _, d := range dirs {
		d := d
		a.settingsRow(c, d.label, d.path, func() {
			if a.settingsAction(c, "open-data-"+d.label, "打开目录", settingsNeutral, false).Label("打开" + d.label + "目录").Clicked() {
				_ = os.MkdirAll(d.path, 0o755) // 旧数据目录可能尚不存在
				c.Services().OpenURL(localDirectoryURL(d.path))
			}
		})
	}
}

var workspaceDraft struct{ path, message string }

// settingsInputDraft keeps editable text independent from persisted settings.
// The source marker lets us refresh after an external save without resetting a
// user edit on every render frame.
type settingsPathDraft struct {
	owner                  *App
	vault, vaultSource     string
	sidecar, sidecarSource string
}

var settingsInputDraft settingsPathDraft

// Drafts belong to the active single-window App, not a prior App/test instance.
func (a *App) pathDrafts() *settingsPathDraft {
	d := &settingsInputDraft
	if d.owner != a {
		*d = settingsPathDraft{owner: a, vault: a.vaultPathOverride, vaultSource: a.vaultPathOverride,
			sidecar: a.sidecarPathOverride, sidecarSource: a.sidecarPathOverride}
	}
	if d.vaultSource != a.vaultPathOverride {
		d.vault, d.vaultSource = a.vaultPathOverride, a.vaultPathOverride
	}
	if d.sidecarSource != a.sidecarPathOverride {
		d.sidecar, d.sidecarSource = a.sidecarPathOverride, a.sidecarPathOverride
	}
	return d
}

// workspaceRows 配置当前应用的项目工作区列表（PP-16）。
func (a *App) workspaceRows(c *ui.Context) {
	ui.Column(c).Gap(theme.Space2).Children(func() {
		ui.Text(c, "管理并快速切换当前应用的项目根目录。").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
		root, err := filepath.EvalSymlinks(a.projectRoot)
		if err == nil && filepath.IsAbs(root) {
			trusted := slices.Contains(a.trustedProjects, root)
			busy := a.settingsStore == nil || a.sessionManager != nil && a.sessionManager.ProjectTrustBusy(a.projectRoot)
			box := ui.Checkbox(c.Key("trust-project"), &trusted, "信任此项目的 Pi 扩展").Label("信任此项目的 Pi 扩展").Disabled(busy)
			a.settingsNote(c, "信任后，普通聊天可以执行此项目的本地扩展代码。授权目录："+root, a.pal.Muted).Wrap()
			if box.Changed() {
				err := a.persistSettings(func(s *settings.Settings) {
					s.TrustedProjects = slices.DeleteFunc(s.TrustedProjects, func(p string) bool { return p == root })
					if trusted {
						s.TrustedProjects = append(s.TrustedProjects, root)
					}
				})
				if err != nil {
					a.appearanceError = err.Error()
				} else {
					a.trustedProjects = slices.DeleteFunc(a.trustedProjects, func(p string) bool { return p == root })
					if trusted {
						a.trustedProjects = append(a.trustedProjects, root)
					}
					if a.sessionManager != nil {
						a.sessionManager.UpdateProjectTrust(a.projectRoot)
					}
				}
			}
		}
		ui.Row(c).Gap(theme.Space2).Children(func() {
			a.settingsInput(c, &workspaceDraft.path, "workspace-path", "项目根目录", false).Label("项目根目录").Basis(0).Grow(1)
			if a.settingsAction(c, "选择工作区文件夹", "选择文件夹", settingsNeutral, a.workspacePicking).Clicked() {
				a.chooseWorkspaceDirectory()
			}
			if a.settingsAction(c, "workspace-add", "添加并切换", settingsNeutral, a.workspacePicking || strings.TrimSpace(workspaceDraft.path) == "").Label("添加工作区并切换").Clicked() {
				root := strings.TrimSpace(workspaceDraft.path)
				if err := a.switchWorkspace(root); err != nil {
					workspaceDraft.message = err.Error()
				} else {
					workspaceDraft.path, workspaceDraft.message = "", ""
				}
			}
		})
		for i, root := range a.projectRoots {
			root := root
			ui.Row(c).Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
				ui.Text(c, root).FontSize(theme.FontCaption).TextColor(a.pal.Muted).
					SingleLine().Ellipsis("…").Tooltip(root).Basis(0).Grow(1).MinWidth(0)
				if root == a.projectRoot {
					ui.Text(c, "当前").Shrink(0).FontSize(theme.FontCaption).TextColor(a.pal.AccentInk)
				} else if a.settingsAction(c, "workspace-switch-"+fmt.Sprint(i), "切换", settingsNeutral, false).Label("切换工作区 " + root).Clicked() {
					if err := a.switchWorkspace(root); err != nil {
						workspaceDraft.message = err.Error()
					}
				}
			})
		}
		if workspaceDraft.message != "" {
			a.settingsNote(c, workspaceDraft.message, a.pal.Danger)
		}
	})
}

// A native folder chooser lets users select protected directories through the
// standard OS dialog. Selection only fills the draft; switching stays explicit.
// Cancel preserves input, errors are visible, and pending picks cannot stack.
func (a *App) chooseWorkspaceDirectory() {
	if a.workspacePicking {
		return
	}
	a.workspacePicking = true
	opts := mygo.OpenDialogOptions{Parent: a.win, Title: "选择项目工作区", Directory: true, DefaultPath: a.projectRoot, ButtonLabel: "选择"}
	pick := a.workspacePicker
	if pick == nil {
		pick = mygo.Dialog.Open
	}
	a.launchWorkspaceIO(func() func() {
		paths, err := pick(opts)
		return func() {
			a.workspacePicking = false
			if err != nil {
				workspaceDraft.message = "选择文件夹失败：" + err.Error()
			} else if len(paths) > 0 {
				workspaceDraft.path, workspaceDraft.message = paths[0], ""
			}
			a.invalidate()
		}
	})
}

// vaultRootRow 配置 Obsidian Vault 根目录（PP-13；只读）。
func (a *App) vaultRootRow(c *ui.Context) {
	draft := a.pathDrafts()
	ui.Column(c).Gap(theme.Space1).Children(func() {
		ui.Text(c, "Obsidian Vault").FontSize(theme.FontBody).FontWeight(theme.WeightLabel).
			TextColor(a.pal.Text)
		ui.Text(c, "只读引用 Vault 内 Markdown，不会自动写回笔记。").
			FontSize(theme.FontCaption).TextColor(a.pal.Muted)
		ui.Row(c).Gap(theme.Space2).Children(func() {
			a.settingsInput(c, &draft.vault, "vault-root", "Vault 根目录", false).Label("Vault 根目录").Basis(0).Grow(1)
			if a.settingsAction(c, "vault-save", "保存", settingsNeutral, false).Label("保存知识库目录").Clicked() {
				a.saveVaultRoot(draft.vault)
			}
			if a.settingsAction(c, "vault-open", "打开", settingsNeutral, strings.TrimSpace(draft.vault) == "").Label("打开知识库目录").Clicked() {
				a.openVault(c, draft.vault)
			}
		})
		a.settingsFeedbackNote(c, "vault")
	})
}

func (a *App) saveVaultRoot(value string) {
	value = strings.TrimSpace(value)
	if value != "" {
		abs, err := filepath.Abs(expandHome(value))
		if err != nil {
			a.setSettingsFeedback("vault", "Vault 路径无效："+err.Error(), true)
			return
		}
		info, err := os.Stat(abs)
		if err != nil || !info.IsDir() {
			a.setSettingsFeedback("vault", "Vault 根目录不存在或不是目录", true)
			return
		}
		value = abs
	}
	if err := a.persistSettings(func(s *settings.Settings) { s.VaultRoot = value }); err != nil {
		a.setSettingsFeedback("vault", err.Error(), true)
		return
	}
	a.vaultPathOverride = value
	if value != "" {
		a.selectVaultCandidate(value)
	}
	a.setSettingsFeedback("vault", "已保存；新会话生效", false)
	access := a.vaultAccessForSessions()
	if a.chat != nil {
		a.chat.SetVaultAccess(access)
	}
	if a.chats[1] != nil {
		a.chats[1].SetVaultAccess(access)
	}
	a.invalidate()
}

func (a *App) openVault(c *ui.Context, root string) {
	root, _ = filepath.Abs(expandHome(strings.TrimSpace(root)))
	// 通过 file URL 打开 Vault 根目录；不会经过 shell，跨平台有安全回退。
	c.Services().OpenURL(localDirectoryURL(root))
}

func localDirectoryURL(root string) string {
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(root)}).String()
}

// sidecarPathRow 编辑 sidecar 二进制路径（空=自动发现）。
func (a *App) sidecarPathRow(c *ui.Context) {
	draft := a.pathDrafts()
	ui.Column(c).Gap(theme.Space1).Children(func() {
		ui.Text(c, "sidecar 路径").FontSize(theme.FontBody).FontWeight(theme.WeightLabel).
			TextColor(a.pal.Text)
		ui.Text(c, "留空自动发现（可执行文件旁 / 仓库 sidecar/dist）；重启应用后生效。").
			FontSize(theme.FontCaption).TextColor(a.pal.Muted)
		ui.Row(c).Gap(theme.Space2).Children(func() {
			a.settingsInput(c, &draft.sidecar, "sidecar-path", "自动发现", false).Label("Sidecar 程序路径").Basis(0).Grow(1)
			if a.settingsAction(c, "sidecar-save", "保存", settingsNeutral, false).Label("保存 Sidecar 路径").Clicked() {
				a.saveSidecarPath(draft.sidecar)
			}
		})
		a.settingsFeedbackNote(c, "sidecar")
	})
}

func (a *App) refreshLoginStatus(read func() bool) {
	a.loginGeneration++
	generation := a.loginGeneration
	a.loginLoaded = false
	a.launchWorkspaceIO(func() func() {
		enabled := read()
		return func() {
			if generation == a.loginGeneration && a.settingsOpen {
				a.loginEnabled, a.loginLoaded = enabled, true
				a.invalidate()
			}
		}
	})
}

func (a *App) loginRow(c *ui.Context) {
	on := a.loginEnabled
	a.settingsRow(c, "开机自启", "登录时启动 Sable（打包安装后生效）", func() {
		if a.settingsSwitch(c, &on, "开机自启", !a.loginLoaded).Changed() {
			if err := mygo.App.SetOpenAtLogin(on); err != nil {
				a.setSettingsFeedback("login", "修改开机自启失败："+err.Error(), true)
			} else {
				a.setSettingsFeedback("login", "", false)
			}
			a.refreshLoginStatus(mygo.App.OpenAtLogin)
		}
	})
	if a.settingsFeedback["login"].message != "" {
		a.settingsGroupedRow(c, func() { a.settingsFeedbackNote(c, "login") })
	}
}

// saveSidecarPath 持久化 sidecar 路径并即时注入 env（下一次连接生效）。
func (a *App) saveSidecarPath(v string) {
	v = strings.TrimSpace(v)
	if v != "" {
		abs, err := filepath.Abs(expandHome(v))
		if err != nil {
			a.setSettingsFeedback("sidecar", "路径无效："+err.Error(), true)
			return
		}
		info, err := os.Stat(abs)
		if err != nil || !info.Mode().IsRegular() || (runtime.GOOS != "windows" && info.Mode().Perm()&0111 == 0) {
			a.setSettingsFeedback("sidecar", "请选择存在的 sidecar 可执行文件", true)
			return
		}
		v = abs
	}
	if err := a.persistSettings(func(s *settings.Settings) { s.SidecarPath = v }); err != nil {
		a.setSettingsFeedback("sidecar", err.Error(), true)
		return
	}
	a.sidecarPathOverride = v
	if v != "" {
		_ = os.Setenv("MYGO_PI_SIDECAR", v) // internal/pi 优先读此 env
	} else {
		_ = os.Unsetenv("MYGO_PI_SIDECAR")
	}
	a.setSettingsFeedback("sidecar", "已保存；重启应用后生效", false)
}

// updateState 是更新区状态（主线程）。
var updateState struct {
	checking bool
	message  string
	failed   bool
}

// updateRow 检查更新（mygo.Updater：Check → Install → Relaunch）。
func (a *App) updateRow(c *ui.Context) {
	msg := updateState.message
	if msg == "" {
		if mygo.Updater.Enabled() {
			msg = "检查并安装新版本（安装后自动重启）"
		} else {
			msg = "当前构建未启用更新（开发态；正式分发构建生效）"
		}
	}
	a.settingsRow(c, "应用更新", msg, func() {
		if updateState.checking {
			ui.Text(c, "检查中…").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
			return
		}
		if a.settingsAction(c, "检查更新", "检查更新", settingsNeutral, !mygo.Updater.Enabled()).Clicked() {
			a.checkUpdate()
		}
	})
	if updateState.failed && updateState.message != "" {
		a.settingsGroupedRow(c, func() {
			a.settingsNote(c, updateState.message, a.pal.Danger)
		})
	}
}

// checkUpdate 执行检查与安装（R-M4.2 流程）。
func (a *App) checkUpdate() {
	if updateState.checking {
		return
	}
	if !mygo.Updater.Enabled() {
		updateState.message = "当前构建未启用自动更新"
		a.invalidate()
		return
	}
	updateState.checking = true
	updateState.message = ""
	updateState.failed = false
	a.invalidate()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		update, err := mygo.Updater.Check(ctx)
		a.onMain(func() {
			updateState.checking = err == nil && update != nil
			if err == mygo.ErrUpdatesDisabled {
				updateState.message = "当前构建未启用更新"
				a.invalidate()
				return
			}
			if err != nil {
				updateState.failed = true
				updateState.message = "检查失败：" + err.Error()
				a.invalidate()
				return
			}
			if update == nil {
				updateState.message = "已是最新版本"
				a.invalidate()
				return
			}
			updateState.message = "发现新版本 " + update.Version + "，正在安装…"
			a.invalidate()
		})
		if err != nil || update == nil {
			return
		}
		if err := update.Install(ctx, nil); err != nil {
			a.onMain(func() {
				updateState.checking, updateState.failed = false, true
				updateState.message = "安装失败：" + err.Error()
				a.invalidate()
			})
			return
		}
		mygo.App.Relaunch()
	}()
}

// browserDraft 迁至 ui_browser.go（PP-08 浏览器页共享）。

// browserRow opens a tab in the app-owned native container.
func (a *App) browserRow(c *ui.Context) {
	ui.Column(c).Gap(theme.Space1).Children(func() {
		ui.Text(c, "内置浏览器").FontSize(theme.FontBody).FontWeight(theme.WeightLabel).
			TextColor(a.pal.Text)
		ui.Text(c, "网页在应用内打开，与 Agent 共享当前会话的标签。").
			FontSize(theme.FontCaption).TextColor(a.pal.Muted)
		ui.Row(c).Gap(theme.Space2).Children(func() {
			if a.settingsInput(c, &browserDraft, "settings-browser-url", "https://…", false).Label("预览网址").Basis(0).Grow(1).Submitted() {
				a.openBrowser()
			}
			if a.settingsAction(c, "settings-browser-open", "打开", settingsNeutral, strings.TrimSpace(browserDraft) == "").Label("打开预览网址").Clicked() {
				a.openBrowser()
			}
			if a.quietBrowserHasActiveTabs() && a.settingsAction(c, "settings-browser-close", "关闭", settingsNeutral, false).Label("关闭预览网页").Clicked() {
				a.browserCloseWindow()
			}
		})
	})
}

func (a *App) openBrowser() {
	a.browserOpenURL(browserDraft)
}
