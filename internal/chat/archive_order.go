package chat

import "context"

// Track acceptance on the UI thread; channel closure publishes the completed
// RPC to operations that were initiated later for the same session.
func (m *Manager) trackPromptAcceptance(id string) (chan struct{}, <-chan struct{}) {
	if m.promptAcceptance == nil {
		m.promptAcceptance = make(map[string]map[chan struct{}]struct{})
	}
	if m.promptAcceptance[id] == nil {
		m.promptAcceptance[id] = make(map[chan struct{}]struct{})
	}
	accepted := make(chan struct{})
	m.promptAcceptance[id][accepted] = struct{}{}
	return accepted, m.archiveAcceptance[id]
}

func (m *Manager) finishPromptAcceptance(id string, accepted chan struct{}) {
	close(accepted)
	m.dispatch(func() {
		pending := m.promptAcceptance[id]
		delete(pending, accepted)
		if len(pending) == 0 {
			delete(m.promptAcceptance, id)
		}
	})
}

func (m *Manager) trackArchiveAcceptance(id string) (chan struct{}, []chan struct{}) {
	if m.archiveAcceptance == nil {
		m.archiveAcceptance = make(map[string]chan struct{})
	}
	done := make(chan struct{})
	m.archiveAcceptance[id] = done
	var pending []chan struct{}
	for accepted := range m.promptAcceptance[id] {
		pending = append(pending, accepted)
	}
	return done, pending
}

func (m *Manager) forgetArchiveAcceptance(id string, done chan struct{}) {
	if m.archiveAcceptance[id] == done {
		delete(m.archiveAcceptance, id)
	}
}

func waitArchiveAcceptance(ctx context.Context, done <-chan struct{}) error {
	if done == nil {
		return nil
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
