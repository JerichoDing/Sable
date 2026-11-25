package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

// memory RPC 类型序列化往返（PP-01 Task 2）：字段名与 omitempty
// 行为在这里固定；TS 侧同名 interface 必须逐字段一致。
func TestMemoryTypesRoundtrip(t *testing.T) {
	t.Run("listMemory", func(t *testing.T) {
		req := ListMemoryRequest{ProjectRoot: "/tmp/proj"}
		b, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		if got := string(b); !strings.Contains(got, `"projectRoot":"/tmp/proj"`) {
			t.Fatalf("field name mismatch: %s", got)
		}
		var back ListMemoryRequest
		if err := json.Unmarshal(b, &back); err != nil {
			t.Fatal(err)
		}
		if back.ProjectRoot != req.ProjectRoot {
			t.Fatalf("roundtrip mismatch: %+v", back)
		}

		resp := ListMemoryResponse{Files: []MemoryFile{{
			Scope: "global", Name: "user_profile.md", Chars: 42, Rev: "abc",
		}}}
		b, _ = json.Marshal(resp)
		if !strings.Contains(string(b), `"scope":"global"`) || !strings.Contains(string(b), `"rev":"abc"`) {
			t.Fatalf("file fields mismatch: %s", b)
		}
	})

	t.Run("readMemory", func(t *testing.T) {
		req := ReadMemoryRequest{Name: "MEMORY.md"} // ProjectRoot 空 = global
		b, _ := json.Marshal(req)
		if strings.Contains(string(b), "projectRoot") {
			t.Fatalf("empty projectRoot must be omitted: %s", b)
		}
		resp := ReadMemoryResponse{Content: "x", Rev: "r1", Versions: []string{"a.md", "b.md"}}
		b2, err := json.Marshal(resp)
		if err != nil {
			t.Fatal(err)
		}
		var back ReadMemoryResponse
		if err := json.Unmarshal(b2, &back); err != nil {
			t.Fatal(err)
		}
		if len(back.Versions) != 2 || back.Versions[0] != "a.md" {
			t.Fatalf("versions mismatch: %+v", back)
		}
	})

	t.Run("writeMemory", func(t *testing.T) {
		resp := WriteMemoryResponse{Rev: "r2", Chars: 100}
		b, _ := json.Marshal(resp)
		if strings.Contains(string(b), "warn") {
			t.Fatalf("empty warn must be omitted: %s", b)
		}
		resp.Warn = "over budget"
		b, _ = json.Marshal(resp)
		if !strings.Contains(string(b), `"warn":"over budget"`) {
			t.Fatalf("warn field name mismatch: %s", b)
		}
	})

	t.Run("archiveMemory", func(t *testing.T) {
		req := ArchiveMemoryRequest{ProjectRoot: "/tmp/proj", Name: "topic.md"}
		b, _ := json.Marshal(req)
		var back ArchiveMemoryRequest
		if err := json.Unmarshal(b, &back); err != nil {
			t.Fatal(err)
		}
		if back.Name != "topic.md" {
			t.Fatalf("roundtrip mismatch: %+v", back)
		}
	})
}
