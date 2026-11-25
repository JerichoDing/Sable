// Package pi 的 WebSocket JSON-RPC 传输：一条连接上复用 RPC 请求与
// 事件通知；读循环在独立 goroutine，写经互斥锁串行。
package pi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"mygo-pilot/internal/protocol"
)

// transport 管理到 sidecar 的 WebSocket 连接。
type transport struct {
	conn *websocket.Conn

	writeMu sync.Mutex
	nextID  int64

	mu       sync.Mutex
	pending  map[int64]chan *protocol.Response
	events   chan protocol.Event
	done     chan struct{}
	closed   bool
	closeErr error

	queue  *eventQueue
	native nativeState
}

// dialTransport 连接 sidecar WebSocket 端点并启动读循环。
func dialTransport(ctx context.Context, port int, token ...string) (*transport, error) {
	headers := http.Header{}
	if len(token) > 0 {
		headers.Set("Authorization", "Bearer "+token[0])
	}
	conn, _, err := websocket.DefaultDialer.DialContext(
		ctx, fmt.Sprintf("ws://127.0.0.1:%d/", port), headers)
	if err != nil {
		return nil, fmt.Errorf("pi: dial sidecar: %w", err)
	}
	q := newEventQueue()
	t := &transport{
		conn:    conn,
		pending: make(map[int64]chan *protocol.Response),
		done:    make(chan struct{}),
		events:  q.out,
		queue:   q,
		native:  newNativeState(),
	}
	conn.SetReadLimit(64 << 20)
	go t.readLoop()
	return t, nil
}

// readLoop 分发响应与事件通知；连接断开时终结所有挂起调用。
func (t *transport) readLoop() {
	for {
		_, data, err := t.conn.ReadMessage()
		if err != nil {
			t.failAll(err)
			return
		}
		// 响应带 id；通知无 id 且 method=event。
		var head struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if err := json.Unmarshal(data, &head); err != nil {
			continue
		}
		if len(head.ID) > 0 && head.Method != "" {
			var req protocol.NativeRequest
			if json.Unmarshal(data, &req) == nil {
				t.handleNative(req)
			}
			continue
		}
		if len(head.ID) > 0 {
			var res protocol.Response
			if err := json.Unmarshal(data, &res); err != nil {
				continue
			}
			// 读循环与 failAll 可能并发：在同一把锁下判断 closed 并投递，
			// 避免 failAll 关闭 pending channel 后再写入导致 panic。
			t.mu.Lock()
			if t.closed {
				t.mu.Unlock()
				continue
			}
			ch := t.pending[res.ID]
			delete(t.pending, res.ID)
			if ch != nil {
				ch <- &res
			}
			t.mu.Unlock()
			continue
		}
		if head.Method == "native.cancel" {
			var n struct {
				Params protocol.NativeCancel `json:"params"`
			}
			if json.Unmarshal(data, &n) == nil {
				t.cancelNative(n.Params.ID)
			}
			continue
		}
		if head.Method == "event" {
			var n protocol.Notification
			if err := json.Unmarshal(data, &n); err != nil {
				continue
			}
			if n.Params.Type == protocol.EventSessionEnd && !n.Params.Replay {
				t.endNativeRun(n.Params.SessionID, n.Params.RunID)
			}
			t.queue.push(n.Params)
		}
	}
}

// call 发起一次 RPC 并等待响应。
func (t *transport) call(ctx context.Context, method string, params any, out any) error {
	return t.callAfterWrite(ctx, method, params, out, nil)
}

// callAfterWrite runs afterWrite after the request write attempt, before waiting
// for its reply (also on a closed transport). Abort uses this to order its RPC
// before native cancellation responses, without waiting for SDK abort to finish.
func (t *transport) callAfterWrite(ctx context.Context, method string, params any, out any, afterWrite func()) error {
	t.mu.Lock()
	if t.closed {
		err := t.closeErr
		t.mu.Unlock()
		if afterWrite != nil {
			afterWrite()
		}
		return err
	}
	t.nextID++
	id := t.nextID
	ch := make(chan *protocol.Response, 1)
	t.pending[id] = ch
	t.mu.Unlock()

	req := protocol.Request{JSONRPC: "2.0", ID: id, Method: method, Params: params}
	err := t.writeJSON(req)
	if afterWrite != nil {
		afterWrite()
	}
	if err != nil {
		t.mu.Lock()
		delete(t.pending, id)
		t.mu.Unlock()
		return err
	}

	select {
	case res := <-ch:
		if res == nil {
			t.mu.Lock()
			err := t.closeErr
			t.mu.Unlock()
			if err == nil {
				err = fmt.Errorf("pi: rpc %s: connection closed", method)
			}
			return err
		}
		if res.Error != nil {
			return &RPCError{Method: method, Code: res.Error.Code, Message: res.Error.Message}
		}
		if out != nil && res.Result != nil {
			raw, _ := json.Marshal(res.Result)
			if err := json.Unmarshal(raw, out); err != nil {
				return fmt.Errorf("pi: rpc %s: decode result: %w", method, err)
			}
		}
		return nil
	case <-t.done:
		t.mu.Lock()
		err := t.closeErr
		t.mu.Unlock()
		if err == nil {
			err = fmt.Errorf("pi: rpc %s: connection closed", method)
		}
		return err
	case <-ctx.Done():
		t.mu.Lock()
		delete(t.pending, id)
		t.mu.Unlock()
		if method == "createSession" || method == "installSkill" {
			go func() {
				_ = t.writeJSON(map[string]any{"jsonrpc": "2.0", "method": "cancelRequest", "params": protocol.CancelRequest{ID: id}})
			}()
		}
		return ctx.Err()
	}
}

// failAll 以 err 终结所有挂起调用并关闭事件通道。
func (t *transport) failAll(err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return
	}
	t.closed = true
	for _, p := range t.native.pending {
		p.cancel()
	}
	t.native.sessions = map[string]nativeSession{}
	t.closeErr = fmt.Errorf("pi: connection closed: %w", err)
	for id, ch := range t.pending {
		// 不关闭 pending channel：readLoop 可能已经取出同一个 ch，
		// 关闭后再写会触发 send on closed channel。用 done 广播终结。
		select {
		case ch <- nil:
		default:
		}
		delete(t.pending, id)
	}
	close(t.done)
	t.queue.finish()
}

// close 关闭连接；等待中的调用收到 ErrClosed。
func (t *transport) close() error {
	t.failAll(errors.New("closed by client"))
	t.queue.cancel()
	return t.conn.Close()
}

func (t *transport) writeJSON(value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	if err = t.conn.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return err
	}
	return t.conn.WriteMessage(websocket.TextMessage, data)
}
