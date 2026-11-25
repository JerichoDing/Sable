package browser

import (
	"context"
	"fmt"
	"github.com/egoist/mygo"
	"mygo-pilot/internal/protocol"
	"time"
)

func (s *Service) nativeTab(id string) (*session, Tab, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	owner := s.sessions[s.tabScopes[id].SessionID]
	if owner == nil || s.closed {
		return nil, nil, fmt.Errorf("tab owner unavailable")
	}
	tab := owner.tabs[id]
	if tab == nil {
		return nil, nil, fmt.Errorf("tab unavailable")
	}
	return owner, tab, nil
}

type PageState struct {
	Tab                 protocol.BrowserTab
	CanBack, CanForward bool
	Loading             bool
	Error               string
}

func (s *Service) NativeView(id string) *mygo.WebView {
	_, tab, err := s.nativeTab(id)
	if err != nil {
		return nil
	}
	if t, ok := tab.(*NativeTab); ok && !t.CachedMetadata().Closed {
		return t.view
	}
	return nil
}
func (s *Service) PageState(id string) PageState {
	_, tab, err := s.nativeTab(id)
	if err != nil {
		return PageState{}
	}
	if t, ok := tab.(*NativeTab); ok {
		return t.State()
	}
	return PageState{Tab: tab.CachedMetadata()}
}
func (s *Service) openPopup(parentID, raw string) {
	s.mu.Lock()
	scope, ok := s.tabScopes[parentID]
	s.mu.Unlock()
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// A popup inherits its opener's authenticated owner, not the focused chat.
	r, err := s.NewUserTab(ctx, scope)
	if err != nil || r.Tab == nil {
		return
	}
	id := r.Tab.ID
	if _, err = s.UserOperation(ctx, id, "navigate", protocol.BrowserOperation{URL: raw}); err != nil {
		_, _ = s.UserOperation(context.Background(), id, "close", protocol.BrowserOperation{})
		return
	}
	if s.OnPresented != nil {
		s.OnPresented(id)
	}
}
