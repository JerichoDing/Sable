package protocol

import (
	"bytes"
	"encoding/json"
	"testing"
)

// TestDelegationRoundtrip DelegationInfo JSON 往返与 omitempty（PP-06 Task 1）。
func TestDelegationRoundtrip(t *testing.T) {
	d := DelegationInfo{
		ID:       "dlg-1",
		ParentID: "s-parent",
		Status:   "running",
		Task:     "调研 X",
	}
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	// 未设字段必须省略（零值 SessionID/Title 等不出现）。
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	for _, absent := range []string{"sessionId", "title", "role", "startedAt", "endedAt", "error", "resultPreview", "expectedOutput"} {
		if _, ok := m[absent]; ok {
			t.Fatalf("零值字段 %s 不应序列化：%s", absent, b)
		}
	}
	var back DelegationInfo
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if back != d {
		t.Fatalf("roundtrip 不等：%+v vs %+v", back, d)
	}
}

// TestDelegationEventPointer 事件携带委派必须用指针（nil 与零值状态区分）。
func TestDelegationEventPointer(t *testing.T) {
	e := Event{Type: EventDelegationUpdate}
	b, _ := json.Marshal(e)
	if bytes.Contains(b, []byte(`"delegation":`)) {
		t.Fatalf("无委派的事件不应含 delegation 字段：%s", b)
	}
	e.Delegation = &DelegationInfo{ID: "dlg-2", Status: "completed"}
	b, _ = json.Marshal(e)
	var back Event
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if back.Delegation == nil || back.Delegation.ID != "dlg-2" {
		t.Fatalf("委派指针 roundtrip 失败：%+v", back.Delegation)
	}
}

// TestDelegationStatusValues 状态常量与协议约定一致。
func TestDelegationStatusValues(t *testing.T) {
	want := []string{"pending", "running", "completed", "failed", "stopped", "interrupted"}
	got := []string{DelegationPending, DelegationRunning, DelegationCompleted, DelegationFailed, DelegationStopped, DelegationInterrupted}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("状态 %d：%s != %s", i, got[i], want[i])
		}
	}
}
