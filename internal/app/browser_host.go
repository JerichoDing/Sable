package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/egoist/mygo"

	"mygo-pilot/internal/browser"
	"mygo-pilot/internal/cdp"
	"mygo-pilot/internal/chat"
	"mygo-pilot/internal/pi"
)

func (a *App) browserHost() *browser.Service {
	a.browserMu.Lock()
	defer a.browserMu.Unlock()
	if a.managedBrowser == nil {
		a.managedBrowser = browser.NewWithFactory(func(ctx context.Context) (browser.Engine, error) {
			if a.win == nil {
				return nil, fmt.Errorf("native browser requires an application window")
			}
			return browser.NewNativeEngine(func(opts mygo.WebViewOptions) (*mygo.WebView, error) { return a.win.NewWebView(opts) }, func(id string) { a.onMain(func() { a.presentNativeBrowser(id) }) }), nil
		}, a.workbench)
		a.managedBrowser.OnChanged = func() { a.onMain(a.invalidate) }
		a.managedBrowser.OnPresented = func(id string) { a.onMain(func() { a.presentNativeBrowser(id); a.invalidate() }) }
	}
	return a.managedBrowser
}

// Capture on the UI thread. User actions have the current conversation's
// ownership; they do not borrow the Agent's active tab selection.
func (a *App) browserUserScope() pi.NativeScope {
	return a.browserScopeForChat(a.chat)
}
func (a *App) browserScopeForChat(ch *chat.Chat) pi.NativeScope {
	scope := pi.NativeScope{SessionID: "user-browser", ProjectRoot: a.projectRoot}
	if ch != nil {
		if root := ch.ProjectRoot(); root != "" {
			scope.ProjectRoot = root
		}
		scope.SessionID = fmt.Sprintf("draft-%p", ch)
		if id := ch.SessionID(); id != "" {
			scope.SessionID = id
		}
	}
	return scope
}
func (a *App) newBrowserTab(ctx context.Context, b BrowserAPI, scope pi.NativeScope) (TabAPI, error) {
	if a.browserOverride != nil {
		return b.NewTab()
	}
	v, err := a.browserHost().NewUserTab(ctx, scope)
	if err != nil {
		return nil, err
	}
	id := v.Tab.ID
	for _, tab := range b.Tabs() {
		if tab.ID() == id {
			return tab, nil
		}
	}
	return nil, fmt.Errorf("created browser tab closed")
}
func (a *App) browserCloseWindow() {
	a.browserRun(func(context.Context) (func(), error) {
		if a.browserOverride != nil {
			a.browserOverride.Close()
		} else {
			a.browserHost().CloseBrowser()
		}
		return func() { a.setActiveTab("") }, nil
	})
}
func (a *App) browserRun(work func(context.Context) (func(), error)) {
	a.browserMu.Lock()
	if a.browserCancel != nil {
		a.browserCancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	a.browserCancel = cancel
	a.browserOperation++
	operation := a.browserOperation
	a.browserMu.Unlock()
	browserStateWrite(func(v *browserPageState) { v.busy = true; v.err = "" })
	go func() {
		update, err := work(ctx)
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		cancel()
		a.onMain(func() {
			a.browserMu.Lock()
			current := operation == a.browserOperation
			if current {
				a.browserCancel = nil
			}
			a.browserMu.Unlock()
			if !current {
				return
			}
			if update != nil && err == nil {
				update()
			}
			browserStateWrite(func(v *browserPageState) {
				v.busy = false
				if errors.Is(err, context.Canceled) {
					v.err = "操作已停止"
				} else if err != nil {
					v.err = err.Error()
				} else {
					v.err = ""
				}
			})
			a.invalidate()
		})
	}()
}
func (a *App) browserStop() {
	a.browserMu.Lock()
	if a.browserCancel != nil {
		a.browserCancel()
	}
	a.browserMu.Unlock()
}
func browserTabAction(ctx context.Context, t TabAPI, action string, args cdp.Operation) (cdp.Result, error) {
	if native, ok := t.(interface {
		Execute(context.Context, string, cdp.Operation) (cdp.Result, error)
	}); ok {
		return native.Execute(ctx, action, args)
	}
	if err := ctx.Err(); err != nil {
		return cdp.Result{}, err
	}
	switch action {
	case "navigate":
		return cdp.Result{}, t.Navigate(args.URL)
	case "present":
		return cdp.Result{}, t.Activate()
	case "extract":
		text, err := t.ExtractText()
		return cdp.Result{Text: text}, err
	}
	return cdp.Result{}, fmt.Errorf("unsupported browser action")
}
