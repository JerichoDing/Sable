package browser

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mygo-pilot/internal/cdp"
	"mygo-pilot/internal/pi"
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/workspace"
)

func browserCall(s *Service, scope pi.NativeScope, action string, args protocol.BrowserOperation) (protocol.BrowserResult, error) {
	v, err := s.Handle(context.Background(), scope, protocol.NativeCall{SessionID: scope.SessionID, ProjectRoot: scope.ProjectRoot, RunID: "test-run", Capability: "browser", Action: action, Args: args})
	if err != nil {
		return protocol.BrowserResult{}, err
	}
	return v.(protocol.BrowserResult), nil
}
func TestSessionOwnershipClosedTargetAndArtifacts(t *testing.T) {
	if _, err := cdp.FindChrome(); err != nil {
		t.Skip(err)
	}
	base := t.TempDir()
	s := New(true, workspace.New(filepath.Join(base, "workbenches")))
	defer s.Close()
	a := pi.NativeScope{SessionID: "session-a", ProjectRoot: base}
	b := pi.NativeScope{SessionID: "session-b", ProjectRoot: base}
	ta, err := browserCall(s, a, "new", protocol.BrowserOperation{})
	if err != nil {
		t.Fatal(err)
	}
	tb, err := browserCall(s, b, "new", protocol.BrowserOperation{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = browserCall(s, b, "script", protocol.BrowserOperation{TabID: ta.Tab.ID, Script: `document.body.textContent='cross-session'`}); err == nil {
		t.Fatal("cross-session operation accepted")
	}
	if _, err = browserCall(s, a, "preview", protocol.BrowserOperation{HTML: `<!doctype html><title>Preview</title><button>Private session A</button>`}); err != nil {
		t.Fatal(err)
	}
	observed, err := browserCall(s, a, "observe", protocol.BrowserOperation{})
	if err != nil || !strings.Contains(observed.Observation.Text, "Private session A") {
		t.Fatalf("preview: %+v %v", observed, err)
	}
	previewURL := observed.Tab.URL
	shot, err := browserCall(s, a, "screenshot", protocol.BrowserOperation{})
	if err != nil {
		t.Fatal(err)
	}
	image, err := os.ReadFile(shot.ArtifactPath)
	if err != nil || len(image) < 1000 || shot.MimeType != "image/png" || shot.ImageBase64 == "" {
		t.Fatalf("artifact missing: %v", err)
	}
	if !strings.HasPrefix(shot.ArtifactPath, filepath.Join(base, "workbenches")+string(filepath.Separator)) {
		t.Fatal("artifact outside workbench")
	}
	if _, err = browserCall(s, a, "select_tab", protocol.BrowserOperation{TabID: tb.Tab.ID}); err == nil {
		t.Fatal("selected another session tab")
	}
	// Closing the active tab leaves an explicit stale selection. It cannot
	// silently target another session's tab or another tab of this session.
	if _, err = browserCall(s, a, "close", protocol.BrowserOperation{}); err != nil {
		t.Fatal(err)
	}
	if _, err = browserCall(s, a, "observe", protocol.BrowserOperation{}); err == nil {
		t.Fatal("closed active tab silently replaced")
	}
	if r, err := browserCall(s, b, "observe", protocol.BrowserOperation{}); err != nil || r.Tab.ID != tb.Tab.ID {
		t.Fatalf("other session damaged: %v", err)
	}
	if r, err := http.Get(previewURL); err == nil {
		r.Body.Close()
		t.Fatal("closed tab preview still serving")
	}
	data, _ := json.Marshal(s.Audit(""))
	if strings.Contains(string(data), "Private session A") || strings.Contains(string(data), "cross-session") {
		t.Fatal("audit leaked page/script input")
	}
	a.ReadOnly = true
	if _, err = browserCall(s, a, "new", protocol.BrowserOperation{}); err == nil {
		t.Fatal("readonly browser operation accepted")
	}
	s.Close()
	if _, err = browserCall(s, b, "new", protocol.BrowserOperation{}); err == nil {
		t.Fatal("closed service relaunched browser")
	}
}

func TestUploadAndPreviewAuthorizedRootBoundaries(t *testing.T) {
	root, outside, attached := t.TempDir(), t.TempDir(), t.TempDir()
	write := func(path, value string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, "index.html"), `<title>Local</title><link rel="stylesheet" href="style.css">`)
	write(filepath.Join(root, "style.css"), "body{color:red}")
	write(filepath.Join(root, ".env"), "SECRET=true")
	secret := filepath.Join(outside, "secret.txt")
	write(secret, "secret")
	write(filepath.Join(attached, "allowed.txt"), "attached")
	if err := os.Symlink(secret, filepath.Join(root, "escape.txt")); err != nil {
		t.Fatal(err)
	}
	scope := pi.NativeScope{SessionID: "files-test", ProjectRoot: root, AttachedDirs: []string{attached}}
	for _, p := range []string{secret, filepath.Join(root, "escape.txt"), "../secret.txt"} {
		if f, err := openAllowed(scope, p); err == nil {
			f.Close()
			t.Fatalf("outside file allowed: %s", p)
		}
	}
	paths, cleanup, err := prepareUpload(context.Background(), scope, []string{filepath.Join(attached, "allowed.txt")})
	if err != nil {
		t.Fatal(err)
	}
	staged := paths[0]
	write(filepath.Join(attached, "allowed.txt"), "changed after staging")
	if content, err := os.ReadFile(staged); err != nil || string(content) != "attached" {
		t.Fatal("upload did not pin original file contents")
	}
	cleanup()
	if _, err := os.Stat(staged); !os.IsNotExist(err) {
		t.Fatal("staged upload not cleaned")
	}
	p, err := newPreview(scope, "index.html", "")
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	get := func(path string) (int, string) {
		t.Helper()
		r, err := http.Get(path)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return r.StatusCode, string(b)
	}
	if code, body := get(p.url); code != 200 || !strings.Contains(body, "Local") {
		t.Fatalf("preview entry: %d %q", code, body)
	}
	prefix := strings.TrimSuffix(p.url, "index.html")
	if code, body := get(prefix + "style.css"); code != 200 || body != "body{color:red}" {
		t.Fatalf("preview resource: %d %q", code, body)
	}
	for _, path := range []string{"escape.txt", ".env", "../secret.txt"} {
		if code, _ := get(prefix + path); code != 404 {
			t.Fatalf("preview served %s: %d", path, code)
		}
	}
	req, _ := http.NewRequest("GET", p.url, nil)
	req.Host = "attacker.example"
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if r.StatusCode != 404 {
		t.Fatal("preview accepted DNS rebinding host")
	}
}

func TestScreenshotWriteRejectsWorkbenchSymlinkEscape(t *testing.T) {
	base, outside := t.TempDir(), t.TempDir()
	s := New(true, workspace.New(base))
	defer s.Close()
	scope := pi.NativeScope{SessionID: "abcdefgh-test", ProjectRoot: t.TempDir()}
	project := filepath.Join(base, workspace.Slugify(scope.ProjectRoot))
	if err := os.MkdirAll(project, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(project, "abcdefgh")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.saveArtifact(context.Background(), scope, []byte("image")); err == nil {
		t.Fatal("artifact followed escaping workbench symlink")
	}
	entries, err := os.ReadDir(outside)
	if err != nil || len(entries) != 0 {
		t.Fatal("outside directory modified")
	}
}

func TestExplicitNewRestartsClosedBrowserWithoutRetargetingOldIDs(t *testing.T) {
	s := New(true, nil)
	defer s.Close()
	scope := pi.NativeScope{SessionID: "recovery", ProjectRoot: t.TempDir()}
	first, err := browserCall(s, scope, "new", protocol.BrowserOperation{})
	if err != nil {
		t.Fatal(err)
	}
	s.Existing().Close() // Chrome's own close/crash is observed by Browser.Closed too.
	if s.Existing() != nil {
		t.Fatal("UI retained a dead browser")
	}
	if _, err = browserCall(s, scope, "observe", protocol.BrowserOperation{}); err == nil {
		t.Fatal("closed active tab silently replaced")
	}
	next, err := browserCall(s, scope, "new", protocol.BrowserOperation{})
	if err != nil {
		t.Fatal(err)
	}
	if next.Tab.ID == first.Tab.ID {
		t.Fatal("reused stale tab identity")
	}
	if _, err = browserCall(s, scope, "observe", protocol.BrowserOperation{TabID: first.Tab.ID}); err == nil {
		t.Fatal("old ID targeted a replacement browser")
	}
	if _, err = browserCall(s, scope, "observe", protocol.BrowserOperation{TabID: next.Tab.ID}); err != nil {
		t.Fatal(err)
	}
}
