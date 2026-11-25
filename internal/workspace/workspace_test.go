package workspace

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestSlugify slug 稳定、安全、可区分。
func TestSlugify(t *testing.T) {
	a := Slugify("/Users/jericho/Desktop/mygo-pilot")
	b := Slugify("/Users/jericho/Desktop/mygo-pilot")
	if a != b {
		t.Fatalf("unstable: %q vs %q", a, b)
	}
	for _, r := range a {
		allowed := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.'
		if !allowed {
			t.Fatalf("unsafe rune %q in %q", r, a)
		}
	}
	// 不同路径不同 slug（哈希后缀保证）。
	c := Slugify("/Users/jericho/Desktop/mygo-pilot2")
	if a == c {
		t.Fatalf("collision: %q", a)
	}
}

// TestEnsureEnsure 幂等创建骨架。
func TestEnsureEnsure(t *testing.T) {
	base := t.TempDir()
	w := New(base)
	dir, err := w.Ensure("/tmp/proj", "sess-12345678-abcd")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(base, Slugify("/tmp/proj"), identityName("/tmp/proj", "sess-12345678-abcd"))
	if dir != want {
		t.Fatalf("dir = %q, want %q", dir, want)
	}
	for _, sub := range []string{"plans", "generated"} {
		fi, err := os.Stat(filepath.Join(dir, sub))
		if err != nil || !fi.IsDir() {
			t.Fatalf("skeleton %s missing: %v", sub, err)
		}
	}
	hb, err := os.ReadFile(filepath.Join(dir, "handoff.md"))
	if err != nil || len(hb) == 0 {
		t.Fatalf("handoff.md missing: %v", err)
	}
	// 幂等：重复 Ensure 不报错、handoff 不被重置（保留用户编辑）。
	time.Sleep(1100 * time.Millisecond) // 模板含秒级时间戳，确保可区分
	if err := os.WriteFile(filepath.Join(dir, "handoff.md"), []byte("# 用户改过"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Ensure("/tmp/proj", "sess-12345678-abcd"); err != nil {
		t.Fatal(err)
	}
	hb, _ = os.ReadFile(filepath.Join(dir, "handoff.md"))
	if string(hb) != "# 用户改过" {
		t.Fatalf("handoff.md overwritten: %q", hb)
	}
}

func TestWorkbenchCheckpointIsAtomicAndIdempotent(t *testing.T) {
	w := New(t.TempDir())
	created := time.Date(2026, 11, 10, 10, 20, 30, 0, time.UTC)
	cp := Checkpoint{
		SessionID: "session-1", Reason: "manual", CreatedAt: created,
		Summary: "保留 `API` 约束\\n第二行", FirstKeptEntryID: "entry-7",
		TokensBefore: 1200, EstimatedTokensAfter: 400,
		Details: map[string]any{"readFiles": []string{"a.go"}},
	}
	first, err := w.WriteCheckpoint("/tmp/project", "session-1", cp)
	if err != nil {
		t.Fatal(err)
	}
	second, err := w.WriteCheckpoint("/tmp/project", "session-1", cp)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("non-idempotent checkpoint paths: %q != %q", first, second)
	}
	data, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{"# Context checkpoint", "Reason: manual", "保留 `API` 约束", "a.go"} {
		if !strings.Contains(text, want) {
			t.Fatalf("checkpoint missing %q: %s", want, text)
		}
	}
	files, err := filepath.Glob(filepath.Join(filepath.Dir(first), "*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 {
		t.Fatalf("expected one checkpoint and no temp files, got %v", files)
	}
}

// TestList 按项目列出、mtime 排序、孤儿标记。
func TestList(t *testing.T) {
	base := t.TempDir()
	w := New(base)
	if _, err := w.Ensure("/tmp/p1", "sess-aaaaaaaa-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Ensure("/tmp/p1", "sess-bbbbbbbb-2"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Ensure("/tmp/p2", "sess-cccccccc-3"); err != nil {
		t.Fatal(err)
	}
	entries, err := w.List("/tmp/p1", func(sessionID string) bool {
		return sessionID == "sess-bbbbbbbb-2" // 必须使用完整身份
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("want 2 entries, got %d", len(entries))
	}
	for _, e := range entries {
		if e.ProjectRoot != "/tmp/p1" {
			t.Fatalf("wrong project: %+v", e)
		}
	}
	// 孤儿标记：a 为孤儿（exists=false），b 不是。
	byID := map[string]Entry{}
	for _, e := range entries {
		byID[e.SessionID] = e
	}
	if !byID["sess-aaa"].Orphan {
		t.Fatal("sess-aaaaaaaa should be orphan")
	}
	if byID["sess-bbb"].Orphan {
		t.Fatal("sess-bbbbbbbb should not be orphan")
	}
}

func TestEnsureRejectsUnsafeSessionIDs(t *testing.T) {
	w := New(t.TempDir())
	for _, id := range []string{"", ".", "..", "../other", "a/b", `a\b`} {
		if dir, err := w.Ensure("/project", id); err == nil {
			t.Errorf("Ensure(%q) allowed %q", id, dir)
		}
	}
}

func TestCheckpointUsesMarkdownNewlines(t *testing.T) {
	body, err := formatCheckpoint(Checkpoint{SessionID: "session", Summary: "first\nsecond", Details: map[string]string{"x": "y"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(body, "# Context checkpoint\n\n") || !strings.Contains(body, "\n## Summary\n\nfirst\nsecond\n") || !strings.Contains(body, "\n```json\n") {
		t.Fatalf("invalid Markdown structure: %q", body)
	}
}

func TestEnsureRejectsEscapingSymlink(t *testing.T) {
	base, outside := t.TempDir(), t.TempDir()
	w := New(base)
	if err := os.Symlink(outside, filepath.Join(base, Slugify("/project"))); err != nil {
		t.Fatal(err)
	}
	if dir, err := w.Ensure("/project", "session"); err == nil {
		t.Fatalf("Ensure followed external symlink: %s", dir)
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Fatalf("external directory modified: %v, %v", entries, err)
	}
}

func TestFullIdentityAndLegacyPreservation(t *testing.T) {
	w := New(t.TempDir())
	legacy := filepath.Join(w.Base(), Slugify("/p"), "abcdefgh")
	if err := os.MkdirAll(legacy, 0755); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(legacy, "handoff.md")
	os.WriteFile(old, []byte("# user edited; identity unknown"), 0644)
	a, err := w.Ensure("/p", "abcdefgh-one")
	if err != nil {
		t.Fatal(err)
	}
	b, err := w.Ensure("/p", "abcdefgh-two")
	if err != nil {
		t.Fatal(err)
	}
	if a == b || a == legacy || b == legacy {
		t.Fatalf("identity collision: %s %s", a, b)
	}
	data, _ := os.ReadFile(old)
	if string(data) != "# user edited; identity unknown" {
		t.Fatal("legacy modified")
	}
	seen := map[string]bool{}
	entries, err := w.List("/p", func(id string) bool { seen[id] = true; return true })
	if err != nil {
		t.Fatal(err)
	}
	if !seen["abcdefgh-one"] || !seen["abcdefgh-two"] || seen["abcdefgh"] {
		t.Fatalf("exists got short/unknown IDs: %v; %+v", seen, entries)
	}
}

func TestCheckpointStableTupleAndSession(t *testing.T) {
	w := New(t.TempDir())
	cp := Checkpoint{Reason: "a\\x00b", FirstKeptEntryID: "c", Summary: "summary"}
	a, err := w.WriteCheckpoint("/p", "session", cp)
	if err != nil {
		t.Fatal(err)
	}
	cp.CreatedAt = time.Now().Add(time.Hour)
	b, err := w.WriteCheckpoint("/p", "session", cp)
	if err != nil {
		t.Fatal(err)
	}
	if a != b {
		t.Fatal("timestamp breaks idempotence")
	}
	cp.Reason = "a"
	cp.FirstKeptEntryID = "b\\x00c"
	c, err := w.WriteCheckpoint("/p", "session", cp)
	if err != nil {
		t.Fatal(err)
	}
	if a == c {
		t.Fatal("tuple delimiter collision")
	}
	cp.SessionID = "other"
	if _, err := w.WriteCheckpoint("/p", "session", cp); err == nil {
		t.Fatal("accepted mismatched session")
	}
}

func TestConcurrentEnsureAndCheckpoint(t *testing.T) {
	base := t.TempDir()
	var wg sync.WaitGroup
	paths := make(chan string, 24)
	for i := 0; i < 24; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			w := New(base)
			p, err := w.WriteCheckpoint("/p", "session", Checkpoint{Summary: "stable", CreatedAt: time.Unix(int64(i), 0), TokensBefore: int64(i)})
			if err != nil {
				t.Error(err)
				return
			}
			paths <- p
		}(i)
	}
	wg.Wait()
	close(paths)
	first := ""
	for p := range paths {
		if first == "" {
			first = p
		}
		if first != p {
			t.Fatal("concurrent duplicates")
		}
	}
	before, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	_, err = New(base).WriteCheckpoint("/p", "session", Checkpoint{Summary: "stable", TokensBefore: 999})
	if err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(first)
	if string(before) != string(after) {
		t.Fatal("checkpoint overwritten")
	}
}

func TestListDoesNotFollowExternalProjectLink(t *testing.T) {
	base, out := t.TempDir(), t.TempDir()
	os.Mkdir(filepath.Join(out, "secret"), 0755)
	os.Symlink(out, filepath.Join(base, Slugify("/p")))
	entries, _ := New(base).List("/p", nil)
	if len(entries) != 0 {
		t.Fatalf("external entries leaked: %+v", entries)
	}
}

func TestVerifiedLegacyAndConflictingIdentity(t *testing.T) {
	for _, verified := range []bool{true, false} {
		t.Run(fmt.Sprint(verified), func(t *testing.T) {
			w := New(t.TempDir())
			project, id := "/p", "abcdefgh-full"
			legacy := filepath.Join(w.Base(), Slugify(project), shortID(id))
			os.MkdirAll(legacy, 0755)
			identityID := id
			if !verified {
				identityID = "abcdefgh-other"
			}
			data, _ := json.Marshal(identity{project, identityID})
			os.WriteFile(filepath.Join(legacy, identityFile), data, 0644)
			os.WriteFile(filepath.Join(legacy, "handoff.md"), []byte("edited"), 0644)
			got, err := w.Ensure(project, id)
			if err != nil {
				t.Fatal(err)
			}
			if (got == legacy) != verified {
				t.Fatalf("legacy reuse = %s", got)
			}
			content, _ := os.ReadFile(filepath.Join(legacy, "handoff.md"))
			if string(content) != "edited" {
				t.Fatal("overwrote legacy")
			}
		})
	}
}

func TestUnknownHashDirectoryIsNotAdopted(t *testing.T) {
	w := New(t.TempDir())
	dir := filepath.Join(w.Base(), Slugify("/p"), identityName("/p", "session"))
	os.MkdirAll(dir, 0755)
	if _, err := w.Ensure("/p", "session"); err == nil {
		t.Fatal("adopted unknown directory")
	}
	files, _ := os.ReadDir(dir)
	if len(files) != 0 {
		t.Fatal("modified unknown directory")
	}
}

func TestListSkipsExternalSessionAndIdentityLinks(t *testing.T) {
	w := New(t.TempDir())
	out := t.TempDir()
	project := filepath.Join(w.Base(), Slugify("/p"))
	os.MkdirAll(project, 0755)
	os.Symlink(out, filepath.Join(project, "external-session"))
	dir := filepath.Join(project, "unknown")
	os.Mkdir(dir, 0755)
	os.WriteFile(filepath.Join(out, "identity"), []byte(`{"projectRoot":"/p","sessionID":"secret"}`), 0644)
	os.Symlink(filepath.Join(out, "identity"), filepath.Join(dir, identityFile))
	entries, err := w.List("/p", func(id string) bool { t.Fatalf("untrusted identity: %s", id); return true })
	if err != nil || len(entries) != 1 || entries[0].FullID != "" {
		t.Fatalf("external list: %+v %v", entries, err)
	}
}
