package review

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T, project string, lines ...string) (*Store, Session) {
	t.Helper()
	s := &Store{Root: t.TempDir()}
	dir := filepath.Join(s.Root, encodeCwd(project))
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	h, _ := json.Marshal(map[string]any{"type": "session", "version": 3, "id": "sid-1", "cwd": project})
	path := filepath.Join(dir, "2026-11-10_sid-1.jsonl")
	if err := os.WriteFile(path, []byte(string(h)+"\n"+strings.Join(lines, "\n")+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := s.List(context.Background(), Query{ProjectRoot: project})
	if err != nil || len(p.Sessions) != 1 {
		t.Fatalf("list: %+v %v", p, err)
	}
	return s, p.Sessions[0]
}

func TestPagedReadIncludesMiddleEvidenceAndWarnings(t *testing.T) {
	project := t.TempDir()
	lines := []string{`{"type":"message","id":"first","message":{"role":"user","content":"string content"}}`, `broken json`}
	for i := 0; i < 121; i++ {
		lines = append(lines, fmt.Sprintf(`{"type":"message","id":"e%d","parentId":"parent","message":{"role":"assistant","content":[{"type":"text","text":"answer-%d"},{"type":"thinking","thinking":"PRIVATE"},{"type":"toolCall","name":"read","arguments":{"secret":"HIDDEN"}}]}}`, i, i))
	}
	lines = append(lines, `{"type":"message","id":"tool","message":{"role":"toolResult","toolName":"read","content":[{"type":"text","text":"tool output"}]}}`, `{"type":"compaction","id":"cp","summary":"checkpoint"}`)
	s, meta := fixture(t, project, lines...)
	var cursor Cursor
	var records []Evidence
	var warnings int
	for pages := 0; pages < 10; pages++ {
		p, err := s.Read(context.Background(), meta, cursor)
		if err != nil {
			t.Fatal(err)
		}
		records = append(records, p.Entries...)
		warnings += len(p.Warnings)
		if !p.HasMore {
			break
		}
		if p.Next.Offset <= cursor.Offset {
			t.Fatal("cursor did not advance")
		}
		cursor = p.Next
	}
	if len(records) != 124 || warnings != 1 {
		t.Fatalf("records=%d warnings=%d", len(records), warnings)
	}
	if records[0].Text != "string content" || records[61].Text != "answer-60" || records[123].Role != "compaction" {
		t.Fatalf("lost evidence: %+v", records[61])
	}
	raw, _ := json.Marshal(records)
	if strings.Contains(string(raw), "PRIVATE") || strings.Contains(string(raw), "HIDDEN") {
		t.Fatal("included private blocks or tool arguments")
	}
	if records[61].Line != 64 || records[61].ParentID != "parent" {
		t.Fatalf("source: %+v", records[61])
	}
}

func TestListDateAndSnapshot(t *testing.T) {
	root := t.TempDir()
	s, meta := fixture(t, root, `{"type":"message","message":{"role":"user","content":"x"}}`)
	p, err := s.List(context.Background(), Query{ProjectRoot: root, Start: meta.Modified.Add(time.Hour)})
	if err != nil || len(p.Sessions) != 0 {
		t.Fatalf("range: %+v %v", p, err)
	}
	f, err := os.OpenFile(meta.Path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("{}\n")
	_ = f.Close()
	if _, err := s.Read(context.Background(), meta, Cursor{}); err == nil {
		t.Fatal("accepted changed file")
	}
}

func TestUnsafeSourcesAreRejected(t *testing.T) {
	root := t.TempDir()
	s, meta := fixture(t, root, `{}`)
	bad := meta
	bad.File = "../../outside.jsonl"
	if _, err := s.Read(context.Background(), bad, Cursor{}); err == nil {
		t.Fatal("accepted traversal")
	}
	// SDK cwd encoding collides for a/b and a-b: header must be authoritative.
	other := strings.Replace(root, "/", "-", 1)
	other = "/" + strings.TrimPrefix(other, "-") + "-different"
	bad = meta
	bad.ProjectRoot = other
	if _, err := s.Read(context.Background(), bad, Cursor{}); err == nil {
		t.Fatal("accepted wrong project")
	}
	outside := filepath.Join(t.TempDir(), "elsewhere.jsonl")
	data, _ := os.ReadFile(meta.Path)
	_ = os.WriteFile(outside, data, 0600)
	_ = os.Remove(meta.Path)
	if err := os.Symlink(outside, meta.Path); err != nil {
		t.Skip(err)
	}
	if _, err := s.Read(context.Background(), meta, Cursor{}); err == nil {
		t.Fatal("accepted file symlink")
	}
	p, err := s.List(context.Background(), Query{ProjectRoot: root})
	if err != nil || len(p.Sessions) != 0 || p.Skipped != 1 {
		t.Fatalf("symlink list: %+v %v", p, err)
	}
}

func TestTruncationAndOversizedLineFailExplicitly(t *testing.T) {
	root := t.TempDir()
	text := strings.Repeat("你", TextLimit+1)
	msg, _ := json.Marshal(map[string]any{"type": "message", "message": map[string]any{"role": "user", "content": text}})
	s, meta := fixture(t, root, string(msg))
	p, err := s.Read(context.Background(), meta, Cursor{})
	if err != nil || len(p.Entries) != 1 || !p.Entries[0].Truncated {
		t.Fatalf("truncate: %+v %v", p, err)
	}
	// An over-budget single record must not cause unbounded allocation or disappear.
	s, meta = fixture(t, root, strings.Repeat("x", MaxLineBytes+1))
	if _, err := s.Read(context.Background(), meta, Cursor{}); err == nil {
		t.Fatal("oversized line silently accepted")
	}
}

func TestEncodingCollisionsAreFilteredByHeader(t *testing.T) {
	base := t.TempDir()
	project := filepath.Join(base, "a", "b")
	collision := filepath.Join(base, "a-b")
	if encodeCwd(project) != encodeCwd(collision) {
		t.Fatal("fixture is not a real collision")
	}
	s, meta := fixture(t, project, `{"type":"message","message":{"role":"user","content":"private"}}`)
	p, err := s.List(context.Background(), Query{ProjectRoot: collision})
	if err != nil || len(p.Sessions) != 0 || p.Skipped != 1 {
		t.Fatalf("wrong project header: %+v %v", p, err)
	}
	meta.ProjectRoot = collision
	if _, err := s.Read(context.Background(), meta, Cursor{}); err == nil {
		t.Fatal("cross-project read")
	}
	for root, want := range map[string]string{`/\workspace/project`: "---workspace-project--", `C:\Users\a`: "--C--Users-a--", "/Users/a": "--Users-a--"} {
		// SDK removes exactly one leading slash/backslash; a Windows colon and
		// following backslash remain separate replacements.
		if got := encodeCwd(root); got != want {
			t.Fatalf("encodeCwd(%q)=%q want %q", root, got, want)
		}
	}
}

type mutationContext struct {
	context.Context
	mutate func()
	done   bool
}

func (c *mutationContext) Err() error {
	if !c.done {
		c.done = true
		c.mutate()
	}
	return nil
}
func TestSourceReplacementAndDirectorySwapFail(t *testing.T) {
	project := t.TempDir()
	s, meta := fixture(t, project, `{"type":"message","message":{"role":"user","content":"OLD"}}`)
	raw, _ := os.ReadFile(meta.Path)
	replacement := meta.Path + ".replacement"
	_ = os.WriteFile(replacement, []byte(strings.ReplaceAll(string(raw), "OLD", "NEW")), 0600)
	_ = os.Chtimes(replacement, meta.Modified, meta.Modified)
	_ = os.Rename(replacement, meta.Path)
	if _, err := s.Read(context.Background(), meta, Cursor{}); err == nil {
		t.Fatal("same-mtime file replacement accepted")
	}
	p, err := s.List(context.Background(), Query{ProjectRoot: project})
	if err != nil {
		t.Fatal(err)
	}
	meta = p.Sessions[0]
	ctx := &mutationContext{Context: context.Background(), mutate: func() { _ = os.WriteFile(replacement, raw, 0600); _ = os.Rename(replacement, meta.Path) }}
	if _, err := s.Read(ctx, meta, Cursor{}); err == nil {
		t.Fatal("mid-read path replacement accepted")
	}
	dir := filepath.Dir(meta.Path)
	outside := t.TempDir()
	_ = os.WriteFile(filepath.Join(outside, meta.File), raw, 0600)
	ctx = &mutationContext{Context: context.Background(), mutate: func() {
		if err := os.Rename(dir, dir+"-moved"); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, dir); err != nil {
			t.Fatal(err)
		}
	}}
	if _, err := s.List(ctx, Query{ProjectRoot: project}); err == nil {
		t.Fatal("directory swap accepted")
	}
}
func TestUnknownRecordsWarnAndPrivateBlocksRemainExcluded(t *testing.T) {
	s, meta := fixture(t, t.TempDir(), `{}`, `null`, `{"type":"custom_message"}`, `{"type":"branch_summary","summary":"not an active decision"}`, `{"type":"message","message":null}`, `{"type":"message","message":{"role":"user","content":null}}`, `{"type":"message","message":{"role":"assistant","content":[{"type":"new_block"},{"type":"text","text":"kept"},{"type":"thinking","thinking":"secret"}]}}`)
	p, err := s.Read(context.Background(), meta, Cursor{})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Warnings) != 7 || len(p.Entries) != 1 || p.Entries[0].Text != "kept" {
		t.Fatalf("unknown handling: %+v", p)
	}
}
func TestTailNoNewlineAndMetadataPages(t *testing.T) {
	lines := make([]string, 250)
	for i := range lines {
		lines[i] = `{"type":"model_change"}`
	}
	lines = append(lines, `{"type":"message","id":"tail","message":{"role":"user","content":"末尾🙂"}}`)
	s, meta := fixture(t, t.TempDir(), lines...)
	raw, _ := os.ReadFile(meta.Path)
	if err := os.WriteFile(meta.Path, bytes.TrimSuffix(raw, []byte("\n")), 0600); err != nil {
		t.Fatal(err)
	}
	list, _ := s.List(context.Background(), Query{ProjectRoot: meta.ProjectRoot})
	meta = list.Sessions[0]
	first, err := s.Read(context.Background(), meta, Cursor{})
	if err != nil {
		t.Fatal(err)
	}
	if !first.HasMore || len(first.Entries) != 0 {
		t.Fatalf("empty metadata page: %+v", first)
	}
	last, err := s.Read(context.Background(), meta, first.Next)
	if err != nil {
		t.Fatal(err)
	}
	if last.HasMore || len(last.Entries) != 1 || last.Entries[0].Line != 252 || last.Entries[0].Text != "末尾🙂" {
		t.Fatalf("tail page: %+v", last)
	}
}
func BenchmarkManyTextBlocks(b *testing.B) {
	blocks := make([]string, 4000)
	for i := range blocks {
		blocks[i] = `{"type":"text","text":"` + strings.Repeat("a", 100) + `"}`
	}
	raw := []byte(`{"type":"message","message":{"role":"assistant","content":[` + strings.Join(blocks, ",") + `]}}`)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var entry rawEntry
		if json.Unmarshal(raw, &entry) != nil {
			b.Fatal("invalid fixture")
		}
		ev, _, _ := extract(1, entry)
		if len(ev.Text) != TextLimit || !ev.Truncated {
			b.Fatal("invalid truncation")
		}
	}
}
