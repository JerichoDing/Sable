// 连接重试状态机测试（退避重试、connErr 语义、singleflight、
// 断连自愈与 Close 拦截）。按 AGENTS.md 测试规范：只测会坏的行为；
// 墙钟间隔经 connectBackoff 注入压到毫秒级，不依赖真实退避节奏。
package chat

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"mygo-pilot/internal/protocol"
)

// eventsClient 给 fakeClient 补真实事件通道：close 即事件流终结，
// 与 internal/pi transport.failAll 的断连行为一致。
type eventsClient struct {
	*fakeClient
	events chan protocol.Event
}

func newEventsClient() *eventsClient {
	return &eventsClient{fakeClient: newFakeClient(), events: make(chan protocol.Event)}
}

func (f *eventsClient) Events() <-chan protocol.Event { return f.events }

// dialResult 是一次拨号脚本的返回。
type dialResult struct {
	c   Client
	err error
}

// dialScript 按序消费脚本结果，耗尽后重复末项（失败序列的常用写法
// 是一个 error 项）。记录调用次数。
type dialScript struct {
	mu     sync.Mutex
	script []dialResult
	calls  int
}

func (s *dialScript) install(t *testing.T) {
	t.Helper()
	orig := dial
	dial = func(context.Context) (Client, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		i := s.calls
		s.calls++
		if len(s.script) == 0 {
			return nil, errors.New("unexpected dial")
		}
		if i < len(s.script) {
			return s.script[i].c, s.script[i].err
		}
		last := s.script[len(s.script)-1]
		return last.c, last.err
	}
	t.Cleanup(func() { dial = orig })
}

func (s *dialScript) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

// fastBackoff 把退避压到毫秒级（验证次数与状态机，不验证真实间隔）。
func fastBackoff(t *testing.T) {
	t.Helper()
	orig := connectBackoff
	connectBackoff = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	t.Cleanup(func() { connectBackoff = orig })
}

// state 在锁内读连接三元组（锁纪律与生产代码一致）。
func (ch *Chat) state() (client Client, connecting bool, connErr string) {
	ch.mu.RLock()
	defer ch.mu.RUnlock()
	return ch.client, ch.connecting, ch.connErr
}

func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", what)
}

// TestConnectRetryExhausts：连续失败 → 首次 + 3 次重试共 4 次拨号后
// 落 connErr，connecting 归位、client 保持 nil（旧行为是 1 次即死）。
func TestConnectRetryExhausts(t *testing.T) {
	fastBackoff(t)
	s := &dialScript{script: []dialResult{{err: errors.New("boom")}}}
	s.install(t)

	ch := New("")
	ch.connect("/root")

	if calls := s.count(); calls != 4 {
		t.Fatalf("dial calls = %d, want 4 (initial + 3 retries)", calls)
	}
	client, connecting, connErr := ch.state()
	if client != nil || connecting {
		t.Fatalf("after exhaust: client=%v connecting=%v, want nil/false", client, connecting)
	}
	if !strings.Contains(connErr, "boom") {
		t.Fatalf("connErr = %q, want last dial error surfaced", connErr)
	}
}

// TestConnectSucceedsAfterRetries：抖动两次、第三次成功 → client
// 就位、脏 connErr 清空、首个会话已建（重试成功路径与首连同路）。
func TestConnectSucceedsAfterRetries(t *testing.T) {
	fastBackoff(t)
	ec := newEventsClient()
	s := &dialScript{script: []dialResult{
		{err: errors.New("jitter 1")},
		{err: errors.New("jitter 2")},
		{c: ec},
	}}
	s.install(t)

	ch := New("")
	ch.mu.Lock()
	ch.connErr = "上次失败残留" // 验证成功清空语义
	ch.mu.Unlock()

	ch.connect("/root")

	if calls := s.count(); calls != 3 {
		t.Fatalf("dial calls = %d, want 3", calls)
	}
	client, _, connErr := ch.state()
	if client != Client(ec) {
		t.Fatalf("client = %v, want the dialed client", client)
	}
	if connErr != "" {
		t.Fatalf("connErr = %q, want cleared on success", connErr)
	}
	if ch.currentSessionID() != "s-fake" {
		t.Fatalf("sessionID = %q, want NewSession ran after retry success", ch.currentSessionID())
	}
	// 清理：解除 owner 后关事件通道，断连仅标记不重连。
	ch.SetOwner(false)
	close(ec.events)
}

// TestRetryConnectSingleflight：序列在飞时并发 connect/RetryConnect
// 不产生第二条拨号；失败落定后 RetryConnect 重开完整序列。
func TestRetryConnectSingleflight(t *testing.T) {
	fastBackoff(t)
	var mu sync.Mutex
	calls := 0
	entered := make(chan struct{}, 16)
	release := make(chan dialResult, 16)
	origDial := dial
	dial = func(context.Context) (Client, error) {
		mu.Lock()
		calls++
		mu.Unlock()
		select {
		case entered <- struct{}{}:
		default:
		}
		r := <-release
		return r.c, r.err
	}
	t.Cleanup(func() { dial = origDial })

	ch := New("")
	ch.projectRoot = "/root"

	go ch.RetryConnect()
	<-entered // 第一条序列已进入 dial（阻塞中）

	// 在飞时：同步 connect 必须立即让位（否则会在 dial 上卡死）。
	done := make(chan struct{})
	go func() { ch.connect("/root"); close(done) }()
	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("concurrent connect not singleflighted (blocked on dial)")
	}
	ch.RetryConnect() // 幂等：在飞时直接返回
	mu.Lock()
	got := calls
	mu.Unlock()
	if got != 1 {
		t.Fatalf("dial calls = %d while in flight, want 1", got)
	}

	// 放行 → 连接成功；全过程仍只有 1 次拨号。
	ec := newEventsClient()
	release <- dialResult{c: ec}
	waitUntil(t, "connect success", func() bool {
		c, _, _ := ch.state()
		return c != nil
	})
	mu.Lock()
	got = calls
	mu.Unlock()
	if got != 1 {
		t.Fatalf("dial calls = %d after success, want 1", got)
	}
	ch.SetOwner(false)
	close(ec.events)
}

// TestRetryConnectRestartsSequence：首次序列耗尽落 connErr 后，
// RetryConnect 重置重试计数，重新走完整 4 次拨号。
func TestRetryConnectRestartsSequence(t *testing.T) {
	fastBackoff(t)
	s := &dialScript{script: []dialResult{{err: errors.New("still down")}}}
	s.install(t)

	ch := New("")
	ch.projectRoot = "/root"

	ch.connect("/root") // 第一轮：4 次耗尽
	if calls := s.count(); calls != 4 {
		t.Fatalf("first sequence dial calls = %d, want 4", calls)
	}
	ch.RetryConnect()
	waitUntil(t, "second sequence exhausted", func() bool {
		_, connecting, _ := ch.state()
		return !connecting && s.count() >= 8
	})
	if calls := s.count(); calls != 8 {
		t.Fatalf("dial calls = %d, want 8 (two full sequences)", calls)
	}
}

// TestDisconnectOwnedReconnects：独占连接（owner）断开 → 自动重连
// 一次完整序列，成功后恢复已连接态并清空断连错误。
func TestDisconnectOwnedReconnects(t *testing.T) {
	fastBackoff(t)
	first := newEventsClient()
	ch := New("")
	ch.mu.Lock()
	ch.client = first
	ch.owner = true
	ch.projectRoot = "/root"
	ch.mu.Unlock()
	go ch.eventLoop(first)

	second := newEventsClient()
	s := &dialScript{script: []dialResult{{c: second}}}
	s.install(t)

	close(first.events) // sidecar 崩溃：事件流终结

	waitUntil(t, "auto-reconnect", func() bool {
		c, _, _ := ch.state()
		return c == Client(second) && ch.currentSessionID() != ""
	})
	if calls := s.count(); calls != 1 {
		t.Fatalf("dial calls = %d, want 1 (immediate reconnect)", calls)
	}
	if _, _, connErr := ch.state(); connErr != "" {
		t.Fatalf("connErr = %q after successful reconnect, want cleared", connErr)
	}
	if ch.currentSessionID() == "" {
		t.Fatal("no session created after reconnect")
	}
	ch.SetOwner(false)
	close(second.events)
}

// TestDisconnectSharedNoReconnect：共享连接（AttachClient 注入，
// owner=false）断开 → 仅标记状态（client=nil、connErr 置位、
// connecting=false），绝不拨号（生命周期归 App 层）。
func TestDisconnectSharedNoReconnect(t *testing.T) {
	s := &dialScript{script: []dialResult{{err: errors.New("must not dial")}}}
	s.install(t)
	fc := newEventsClient()
	ch := New("")
	ch.mu.Lock()
	ch.client = fc
	ch.owner = false
	ch.projectRoot = "/root"
	ch.mu.Unlock()
	go ch.eventLoop(fc)

	close(fc.events)

	waitUntil(t, "disconnect marked", func() bool {
		c, _, _ := ch.state()
		return c == nil
	})
	if calls := s.count(); calls != 0 {
		t.Fatalf("shared connection dialed %d times, want 0", calls)
	}
	if _, connecting, connErr := ch.state(); connecting || connErr == "" {
		t.Fatalf("after shared disconnect: connecting=%v connErr=%q", connecting, connErr)
	}
}

// TestClosePreventsReconnect：Close 后断连不复活 sidecar（closed
// 拦截自动重连与手动 RetryConnect）。app 层退出（shell.go）与并排
// 关闭（app.go）都依赖此语义。
func TestClosePreventsReconnect(t *testing.T) {
	s := &dialScript{script: []dialResult{{err: errors.New("must not dial")}}}
	s.install(t)
	fc := newEventsClient()
	ch := New("")
	ch.mu.Lock()
	ch.client = fc
	ch.owner = true
	ch.projectRoot = "/root"
	ch.mu.Unlock()
	go ch.eventLoop(fc)

	ch.Close()
	close(fc.events) // Close 关闭 owner 连接后事件流终结

	waitUntil(t, "disconnect after close", func() bool {
		c, _, _ := ch.state()
		return c == nil
	})
	if _, _, connErr := ch.state(); connErr != "" {
		t.Fatalf("connErr = %q during shutdown, want silent", connErr)
	}
	time.Sleep(30 * time.Millisecond) // 若误自愈，拨号会计数
	if calls := s.count(); calls != 0 {
		t.Fatalf("dialed %d times after Close, want 0", calls)
	}

	ch.RetryConnect() // Close 后手动重连也必须无效
	time.Sleep(30 * time.Millisecond)
	if calls := s.count(); calls != 0 {
		t.Fatalf("RetryConnect dialed %d times after Close, want 0", calls)
	}
}
