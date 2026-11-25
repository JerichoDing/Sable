package chat

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMediaImagesRejectsRemoteAbsoluteAndEscape(t *testing.T) {
	root := t.TempDir()
	media := filepath.Join(root, "generated", "media")
	if err := os.MkdirAll(media, 0o755); err != nil {
		t.Fatal(err)
	}
	load := mediaImages(media)
	for _, ref := range []string{"https://example.com/a.png", "data:image/png;base64,x", "/tmp/a.png", "../secret.png"} {
		if _, err := load(ref); err == nil {
			t.Fatalf("media loader accepted %q", ref)
		}
	}
}

func TestMediaImagesRejectsSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	media := filepath.Join(root, "media")
	if err := os.MkdirAll(media, 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside.png")
	if err := os.WriteFile(outside, []byte("not image"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(media, "escape.png")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := mediaImages(media)("escape.png"); err == nil {
		t.Fatal("media loader accepted symlink escape")
	}
}
