package vault

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDirectoryLister_NaturalSortFilteringPaginationAndTTL(t *testing.T) {
	vaultDir := t.TempDir()

	// Create folders and files in non-sorted order plus hidden / non-md entries.
	dirs := []string{"Folder 10", "Folder 2", "Alpha", ".obsidian", ".git", ".hidden"}
	for _, d := range dirs {
		if err := os.MkdirAll(filepath.Join(vaultDir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	files := []string{"Note 10.md", "Note 2.md", "Note 1.md", "readme.MD", "image.png", ".secret.md", "data.json"}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(vaultDir, f), []byte("hello"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(filepath.Join(vaultDir, "Note 1.md"), filepath.Join(vaultDir, "sym.md")); err != nil {
			t.Fatal(err)
		}
	}

	lister := NewDirectoryLister(2, 100*time.Millisecond)

	// Paginate 3 entries at a time.
	var gotNames []string
	var gotKinds []string
	var firstSig string
	cursor := ""
	pages := 0
	for {
		page, err := lister.ListDirectory(vaultDir, "", cursor, 3)
		if err != nil {
			t.Fatalf("ListDirectory page %d: %v", pages, err)
		}
		if pages == 0 {
			firstSig = page.EntrySignature
			if page.Total != 7 {
				t.Fatalf("page.Total = %d, want 7", page.Total)
			}
		} else if page.EntrySignature != firstSig {
			t.Fatalf("EntrySignature changed mid-pagination: %q vs %q", page.EntrySignature, firstSig)
		}
		for _, e := range page.Entries {
			gotNames = append(gotNames, e.Name)
			gotKinds = append(gotKinds, e.Kind)
		}
		pages++
		if !page.HasMore {
			if page.NextCursor != "" {
				t.Fatalf("expected empty NextCursor when HasMore=false, got %q", page.NextCursor)
			}
			break
		}
		cursor = page.NextCursor
	}

	wantNames := []string{"Alpha", "Folder 2", "Folder 10", "Note 1.md", "Note 2.md", "Note 10.md", "readme.MD"}
	wantKinds := []string{"folder", "folder", "folder", "file", "file", "file", "file"}
	if strings.Join(gotNames, "|") != strings.Join(wantNames, "|") {
		t.Fatalf("got order %v, want %v", gotNames, wantNames)
	}
	if strings.Join(gotKinds, "|") != strings.Join(wantKinds, "|") {
		t.Fatalf("got kinds %v, want %v", gotKinds, wantKinds)
	}
	if pages != 3 {
		t.Fatalf("expected 3 pages for 7 items @ limit=3, got %d", pages)
	}

	// Cursor expires after TTL.
	p0, err := lister.ListDirectory(vaultDir, "", "", 2)
	if err != nil || !p0.HasMore {
		t.Fatalf("expected paginated first page, got (%+v, %v)", p0, err)
	}
	time.Sleep(130 * time.Millisecond)
	if _, err := lister.ListDirectory(vaultDir, "", p0.NextCursor, 2); !errors.Is(err, ErrCursorExpired) {
		t.Fatalf("expired cursor error = %v, want ErrCursorExpired", err)
	}

	// EntrySignature changes when directory contents change.
	if err := os.WriteFile(filepath.Join(vaultDir, "Note 99.md"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	pAfter, err := lister.ListDirectory(vaultDir, "", "", 10)
	if err != nil {
		t.Fatalf("ListDirectory after add: %v", err)
	}
	if pAfter.EntrySignature == firstSig {
		t.Fatalf("expected EntrySignature to change after adding Note 99.md")
	}
}

func TestDocumentCRUD_OptimisticLockSizeLimitAndLifecycle(t *testing.T) {
	vaultDir := t.TempDir()

	// CreateIfMissing write.
	w1, err := WriteDocument(vaultDir, WriteDocumentRequest{
		RelativePath:    "notes/spec.md",
		Content:         "# Spec v1\n",
		CreateIfMissing: true,
	})
	if err != nil {
		t.Fatalf("WriteDocument create: %v", err)
	}
	if w1.SHA256 == "" || w1.Conflict {
		t.Fatalf("unexpected create result: %+v", w1)
	}

	// ReadDocument returns matching content & SHA256.
	doc, err := ReadDocument(vaultDir, "notes/spec.md")
	if err != nil {
		t.Fatalf("ReadDocument: %v", err)
	}
	if doc.Content != "# Spec v1\n" || doc.SHA256 != w1.SHA256 {
		t.Fatalf("ReadDocument mismatch: %+v vs %+v", doc, w1)
	}

	// Write with matching ExpectedSHA256 succeeds.
	w2, err := WriteDocument(vaultDir, WriteDocumentRequest{
		RelativePath:   "notes/spec.md",
		Content:        "# Spec v2\n",
		ExpectedSHA256: doc.SHA256,
	})
	if err != nil {
		t.Fatalf("WriteDocument v2: %v", err)
	}
	if w2.SHA256 == w1.SHA256 || w2.Conflict {
		t.Fatalf("expected updated sha256 without conflict, got %+v", w2)
	}

	// Write with stale ExpectedSHA256 returns Conflict + CurrentSHA256 + ErrConflict.
	wConflict, err := WriteDocument(vaultDir, WriteDocumentRequest{
		RelativePath:   "notes/spec.md",
		Content:        "# Stale overwrite\n",
		ExpectedSHA256: doc.SHA256,
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("stale write err = %v, want ErrConflict", err)
	}
	if !wConflict.Conflict || wConflict.CurrentSHA256 != w2.SHA256 {
		t.Fatalf("conflict result = %+v, want Conflict=true CurrentSHA256=%q", wConflict, w2.SHA256)
	}

	// Content on disk must remain v2.
	docCheck, err := ReadDocument(vaultDir, "notes/spec.md")
	if err != nil || docCheck.Content != "# Spec v2\n" {
		t.Fatalf("disk content altered on conflict: (%+v, %v)", docCheck, err)
	}

	// Enforce 2 MiB size limit on write and read.
	oversized := strings.Repeat("a", MaxDocumentBytes+1)
	if _, err := WriteDocument(vaultDir, WriteDocumentRequest{
		RelativePath:    "notes/big.md",
		Content:         oversized,
		CreateIfMissing: true,
	}); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversized write err = %v, want ErrTooLarge", err)
	}
	if err := os.WriteFile(filepath.Join(vaultDir, "notes", "big-on-disk.md"), []byte(oversized), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadDocument(vaultDir, "notes/big-on-disk.md"); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversized read err = %v, want ErrTooLarge", err)
	}

	// CreateFolder, Rename, Delete.
	if folderRel, err := CreateFolder(vaultDir, "projects/2026"); err != nil || folderRel != "projects/2026" {
		t.Fatalf("CreateFolder = (%q, %v)", folderRel, err)
	}
	movedRel, err := Rename(vaultDir, "notes/spec.md", "projects/2026/spec-final.md")
	if err != nil || movedRel != "projects/2026/spec-final.md" {
		t.Fatalf("Rename = (%q, %v)", movedRel, err)
	}
	if _, err := ReadDocument(vaultDir, "notes/spec.md"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("old path after rename = %v, want ErrNotFound", err)
	}
	if movedDoc, err := ReadDocument(vaultDir, movedRel); err != nil || movedDoc.Content != "# Spec v2\n" {
		t.Fatalf("moved doc = (%+v, %v)", movedDoc, err)
	}

	// Delete file and refuse deleting vault root.
	if err := Delete(vaultDir, movedRel); err != nil {
		t.Fatalf("Delete file: %v", err)
	}
	if err := Delete(vaultDir, ""); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("Delete root = %v, want ErrInvalidPath", err)
	}
}

func TestCreateUntitled_ConcurrentOExcl(t *testing.T) {
	vaultDir := t.TempDir()
	if _, err := CreateFolder(vaultDir, "Inbox"); err != nil {
		t.Fatalf("CreateFolder(Inbox): %v", err)
	}
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)

	const workers = 20
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		created []string
		errs    []error
	)

	start := make(chan struct{})
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			doc, err := CreateUntitled(vaultDir, "Inbox", now)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, err)
				return
			}
			created = append(created, doc.RelativePath)
		}()
	}
	close(start)
	wg.Wait()

	if len(errs) != 0 {
		t.Fatalf("concurrent CreateUntitled errors: %v", errs)
	}
	if len(created) != workers {
		t.Fatalf("created %d files, want %d", len(created), workers)
	}

	sort.Strings(created)
	want := make([]string, 0, workers)
	want = append(want, "Inbox/Untitled 2026-11-25.md")
	for i := 2; i <= workers; i++ {
		want = append(want, fmt.Sprintf("Inbox/Untitled 2026-11-25 %d.md", i))
	}
	sort.Strings(want)

	for i := range want {
		if created[i] != want[i] {
			t.Fatalf("created[%d] = %q, want %q (all: %v)", i, created[i], want[i], created)
		}
	}
}
