package vault

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func minimalPNG() []byte {
	return []byte{
		0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n',
		0x00, 0x00, 0x00, 0x0d, 'I', 'H', 'D', 'R',
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x02, 0x00, 0x00, 0x00, 0x90, 0x77, 0x53, 0xde,
	}
}

func minimalJPEG() []byte {
	return []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0x01, 0xff, 0xd9}
}

func minimalGIF() []byte {
	return []byte("GIF89a\x01\x00\x01\x00\x80\x00\x00\x00\x00\x00\xff\xff\xff!\xf9\x04\x01\x00\x00\x00\x00,\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x02D\x01\x00;")
}

func minimalWebP() []byte {
	return []byte{'R', 'I', 'F', 'F', 0x10, 0x00, 0x00, 0x00, 'W', 'E', 'B', 'P', 'V', 'P', '8', ' ', 0x00, 0x00, 0x00, 0x00}
}

func TestResolveMedia_MagicBytesSizeAndSafety(t *testing.T) {
	vaultDir := t.TempDir()
	assetsDir := filepath.Join(vaultDir, "notes", "assets")
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	writeAsset := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(assetsDir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	writeAsset("ok.png", minimalPNG())
	writeAsset("ok.jpg", minimalJPEG())
	writeAsset("ok.gif", minimalGIF())
	writeAsset("ok.webp", minimalWebP())
	writeAsset("ok.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><rect width="10" height="10"/></svg>`))
	writeAsset("spoof.png", []byte("not actually a png file"))
	writeAsset("evil.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`))
	writeAsset("evil2.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"></svg>`))
	writeAsset("notes.txt", []byte("plain text"))

	// Valid images resolve properly relative to notePath.
	validCases := []struct {
		src      string
		wantMIME string
	}{
		{"assets/ok.png", "image/png"},
		{"assets/ok.jpg", "image/jpeg"},
		{"assets/ok.gif", "image/gif"},
		{"assets/ok.webp", "image/webp"},
		{"assets/ok.svg", "image/svg+xml"},
	}
	for _, tc := range validCases {
		asset, err := ResolveMedia(vaultDir, "notes/page.md", tc.src)
		if err != nil {
			t.Errorf("ResolveMedia(%q) failed: %v", tc.src, err)
			continue
		}
		if asset.MIMEType != tc.wantMIME || asset.Size <= 0 {
			t.Errorf("ResolveMedia(%q) = %+v, want MIME %q", tc.src, asset, tc.wantMIME)
		}
	}

	// Spoofed magic bytes, unsafe SVGs, and non-image extensions are rejected.
	for _, src := range []string{"assets/spoof.png", "assets/evil.svg", "assets/evil2.svg", "assets/notes.txt"} {
		if _, err := ResolveMedia(vaultDir, "notes/page.md", src); !errors.Is(err, ErrInvalidMedia) {
			t.Errorf("ResolveMedia(%q) err = %v, want ErrInvalidMedia", src, err)
		}
	}

	// Traversal outside vault rejected.
	if _, err := ResolveMedia(vaultDir, "notes/page.md", "../../etc/passwd.png"); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("ResolveMedia traversal err = %v, want ErrInvalidPath", err)
	}

	// >10 MiB file rejected with ErrTooLarge.
	huge := append(minimalPNG(), bytes.Repeat([]byte{0}, MaxMediaBytes)...)
	writeAsset("huge.png", huge)
	if _, err := ResolveMedia(vaultDir, "notes/page.md", "assets/huge.png"); !errors.Is(err, ErrTooLarge) {
		t.Errorf("ResolveMedia huge err = %v, want ErrTooLarge", err)
	}
}

func TestSavePastedImage_ObsidianAttachmentConfigAndFallback(t *testing.T) {
	t.Run("fallback to noteDir/assets when app.json absent", func(t *testing.T) {
		vaultDir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(vaultDir, "notes"), 0o755); err != nil {
			t.Fatal(err)
		}

		saved, err := SavePastedImage(vaultDir, "notes/daily.md", minimalPNG(), "image/png")
		if err != nil {
			t.Fatalf("SavePastedImage fallback: %v", err)
		}
		if !strings.HasPrefix(saved.RelativePath, "notes/assets/pasted-image-") || !strings.HasSuffix(saved.RelativePath, ".png") {
			t.Fatalf("unexpected fallback RelativePath: %q", saved.RelativePath)
		}
		if !strings.HasPrefix(saved.LinkPath, "assets/pasted-image-") {
			t.Fatalf("unexpected fallback LinkPath: %q", saved.LinkPath)
		}
		if saved.MIMEType != "image/png" {
			t.Fatalf("unexpected MIME: %q", saved.MIMEType)
		}
	})

	t.Run("reads vault-relative attachmentFolderPath from .obsidian/app.json", func(t *testing.T) {
		vaultDir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(vaultDir, ".obsidian"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(
			filepath.Join(vaultDir, ".obsidian", "app.json"),
			[]byte(`{"attachmentFolderPath": "attachments/img"}`),
			0o644,
		); err != nil {
			t.Fatal(err)
		}

		saved, err := SavePastedImage(vaultDir, "docs/spec.md", minimalJPEG(), "image/jpeg")
		if err != nil {
			t.Fatalf("SavePastedImage vault attachmentFolderPath: %v", err)
		}
		if !strings.HasPrefix(saved.RelativePath, "attachments/img/pasted-image-") || !strings.HasSuffix(saved.RelativePath, ".jpg") {
			t.Fatalf("unexpected RelativePath: %q", saved.RelativePath)
		}
	})

	t.Run("reads note-relative ./sub attachmentFolderPath from .obsidian/app.json", func(t *testing.T) {
		vaultDir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(vaultDir, ".obsidian"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(
			filepath.Join(vaultDir, ".obsidian", "app.json"),
			[]byte(`{"attachmentFolderPath": "./media"}`),
			0o644,
		); err != nil {
			t.Fatal(err)
		}

		saved, err := SavePastedImage(vaultDir, "docs/nested/spec.md", minimalWebP(), "image/webp")
		if err != nil {
			t.Fatalf("SavePastedImage note-relative attachmentFolderPath: %v", err)
		}
		if !strings.HasPrefix(saved.RelativePath, "docs/nested/media/pasted-image-") || !strings.HasSuffix(saved.RelativePath, ".webp") {
			t.Fatalf("unexpected RelativePath: %q", saved.RelativePath)
		}
	})

	t.Run("rejects invalid magic bytes and oversized payloads", func(t *testing.T) {
		vaultDir := t.TempDir()
		if _, err := SavePastedImage(vaultDir, "note.md", []byte("not an image"), "image/png"); !errors.Is(err, ErrInvalidMedia) {
			t.Fatalf("invalid bytes err = %v, want ErrInvalidMedia", err)
		}
		oversized := append(minimalPNG(), bytes.Repeat([]byte{0}, MaxMediaBytes)...)
		if _, err := SavePastedImage(vaultDir, "note.md", oversized, "image/png"); !errors.Is(err, ErrTooLarge) {
			t.Fatalf("oversized err = %v, want ErrTooLarge", err)
		}
	})

	t.Run("concurrent pastes produce unique files via O_EXCL", func(t *testing.T) {
		vaultDir := t.TempDir()
		const n = 10
		var (
			wg    sync.WaitGroup
			mu    sync.Mutex
			paths = make(map[string]struct{}, n)
			errs  []error
		)
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				saved, err := SavePastedImage(vaultDir, "note.md", minimalPNG(), "image/png")
				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					errs = append(errs, err)
					return
				}
				paths[saved.RelativePath] = struct{}{}
			}()
		}
		wg.Wait()
		if len(errs) != 0 {
			t.Fatalf("concurrent SavePastedImage errors: %v", errs)
		}
		if len(paths) != n {
			t.Fatalf("got %d unique files, want %d", len(paths), n)
		}
	})
}
