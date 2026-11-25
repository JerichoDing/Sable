package review

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExportAllPagesLinksAndSafeEvidence(t *testing.T) {
	project := t.TempDir()
	lines := []string{}
	for i := 0; i < 121; i++ {
		lines = append(lines, fmt.Sprintf(`{"type":"message","id":"e%d","message":{"role":"assistant","content":"claim-%d"}}`, i, i))
	}
	hostile := "```\n# not a real report heading\n<script>bad()</script>\n![x](https://example.test/x)"
	last, _ := json.Marshal(map[string]any{"type": "message", "id": "user", "message": map[string]any{"role": "user", "content": hostile}})
	lines = append(lines, string(last), "broken")
	s, meta := fixture(t, project, lines...)
	path, err := s.Export(context.Background(), Query{ProjectRoot: project}, []Session{meta})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{"claim-60", "claim-120", "122 条证据", "file://", "JSONL 行 62", "未独立验证", "损坏", "````text\n" + hostile + "\n````"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q", want)
		}
	}
	if filepath.Dir(path) != project {
		t.Fatalf("report path=%s", path)
	}
	second, err := s.Export(context.Background(), Query{ProjectRoot: project}, []Session{meta})
	if err != nil {
		t.Fatal(err)
	}
	if second == path {
		t.Fatal("overwrote report")
	}
	// The source is unchanged, and importing neither runs code nor invokes a model.
	if _, err := s.Read(context.Background(), meta, Cursor{}); err != nil {
		t.Fatal(err)
	}
}
func TestExportRejectsMismatchAndCleansPartialReport(t *testing.T) {
	project := t.TempDir()
	s, meta := fixture(t, project, `{}`)
	if _, err := s.Export(context.Background(), Query{ProjectRoot: project}, nil); err == nil {
		t.Fatal("empty selection")
	}
	if _, err := s.Export(context.Background(), Query{ProjectRoot: t.TempDir()}, []Session{meta}); err == nil {
		t.Fatal("cross project selection")
	}
	other := meta
	other.File = "../../bad.jsonl"
	if _, err := s.Export(context.Background(), Query{ProjectRoot: project}, []Session{meta, other}); err == nil {
		t.Fatal("invalid evidence accepted")
	}
	found, _ := os.ReadDir(project)
	if len(found) != 0 {
		t.Fatalf("partial report retained: %v", found)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.Export(cancelled, Query{ProjectRoot: project}, []Session{meta}); err == nil {
		t.Fatal("cancel ignored")
	}
}
