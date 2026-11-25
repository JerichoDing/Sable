package protocol

import (
	"encoding/json"
	"testing"
)

// TestDelegationRoundtrip DelegationInfo 与 DelegationGrant JSON 往返与 omitempty。
func TestDelegationRoundtrip(t *testing.T) {
	d := DelegationInfo{
		ID:       "dlg-1",
		ParentID: "s-parent",
		Status:   DelegationRunning,
		Task:     "调研 X",
	}
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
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

	grant := DelegationGrant{
		ReadOnly:     true,
		AllowAskUser: false,
	}
	req := SessionRequest{
		ProjectRoot:     "/tmp/demo",
		ParentSessionID: "s-parent",
		DelegationDepth: 1,
		DelegationGrant: &grant,
		TriggeredBy:     "delegation",
	}
	raw, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	var got SessionRequest
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.ParentSessionID != "s-parent" || got.DelegationDepth != 1 || got.DelegationGrant == nil || !got.DelegationGrant.ReadOnly {
		t.Fatalf("SessionRequest delegation grant roundtrip failed: %+v", got)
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
