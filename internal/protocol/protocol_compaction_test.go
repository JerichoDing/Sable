package protocol

import (
	"encoding/json"
	"testing"
)

func TestCompactionProtocolRoundTrip(t *testing.T) {
	req := CompactSessionRequest{SessionID: "s-1", CustomInstructions: "保留 API 约束"}
	data, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `{"sessionId":"s-1","customInstructions":"保留 API 约束"}` {
		t.Fatalf("request JSON = %s", data)
	}

	var got CompactionResult
	if err := json.Unmarshal([]byte(`{"summary":"摘要","firstKeptEntryId":"entry-7","tokensBefore":1200,"estimatedTokensAfter":400,"details":{"readFiles":["a.go"]}}`), &got); err != nil {
		t.Fatal(err)
	}
	if got.Summary != "摘要" || got.FirstKeptEntryID != "entry-7" || got.TokensBefore != 1200 || got.EstimatedTokensAfter != 400 {
		t.Fatalf("result = %+v", got)
	}

	var e Event
	if err := json.Unmarshal([]byte(`{"type":"compaction-end","sessionId":"s-1","compactionReason":"threshold","compactionSummary":"摘要","firstKeptEntryId":"entry-7","tokensBefore":1200,"willRetry":true}`), &e); err != nil {
		t.Fatal(err)
	}
	if e.Type != EventCompactionEnd || e.CompactionReason != "threshold" || !e.WillRetry || e.CompactionSummary != "摘要" {
		t.Fatalf("event = %+v", e)
	}
}

func TestCompactionProtocolOmitsEmptyOptionalFields(t *testing.T) {
	data, err := json.Marshal(CompactSessionRequest{SessionID: "s-1"})
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `{"sessionId":"s-1"}` {
		t.Fatalf("empty optional field was not omitted: %s", data)
	}
}
