package vault

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestNormalizeRelativePath_Valid(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"note.md", "note.md"},
		{"folder/note.md", "folder/note.md"},
		{`folder\sub\note.md`, "folder/sub/note.md"},
		{"2026/11/Daily Note (1).md", "2026/11/Daily Note (1).md"},
		{"a/b/c.MD", "a/b/c.MD"},
		{"中文/笔记.md", "中文/笔记.md"},
		{"console.md", "console.md"},
		{"com10.md", "com10.md"},
	}
	for _, tc := range cases {
		got, err := NormalizeRelativePath(tc.in)
		if err != nil {
			t.Errorf("NormalizeRelativePath(%q) unexpected error: %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("NormalizeRelativePath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestNormalizeRelativePath_Rejected(t *testing.T) {
	invalid := []string{
		"",
		"   ",
		"/etc/passwd",
		`\Windows\System32`,
		`\\server\share\note.md`,
		"//server/share/note.md",
		"C:note.md",
		"C:/note.md",
		`C:\note.md`,
		"a//b.md",
		"a/",
		"a/./b.md",
		".",
		"..",
		"../secret.md",
		"a/../b.md",
		"a/b/..",
		"note\x00.md",
		"note\n.md",
		"note.md:stream",
		"dir:ads/note.md",
		"folder /note.md",
		"folder/note.md ",
		"folder/note.md.",
		"folder ./note.md",
		"folder./note.md",
		"CON",
		"con.md",
		"PRN.txt",
		"AUX",
		"NUL.md",
		"COM1",
		"com9.md",
		"LPT1",
		"lpt9.tar.gz",
		"nested/COM3.md",
		"nested/NUL/note.md",
	}
	for _, in := range invalid {
		got, err := NormalizeRelativePath(in)
		if err == nil {
			t.Errorf("NormalizeRelativePath(%q) succeeded with %q, expected ErrInvalidPath", in, got)
			continue
		}
		if !errors.Is(err, ErrInvalidPath) {
			t.Errorf("NormalizeRelativePath(%q) error = %v, want ErrInvalidPath", in, err)
		}
	}
}

func TestSafeResolve_SymlinkAndEscapeProtection(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation requires elevated privileges on Windows")
	}

	vaultDir := t.TempDir()
	outsideDir := t.TempDir()

	// Real file and dir inside vault.
	realDir := filepath.Join(vaultDir, "notes")
	if err := os.MkdirAll(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	realNote := filepath.Join(realDir, "ok.md")
	if err := os.WriteFile(realNote, []byte("# OK\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Secret file outside vault.
	secretFile := filepath.Join(outsideDir, "secret.md")
	if err := os.WriteFile(secretFile, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Symlinked directory pointing outside vault.
	if err := os.Symlink(outsideDir, filepath.Join(vaultDir, "escape-dir")); err != nil {
		t.Fatal(err)
	}
	// Symlinked leaf file pointing outside vault.
	if err := os.Symlink(secretFile, filepath.Join(realDir, "escape.md")); err != nil {
		t.Fatal(err)
	}
	// Symlinked leaf file pointing inside vault (must still be rejected).
	if err := os.Symlink(realNote, filepath.Join(realDir, "internal-link.md")); err != nil {
		t.Fatal(err)
	}
	// Dangling symlink.
	if err := os.Symlink(filepath.Join(outsideDir, "missing.md"), filepath.Join(realDir, "dangling.md")); err != nil {
		t.Fatal(err)
	}

	// Valid existing file.
	absPath, normRel, canonRoot, info, err := SafeResolveExisting(vaultDir, "notes/ok.md")
	if err != nil {
		t.Fatalf("SafeResolveExisting(notes/ok.md) failed: %v", err)
	}
	if normRel != "notes/ok.md" || info.IsDir() {
		t.Fatalf("unexpected resolved result: rel=%q isDir=%v", normRel, info.IsDir())
	}
	if err := VerifyNoSymlinkEscape(canonRoot, absPath); err != nil {
		t.Fatalf("VerifyNoSymlinkEscape(valid) failed: %v", err)
	}

	// Valid non-existent leaf under real directory (for create/write).
	if _, normRel, _, err := SafeResolve(vaultDir, "notes/new-note.md"); err != nil || normRel != "notes/new-note.md" {
		t.Fatalf("SafeResolve(new-note.md) = (%q, %v), want ok", normRel, err)
	}
	if _, _, _, _, err := SafeResolveExisting(vaultDir, "notes/new-note.md"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("SafeResolveExisting(new-note.md) err = %v, want ErrNotFound", err)
	}

	// Symlink directory escape (existing and non-existing leaf).
	for _, rel := range []string{
		"escape-dir/secret.md",
		"escape-dir/new.md",
		"notes/escape.md",
		"notes/internal-link.md",
		"notes/dangling.md",
	} {
		_, _, _, err := SafeResolve(vaultDir, rel)
		if !errors.Is(err, ErrSymlinkRejected) {
			t.Errorf("SafeResolve(%q) err = %v, want ErrSymlinkRejected", rel, err)
		}
	}

	// Symlinked vault root itself must be rejected.
	rootLink := filepath.Join(t.TempDir(), "vault-link")
	if err := os.Symlink(vaultDir, rootLink); err != nil {
		t.Fatal(err)
	}
	if _, err := CanonicalRoot(rootLink); !errors.Is(err, ErrSymlinkRejected) {
		t.Errorf("CanonicalRoot(symlink) err = %v, want ErrSymlinkRejected", err)
	}
}
