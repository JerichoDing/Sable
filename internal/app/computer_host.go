package app

import (
	"context"
	"fmt"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/computer"
	"mygo-pilot/internal/pi"
	"mygo-pilot/internal/theme"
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
		a.desktop = computer.New(computer.NewNative())
		a.desktop.OnChanged = func() { a.onMain(func() { a.syncComputerHUD(); a.invalidate() }) }
		a.desktop.OnControlStart = a.presentComputerHUD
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

// The native stop panel is independent of the main window, including when the
// latter is hidden/minimized. A failed shortcut registration disables grants.
func (a *App) setupComputerStop() {
	host := a.computerHost()
	err := mygo.GlobalShortcut.Register(computerStopShortcut(), func() { a.stopComputer() })
	if err != nil {
		a.computerWrite(func(v *computerPageState) { v.err = "停止快捷键注册失败：" + err.Error() })
	}
	host.SetStopShortcutReady(err == nil)
	mygo.Screen.OnDisplaysChanged(func() {
		a.onMain(func() {
			if a.computerHUD != nil && a.computerHUD.IsVisible() {
				a.positionComputerHUD()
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
			a.computerHUD = mygo.NewWindow(mygo.WindowOptions{
				Title: "Sable · 电脑控制", Width: theme.ComputerHUDWidth, Height: theme.ComputerHUDHeight,
				Panel: true, Hidden: true, Frameless: true, DisableResize: true, DisableMinimize: true,
				DisableMaximize: true, Content: ui.View(a.computerHUDView),
			})
			a.computerHUD.OnClose(func(e *mygo.CloseEvent) {
				if !quitting {
					e.PreventDefault()
					a.computerHost().Stop()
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
	if st.OwnerSessionID == "" && !st.Stopping && st.Error == "" {
		a.computerHUD.Hide()
	} else {
		a.computerHUD.Update(func() {})
	}
}
func (a *App) computerHUDView(c *ui.Context) {
	pal := theme.PaletteFor(c.Theme())
	st := a.computerHost().Status("")
	title := "电脑控制中"
	if st.Stopping {
		title = "正在停止电脑控制…"
	}
	if st.Error != "" {
		title = "输入释放失败，请重试停止"
	}
	ui.Column(c).Fill().Padding(theme.Space3).Gap(theme.Space2).Background(pal.PopoverFill).Border(theme.PopoverBorderWidth, pal.PopoverEdge).Children(func() {
		ui.Text(c, title).FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(pal.Text)
		target := "正在释放输入"
		if st.Target != nil {
			target = st.Target.Name
		}
		ui.Text(c, "会话："+st.OwnerSessionID).FontSize(theme.FontCaption).TextColor(pal.Muted).SingleLine().Ellipsis("…").FillWidth()
		ui.Text(c, target).FontSize(theme.FontCaption).TextColor(pal.Muted).SingleLine().Ellipsis("…").FillWidth()
		ui.Row(c).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
			ui.Text(c, computerStopLabel()).FontSize(theme.FontCaption).TextColor(pal.Muted).Grow(1)
			a.pal = pal
			if a.settingsAction(c, "computer-global-stop", "停止控制", settingsDanger, st.Stopping).Label("computer-global-stop").Clicked() {
				a.computerHost().Stop()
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
	a.computerHost().Stop()
}

func (a *App) positionComputerHUD() {
	r := mygo.Screen.PrimaryDisplay().WorkArea
	a.computerHUD.SetPosition(r.X+r.Width-theme.ComputerHUDWidth-int(theme.Space4), r.Y+r.Height-theme.ComputerHUDHeight-int(theme.Space4))
}
