package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

// SessionRequest.AttachedDirs（PP-04 Task 1）：字段名与 omitempty 在此
// 固定；缺省不影响旧客户端（向后兼容）。
func TestSessionRequestAttachedDirs(t *testing.T) {
	req := SessionRequest{
		ProjectRoot:  "/tmp/proj",
		Model:        "glm-5.3",
		AttachedDirs: []string{"/tmp/extra1", "/tmp/extra2"},
	}
	b, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)
	if !strings.Contains(got, `"attachedDirs":["/tmp/extra1","/tmp/extra2"]`) {
		t.Fatalf("attachedDirs field mismatch: %s", got)
	}
	var back SessionRequest
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if len(back.AttachedDirs) != 2 || back.AttachedDirs[0] != "/tmp/extra1" {
		t.Fatalf("roundtrip mismatch: %+v", back)
	}

	// 缺省：不携带该键（旧客户端兼容）。
	b, _ = json.Marshal(SessionRequest{ProjectRoot: "/tmp/p"})
	if strings.Contains(string(b), "attachedDirs") {
		t.Fatalf("empty attachedDirs must be omitted: %s", b)
	}
	// 旧载荷（无该字段）解析正常。
	var legacy SessionRequest
	if err := json.Unmarshal([]byte(`{"projectRoot":"/tmp/p","model":"m"}`), &legacy); err != nil {
		t.Fatal(err)
	}
	if legacy.AttachedDirs != nil {
		t.Fatalf("legacy payload should leave AttachedDirs nil: %+v", legacy)
	}
}
