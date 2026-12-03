package app

import (
	"context"
	"fmt"
	"image"
	"os/exec"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"sable/internal/components"
	"sable/internal/computer"
	"sable/internal/pi"
	"sable/internal/theme"
)

func computerStopShortcut() string {
	// Keep Windows' Ctrl+Shift+Escape system shortcut available.
	if runtime.GOOS == "windows" {
		return "Ctrl+Shift+F8"
	}
	return "CmdOrCtrl+Shift+Escape"
}

func computerStopLabel() string {
	if runtime.GOOS == "windows" {
		return "Ctrl + Shift + F8"
	}
	return "⌘ + Shift + Esc"
}

func (a *App) computerHost() *computer.Service {
	a.computerMu.Lock()
	defer a.computerMu.Unlock()
	if a.desktop == nil {
		a.desktop = computer.NewService(computer.ServiceOptions{
			OnChanged: func() {
				a.onMain(func() {
					a.syncComputerHUD()
					a.invalidate()
				})
			},
			OnControlStart: a.presentComputerHUD,
			OnPreviewFrame: func(frame *image.RGBA, st computer.PreviewStatus) {
				if frame == nil {
					return
				}
				// mygo adapter boundary: ui.NewBitmap wraps the ScreenCaptureKit/snapshot
				// *image.RGBA frame for zero-copy MyGo UI painting inside the floating HUD.
				bmp := ui.NewBitmap(frame)
				a.computerWrite(func(v *computerPageState) {
					v.preview = bmp
					v.previewStatus = st
				})
				a.onMain(func() {
					a.syncComputerHUD()
					a.invalidate()
				})
			},
			OnPreviewState: func(st computer.PreviewStatus) {
				a.computerWrite(func(v *computerPageState) {
					v.previewStatus = st
					if !st.Visible {
						v.preview = nil
					}
				})
				a.onMain(func() {
					a.syncComputerHUD()
					a.invalidate()
				})
			},
		})
	}
	return a.desktop
}

func (a *App) computerScope() pi.NativeScope {
	scope := pi.NativeScope{ReadOnly: true}
	if a.chat != nil {
		scope.SessionID = a.chat.SessionID()
		scope.ProjectRoot = a.chat.ProjectRoot()
		scope.ReadOnly = !a.chat.CanControlComputer()
	}
	return scope
}

// The native preview + emergency-stop HUD panel is independent of the main window,
// including when the latter is hidden/minimized. A failed shortcut registration
// disables grants fail-closed.
func (a *App) setupComputerStop() {
	host := a.computerHost()
	// mygo adapter boundary: GlobalShortcut registers the OS-level emergency stop key.
	err := mygo.GlobalShortcut.Register(computerStopShortcut(), func() { a.stopComputer() })
	if err != nil {
		a.computerWrite(func(v *computerPageState) { v.err = "停止快捷键注册失败：" + err.Error() })
	}
	host.SetStopShortcutReady(err == nil)
	// mygo adapter boundary: Screen.OnDisplaysChanged repositions the floating HUD
	// when display topology changes.
	mygo.Screen.OnDisplaysChanged(func() {
		a.onMain(func() {
			if a.computerHUD != nil && a.computerHUD.IsVisible() {
				r := a.computerHUD.Bounds()
				area := mygo.Screen.DisplayMatching(r).WorkArea
				// Keep the user's dragged position when the display still fits it.
				x := max(area.X, min(r.X, area.X+area.Width-r.Width))
				y := max(area.Y, min(r.Y, area.Y+area.Height-r.Height))
				if x != r.X || y != r.Y {
					a.computerHUD.SetPosition(x, y)
				}
			}
		})
	})
}

func (a *App) presentComputerHUD(ctx context.Context) error {
	if a.win == nil {
		return fmt.Errorf("native stop panel unavailable")
	}
	done := make(chan error, 1)
	a.onMain(func() {
		if err := ctx.Err(); err != nil {
			done <- err
			return
		}
		if a.computerHUD == nil {
			// mygo adapter boundary: Panel floating window hosts the 2-in-1 live
			// ScreenCaptureKit preview and emergency-stop HUD.
			a.computerHUD = mygo.NewWindow(mygo.WindowOptions{
				Title:           "Sable · 电脑控制预览",
				Width:           theme.ComputerHUDWidth,
				Height:          theme.ComputerHUDHeight,
				Panel:           true,
				Hidden:          true,
				Frameless:       true,
				DisableResize:   true,
				DisableMinimize: true,
				DisableMaximize: true,
				Content:         ui.View(a.computerHUDView),
			})
			a.computerHUD.OnClose(func(e *mygo.CloseEvent) {
				if !quitting {
					e.PreventDefault()
					a.computerHost().EmergencyStop()
				}
			})
		}
		if !a.computerHUD.IsVisible() {
			a.positionComputerHUD()
			a.computerHUD.ShowInactive()
		}
		done <- nil
	})
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (a *App) syncComputerHUD() {
	if a.computerHUD == nil {
		return
	}
	st := a.computerHost().Status("")
	show := st.OwnerSessionID != "" || st.Stopping || st.Revoked || st.Error != "" || st.Preview.Visible
	if !show {
		a.computerHUD.Hide()
	} else {
		a.computerHUD.Update(func() {})
	}
}

// computerHUDView renders the 2-in-1 Live Preview & Emergency Stop floating HUD.
func (a *App) computerHUDView(c *ui.Context) {
	pal := theme.PaletteFor(c.Theme())
	st := a.computerHost().Status("")
	v := a.computerRead()

	title := "电脑控制中"
	if st.Stopping {
		title = "正在停止电脑控制…"
	} else if st.Revoked {
		title = "已紧急停止"
	} else if st.Error != "" {
		title = "停止异常，请重试"
	} else if st.Preview.Label != "" {
		title = st.Preview.Label
	}

	ui.Column(c).Fill().Padding(theme.Space3).Gap(theme.Space2).DragWindow().Cursor(ui.CursorGrab).
		Background(pal.PopoverFill).Border(theme.PopoverBorderWidth, pal.PopoverEdge).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(theme.Space2).Children(func() {
			ui.Text(c, title).FontSize(theme.FontBody).FontWeight(theme.WeightLabel).
				TextColor(pal.Text).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
			if st.Preview.Source != "" {
				components.Badge(c, components.BadgeOptions{
					Text:    string(st.Preview.Source),
					Variant: components.BadgeNeutral,
					Pill:    true,
				})
			}
		})
		if v.preview != nil {
			ui.Box(c.Key("hud-preview-box")).FillWidth().Grow(1).MinHeight(0).
				Radius(theme.RadiusControl).Background(pal.Inset).Clip().Children(func() {
				ui.Image(c, v.preview).Fill().Fit(ui.Contain).Label("computer-hud-preview-image")
			})
		} else if st.OwnerSessionID != "" {
			ui.Text(c, "会话："+st.OwnerSessionID).FontSize(theme.FontCaption).
				TextColor(pal.Muted).SingleLine().Ellipsis("…").FillWidth()
		}
		ui.Row(c).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
			ui.Text(c, computerStopLabel()).FontSize(theme.FontCaption).TextColor(pal.Muted).Grow(1)
			a.pal = pal
			if st.Revoked {
				if a.settingsAction(c, "computer-global-reset", "解除急停", settingsNeutral, false).Label("computer-global-reset").Clicked() {
					_ = a.computerHost().ResetEmergencyStop()
					a.syncComputerHUD()
				}
			} else {
				if a.settingsAction(c, "computer-global-stop", "停止控制", settingsDanger, st.Stopping).Label("computer-global-stop").Clicked() {
					a.computerHost().EmergencyStop()
				}
			}
		})
	})
}

// UI work has its own cancellation and never supplies a tool grant implicitly.
func (a *App) computerRun(work func(context.Context) (func(*computerPageState), error)) {
	a.computerMu.Lock()
	if a.computerUI.busy {
		a.computerMu.Unlock()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	a.computerUI.busy, a.computerUI.err, a.computerUI.cancel = true, "", cancel
	a.computerMu.Unlock()
	go func() {
		update, err := work(ctx)
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		cancel()
		a.computerWrite(func(v *computerPageState) {
			v.busy, v.cancel = false, nil
			if err != nil {
				v.err = err.Error()
			} else if update != nil {
				update(v)
			}
		})
		a.onMain(a.invalidate)
	}()
}

func (a *App) stopComputer() {
	a.computerMu.Lock()
	if a.computerUI.cancel != nil {
		a.computerUI.cancel()
	}
	a.computerMu.Unlock()
	a.computerHost().EmergencyStop()
}

func (a *App) positionComputerHUD() {
	r := mygo.Screen.DisplayMatching(a.win.Bounds()).WorkArea
	pos := computerHUDOrigin(r)
	a.computerHUD.SetPosition(pos.X, pos.Y)
}

func computerHUDOrigin(area mygo.Rectangle) mygo.Point {
	return mygo.Point{X: area.X + max(0, area.Width-theme.ComputerHUDWidth-int(theme.Space4)), Y: area.Y + int(theme.Space4)}
}

// openMacOSPrivacyPane opens macOS System Settings to the requested TCC pane
// ("accessibility" or "screen") for the drag-to-authorize onboarding flow.
func openMacOSPrivacyPane(pane string) {
	if runtime.GOOS != "darwin" {
		return
	}
	target := "x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility"
	if pane == "screen" {
		target = "x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture"
	}
	_ = exec.Command("open", target).Start()
}

// revealInFinder reveals bundlePath in macOS Finder so the user can drag the
// app icon into System Settings Privacy panes.
func revealInFinder(bundlePath string) {
	if runtime.GOOS != "darwin" || bundlePath == "" {
		return
	}
	_ = exec.Command("open", "-R", bundlePath).Start()
}
