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
				a.newBrowserView,
				func(id string) { a.onMain(func() { a.presentNativeBrowser(id) }) },
			), nil
		}, a.workbench)
		a.managedBrowser.OnChanged = func() { a.onMain(a.invalidate) }
		a.managedBrowser.OnPresented = func(id string) { a.onMain(func() { a.presentNativeBrowser(id); a.invalidate() }) }
	}
	return a.managedBrowser
}

// MyGo creates a native WebView with empty bounds until its first layout.
// Size it before the first navigation, including for a quiet/background tab.
// Otherwise a page with autofocus may scroll horizontally and vertically in a
// zero-sized viewport and retain that offset when the user opens the panel.
func (a *App) newBrowserView(ctx context.Context, opts mygo.WebViewOptions) (*mygo.WebView, error) {
	view, err := a.win.NewWebView(opts)
	if err != nil {
		return nil, err
	}
	placed := make(chan struct{})
	a.onMain(func() {
		if ctx.Err() == nil {
			if a.initialBrowserViews == nil {
				a.initialBrowserViews = make(map[*mygo.WebView]chan struct{})
			}
			a.initialBrowserViews[view] = placed
		}
	})
	// An occluded or minimized window may never receive a display frame.
	// MyGo's offscreen content capture flushes pending layout in that case.
	// Discard its pixels; the browser always displays the live native page.
	flushFailed := make(chan error, 1)
	const offscreenLayoutDelay = 250 * time.Millisecond
	flush := time.AfterFunc(offscreenLayoutDelay, func() {
		for range 2 { // commit placement, then read its committed bounds
			select {
			case <-placed:
				return
			case <-ctx.Done():
				return
			default:
			}
			a.win.Invalidate()
			if _, err := a.win.CapturePage(); err != nil {
				flushFailed <- err
				return
			}
		}
	})
	defer flush.Stop()
	select {
	case <-placed:
		return view, nil
	case <-ctx.Done():
		err = ctx.Err()
	case err = <-flushFailed:
	}
	a.onMain(func() {
		delete(a.initialBrowserViews, view)
		view.Destroy()
	})
	return nil, err
}

func (a *App) layoutInitialBrowserViews(c *ui.Context) {
	if len(a.initialBrowserViews) == 0 {
		return
	}
	w, h := c.Size()
	width := min(workspaceWidthPreference(a.workspaceWidth), w)
	height := max(theme.ControlHeightPill, h-topBar(c)-theme.DetailToolbarHeight-2*(theme.ControlHeightPill+2*theme.Space2))
	// A clipped transparent slot establishes real page bounds without showing
	// the page above other content or giving it focus. The platform retains its
	// last frame when unmounted. The visible panel subsequently owns layout.
	ui.Box(c.Key("initial-browser-layout")).Absolute().Top(0).Left(0).Size(theme.BorderHairline, theme.BorderHairline).
		Clip().Opacity(0).AccessHidden(true).Children(func() {
		for view, placed := range a.initialBrowserViews {
			el := ui.WebView(c.Key(view), view).Absolute().Left(0).Top(0).Size(width, height).Disabled(true)
			if bounds := el.Bounds(); bounds.W > 0 && bounds.H > 0 {
				delete(a.initialBrowserViews, view)
				close(placed)
			}
		}
	})
	// Bounds become available on the build after the placement was committed.
	c.Invalidate()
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

func (a *App) browserCloseWindow() {
	if a.managedBrowser != nil {
		a.managedBrowser.CloseBrowser()
	}
	a.invalidate()
}

// browserOpenURL opens raw URL in the current conversation's right-side Browser
// dock panel (replacing the legacy standalone browser page).
func (a *App) browserOpenURL(raw string) {
	url := strings.TrimSpace(raw)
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
	a.submitDockBrowserAddress(tab)
}

// browserQuietPreviewOverlay renders the Quiet Mode floating browser thumbnail
// in the top-right corner of the Chat workspace whenever the Agent has an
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
}

// quietBrowserHasActiveTabs reports whether the managed browser has any open tabs.
func (a *App) quietBrowserHasActiveTabs() bool {
	if a.managedBrowser == nil {
		return false
	}
	return a.managedBrowser.Existing() != nil
}
