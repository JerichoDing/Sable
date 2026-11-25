package browser

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"sable/internal/pi"
	"sable/internal/protocol"
	"sable/internal/workspace"
)

func TestSessionOwnershipClosedTargetAndArtifacts(t *testing.T) {
	base := t.TempDir()
	s, _ := newTestService(t, workspace.New(filepath.Join(base, "workbenches")))
	a := pi.NativeScope{SessionID: "session-a", ProjectRoot: base}
	b := pi.NativeScope{SessionID: "session-b", ProjectRoot: base}

	ta, err := browserCall(s, a, "new_tab", Operation{})
	if err != nil {
		t.Fatal(err)
	}
	tb, err := browserCall(s, b, "new_tab", Operation{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = browserCall(s, b, "script", Operation{TabID: ta.Tab.ID, Script: `document.body.textContent='cross-session'`}); err == nil {
		t.Fatal("cross-session operation accepted")
	}
	prev, err := browserCall(s, a, "preview_open", Operation{HTML: `<!doctype html><title>Preview</title><button>Private session A</button>`})
	if err != nil {
		t.Fatal(err)
	}
	previewURL := prev.Tab.URL
	if r, err := http.Get(previewURL); err != nil || r.StatusCode != 200 {
		t.Fatalf("preview HTTP server unreachable: %v", err)
	} else {
		r.Body.Close()
	}

	shot, err := browserCall(s, a, "screenshot", Operation{})
	if err != nil {
		t.Fatal(err)
	}
	image, err := os.ReadFile(shot.ArtifactPath)
	if err != nil || len(image) < 100 || shot.MimeType != "image/png" || shot.ImageBase64 == "" {
		t.Fatalf("artifact missing: %v len=%d", err, len(image))
	}
	if !strings.HasPrefix(shot.ArtifactPath, filepath.Join(base, "workbenches")+string(filepath.Separator)) {
		t.Fatal("artifact outside workbench")
	}
	if _, err = browserCall(s, a, "select_tab", Operation{TabID: tb.Tab.ID}); err == nil {
		t.Fatal("selected another session tab")
	}

	// Closing the active tab leaves an explicit stale selection.
	if _, err = browserCall(s, a, "close_tab", Operation{}); err != nil {
		t.Fatal(err)
	}
	if _, err = browserCall(s, a, "observe", Operation{}); err == nil {
		t.Fatal("closed active tab silently replaced")
	}
	if r, err := browserCall(s, b, "observe", Operation{}); err != nil || r.Tab.ID != tb.Tab.ID {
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
	if _, err = browserCall(s, a, "new_tab", Operation{}); err == nil {
		t.Fatal("readonly browser operation accepted")
	}
	s.Close()
	if _, err = browserCall(s, b, "new_tab", Operation{}); err == nil {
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
	// Directory preview with escaping index.html symlink must be rejected.
	badDir := filepath.Join(root, "bad-dir")
	if err := os.MkdirAll(badDir, 0700); err != nil {
		t.Fatal(err)
	}
	outsideHTML := filepath.Join(outside, "evil.html")
	write(outsideHTML, "<h1>escape</h1>")
	if err := os.Symlink(outsideHTML, filepath.Join(badDir, "index.html")); err != nil {
		t.Fatal(err)
	}
	// Directory preview with valid index.htm fallback.
	htmDir := filepath.Join(root, "htm-dir")
	if err := os.MkdirAll(htmDir, 0700); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(htmDir, "index.htm"), `<h1>HTM Fallback</h1>`)

	scope := pi.NativeScope{SessionID: "files-test", ProjectRoot: root, AttachedDirs: []string{attached}}
	for _, p := range []string{secret, filepath.Join(root, "escape.txt"), "../secret.txt"} {
		if f, _, err := openAllowed(scope, p); err == nil {
			f.Close()
			t.Fatalf("outside file allowed: %s", p)
		}
	}
	// Authorized upload files succeed and encode payload properly.
	payloads, err := ReadAuthorizedUploadFiles(context.Background(), scope, []string{filepath.Join(attached, "allowed.txt")}, MaxUploadFileBytes)
	if err != nil {
		t.Fatal(err)
	}
	if len(payloads) != 1 || payloads[0].Name != "allowed.txt" {
		t.Fatalf("unexpected upload payload: %+v", payloads)
	}
	decoded, err := base64.StdEncoding.DecodeString(payloads[0].Base64)
	if err != nil || string(decoded) != "attached" {
		t.Fatalf("upload payload content mismatch: %q %v", string(decoded), err)
	}
	// Outside/symlink upload paths must be rejected.
	if _, err := ReadAuthorizedUploadFiles(context.Background(), scope, []string{secret}, MaxUploadFileBytes); err == nil {
		t.Fatal("outside upload file accepted")
	}
	if _, err := ReadAuthorizedUploadFiles(context.Background(), scope, []string{filepath.Join(root, "escape.txt")}, MaxUploadFileBytes); err == nil {
		t.Fatal("symlink escape upload file accepted")
	}
	// Size limit check.
	if _, err := ReadAuthorizedUploadFiles(context.Background(), scope, []string{filepath.Join(attached, "allowed.txt")}, 4); err == nil {
		t.Fatal("oversized upload accepted")
	}

	// Escaping directory preview must fail.
	if _, err := newPreview(scope, "bad-dir", ""); err == nil {
		t.Fatal("directory preview followed escaping index.html symlink")
	}
	// Valid index.htm directory preview works.
	pHtm, err := newPreview(scope, "htm-dir", "")
	if err != nil {
		t.Fatal(err)
	}
	defer pHtm.close()
	if !strings.HasSuffix(pHtm.url, "/index.htm") {
		t.Fatalf("expected index.htm URL, got %q", pHtm.url)
	}

	p, err := newPreview(scope, "index.html", "")
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	get := func(u string) (int, string) {
		t.Helper()
		r, err := http.Get(u)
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
	s, _ := newTestService(t, workspace.New(base))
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
	s, _ := newTestService(t, nil)
	scope := pi.NativeScope{SessionID: "recovery", ProjectRoot: t.TempDir()}
	first, err := browserCall(s, scope, "new_tab", Operation{})
	if err != nil {
		t.Fatal(err)
	}
	s.Existing().Close()
	if s.Existing() != nil {
		t.Fatal("UI retained a dead browser")
	}
	if _, err = browserCall(s, scope, "observe", Operation{}); err == nil {
		t.Fatal("closed active tab silently replaced")
	}
	next, err := browserCall(s, scope, "new_tab", Operation{})
	if err != nil {
		t.Fatal(err)
	}
	if next.Tab.ID == first.Tab.ID {
		t.Fatal("reused stale tab identity")
	}
	if _, err = browserCall(s, scope, "observe", Operation{TabID: first.Tab.ID}); err == nil {
		t.Fatal("old ID targeted a replacement browser")
	}
	if _, err = browserCall(s, scope, "observe", Operation{TabID: next.Tab.ID}); err != nil {
		t.Fatal(err)
	}
}

func TestSearchQueryGoogleToBingFallback(t *testing.T) {
	s, eng := newTestService(t, nil)
	s.SearchFallbackTimeout = 40 * time.Millisecond
	var attempted []string
	var mu sync.Mutex
	eng.mu.Lock()
	eng.onExec = func(tab *fakeTab, ctx context.Context, action string, args Operation) (Result, error) {
		if action == "navigate" {
			mu.Lock()
			attempted = append(attempted, args.URL)
			mu.Unlock()
			if strings.Contains(args.URL, "google.com") {
				<-ctx.Done()
				return Result{}, ctx.Err()
			}
			tab.mu.Lock()
			tab.meta.URL = args.URL
			tab.meta.Title = "Bing Search"
			meta := tab.meta
			tab.mu.Unlock()
			return Result{Tab: &meta}, nil
		}
		meta := tab.CachedMetadata()
		return Result{Tab: &meta}, nil
	}
	eng.mu.Unlock()

	scope := pi.NativeScope{SessionID: "search-fallback", ProjectRoot: t.TempDir()}
	created, err := browserCall(s, scope, "new_tab", Operation{})
	if err != nil {
		t.Fatal(err)
	}
	res, err := browserCall(s, scope, "navigate", Operation{TabID: created.Tab.ID, URL: "sable browser engine"})
	if err != nil {
		t.Fatalf("search fallback failed: %v", err)
	}
	if !strings.Contains(res.Tab.URL, "bing.com/search?q=sable+browser+engine") {
		t.Fatalf("expected Bing fallback URL, got %q", res.Tab.URL)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(attempted) != 2 || !strings.Contains(attempted[0], "google.com") || !strings.Contains(attempted[1], "bing.com") {
		t.Fatalf("unexpected navigation attempts: %v", attempted)
	}
}

func TestAll23ActionsDispatchAndStaleRefGenerationRejected(t *testing.T) {
	root := t.TempDir()
	uploadFile := filepath.Join(root, "sample.txt")
	if err := os.WriteFile(uploadFile, []byte("hello upload"), 0600); err != nil {
		t.Fatal(err)
	}
	previewFile := filepath.Join(root, "demo.html")
	if err := os.WriteFile(previewFile, []byte("<h1>Demo</h1>"), 0600); err != nil {
		t.Fatal(err)
	}

	s, _ := newTestService(t, workspace.New(filepath.Join(root, "wb")))
	scope := pi.NativeScope{SessionID: "all-23", ProjectRoot: root}

	// 1. new_tab
	t1, err := browserCall(s, scope, "new_tab", Operation{URL: "https://example.com"})
	if err != nil {
		t.Fatalf("new_tab: %v", err)
	}
	// 2. list_tabs
	if r, err := browserCall(s, scope, "list_tabs", Operation{}); err != nil || len(r.Tabs) != 1 {
		t.Fatalf("list_tabs: %+v %v", r, err)
	}
	// 3. navigate
	if _, err := browserCall(s, scope, "navigate", Operation{URL: "example.org/home"}); err != nil {
		t.Fatalf("navigate: %v", err)
	}
	// 4. back, 5. forward, 6. reload
	for _, act := range []string{"back", "forward", "reload"} {
		if _, err := browserCall(s, scope, act, Operation{}); err != nil {
			t.Fatalf("%s: %v", act, err)
		}
	}
	// 7. observe -> gets ref at generation G1
	obs1, err := browserCall(s, scope, "observe", Operation{MaxElements: 240})
	if err != nil || obs1.Observation == nil || len(obs1.Observation.Elements) == 0 {
		t.Fatalf("observe: %+v %v", obs1, err)
	}
	staleRef := obs1.Observation.Elements[0].Ref

	// 8. find -> bumps generation to G2, invalidating staleRef!
	found, err := browserCall(s, scope, "find", Operation{Role: "button", Name: "Submit", MaxResults: 10})
	if err != nil || len(found.Matched) == 0 {
		t.Fatalf("find: %+v %v", found, err)
	}
	freshRef := found.Matched[0].Ref

	// Stale ref from obs1 MUST fail fast in Service.
	if _, err := browserCall(s, scope, "click", Operation{Ref: staleRef}); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("expected stale ref error, got: %v", err)
	}

	// 9..20 atomic interactions with freshRef
	if _, err := browserCall(s, scope, "click", Operation{Ref: freshRef}); err != nil {
		t.Fatalf("click: %v", err)
	}
	if r, err := browserCall(s, scope, "act", Operation{Ref: freshRef, WaitKind: "text", WaitValue: "Done"}); err != nil || r.Wait == nil || !r.Wait.Matched {
		t.Fatalf("act: %+v %v", r, err)
	}
	if _, err := browserCall(s, scope, "fill", Operation{Ref: freshRef, Text: "hello"}); err != nil {
		t.Fatalf("fill: %v", err)
	}
	if _, err := browserCall(s, scope, "type", Operation{Ref: freshRef, Text: " world"}); err != nil {
		t.Fatalf("type: %v", err)
	}
	if _, err := browserCall(s, scope, "press", Operation{Key: "Enter"}); err != nil {
		t.Fatalf("press: %v", err)
	}
	if _, err := browserCall(s, scope, "hover", Operation{Ref: freshRef}); err != nil {
		t.Fatalf("hover: %v", err)
	}
	if _, err := browserCall(s, scope, "drag", Operation{SourceRef: freshRef, TargetRef: freshRef}); err != nil {
		t.Fatalf("drag: %v", err)
	}
	if r, err := browserCall(s, scope, "scroll", Operation{DeltaY: 300}); err != nil || r.ScrollResult == nil || !r.ScrollResult.Moved {
		t.Fatalf("scroll: %+v %v", r, err)
	}
	if r, err := browserCall(s, scope, "select_option", Operation{Selector: "#country", Value: "us", Label: "US"}); err != nil || r.SelectResult == nil {
		t.Fatalf("select_option: %+v %v", r, err)
	}
	if r, err := browserCall(s, scope, "upload", Operation{Ref: freshRef, FilePaths: []string{"sample.txt"}}); err != nil {
		t.Fatalf("upload: %+v %v", r, err)
	}
	if r, err := browserCall(s, scope, "dom_action", Operation{DomAction: "inspect", Selector: "#password"}); err != nil || r.DomResult == nil || r.DomResult.ValuePreview != nil {
		t.Fatalf("dom_action password must mask preview: %+v %v", r, err)
	}
	if r, err := browserCall(s, scope, "extract", Operation{Format: "markdown", MaxChars: 4000}); err != nil || r.ExtractResult == nil {
		t.Fatalf("extract: %+v %v", r, err)
	}
	if r, err := browserCall(s, scope, "wait_for", Operation{Kind: "url", Value: "example.org"}); err != nil || r.Wait == nil || !r.Wait.Matched {
		t.Fatalf("wait_for: %+v %v", r, err)
	}
	if r, err := browserCall(s, scope, "screenshot", Operation{}); err != nil || r.ArtifactPath == "" {
		t.Fatalf("screenshot: %+v %v", r, err)
	}
	if r, err := browserCall(s, scope, "script", Operation{Script: "1+1"}); err != nil || r.Value == nil {
		t.Fatalf("script: %+v %v", r, err)
	}
	if _, err := browserCall(s, scope, "preview_open", Operation{Path: "demo.html"}); err != nil {
		t.Fatalf("preview_open: %v", err)
	}
	if _, err := browserCall(s, scope, "select_tab", Operation{TabID: t1.Tab.ID, Present: true}); err != nil {
		t.Fatalf("select_tab: %v", err)
	}
	if _, err := browserCall(s, scope, "close_tab", Operation{TabID: t1.Tab.ID}); err != nil {
		t.Fatalf("close_tab: %v", err)
	}
	if _, err := browserCall(s, scope, "close_session", Operation{}); err != nil {
		t.Fatalf("close_session: %v", err)
	}
}

func TestPerTabSerialQueueDoesNotBlockSiblingTab(t *testing.T) {
	s, eng := newTestService(t, nil)
	tab1Entered := make(chan struct{})
	releaseTab1 := make(chan struct{})

	scope := pi.NativeScope{SessionID: "concurrent-tabs", ProjectRoot: t.TempDir()}
	r1, err := browserCall(s, scope, "new_tab", Operation{})
	if err != nil {
		t.Fatal(err)
	}
	r2, err := browserCall(s, scope, "new_tab", Operation{})
	if err != nil {
		t.Fatal(err)
	}

	eng.mu.Lock()
	eng.onExec = func(tab *fakeTab, ctx context.Context, action string, args Operation) (Result, error) {
		if tab.ID() == r1.Tab.ID && action == "wait_for" {
			close(tab1Entered)
			<-releaseTab1
		}
		meta := tab.CachedMetadata()
		return Result{Tab: &meta, Wait: &WaitResult{Matched: true}}, nil
	}
	eng.mu.Unlock()

	done1 := make(chan error, 1)
	go func() {
		_, err := browserCall(s, scope, "wait_for", Operation{TabID: r1.Tab.ID, Kind: "text", Value: "x"})
		done1 <- err
	}()
	<-tab1Entered

	// Operation on Tab 2 MUST complete immediately without waiting for Tab 1!
	done2 := make(chan error, 1)
	go func() {
		_, err := browserCall(s, scope, "observe", Operation{TabID: r2.Tab.ID})
		done2 <- err
	}()
	select {
	case err := <-done2:
		if err != nil {
			t.Fatalf("tab 2 observe failed: %v", err)
		}
	case <-time.After(time.Second):
		close(releaseTab1)
		t.Fatal("tab 2 was blocked by tab 1's operation queue")
	}

	close(releaseTab1)
	if err := <-done1; err != nil {
		t.Fatalf("tab 1 wait failed: %v", err)
	}
}

func TestUserContextTracksVisibleTabOnlyWithoutBody(t *testing.T) {
	s, _ := newTestService(t, nil)
	scope := pi.NativeScope{SessionID: "user-ctx", ProjectRoot: t.TempDir()}

	// Draft agent tab must not appear as user focus.
	if _, err := browserCall(s, scope, "new_tab", Operation{URL: "https://example.com/draft"}); err != nil {
		t.Fatal(err)
	}
	if uc := s.UserContext(scope.SessionID); uc != nil {
		t.Fatalf("quiet draft tab leaked into UserContext: %+v", uc)
	}

	// User opens tab and navigates -> UserContext reflects ActiveTabID, URL, Title.
	uTab, err := s.NewUserTab(context.Background(), scope)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UserOperation(context.Background(), uTab.Tab.ID, "navigate", protocol.BrowserOperation{URL: "https://sable.dev/docs"}); err != nil {
		t.Fatal(err)
	}
	uc := s.UserContext(scope.SessionID)
	if uc == nil || uc.ActiveTabID != uTab.Tab.ID || uc.URL != "https://sable.dev/docs" || uc.Title == "" {
		t.Fatalf("unexpected UserContext: %+v", uc)
	}
}
