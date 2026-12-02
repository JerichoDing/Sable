package app

import (
	"context"
	"fmt"
	"runtime"

	"github.com/egoist/mygo/ui"

	bizcomponents "sable/internal/business/components"
	"sable/internal/components"
	"sable/internal/computer"
	"sable/internal/theme"
)

type computerPageState struct {
	driver        computer.DriverInstallation
	permissions   computer.DualPermissions
	updateInfo    *computer.DriverUpdateInfo
	previewStatus computer.PreviewStatus
	onboarding    bool
	err           string
	loaded, busy  bool
	cancel        context.CancelFunc
	preview       *ui.Bitmap
}

func (a *App) computerRead() computerPageState {
	a.computerMu.Lock()
	defer a.computerMu.Unlock()
	return a.computerUI
}

func (a *App) computerWrite(fn func(*computerPageState)) {
	a.computerMu.Lock()
	defer a.computerMu.Unlock()
	fn(&a.computerUI)
}

func (a *App) refreshComputer() {
	host := a.computerHost()
	a.computerRun(func(ctx context.Context) (func(*computerPageState), error) {
		install, perms := host.Refresh(ctx)
		return func(v *computerPageState) {
			v.driver = install
			v.permissions = perms
			v.loaded = true
		}, nil
	})
}

func (a *App) checkComputerDriverUpdate() {
	host := a.computerHost()
	a.computerRun(func(ctx context.Context) (func(*computerPageState), error) {
		info, err := host.CheckUpdate(ctx, true)
		if err != nil {
			return nil, err
		}
		return func(v *computerPageState) {
			cp := info
			v.updateInfo = &cp
		}, nil
	})
}

func (a *App) authorizeComputerSession() {
	host, scope := a.computerHost(), a.computerScope()
	a.computerRun(func(ctx context.Context) (func(*computerPageState), error) {
		return nil, host.AuthorizeSession(scope)
	})
}

func (a *App) revokeComputerSession() {
	host, scope := a.computerHost(), a.computerScope()
	a.computerRun(func(ctx context.Context) (func(*computerPageState), error) {
		host.RevokeSession(ctx, scope.SessionID)
		return nil, nil
	})
}

func permBadgeVariant(st computer.PermissionState) (string, components.BadgeVariant) {
	switch st {
	case computer.PermGranted:
		return "已授权", components.BadgeSuccess
	case computer.PermDenied:
		return "未授权", components.BadgeDanger
	default:
		return "未知", components.BadgeNeutral
	}
}

// computerView renders the Cua Driver Computer Use page:
// dual-identity permissions (Sable Screen Recording vs CuaDriver.app Accessibility/Screen Recording),
// pure Go/MyGo drag-to-authorize onboarding sheet, session grant/revoke, emergency stop, and live preview.
func (a *App) computerView(c *ui.Context) {
	a.pal = theme.PaletteFor(c.Theme())
	v, scope := a.computerRead(), a.computerScope()
	st := a.computerHost().Status(scope.SessionID)
	root := ui.Column(c.Key("computer-root")).Fill().MinHeight(0)
	w, _ := c.Size()
	padX := float32(pagePad)
	if w < theme.NarrowViewportWidth {
		padX = theme.Space4
	}
	root.Children(func() {
		a.settingsReturnHeader(c, "computer")
		ui.Scroll(c.Key("computer-page")).Scrollbars(false).Grow(1).MinHeight(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(a.managementPageTop(c, "computer"), padX, theme.Space5, padX).Gap(theme.Space4).Children(func() {
				a.pageHeading(c, "电脑控制", "Cua Driver 托管操控 · Apple Vision OCR · 随时急停")
				ui.Text(c, "Agent 通过受管 cua-driver 操控其他桌面应用（严禁自操作 Sable 界面）。授权仅在本次运行有效；急停快捷键 "+computerStopLabel()+" 会立即撤销全部会话授权。").
					FontSize(theme.FontBody).TextColor(a.pal.Muted).Wrap()

				// Top action bar
				ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).Children(func() {
					a.namedGhostButton(c, "computer-refresh", "检查驱动与权限", v.busy, a.refreshComputer)
					a.namedGhostButton(c, "computer-onboarding-toggle", map[bool]string{true: "收起授权引导", false: "拖拽授权引导"}[v.onboarding], false, func() {
						a.computerWrite(func(s *computerPageState) { s.onboarding = !s.onboarding })
					})
					if st.Revoked {
						a.namedGhostButton(c, "computer-reset-stop", "解除急停锁", v.busy, func() {
							_ = a.computerHost().ResetEmergencyStop()
							a.invalidate()
						})
					} else {
						a.namedGhostButton(c, "computer-stop", "紧急停止全部控制", st.Stopping, a.stopComputer)
					}
					a.namedGhostButton(c, "computer-check-update", "检查驱动更新", v.busy, a.checkComputerDriverUpdate)
				})

				if !st.StopShortcutReady {
					ui.Text(c, "全局急停快捷键尚未就绪，已安全锁定（无法授予会话操控权限）。").
						FontSize(theme.FontCaption).TextColor(a.pal.Danger).Wrap()
				}
				if st.Revoked {
					ui.Text(c, "电脑控制已触发急停锁，请确认安全后点击「解除急停锁」再重新授权。").
						FontSize(theme.FontCaption).TextColor(a.pal.Danger).Wrap()
				}
				for _, errText := range []string{v.err, st.Error} {
					if errText != "" {
						ui.Text(c, errText).Label("电脑控制错误").FontSize(theme.FontCaption).TextColor(a.pal.Danger).Wrap()
					}
				}

				// Cua Driver status card
				a.pageSection(c, "Cua Driver 状态")
				components.Box(c.Key("computer-driver-card"), components.SurfaceOptions{
					Tone:    components.SurfaceToneCard,
					Padding: theme.Space3,
					Gap:     theme.Space2,
				}, func() {
					statusLabel := "未检查"
					statusVar := components.BadgeNeutral
					switch v.driver.Status {
					case computer.InstallStatusInstalled:
						statusLabel = "已安装 " + v.driver.Version
						statusVar = components.BadgeSuccess
					case computer.InstallStatusNotInstalled:
						statusLabel = "未安装"
						statusVar = components.BadgeDanger
					case computer.InstallStatusNeedsAttention:
						statusLabel = "需关注"
						statusVar = components.BadgeWarning
					case computer.InstallStatusUnsupported:
						statusLabel = "当前平台不支持"
						statusVar = components.BadgeNeutral
					}
					ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(theme.Space2).Children(func() {
						ui.Text(c, "cua-driver").FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(a.pal.Text)
						components.Badge(c, components.BadgeOptions{Text: statusLabel, Variant: statusVar, Pill: true})
					})
					if v.driver.BinaryPath != "" {
						ui.Text(c, "路径："+v.driver.BinaryPath).FontSize(theme.FontCaption).TextColor(a.pal.Muted).SingleLine().Ellipsis("…")
					}
					if v.driver.Error != "" {
						ui.Text(c, v.driver.Error).FontSize(theme.FontCaption).TextColor(a.pal.Danger).Wrap()
					}
					if v.updateInfo != nil {
						msg := fmt.Sprintf("当前 %s · 最新 %s", v.updateInfo.CurrentVersion, v.updateInfo.LatestVersion)
						if v.updateInfo.UpdateAvailable {
							msg += "（有可用更新）"
						}
						ui.Text(c, msg).FontSize(theme.FontCaption).TextColor(a.pal.Muted).Wrap()
					}
				})

				// Dual-identity permissions card (Sable Screen Recording vs CuaDriver Accessibility + Screen Recording)
				a.pageSection(c, "双主体系统权限")
				components.Box(c.Key("computer-perms-card"), components.SurfaceOptions{
					Tone:    components.SurfaceToneCard,
					Padding: theme.Space3,
					Gap:     theme.Space2,
				}, func() {
					sableLabel, sableVar := permBadgeVariant(v.permissions.Sable.ScreenRecording)
					ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(theme.Space2).Children(func() {
						ui.Text(c, "Sable · 屏幕录制（仅用于实时预览，不需要辅助功能）").
							FontSize(theme.FontSecondary).TextColor(a.pal.Text).Grow(1).MinWidth(0)
						components.Badge(c, components.BadgeOptions{Text: sableLabel, Variant: sableVar, Pill: true})
					})
					axLabel, axVar := permBadgeVariant(v.permissions.Driver.Accessibility)
					ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(theme.Space2).Children(func() {
						ui.Text(c, "CuaDriver.app · 辅助功能（用于桌面键鼠操控）").
							FontSize(theme.FontSecondary).TextColor(a.pal.Text).Grow(1).MinWidth(0)
						components.Badge(c, components.BadgeOptions{Text: axLabel, Variant: axVar, Pill: true})
					})
					drLabel, drVar := permBadgeVariant(v.permissions.Driver.ScreenRecording)
					ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(theme.Space2).Children(func() {
						ui.Text(c, "CuaDriver.app · 屏幕录制（用于抓图与 OCR）").
							FontSize(theme.FontSecondary).TextColor(a.pal.Text).Grow(1).MinWidth(0)
						components.Badge(c, components.BadgeOptions{Text: drLabel, Variant: drVar, Pill: true})
					})
				})

				// Pure Go/MyGo Drag-to-Authorize Onboarding Sheet
				if v.onboarding {
					a.computerOnboardingCard(c, v)
				}

				// Session authorization controls
				a.pageSection(c, "会话授权")
				if st.Authorized {
					ui.Text(c, "当前会话已授权使用 Cua Driver 与 Apple Vision OCR。").
						FontSize(theme.FontBody).TextColor(a.pal.Success).Wrap()
				}
				if st.OwnerSessionID != "" {
					ui.Text(c, "当前占用会话："+st.OwnerSessionID).
						FontSize(theme.FontCaption).TextColor(a.pal.Muted).SingleLine().Ellipsis("…").Tooltip(st.OwnerSessionID)
				}
				ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).Children(func() {
					grantDisabled := v.busy || scope.ReadOnly || !st.StopShortcutReady || st.Stopping || st.Revoked || st.Authorized
					a.namedGhostButton(c, "computer-grant", "授权当前会话", grantDisabled, a.authorizeComputerSession)
					a.namedGhostButton(c, "computer-revoke", "撤销当前会话授权", !st.Authorized, a.revokeComputerSession)
				})

				if v.busy {
					ui.Text(c, "正在处理…").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
				}

				// Beautiful UI Agent Screen (Live Preview via ScreenCaptureKit / snapshot fallback)
				screenMode := bizcomponents.AgentScreenModeWorking
				screenAvail := bizcomponents.AgentScreenEmpty
				screenStatus := "Agent 启动桌面操控时自动开启实时预览"
				if v.busy {
					screenMode = bizcomponents.AgentScreenModeLoading
					screenStatus = "正在检查驱动与权限…"
				} else if v.loaded && v.permissions.Sable.Supported && v.permissions.Sable.ScreenRecording == computer.PermDenied {
					screenAvail = bizcomponents.AgentScreenUnauthorized
					screenStatus = "需要为 Sable 开启屏幕录制权限以展示实时预览"
				} else if v.preview != nil {
					screenAvail = bizcomponents.AgentScreenAvailable
					screenStatus = fmt.Sprintf("实时流 · %s (%d×%d)", v.previewStatus.Source, v.previewStatus.Width, v.previewStatus.Height)
				}
				var screenSlot func()
				if v.preview != nil {
					bmp := v.preview
					screenSlot = func() {
						ui.Image(c, bmp).Fill().Fit(ui.Contain).Label("computer-preview-image")
					}
				}
				bizcomponents.AgentScreen(c, bizcomponents.AgentScreenProps{
					Model: bizcomponents.AgentScreenModel{
						Key:          "computer-agent-screen",
						Mode:         screenMode,
						Availability: screenAvail,
						Title:        "桌面实时预览",
						StatusText:   screenStatus,
						Height:       theme.ComputerPreviewHeight,
					},
					ScreenSlot: screenSlot,
					Sound:      a.clickAudioService(),
					OnRefresh:  a.refreshComputer,
				})
			})
		})
	})
	if root.OverlayShortcut(0, ui.KeyEscape) {
		a.returnToSettings("computer")
	}
}

// computerOnboardingCard renders the pure Go/MyGo drag-to-authorize guidance card
// for macOS TCC permissions (Accessibility & Screen Recording).
func (a *App) computerOnboardingCard(c *ui.Context, v computerPageState) {
	components.Box(c.Key("computer-onboarding-card"), components.SurfaceOptions{
		Tone:    components.SurfaceToneInset,
		Padding: theme.Space4,
		Gap:     theme.Space3,
	}, func() {
		ui.Text(c, "macOS 拖拽授权引导").FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(a.pal.Text)
		ui.Text(c, "1. 点击下方按钮打开系统设置对应的隐私面板。\n2. 点击「在访达中显示」定位 CuaDriver.app 或 Sable.app，直接将应用图标拖入系统设置列表并勾选。\n3. 完成后点击「重新检测权限」。").
			FontSize(theme.FontSecondary).TextColor(a.pal.Muted).Wrap()
		if runtime.GOOS == "darwin" {
			ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).Children(func() {
				a.namedGhostButton(c, "computer-open-ax", "打开辅助功能设置", false, func() { openMacOSPrivacyPane("accessibility") })
				a.namedGhostButton(c, "computer-open-sr", "打开屏幕录制设置", false, func() { openMacOSPrivacyPane("screen") })
				if v.driver.BundlePath != "" {
					bp := v.driver.BundlePath
					a.namedGhostButton(c, "computer-reveal-driver", "在访达中显示 CuaDriver.app", false, func() { revealInFinder(bp) })
				}
				if v.permissions.Sable.BundlePath != "" {
					sp := v.permissions.Sable.BundlePath
					a.namedGhostButton(c, "computer-reveal-sable", "在访达中显示 Sable.app", false, func() { revealInFinder(sp) })
				}
				a.namedGhostButton(c, "computer-recheck-perms", "重新检测权限", v.busy, a.refreshComputer)
			})
		} else {
			ui.Text(c, "当前平台无需 macOS TCC 拖拽授权，直接安装 cua-driver 即可使用。").
				FontSize(theme.FontCaption).TextColor(a.pal.Muted).Wrap()
		}
	})
}
