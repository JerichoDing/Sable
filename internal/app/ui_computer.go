package app

import (
	"context"
	"fmt"
	"runtime"
	"slices"

	"github.com/egoist/mygo/ui"

	bizcomponents "mygo-pilot/internal/business/components"
	"mygo-pilot/internal/computer"
	"mygo-pilot/internal/theme"
)

type computerPageState struct {
	permissions   computer.Permissions
	targets       []computer.Target
	selected, err string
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
		p, targets, err := host.Refresh(ctx)
		return func(v *computerPageState) {
			v.permissions, v.targets, v.loaded = p, targets, true
			if !slices.ContainsFunc(targets, func(t computer.Target) bool { return t.ID == v.selected }) {
				v.selected = ""
				v.preview = nil
			}
		}, err
	})
}
func (a *App) requestComputerPermission(kind string) {
	host := a.computerHost()
	a.computerRun(func(ctx context.Context) (func(*computerPageState), error) {
		if err := host.RequestPermission(ctx, kind); err != nil {
			return nil, err
		}
		p, targets, err := host.Refresh(ctx)
		return func(v *computerPageState) { v.permissions, v.targets, v.loaded = p, targets, true }, err
	})
}
func (a *App) previewComputer(target string) {
	host := a.computerHost()
	a.computerRun(func(ctx context.Context) (func(*computerPageState), error) {
		capture, err := host.Preview(ctx, target)
		if err != nil {
			return nil, err
		}
		bitmap, err := ui.DecodeBitmap(capture.PNG)
		return func(v *computerPageState) {
			if v.selected == target {
				v.preview = bitmap
			}
		}, err
	})
}
func (a *App) grantComputer(target string) {
	host, scope := a.computerHost(), a.computerScope()
	a.computerRun(func(ctx context.Context) (func(*computerPageState), error) {
		return nil, host.Grant(ctx, scope, target)
	})
}

// States: unchecked/missing permissions disable authorization; selected target
// uses listRowFeedback; busy disables edits; granted idle can revoke; active
// ownership always exposes stop. Native buttons retain hover/press/focus states.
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
		ui.Scroll(c.Key("computer-page")).Grow(1).MinHeight(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(a.managementPageTop(c, "computer"), padX, theme.Space5, padX).Gap(theme.Space4).Children(func() {
				a.pageHeading(c, "电脑控制", "选择屏幕或窗口，并授权当前会话 · 随时停止")
				ui.Text(c, "截图可能进入会话记录。授权只在本次应用运行期间有效；停止控制会撤销所有会话的电脑控制授权。").FontSize(theme.FontBody).TextColor(a.pal.Muted).Wrap()
				ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).Children(func() {
					a.namedGhostButton(c, "computer-refresh", "检查权限与刷新目标", v.busy, a.refreshComputer)
					a.namedGhostButton(c, "computer-stop", "停止全部控制", st.Stopping, a.stopComputer)
				})
				if !st.StopShortcutReady {
					ui.Text(c, "全局停止快捷键尚未就绪，暂不能授权控制。").FontSize(theme.FontCaption).TextColor(a.pal.Danger).Wrap()
				}
				if v.loaded {
					if !v.permissions.Supported {
						ui.Text(c, v.permissions.Reason).FontSize(theme.FontBody).TextColor(a.pal.Muted).Wrap()
					} else {
						ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).Children(func() {
							if !v.permissions.ScreenCapture && runtime.GOOS == "darwin" {
								a.namedGhostButton(c, "computer-screen-permission", "允许屏幕录制", v.busy, func() { a.requestComputerPermission("screen") })
							} else if v.permissions.ScreenCapture {
								ui.Text(c, "屏幕捕获可用").TextColor(a.pal.Muted).FontSize(theme.FontCaption)
							}
							if !v.permissions.Input && runtime.GOOS == "darwin" {
								a.namedGhostButton(c, "computer-input-permission", "允许辅助功能控制", v.busy, func() { a.requestComputerPermission("input") })
							} else if v.permissions.Input {
								ui.Text(c, "输入控制可用").TextColor(a.pal.Muted).FontSize(theme.FontCaption)
							}
						})
					}
				}
				if v.loaded && v.permissions.Supported && (!v.permissions.ScreenCapture || !v.permissions.Input) {
					message := v.permissions.Reason
					if runtime.GOOS == "darwin" {
						message = "请在系统设置完成授权；若系统要求，请重启应用后再检查。"
					}
					if message != "" {
						ui.Text(c, message).FontSize(theme.FontCaption).TextColor(a.pal.Muted).Wrap()
					}
				}
				if scope.ReadOnly {
					ui.Text(c, "请先打开可编辑的会话，再授权电脑控制。历史记录和规划模式不能获得控制权。").FontSize(theme.FontBody).TextColor(a.pal.Muted).Wrap()
				}
				if st.Granted && st.Target != nil {
					ui.Text(c, "当前会话已授权："+st.Target.Name).FontSize(theme.FontBody).TextColor(a.pal.Text).Wrap()
				}
				if st.OwnerSessionID != "" {
					ui.Text(c, "占用会话："+st.OwnerSessionID).FontSize(theme.FontCaption).TextColor(a.pal.Muted).SingleLine().Ellipsis("…").Tooltip(st.OwnerSessionID)
				}
				a.pageSection(c, "控制目标")
				if v.loaded && v.permissions.ScreenCapture && len(v.targets) == 0 {
					ui.Text(c, "没有可用目标，请刷新。").FontSize(theme.FontBody).TextColor(a.pal.Muted).Wrap()
				}
				if len(v.targets) > 0 {
					ui.Scroll(c.Key("computer-target-list")).Label("computer-target-list").FillWidth().Height(min(theme.ComputerTargetListHeight, float32(len(v.targets))*(theme.ControlHeightPill+theme.Space1))).Children(func() {
						ui.Column(c).FillWidth().Gap(theme.Space1).Children(func() {
							for _, target := range v.targets {
								selected := target.ID == v.selected
								label := target.Name
								if target.App != "" {
									label = target.App + " · " + label
								}
								row := ui.ButtonBase(c.Key("computer-target-"+target.ID)).FillWidth().Height(theme.ControlHeightPill).Shrink(0).Padding(theme.Space2, theme.Space3).Gap(theme.Space2).Radius(theme.RadiusInput).AlignItems(ui.Center).Label("computer-target-" + target.ID).Tooltip(label).Checked(selected).Disabled(v.busy || st.OwnerSessionID != "" || st.Stopping)
								listRowFeedback(c, row, a.pal, selected)
								row.Children(func() {
									titleCol := a.pal.Text
									if selected {
										titleCol = a.pal.AccentInk
									}
									ui.Text(c, label).FontSize(theme.FontBody).TextColor(titleCol).SingleLine().Ellipsis("…").MinWidth(0).Grow(1)
									ui.Text(c, fmt.Sprintf("%g × %g", target.Bounds.Width, target.Bounds.Height)).FontSize(theme.FontCaption).TextColor(a.pal.Muted).Shrink(0)
									if selected {
										ui.Icon(c, iconCheck).Size(theme.IconSmall, theme.IconSmall).TextColor(a.pal.AccentInk).Shrink(0)
									}
								})
								if row.Clicked() {
									a.computerWrite(func(v *computerPageState) { v.selected = target.ID; v.preview = nil })
								}
							}
						})
					})
				}

				ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).Children(func() {
					a.namedGhostButton(c, "computer-preview", "预览选中目标", v.busy || v.selected == "" || st.OwnerSessionID != "" || st.Stopping, func() { a.previewComputer(v.selected) })
					disabled := v.busy || v.selected == "" || scope.ReadOnly || !st.StopShortcutReady || !v.permissions.Input || !v.permissions.ScreenCapture || st.Stopping || st.OwnerSessionID != ""
					a.namedGhostButton(c, "computer-grant", "授权当前会话", disabled, func() { a.grantComputer(v.selected) })
					a.namedGhostButton(c, "computer-revoke", "撤销当前会话授权", !st.Granted, func() { a.computerHost().Revoke(scope.SessionID) })
				})
				if v.busy {
					ui.Text(c, "正在处理…").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
				}
				for _, err := range []string{v.err, st.Error} {
					if err != "" {
						ui.Text(c, err).Label("电脑控制错误").FontSize(theme.FontCaption).TextColor(a.pal.Danger).Wrap()
					}
				}
				// 接入 Beautiful UI Agent Screen (Working / Loading)，严格按真实权限与捕获画面展示。
				screenMode := bizcomponents.AgentScreenModeWorking
				screenAvail := bizcomponents.AgentScreenEmpty
				screenStatus := "选择目标并点击“预览选中目标”捕获真实画面"
				if v.busy {
					screenMode = bizcomponents.AgentScreenModeLoading
					screenStatus = "正在处理…"
				} else if v.loaded && v.permissions.Supported && !v.permissions.ScreenCapture {
					screenAvail = bizcomponents.AgentScreenUnauthorized
					screenStatus = "需要屏幕录制权限"
				} else if v.preview != nil {
					screenAvail = bizcomponents.AgentScreenAvailable
					screenStatus = v.selected
				}
				var onRefresh func()
				if v.selected != "" && !v.busy && st.OwnerSessionID == "" && !st.Stopping {
					targetID := v.selected
					onRefresh = func() { a.previewComputer(targetID) }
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
					OnRefresh:  onRefresh,
				})
			})
		})
	})
	if root.OverlayShortcut(0, ui.KeyEscape) {
		a.returnToSettings("computer")
	}
}
