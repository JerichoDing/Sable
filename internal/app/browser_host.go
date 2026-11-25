package app

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"sable/internal/browser"
	bizcomponents "sable/internal/business/components"
	"sable/internal/chat"
	"sable/internal/pi"
	"sable/internal/theme"
)

// browserQuietPreviewState holds cached preview thumbnail metadata for the
// Quiet Mode floating preview card on the Chat page.
type browserQuietPreviewState struct {
	mu          sync.Mutex
	tabID       string
	url         string
	title       string
	bitmap      *ui.Bitmap
	capturedAt  time.Time
	capturingID string
	dismissedID string
	err         string
}

var (
	browserDraft   string
	browserQuietUI browserQuietPreviewState
)

func (a *App) browserHost() *browser.Service {
	a.browserMu.Lock()
	defer a.browserMu.Unlock()
	if a.managedBrowser == nil {
		// mygo adapter boundary: isolate mygo.Window.NewWebView (WKWebView native
		// quiet-mode container) behind browser.NewNativeEngine so higher-level
		// browser session/lifecycle logic stays independent of mygo version details.
		a.managedBrowser = browser.NewWithFactory(func(ctx context.Context) (browser.Engine, error) {
			if a.win == nil {
				return nil, fmt.Errorf("native browser requires an application window")
			}
			return browser.NewNativeEngine(
				func(opts mygo.WebViewOptions) (*mygo.WebView, error) { return a.win.NewWebView(opts) },
				func(id string) { a.onMain(func() { a.presentNativeBrowser(id) }) },
			), nil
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

func (a *App) setActiveTab(id string) {
	a.activeBrowserTab = id
}

func (a *App) browserCloseWindow() {
	if a.managedBrowser != nil {
		a.managedBrowser.CloseBrowser()
	}
	a.setActiveTab("")
	a.invalidate()
}

// browserOpenURL opens raw URL in the current conversation's right-side Browser
// dock panel (replacing the legacy standalone browser page).
func (a *App) browserOpenURL(raw string) {
	url := browserAddress(raw)
	if url == "" || a.chat == nil {
		return
	}
	a.settingsOpen = false
	a.nav = "chat"
	a.openConversationDock(a.chat, "browser")
	d := a.conversationDocks[a.chat]
	if d == nil || d.active < 0 || d.active >= len(d.tabs) {
		return
	}
	tab := d.tabs[d.active]
	if tab == nil || tab.browser == nil {
		return
	}
	tab.browser.draft = url
	if tab.browser.id != "" {
		a.dockBrowserAction(tab, "navigate", url)
	} else {
		// Tab is still starting; enqueue navigation once NewUserTab finishes.
		p := tab.browser
		a.launchWorkspaceIO(func() func() {
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				if p.closed {
					return nil
				}
				if p.id != "" {
					return func() {
						if !p.closed && p.id != "" {
							a.dockBrowserAction(tab, "navigate", url)
						}
					}
				}
				time.Sleep(50 * time.Millisecond)
			}
			return nil
		})
	}
}

// browserQuietPreviewOverlay renders the Quiet Mode floating browser thumbnail
// in the bottom-right corner of the Chat workspace whenever the Agent has an
// active background browser tab for the current conversation and the dock
// Browser tab is not already open.
func (a *App) browserQuietPreviewOverlay(c *ui.Context, ch *chat.Chat) {
	if ch == nil || a.managedBrowser == nil {
		return
	}
	if d := a.currentDock(); d != nil {
		return
	}
	scope := a.browserScopeForChat(ch)
	tabs := a.managedBrowser.AllSessionTabs(scope.SessionID)
	var candidate *browser.TabMetadata
	for i := range tabs {
		t := &tabs[i]
		if t.Closed || !t.OpenedByAgent {
			continue
		}
		candidate = t
		if !t.Retained {
			break
		}
	}
	if candidate == nil {
		return
	}

	browserQuietUI.mu.Lock()
	if browserQuietUI.dismissedID == candidate.ID {
		browserQuietUI.mu.Unlock()
		return
	}
	needCapture := browserQuietUI.capturingID != candidate.ID &&
		(browserQuietUI.tabID != candidate.ID ||
			browserQuietUI.url != candidate.URL ||
			time.Since(browserQuietUI.capturedAt) > 2*time.Second)
	var bmp *ui.Bitmap
	if browserQuietUI.tabID == candidate.ID {
		bmp = browserQuietUI.bitmap
	}
	if needCapture {
		browserQuietUI.capturingID = candidate.ID
	}
	browserQuietUI.mu.Unlock()

	if needCapture {
		tabID := candidate.ID
		tabURL := candidate.URL
		tabTitle := candidate.Title
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), browser.PreviewCaptureTimeout)
			defer cancel()
			frame, err := a.managedBrowser.CapturePreview(ctx, tabID)
			browserQuietUI.mu.Lock()
			if browserQuietUI.capturingID == tabID {
				browserQuietUI.capturingID = ""
			}
			if err == nil {
				browserQuietUI.tabID = tabID
				browserQuietUI.url = tabURL
				browserQuietUI.title = tabTitle
				browserQuietUI.bitmap = frame.Bitmap
				browserQuietUI.capturedAt = frame.CapturedAt
				browserQuietUI.err = ""
			} else {
				browserQuietUI.err = err.Error()
			}
			browserQuietUI.mu.Unlock()
			a.onMain(a.invalidate)
		}()
	}

	ctrl := a.managedBrowser.Control(candidate.ID)
	tabID := candidate.ID
	title := strings.TrimSpace(candidate.Title)
	if title == "" {
		title = candidate.URL
	}
	ui.Box(c.Key("browser-quiet-preview-wrap")).Absolute().Right(theme.Space4).Bottom(theme.Space4).Children(func() {
		statusLabel := ""
		if len(tabs) > 1 {
			statusLabel = fmt.Sprintf("%d 个标签页", len(tabs))
		}
		bizcomponents.BrowserPreview(c, bizcomponents.BrowserPreviewProps{
			Model: bizcomponents.BrowserPreviewModel{
				Key:         "quiet-browser-" + tabID,
				Title:       title,
				URL:         candidate.URL,
				Active:      ctrl.AgentRunning,
				QuietMode:   !candidate.Retained,
				Loading:     ctrl.AgentRunning,
				Thumbnail:   bmp,
				StatusLabel: statusLabel,
			},
			Sound: a.clickAudioService(),
			OnOpenDock: func() {
				a.managedBrowser.MarkRetained(tabID)
				a.presentNativeBrowser(tabID)
			},
			OnClose: func() {
				browserQuietUI.mu.Lock()
				browserQuietUI.dismissedID = tabID
				browserQuietUI.mu.Unlock()
				a.invalidate()
			},
		})
	})
}

// quietBrowserHasActiveTabs reports whether the managed browser has any open tabs.
func (a *App) quietBrowserHasActiveTabs() bool {
	if a.managedBrowser == nil {
		return false
	}
	return a.managedBrowser.Existing() != nil
}
