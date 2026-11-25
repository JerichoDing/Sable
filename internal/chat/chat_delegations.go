package chat

import (
	"context"
	"reflect"

	"sable/internal/protocol"
)

// onDelegationUpdate 委派状态迁移（PP-06）：更新缓存并通知 UI 刷新。
func (ch *Chat) onDelegationUpdate(e protocol.Event) {
	if e.Delegation == nil {
		return
	}
	ch.mu.Lock()
	d := *e.Delegation
	for i := range ch.delegations {
		if ch.delegations[i].ID == d.ID {
			ch.delegations[i] = d
			ch.mu.Unlock()
			ch.notifyDelegations()
			return
		}
	}
	ch.delegations = append([]protocol.DelegationInfo{d}, ch.delegations...)
	ch.mu.Unlock()
	ch.notifyDelegations()
}

// Delegations 返回当前缓存快照（UI 看板用；主动刷新走 LoadDelegations）。
func (ch *Chat) Delegations() []protocol.DelegationInfo {
	ch.mu.Lock()
	defer ch.mu.Unlock()
	out := make([]protocol.DelegationInfo, len(ch.delegations))
	copy(out, ch.delegations)
	return out
}

// SetDelegationsForTesting 注入看板缓存（仅测试）。
func (ch *Chat) SetDelegationsForTesting(ds []protocol.DelegationInfo) {
	ch.mu.Lock()
	ch.delegations = ds
	ch.mu.Unlock()
}

// LoadDelegations 主动拉全量看板（进入 Agent 页时）。
func (ch *Chat) LoadDelegations(parentID string) {
	_, _, revision, client := ch.SessionBinding()
	if client == nil {
		return
	}
	go func() {
		res, err := client.ListDelegations(context.Background(), protocol.ListDelegationsRequest{SessionID: parentID})
		if err == nil {
			ch.onMain(func() {
				ch.mu.Lock()
				if ch.closed || revision != ch.sessionRevision {
					ch.mu.Unlock()
					return
				}
				ch.delegations = res.Delegations
				ch.mu.Unlock()
				ch.notifyDelegations()
			})
		}
	}()
}

// ProjectRoot 返回当前项目根（Changes 面板/工作台等 UI 用）。
func (ch *Chat) ProjectRoot() string {
	ch.mu.RLock()
	defer ch.mu.RUnlock()
	return ch.projectRoot
}

// SessionBinding atomically identifies the session and transport used for a
// host-side read. A standalone Chat can be rebound to the same ID between frames.
func (ch *Chat) SessionBinding() (project, session string, revision uint64, client Client) {
	ch.mu.RLock()
	defer ch.mu.RUnlock()
	return ch.projectRoot, ch.sessionID, ch.sessionRevision, ch.client
}

// bindClientLocked invalidates scoped UI reads on the transport transition,
// not on a later frame. Re-preparing a view on the same pointer client leaves
// its cache alone. Non-comparable value clients are conservatively a new binding.
func (ch *Chat) bindClientLocked(c Client) {
	if (c == nil || reflect.ValueOf(c).Comparable()) && c == ch.client {
		return
	}
	ch.client = c
	ch.sessionRevision++
	ch.delegations = nil
}

// A standalone model is reused on a session switch; none of its old delegation
// rows (including their stop actions) belong to the new binding. Caller holds mu.
func (ch *Chat) bindSessionLocked(res protocol.SessionResponse) {
	ch.sessionID = res.SessionID
	ch.sessionModel = orDefault(res.ResolvedModel, ch.model)
	ch.sessionRevision++
	ch.delegations = nil
}

// SetOnDelegations 注入看板刷新回调（App 装配时）。
func (ch *Chat) SetOnDelegations(fn func()) {
	ch.mu.Lock()
	ch.onDelegations = fn
	ch.mu.Unlock()
}

// StopDelegationByID 停止委派（UI 看板按钮；结果经事件流刷新）。
func (ch *Chat) StopDelegationByID(id string) {
	_, _, revision, client := ch.SessionBinding()
	if client == nil {
		return
	}
	go func() {
		if _, err := client.StopDelegation(context.Background(), id); err != nil {
			ch.onMain(func() {
				ch.mu.Lock()
				if ch.closed || ch.sessionRevision != revision {
					ch.mu.Unlock()
					return
				}
				ch.connErr = err.Error()
				ch.mu.Unlock()
				ch.invalidate()
			})
		}
	}()
}

// GetDelegationFull 精读委派全文（UI「全文」展开）。
func (ch *Chat) GetDelegationFull(id string) (string, error) {
	ch.mu.RLock()
	client := ch.client
	ch.mu.RUnlock()
	if client == nil {
		return "", nil
	}
	res, err := client.GetDelegationResults(context.Background(), protocol.GetDelegationResultsRequest{ID: id, Full: true})
	if err != nil {
		return "", err
	}
	return res.FullText, nil
}

// notifyDelegations 触发 UI 回调（onMain）。
func (ch *Chat) notifyDelegations() {
	ch.mu.RLock()
	notify := ch.onDelegations
	ch.mu.RUnlock()
	if notify != nil {
		notify()
	}
}
