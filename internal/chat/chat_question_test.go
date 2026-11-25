package chat

import (
	"testing"
	"time"

	"mygo-pilot/internal/protocol"
)

// TestQuestionLifecycle 验证 AskUser 挂起与裁决（PP-02 Task 3）：
// 事件入态 → 提交选择走 RPC → 回合正常结束不清提问（已提交）、
// abort 场景 agent-end 收尾为已取消气泡。
func TestQuestionLifecycle(t *testing.T) {
	ch := New("")
	// 无连接时提交：早退不炸、状态清空。
	ch.onQuestionRequest(protocol.Event{
		Type: protocol.EventQuestionRequest, SessionID: "s1", QuestionID: "q1",
		Questions: []protocol.Question{{
			Question: "选哪个？", Options: []protocol.QuestionOption{{Label: "A"}, {Label: "B"}},
		}},
	})
	if ch.question == nil || ch.question.id != "q1" || len(ch.question.questions) != 1 {
		t.Fatalf("question state: %+v", ch.question)
	}
	ch.resolveQuestion(map[string]string{"选哪个？": "A"})
	if ch.question != nil {
		t.Fatal("resolve 未清空挂起提问")
	}

	// 有连接：提交参数正确（fakeClient 记录）。
	fake := newFakeClient()
	ch.mu.Lock()
	ch.client = fake
	ch.sessionID = "s-q"
	ch.mu.Unlock()
	ch.onQuestionRequest(protocol.Event{
		Type: protocol.EventQuestionRequest, SessionID: "s-q", QuestionID: "q2",
		Questions: []protocol.Question{{
			Question: "主题？", MultiSelect: true,
			Options: []protocol.QuestionOption{{Label: "深色"}, {Label: "浅色"}},
		}},
	})
	ch.resolveQuestion(map[string]string{"主题？": "深色"})
	// RPC 异步发送：轮询等待（上限 2s）。
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		fake.mu.Lock()
		n := len(fake.questions)
		fake.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	fake.mu.Lock()
	calls := append([]protocol.ResolveQuestionRequest(nil), fake.questions...)
	fake.mu.Unlock()
	if len(calls) != 1 {
		t.Fatalf("ResolveQuestion calls: %d", len(calls))
	}
	call := calls[0]
	if call.SessionID != "s-q" || call.QuestionID != "q2" || call.Answers["主题？"] != "深色" {
		t.Fatalf("call params: %+v", call)
	}

	// abort 场景：挂起未决 + agent-end（非重试）→ 取消气泡。
	ch.onQuestionRequest(protocol.Event{
		Type: protocol.EventQuestionRequest, SessionID: "s-q", QuestionID: "q3",
		Questions: []protocol.Question{{Question: "x", Options: []protocol.QuestionOption{{Label: "A"}, {Label: "B"}}}},
	})
	before := len(ch.messages)
	feedEvent(ch, protocol.Event{Type: protocol.EventAgentEnd})
	if ch.question != nil {
		t.Fatal("agent-end 未取消挂起提问")
	}
	if len(ch.messages) != before+1 || ch.messages[len(ch.messages)-1].text != "（提问已取消）" {
		t.Fatalf("cancel bubble missing: %d msgs", len(ch.messages))
	}

	// willRetry 不收尾。
	ch.onQuestionRequest(protocol.Event{
		Type: protocol.EventQuestionRequest, SessionID: "s-q", QuestionID: "q4",
		Questions: []protocol.Question{{Question: "x", Options: []protocol.QuestionOption{{Label: "A"}, {Label: "B"}}}},
	})
	feedEvent(ch, protocol.Event{Type: protocol.EventAgentEnd, WillRetry: true})
	if ch.question == nil {
		t.Fatal("willRetry 不应取消提问")
	}

	// session-end 兜底同样收尾。
	feedEvent(ch, protocol.Event{Type: protocol.EventSessionEnd})
	if ch.question != nil {
		t.Fatal("session-end 未取消挂起提问")
	}
}
