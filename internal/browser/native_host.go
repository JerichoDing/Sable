package browser

import (
	"context"
	"fmt"
	"time"

	"github.com/egoist/mygo"
	"sable/internal/protocol"
)

func (s *Service) nativeTab(id string) (*session, *tabRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, nil, fmt.Errorf("tab owner unavailable")
	}
	rec := s.tabRecords[id]
	if rec == nil {
		return nil, nil, fmt.Errorf("tab unavailable")
	}
	owner := s.sessions[rec.sessionID]
	if owner == nil {
		return nil, nil, fmt.Errorf("tab owner unavailable")
	}
	return owner, rec, nil
}

// PageState is the native UI snapshot for a managed tab.
// Tab remains protocol.BrowserTab to stay compatible with existing app UI callers;
// Quiet Mode lifecycle fields are exposed alongside it.
type PageState struct {
	Tab                 protocol.BrowserTab
	CanBack, CanForward bool
	Loading             bool
	Error               string
	Retained            bool
	OpenedByAgent       bool
	OpenedByPopup       bool
	LocalPreviewPath    string
}

// NativeView returns the underlying MyGo WebView for mounting inside ui.WebView
// (either in the visible panel or the Quiet Mode 1x1 Clip background dock).
// mygo adapter boundary: exposes *mygo.WebView only to native UI host code.
func (s *Service) NativeView(id string) *mygo.WebView {
	_, rec, err := s.nativeTab(id)
	if err != nil {
		return nil
	}
	if t, ok := rec.tab.(*NativeTab); ok && !t.CachedMetadata().Closed {
		return t.view
	}
	return nil
}

func (s *Service) PageState(id string) PageState {
	_, rec, err := s.nativeTab(id)
	if err != nil {
		return PageState{}
	}
	s.mu.Lock()
	retained := rec.retained
	openedByAgent := rec.openedByAgent
	openedByPopup := rec.openedByPopup
	localPreviewPath := rec.localPreviewPath
	s.mu.Unlock()

	if t, ok := rec.tab.(*NativeTab); ok {
		st := t.State()
		st.Retained = retained
		st.OpenedByAgent = openedByAgent
		st.OpenedByPopup = openedByPopup
		st.LocalPreviewPath = localPreviewPath
		return st
	}
	meta := rec.tab.CachedMetadata()
	return PageState{
		Tab:              meta.ToProtocol(),
		CanBack:          meta.CanGoBack,
		CanForward:       meta.CanGoForward,
		Loading:          meta.Loading,
		Retained:         retained,
		OpenedByAgent:    openedByAgent,
		OpenedByPopup:    openedByPopup,
		LocalPreviewPath: localPreviewPath,
	}
}

// CapturePreview captures a cached/scaled 640x400 Quiet Mode thumbnail for tabID.
func (s *Service) CapturePreview(ctx context.Context, tabID string) (PreviewFrame, error) {
	_, rec, err := s.nativeTab(tabID)
	if err != nil {
		return PreviewFrame{}, err
	}
	return s.previewCapturer.Capture(ctx, rec.tab)
}

// openPopup handles WKWebView window.open / target="_blank" requests.
// A popup inherits its opener's authenticated session scope AND retained status
// (Quiet Mode draft popups remain draft and do not force-open the right panel).
func (s *Service) openPopup(parentID, raw string) {
	s.mu.Lock()
	scope, ok := s.tabScopes[parentID]
	parentRec := s.tabRecords[parentID]
	parentRetained := false
	if parentRec != nil {
		parentRetained = parentRec.retained
	}
	s.mu.Unlock()
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	res, err := s.createManagedTab(ctx, scope, parentRetained, false, true, raw)
	if err != nil || res.Tab == nil {
		return
	}
	s.mu.Lock()
	s.appendTraceLocked(TraceEntry{
		Kind:      "popup",
		SessionID: scope.SessionID,
		TabID:     res.Tab.ID,
		Action:    "popup_open",
		Detail:    fmt.Sprintf("opener=%s retained=%v", parentID, parentRetained),
		At:        s.now(),
	})
	s.mu.Unlock()

	if parentRetained && s.OnPresented != nil {
		s.OnPresented(res.Tab.ID)
	}
}
