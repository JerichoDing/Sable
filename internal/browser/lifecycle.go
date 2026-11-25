package browser

import (
	"slices"
	"time"
)

const (
	// MaxBrowserTabs caps total managed tabs via LRU eviction.
	// Retained tabs, active tabs, agent tabs, and in-flight tabs are never evicted.
	MaxBrowserTabs = 20

	// MaxBackgroundSessions caps idle background sessions via LRU eviction.
	MaxBackgroundSessions = 8
)

type tabRecord struct {
	id               string
	sessionID        string
	tab              Tab
	opGate           chan struct{}
	retained         bool
	openedByAgent    bool
	openedByPopup    bool
	localPreviewPath string
	lastUsed         time.Time
	inFlight         int
}

func (r *tabRecord) metadata() TabMetadata {
	meta := r.tab.CachedMetadata()
	meta.Retained = r.retained
	meta.OpenedByAgent = r.openedByAgent
	meta.OpenedByPopup = r.openedByPopup
	meta.LocalPreviewPath = r.localPreviewPath
	return meta
}

// RetainedTabs returns open retained tabs (draft tabs with Retained == false are
// excluded so Quiet Mode browsing never pollutes the visible tab bar).
// Pass sessionID == "" to list retained tabs across all sessions.
func (s *Service) RetainedTabs(sessionID string) []TabMetadata {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]TabMetadata, 0)
	for _, rec := range s.tabRecords {
		if sessionID != "" && rec.sessionID != sessionID {
			continue
		}
		meta := rec.metadata()
		if meta.Closed || !meta.Retained {
			continue
		}
		out = append(out, meta)
	}
	sortTabMetadata(out)
	return out
}

// DraftTabs returns open Quiet Mode draft tabs (Retained == false) for sessionID.
// Pass sessionID == "" to list draft tabs across all sessions.
func (s *Service) DraftTabs(sessionID string) []TabMetadata {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]TabMetadata, 0)
	for _, rec := range s.tabRecords {
		if sessionID != "" && rec.sessionID != sessionID {
			continue
		}
		meta := rec.metadata()
		if meta.Closed || meta.Retained {
			continue
		}
		out = append(out, meta)
	}
	sortTabMetadata(out)
	return out
}

// AllSessionTabs returns all non-closed tabs (retained and draft) owned by sessionID.
func (s *Service) AllSessionTabs(sessionID string) []TabMetadata {
	s.mu.Lock()
	defer s.mu.Unlock()
	owner := s.sessions[sessionID]
	if owner == nil {
		return []TabMetadata{}
	}
	out := make([]TabMetadata, 0, len(owner.tabs))
	for _, rec := range owner.tabs {
		meta := rec.metadata()
		if meta.Closed {
			continue
		}
		out = append(out, meta)
	}
	sortTabMetadata(out)
	return out
}

// MarkRetained permanently promotes a tab from Quiet Mode draft to retained.
func (s *Service) MarkRetained(tabID string) bool {
	s.mu.Lock()
	rec := s.tabRecords[tabID]
	if rec == nil || rec.tab.CachedMetadata().Closed {
		s.mu.Unlock()
		return false
	}
	wasRetained := rec.retained
	rec.retained = true
	rec.lastUsed = s.now()
	s.mu.Unlock()
	if !wasRetained && s.OnChanged != nil {
		s.OnChanged()
	}
	return true
}

// ReclaimDraftTabs is triggered on runFinished to safely close all non-retained
// draft tabs in sessionID except the session's current agentTabId and any tab
// with an in-flight operation. Returns the number of reclaimed tabs.
func (s *Service) ReclaimDraftTabs(sessionID string) int {
	var toClose []Tab
	var previewsToClose []*preview

	s.mu.Lock()
	owner := s.sessions[sessionID]
	if owner != nil {
		for id, rec := range owner.tabs {
			if rec.retained || id == owner.agentTabID || rec.inFlight > 0 {
				continue
			}
			if rec.tab.CachedMetadata().Closed {
				continue
			}
			toClose = append(toClose, rec.tab)
			if p := s.previews[id]; p != nil {
				previewsToClose = append(previewsToClose, p)
				delete(s.previews, id)
			}
			s.appendTraceLocked(TraceEntry{
				Kind:      "lifecycle",
				SessionID: sessionID,
				TabID:     id,
				Action:    "reclaim_draft",
				At:        s.now(),
			})
		}
	}
	s.mu.Unlock()

	for _, p := range previewsToClose {
		p.close()
	}
	for _, t := range toClose {
		_ = t.Close()
	}
	if len(toClose) > 0 && s.OnChanged != nil {
		s.OnChanged()
	}
	return len(toClose)
}

// FindReusablePreviewTab searches sessionID for an open tab that was opened
// for the exact same canonical local preview path.
func (s *Service) FindReusablePreviewTab(sessionID, canonicalPath string) (Tab, bool) {
	if canonicalPath == "" {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.findReusablePreviewTabLocked(sessionID, canonicalPath)
}

func (s *Service) findReusablePreviewTabLocked(sessionID, canonicalPath string) (Tab, bool) {
	owner := s.sessions[sessionID]
	if owner == nil || canonicalPath == "" {
		return nil, false
	}
	var best *tabRecord
	for _, rec := range owner.tabs {
		if rec.localPreviewPath == canonicalPath && !rec.tab.CachedMetadata().Closed {
			if best == nil || rec.lastUsed.After(best.lastUsed) {
				best = rec
			}
		}
	}
	if best == nil {
		return nil, false
	}
	return best.tab, true
}

// enforceTabLRULocked collects excess evictable draft tabs when total open tabs
// exceed MaxBrowserTabs (20). Retained, active, agentTabId, and in-flight tabs
// are strictly protected from eviction.
func (s *Service) enforceTabLRULocked() ([]Tab, []*preview) {
	openCount := 0
	var candidates []*tabRecord
	for _, rec := range s.tabRecords {
		if rec.tab.CachedMetadata().Closed {
			continue
		}
		openCount++
		owner := s.sessions[rec.sessionID]
		isProtected := rec.retained || rec.inFlight > 0
		if owner != nil && (rec.id == owner.active || rec.id == owner.agentTabID) {
			isProtected = true
		}
		if !isProtected {
			candidates = append(candidates, rec)
		}
	}
	if openCount <= MaxBrowserTabs || len(candidates) == 0 {
		return nil, nil
	}
	slices.SortFunc(candidates, func(a, b *tabRecord) int {
		if a.lastUsed.Before(b.lastUsed) {
			return -1
		}
		if a.lastUsed.After(b.lastUsed) {
			return 1
		}
		if a.id < b.id {
			return -1
		}
		if a.id > b.id {
			return 1
		}
		return 0
	})
	excess := openCount - MaxBrowserTabs
	if excess > len(candidates) {
		excess = len(candidates)
	}
	toClose := make([]Tab, 0, excess)
	var previews []*preview
	for _, rec := range candidates[:excess] {
		toClose = append(toClose, rec.tab)
		if p := s.previews[rec.id]; p != nil {
			previews = append(previews, p)
			delete(s.previews, rec.id)
		}
		s.appendTraceLocked(TraceEntry{
			Kind:      "lifecycle",
			SessionID: rec.sessionID,
			TabID:     rec.id,
			Action:    "evict_tab_lru",
			At:        s.now(),
		})
	}
	return toClose, previews
}

// enforceBackgroundSessionLRULocked evicts oldest idle background sessions when
// there are more than MaxBackgroundSessions (8) background sessions.
// A session is background-evictable if it is not the current activeSessionID,
// has no retained open tabs, and has no in-flight operations.
func (s *Service) enforceBackgroundSessionLRULocked(currentSessionID string) ([]Tab, []*preview) {
	type bgEntry struct {
		id       string
		sess     *session
		lastUsed time.Time
	}
	var bg []bgEntry
	for id, sess := range s.sessions {
		if id == currentSessionID || id == s.foregroundSession {
			continue
		}
		hasRetained := false
		hasInFlight := false
		for _, rec := range sess.tabs {
			if rec.inFlight > 0 {
				hasInFlight = true
				break
			}
			if rec.retained && !rec.tab.CachedMetadata().Closed {
				hasRetained = true
				break
			}
		}
		if hasRetained || hasInFlight {
			continue
		}
		bg = append(bg, bgEntry{id: id, sess: sess, lastUsed: sess.lastUsed})
	}
	if len(bg) <= MaxBackgroundSessions {
		return nil, nil
	}
	slices.SortFunc(bg, func(a, b bgEntry) int {
		if a.lastUsed.Before(b.lastUsed) {
			return -1
		}
		if a.lastUsed.After(b.lastUsed) {
			return 1
		}
		if a.id < b.id {
			return -1
		}
		if a.id > b.id {
			return 1
		}
		return 0
	})
	excess := len(bg) - MaxBackgroundSessions
	var toClose []Tab
	var previews []*preview
	for _, entry := range bg[:excess] {
		for tabID, rec := range entry.sess.tabs {
			if !rec.tab.CachedMetadata().Closed {
				toClose = append(toClose, rec.tab)
			}
			if p := s.previews[tabID]; p != nil {
				previews = append(previews, p)
				delete(s.previews, tabID)
			}
			delete(s.tabRecords, tabID)
			delete(s.tabScopes, tabID)
		}
		delete(s.sessions, entry.id)
		s.appendTraceLocked(TraceEntry{
			Kind:      "lifecycle",
			SessionID: entry.id,
			Action:    "evict_background_session_lru",
			At:        s.now(),
		})
	}
	return toClose, previews
}

func sortTabMetadata(tabs []TabMetadata) {
	slices.SortFunc(tabs, func(a, b TabMetadata) int {
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
}
