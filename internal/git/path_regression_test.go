package git

import (
	"path/filepath"
	"testing"
)

func TestStatusPreservesLiteralQuotedPath(t *testing.T) {
	root := setupRepo(t)
	name := `"literal.txt"`
	write(t, root, name, "fixture")
	entries, err := Status(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Path != name {
		t.Fatalf("literal path changed: %+v", entries)
	}
}

func TestWorktreeListPreservesSpecialPaths(t *testing.T) {
	root := setupRepo(t)
	for i, name := range []string{"中文 空格", "line\nbreak", "trailing\r"} {
		path := filepath.Join(t.TempDir(), name)
		if err := WorktreeAddDetached(root, path); err != nil {
			t.Fatal(err)
		}
		realPath, err := filepath.EvalSymlinks(path)
		if err != nil {
			t.Fatal(err)
		}
		entries, err := WorktreeList(root)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, entry := range entries {
			if entry.Path == realPath {
				found = true
				if entry.Branch != "" {
					t.Errorf("detached branch: %q", entry.Branch)
				}
			}
		}
		if !found {
			t.Errorf("case %d: missing exact path %q in %+v", i, realPath, entries)
		}
	}
}
