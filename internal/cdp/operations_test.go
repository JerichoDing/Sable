package cdp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func browserFixture(t *testing.T) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><title>Example %s</title>
<label>Name <input id="name"></label><button id="submit" onclick="document.querySelector('#output').textContent=document.querySelector('#name').value">Submit</button>
<p id="output">Local browser test fixture, independent of the public internet.</p>
<label>Choice<select id="choice"><option value="a">Alpha</option><option value="b">Beta</option></select></label>
<input type="file" aria-label="Upload" id="file"><button id="double" ondblclick="this.textContent='Twice'">Double</button>
<button id="remove" onclick="this.remove()">Remove</button>
<a href="/second">Second page</a><div style="height:2000px"></div><button>Bottom</button>
<script>globalThis.__pilot={observe(){throw Error('page world compromised')}};</script>`, r.URL.Path)
	}))
	t.Cleanup(s.Close)
	return s
}

func fixtureTab(t *testing.T) (*Tab, *httptest.Server) {
	t.Helper()
	if _, err := FindChrome(); err != nil {
		t.Skip(err)
	}
	b, err := Launch(true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	tab, err := b.NewTab()
	if err != nil {
		t.Fatal(err)
	}
	server := browserFixture(t)
	if err = tab.Navigate(server.URL); err != nil {
		t.Fatal(err)
	}
	return tab, server
}

func runBrowser(t *testing.T, tab *Tab, action string, args Operation) Result {
	t.Helper()
	r, err := tab.Execute(context.Background(), action, args)
	if err != nil {
		t.Fatalf("%s: %v", action, err)
	}
	return r
}
func findRef(t *testing.T, tab *Tab, selector string) string {
	t.Helper()
	r := runBrowser(t, tab, "find", Operation{Selector: selector})
	if r.Observation == nil || len(r.Observation.Elements) != 1 {
		t.Fatalf("find %s: %+v", selector, r)
	}
	return r.Observation.Elements[0].Ref
}

func TestBrowserOperationsLocalFormAndReferenceIsolation(t *testing.T) {
	tab, server := fixtureTab(t)
	input := findRef(t, tab, "#name")
	runBrowser(t, tab, "fill", Operation{Ref: input, Text: "中文与 emoji 🐈"})
	runBrowser(t, tab, "click", Operation{Ref: findRef(t, tab, "#submit")})
	if got := runBrowser(t, tab, "extract", Operation{Selector: "#output"}).Text; got != "中文与 emoji 🐈" {
		t.Fatalf("input lost: %q", got)
	}
	runBrowser(t, tab, "select", Operation{Ref: findRef(t, tab, "#choice"), Values: []string{"b"}})
	if got := runBrowser(t, tab, "script", Operation{Script: `document.querySelector('#choice').value`}).Value; got != "b" {
		t.Fatalf("select: %v", got)
	}
	runBrowser(t, tab, "key", Operation{Ref: input, Key: "End"})
	runBrowser(t, tab, "key", Operation{Key: "!"})
	if got := runBrowser(t, tab, "script", Operation{Script: `document.querySelector('#name').value`}).Value; got != "中文与 emoji 🐈!" {
		t.Fatalf("key: %v", got)
	}
	runBrowser(t, tab, "click", Operation{Ref: findRef(t, tab, "#double"), ClickCount: 2})
	if got := runBrowser(t, tab, "extract", Operation{Selector: "#double"}).Text; got != "Twice" {
		t.Fatalf("double click: %q", got)
	}
	removed := findRef(t, tab, "#remove")
	runBrowser(t, tab, "click", Operation{Ref: removed})
	if _, err := tab.Execute(context.Background(), "click", Operation{Ref: removed}); err == nil {
		t.Fatal("detached ref was accepted")
	}
	file := filepath.Join(t.TempDir(), "fixture.txt")
	if err := os.WriteFile(file, []byte("local upload"), 0600); err != nil {
		t.Fatal(err)
	}
	runBrowser(t, tab, "upload", Operation{Ref: findRef(t, tab, "#file"), Paths: []string{file}})
	if got := runBrowser(t, tab, "script", Operation{Script: `document.querySelector('#file').files[0].name`}).Value; got != "fixture.txt" {
		t.Fatalf("upload: %v", got)
	}
	runBrowser(t, tab, "scroll", Operation{DeltaY: 500})
	if got := runBrowser(t, tab, "script", Operation{Script: `scrollY`}).Value; got.(float64) <= 0 {
		t.Fatal("scroll did not move")
	}
	if got := runBrowser(t, tab, "screenshot", Operation{}).PNG; len(got) < 1000 {
		t.Fatal("empty screenshot")
	}
	other, err := tab.b.NewTab()
	if err != nil {
		t.Fatal(err)
	}
	if err = other.Navigate(server.URL); err != nil {
		t.Fatal(err)
	}
	if _, err := other.Execute(context.Background(), "fill", Operation{Ref: input, Text: "bad"}); err == nil {
		t.Fatal("cross-tab ref accepted")
	}
	runBrowser(t, tab, "navigate", Operation{URL: server.URL + "/second"})
	if _, err := tab.Execute(context.Background(), "fill", Operation{Ref: input, Text: "bad"}); err == nil {
		t.Fatal("old document ref accepted")
	}
	runBrowser(t, tab, "back", Operation{})
	if got := runBrowser(t, tab, "observe", Operation{}).Observation.URL; got != server.URL+"/" {
		t.Fatalf("back: %q", got)
	}
	runBrowser(t, tab, "forward", Operation{})
	if got := runBrowser(t, tab, "observe", Operation{}).Observation.URL; got != server.URL+"/second" {
		t.Fatalf("forward: %q", got)
	}
	beforeReload := findRef(t, tab, "#name")
	runBrowser(t, tab, "reload", Operation{})
	if _, err := tab.Execute(context.Background(), "fill", Operation{Ref: beforeReload, Text: "bad"}); err == nil {
		t.Fatal("reload retained refs")
	}
	if m := tab.CachedMetadata(); !strings.Contains(m.Title, "Example") || m.URL != server.URL+"/second" {
		t.Fatalf("cached metadata: %+v", m)
	}
}

func TestBrowserWaitCancellationAndClosedTarget(t *testing.T) {
	tab, _ := fixtureTab(t)
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	_, err := tab.Execute(ctx, "wait", Operation{Selector: "#not-there"})
	if !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
		t.Fatalf("wait cancellation: %v", err)
	}
	// A queued, already canceled click must not execute after the current work.
	tab.op <- struct{}{}
	queued, cancelQueued := context.WithCancel(context.Background())
	cancelQueued()
	if _, err := tab.Execute(queued, "navigate", Operation{URL: "https://invalid.example"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled queue: %v", err)
	}
	<-tab.op
	if got := runBrowser(t, tab, "observe", Operation{}).Observation; got == nil {
		t.Fatal("cancel closed target")
	}
	if err := tab.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := tab.Execute(context.Background(), "observe", Operation{}); err == nil {
		t.Fatal("closed target used")
	}
}
