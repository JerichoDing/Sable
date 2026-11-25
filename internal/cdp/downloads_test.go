package cdp

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDownloadURLAndClickUseBrowserCookies(t *testing.T) {
	tab, _ := fixtureTab(t)
	data := []byte{0, 1, 2, 255, 128, 0}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.SetCookie(w, &http.Cookie{Name: "download-auth", Value: "local-test", Path: "/"})
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<a id="download" href="/file">Download</a>`))
			return
		}
		cookie, err := r.Cookie("download-auth")
		if err != nil || cookie.Value != "local-test" {
			http.Error(w, "no cookie", 403)
			return
		}
		w.Header().Set("Content-Disposition", `attachment; filename="fixture.bin"`)
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(data)
	}))
	defer server.Close()
	defer server.CloseClientConnections()
	if err := tab.Navigate(server.URL); err != nil {
		t.Fatal(err)
	}
	for _, args := range []Operation{{URL: server.URL + "/file"}, {Ref: findRef(t, tab, "#download")}} {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		got, err := tab.Download(ctx, args)
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got.Data, data) || got.Filename != "fixture.bin" {
			t.Fatalf("download: %+v", got)
		}
	}
	if err := tab.Navigate(server.URL + "/file"); err == nil || !strings.Contains(err.Error(), "browser_download") {
		t.Fatalf("unmanaged download not rejected: %v", err)
	}
}

func TestDownloadCancellationStopsNetworkAndPreservesTab(t *testing.T) {
	tab, _ := fixtureTab(t)
	started, stopped := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Disposition", `attachment; filename="slow.bin"`)
		w.Header().Set("Content-Type", "application/octet-stream")
		w.WriteHeader(200)
		_, _ = w.Write([]byte("start"))
		w.(http.Flusher).Flush()
		close(started)
		<-r.Context().Done()
		close(stopped)
	}))
	defer server.Close()
	defer server.CloseClientConnections()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := tab.Download(ctx, Operation{URL: server.URL}); done <- err }()
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("download did not start")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("download did not cancel")
	}
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("download network request survived cancellation")
	}
	if _, err := tab.Execute(context.Background(), "observe", Operation{}); err != nil {
		t.Fatalf("cancellation destroyed tab: %v", err)
	}
}

func TestForeignTabDownloadCannotFulfillLease(t *testing.T) {
	tab, _ := fixtureTab(t)
	other, err := tab.b.NewTab()
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Disposition", `attachment; filename="file.bin"`)
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write([]byte("download"))
		w.(http.Flusher).Flush()
		if r.URL.Path == "/slow" {
			close(started)
			<-r.Context().Done()
		}
	}))
	defer server.Close()
	defer server.CloseClientConnections()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := tab.Download(ctx, Operation{URL: server.URL + "/slow"}); done <- err }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	_ = other.Navigate(server.URL + "/foreign")
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "unexpected concurrent download") {
			t.Fatalf("foreign result: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("lease did not reject foreign download")
	}
}
