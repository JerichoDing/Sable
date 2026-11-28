package chat

import (
	"context"
	"fmt"
	"time"

	"github.com/egoist/mygo"
	"sable/internal/protocol"
)

// Attach 记录窗口引用并异步连接 sidecar；连接成功后建首个会话。
func (ch *Chat) Attach(win *mygo.Window, projectRoot string) {
	ch.win = win
	ch.mu.Lock()
	ch.projectRoot = projectRoot
	ch.mu.Unlock()
	go ch.connect(projectRoot)
}

// AttachClient 注入既有连接（App 层共享单连接的多 Chat 场景，
// R-M2.6）：不建新 sidecar 进程，直接复用；事件循环过滤本会话。
func (ch *Chat) AttachClient(win *mygo.Window, projectRoot string, c Client) {
	ch.win = win
	ch.mu.Lock()
	ch.projectRoot = projectRoot
	ch.bindClientLocked(c)
	ch.connecting = false
	ch.mu.Unlock()
	h := eventHubFor(c)
	if h != nil {
		go ch.eventLoopSubscription(h.subscribe(ch), c)
	}
	ch.NewSession()
	ch.refreshSessions()
}

func (ch *Chat) connect(projectRoot string) {
	ctx := context.Background()
	// singleflight：connecting 在 mu 内 test-and-set；Attach、
	// RetryConnect 与断连自愈并发触发时同一时刻只有一条序列在飞，
	// 后来者直接返回。closed（应用退出）也在此拦截。
	ch.mu.Lock()
	if ch.closed || ch.connecting {
		ch.mu.Unlock()
		return
	}
	ch.connecting = true
	ch.mu.Unlock()
	ch.invalidate()

	var lastErr error
	for attempt := 0; attempt <= len(connectBackoff); attempt++ {
		if attempt > 0 {
			time.Sleep(connectBackoff[attempt-1]) // 退避；期间保持 connecting=true
			ch.mu.RLock()
			stop := ch.closed || ch.client != nil
			ch.mu.RUnlock()
			if stop { // 已关闭，或 AttachClient 已注入共享连接：让位
				ch.mu.Lock()
				ch.connecting = false
				ch.mu.Unlock()
				return
			}
		}
		c, err := dial(ctx)
		if err == nil {
			ch.onConnected(c)
			return
		}
		lastErr = err
	}
	ch.mu.Lock()
	ch.connecting = false
	ch.connErr = fmt.Sprintf("%v（已自动重试 %d 次）", lastErr, len(connectBackoff))
	ch.mu.Unlock()
	ch.invalidate()
}

// onConnected 是连接成功路径（首连与重试成功共用）：置 client/owner、
// 清空 connErr（成功即清除历史错误）、起事件循环并补建首个会话
// （sessions 为空时 NewSession 兑底也在此生效）。
func (ch *Chat) onConnected(c Client) {
	ch.mu.Lock()
	if ch.closed || !ch.connecting {
		// 拨号期间归属被改变（Close，或 AttachClient 注入共享连接）：
		// 弃用冗余拨号结果并回收 sidecar 进程，不覆盖现有状态。
		ch.mu.Unlock()
		_ = c.Close()
		return
	}
	ch.bindClientLocked(c)
	ch.connecting = false
	ch.connErr = ""
	ch.owner = true
	ch.mu.Unlock()
	h := eventHubFor(c)
	if h != nil {
		go ch.eventLoopSubscription(h.subscribe(ch), c)
	}

	ch.NewSession() // 首个会话
	ch.refreshSessions()
}

// ensureFileIndex 懒构建文件索引。
func (ch *Chat) ensureFileIndex() {
	if ch.files == nil && ch.projectRoot != "" {
		ch.files = buildFileIndex(ch.projectRoot)
	}
}

// ConnErr 返回连接失败的终态错误（重试耗尽后非空；成功连接会被
// 清空）。侧栏状态行据此区分「连接中」与「连接失败」。
func (ch *Chat) ConnErr() string {
	ch.mu.RLock()
	defer ch.mu.RUnlock()
	return ch.connErr
}

// RetryConnect 手动重连入口（连接失败时 UI 的"重连"按钮）：每次
// 调用从头开始完整的退避重试序列（重试计数随新序列重置）。幂等
// ——已连接、序列在飞或已 Close 时直接返回；connect 的 singleflight
// 兑底并发窗口（两个 RetryConnect 同时过检只出一条序列）。
func (ch *Chat) RetryConnect() {
	if ch.manager != nil {
		if ch.manager.Client() == nil {
			ch.manager.Connect()
		} else {
			ch.manager.prepare(ch)
		}
		return
	}
	ch.mu.RLock()
	c, connecting := ch.client, ch.connecting
	ch.mu.RUnlock()
	if c != nil || connecting {
		return
	}
	if ch.projectRoot == "" {
		return
	}
	go ch.connect(ch.projectRoot)
}

// ---------------------------------------------------------------------------
// 事件循环与状态机
// ---------------------------------------------------------------------------

// eventLoop 消费事件流并在主线程更新消息（16ms 合帧）。
func (ch *Chat) eventLoop(c Client) {
	h := eventHubFor(c)
	if h != nil {
		ch.eventLoopSubscription(h.subscribe(ch), c)
		return
	}
	// Non-comparable test clients cannot be keyed in a shared hub.
	if c.Events() == nil {
		return
	}
	events := make(chan protocol.Event)
	go func() {
		for e := range c.Events() {
			events <- e
		}
		close(events)
	}()
	ch.eventLoopSubscription(&eventSubscription{events: events, done: make(chan struct{})}, c)
}

func (ch *Chat) eventLoopSubscription(sub *eventSubscription, c Client) {
	var dirty bool
	flush := func() { dirty = false; ch.invalidate() }

	for {
		var e protocol.Event
		select {
		case <-sub.done:
			return
		case next, ok := <-sub.events:
			if !ok {
				ch.onDisconnect(c)
				return
			}
			e = next
		}
		if e.SessionID != ch.currentSessionID() {
			continue // 其它会话的事件（多会话恢复场景 R-M1.5 路由）
		}
		ch.handleEvent(e)
		if !dirty {
			dirty = true
			ch.onMain(func() { flush() })
			time.Sleep(16 * time.Millisecond)
		}
	}

}

// handleEvent mutates one conversation; Manager invokes it on the UI dispatcher.
func (ch *Chat) handleEvent(e protocol.Event) {
	switch e.Type {
	case protocol.EventMessageStart:
		ch.onMessageStart(e)
	case protocol.EventMessageDelta:
		ch.onDelta(e)
	case protocol.EventThinkingDelta:
		ch.onThinking(e)
	case protocol.EventToolStart:
		ch.onToolStart(e)
	case protocol.EventToolUpdate:
		ch.onToolUpdate(e)
	case protocol.EventToolEnd:
		ch.onToolEnd(e)
	case protocol.EventMessageEnd:
		ch.onMessageEnd(e)
	case protocol.EventPermissionRequest:
		ch.onPermissionRequest(e)
	case protocol.EventQuestionRequest:
		ch.onQuestionRequest(e)
	case protocol.EventAgentEnd:
		ch.onAgentEnd(e)
	case protocol.EventSessionTitleChanged:
		ch.refreshSessionsAsync()
	case protocol.EventSessionEnd:
		ch.onSessionEnd(e)
	case protocol.EventCompactionStart:
		ch.onCompactionStart(e)
	case protocol.EventCompactionEnd:
		ch.onCompactionEnd(e)
	case protocol.EventThinkingLevelChanged:
		ch.thinkingLevel = e.ThinkingLevel
	case protocol.EventQueueUpdate:
		ch.queueSteering = max(0, e.Steering)
		ch.queueFollowUp = max(0, e.FollowUp)
	case protocol.EventSkillActivated:
		ch.onSkillActivated(e)
	default:
		return // agent-start 暂不驱动 UI
	}
}

// onDisconnect 处理事件流终结：client 一致性检查防旧连接的残留
// 事件循环误清新连接（重连就位后旧循环才退出的窗口）；closed 时
// 不写 connErr（退出中不闪错误态）。
func (ch *Chat) onDisconnect(c Client) {
	ch.mu.Lock()
	if ch.client != c {
		ch.mu.Unlock()
		return
	}
	reconnect := ch.owner && !ch.closed && ch.projectRoot != ""
	ch.bindClientLocked(nil)
	ch.connecting = false
	ch.owner = false
	if !ch.closed {
		ch.connErr = "sidecar 连接已断开"
	}
	ch.mu.Unlock()
	ch.invalidate()
	if reconnect {
		go ch.connect(ch.projectRoot)
	}
}

// Close 关闭 sidecar 连接。owner=false（注入的共享连接）时不关闭
// ——生命周期归 App 层（R-M2.6）。置 closed：此后拨号、自动重连与
// RetryConnect 全部让位（防应用退出/页面销毁后 sidecar 复活）。
func (ch *Chat) Close() {
	if ch.manager != nil {
		return
	} // Pane disposal is not conversation disposal.
	ch.mu.Lock()
	ch.closed = true
	c, owner := ch.client, ch.owner
	h := ch.eventHub
	ch.mu.Unlock()
	if h != nil {
		h.unsubscribe(ch)
	}
	if c != nil && owner {
		_ = c.Close()
	}
}

// SharedClient 暴露连接给并排 Chat 注入（App 层协调；注入方须
// SetOwner(false) 防误关）。
func (ch *Chat) SharedClient() Client {
	ch.mu.RLock()
	defer ch.mu.RUnlock()
	return ch.client
}
