package cdp

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/chromedp/cdproto/browser"
	cdproto "github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

const maxDownloadBytes = 128 * 1024 * 1024

type Download struct {
	Data     []byte
	Filename string
}
type downloadSink struct{ receive func(any) }

func (b *Browser) cancelDownload(id string) {
	ctx, cancel := context.WithTimeout(b.browserCtx, 3*time.Second)
	defer cancel()
	_, _ = cdproto.Call(ctx, chromedp.FromContext(b.browserCtx).Browser, browser.CancelDownload, browser.CancelDownloadParams{GUID: id})
}
func (b *Browser) initDownloads(ctx context.Context) error {
	if err := chromedp.ListenBrowser(b.browserCtx, func(event any) {
		b.mu.Lock()
		sink := b.downloadSink
		b.mu.Unlock()
		if sink != nil {
			sink.receive(event)
			return
		}
		if e, ok := event.(*browser.EventDownloadWillBegin); ok {
			go b.cancelDownload(e.GUID)
		}
	}); err != nil {
		return err
	}
	return b.setDownloads(ctx, "deny", "")
}

func (b *Browser) setDownloads(ctx context.Context, behavior, dir string) error {
	events := true
	_, err := cdproto.Call(ctx, chromedp.FromContext(b.browserCtx).Browser, browser.SetDownloadBehavior, browser.SetDownloadBehaviorParams{Behavior: browser.SetDownloadBehaviorBehavior(behavior), DownloadPath: dir, EventsEnabled: &events})
	return err
}

// Download captures exactly one download from this tab. Chrome's download
// setting is browser-wide, so the lease is global and files first go to a
// private quarantine, never directly to a session directory. A different tab's
// download fails the lease and is canceled instead of being misattributed.
// Outside a lease Chrome denies downloads, including delayed page scripts.
func (t *Tab) Download(parent context.Context, args Operation) (result Download, err error) {
	if (args.URL == "") == (args.Ref == "") {
		return result, fmt.Errorf("download requires exactly one of url or ref")
	}
	if args.URL != "" {
		if err = validURL(args.URL); err != nil {
			return result, err
		}
		if args.URL == "about:blank" {
			return result, fmt.Errorf("download requires HTTP(S)")
		}
	}
	ctx, release, err := t.operationContextTimeout(parent, 120*time.Second)
	if err != nil {
		return result, err
	}
	defer release()
	select {
	case t.b.downloadGate <- struct{}{}:
	case <-ctx.Done():
		return result, ctx.Err()
	}
	defer func() { <-t.b.downloadGate }()
	if err = ctx.Err(); err != nil {
		return result, err
	}
	doc, ownedFrames, err := t.documentFor(ctx, args)
	if err != nil {
		return result, err
	}
	if args.URL != "" && args.FrameID != "" {
		return result, fmt.Errorf("URL downloads use the whole tab; omit frameId")
	}
	frames := map[cdproto.FrameID]bool{}
	for _, f := range ownedFrames {
		frames[cdproto.FrameID(f.ID)] = true
	}
	dir, err := os.MkdirTemp("", "pilot-download-")
	if err != nil {
		return result, err
	}
	t.b.mu.Lock()
	if t.b.bcancel == nil {
		t.b.mu.Unlock()
		os.RemoveAll(dir)
		return result, fmt.Errorf("browser closed")
	}
	t.b.downloadDirs = append(t.b.downloadDirs, dir)
	t.b.mu.Unlock()
	triggerCtx, stopTrigger := context.WithCancel(ctx)
	var mu sync.Mutex
	var guid, filename string
	var completed bool
	var failure error
	var revoked bool
	triggerReturned := make(chan struct{})
	triggerStarted := false
	sink := &downloadSink{}
	all := map[string]bool{}
	changed := make(chan struct{}, 1)
	signal := func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	}
	defer func() {
		stopTrigger()
		cleanup, stop := context.WithTimeout(t.b.browserCtx, 3*time.Second)
		defer stop()
		// A canceled navigate can still be waiting for response sniffing before
		// Chrome assigns a download GUID. CancelDownload alone cannot stop it.
		if err != nil || ctx.Err() != nil {
			tabCleanup, stopTab := context.WithTimeout(t.ctx, time.Second)
			_, _ = chromedp.Call(tabCleanup, page.StopLoading, cdproto.Empty{})
			stopTab()
		}
		// Revoke before cleaning files or allowing the next lease to start.
		if reset := t.b.setDownloads(cleanup, "deny", ""); reset != nil && t.b.browserCtx.Err() == nil {
			t.b.Close()
			if err == nil {
				err = fmt.Errorf("download policy could not be reset: %w", reset)
			}
		}
		mu.Lock()
		revoked = true
		ids := make([]string, 0, len(all))
		for id, done := range all {
			if !done {
				ids = append(ids, id)
			}
		}
		mu.Unlock()
		for _, id := range ids {
			_, _ = cdproto.Call(cleanup, chromedp.FromContext(t.b.browserCtx).Browser, browser.CancelDownload, browser.CancelDownloadParams{GUID: id})
		}
		t.b.mu.Lock()
		if t.b.downloadSink == sink {
			t.b.downloadSink = nil
		}
		t.b.mu.Unlock()
		if triggerStarted {
			select {
			case <-triggerReturned:
			case <-cleanup.Done():
				_ = t.Close()
			}
		}
		// Windows may keep a canceled .crdownload handle briefly. Browser.Close
		// repeats cleanup after the process exits; no quarantined file is shared.
		_ = os.RemoveAll(dir)
	}()
	sink.receive = func(event any) {
		mu.Lock()
		defer mu.Unlock()
		switch e := event.(type) {
		case *browser.EventDownloadWillBegin:
			if revoked {
				go t.b.cancelDownload(e.GUID)
				return
			}
			all[e.GUID] = false
			if !frames[e.FrameID] || guid != "" {
				failure = fmt.Errorf("unexpected concurrent download; no file delivered")
				signal()
				return
			}
			if !filepath.IsLocal(e.GUID) || filepath.Base(e.GUID) != e.GUID {
				failure = fmt.Errorf("invalid download identifier")
				signal()
				return
			}
			guid, filename = e.GUID, e.SuggestedFilename
		case *browser.EventDownloadProgress:
			if _, ok := all[e.GUID]; !ok {
				return
			}
			if string(e.State) == "completed" || string(e.State) == "canceled" {
				all[e.GUID] = true
			}
			if e.GUID != guid {
				return
			}
			if e.ReceivedBytes > maxDownloadBytes || e.TotalBytes > maxDownloadBytes {
				failure = fmt.Errorf("download exceeds 128 MiB")
				signal()
				return
			}
			switch string(e.State) {
			case "completed":
				completed = true
				signal()
			case "canceled":
				failure = fmt.Errorf("download canceled by Chrome")
				signal()
			}
		}
	}
	t.b.mu.Lock()
	t.b.downloadSink = sink
	t.b.mu.Unlock()
	if err = t.b.setDownloads(ctx, "allowAndName", dir); err != nil {
		return result, err
	}
	triggered := make(chan error, 1)
	triggerStarted = true
	go func() {
		defer close(triggerReturned)
		if args.URL != "" {
			r, e := chromedp.Call(triggerCtx, page.Navigate, page.NavigateParams{URL: args.URL})
			if e == nil && r.ErrorText != "" && !r.IsDownload {
				e = fmt.Errorf("download navigation: %s", r.ErrorText)
			}
			triggered <- e
		} else {
			dc, done := doc.boundContext(triggerCtx)
			defer done()
			triggered <- doc.interact(dc, "click", Operation{Ref: args.Ref})
		}
	}()
	triggerDone := false
	for {
		mu.Lock()
		done, failed, id, name := completed, failure, guid, filename
		mu.Unlock()
		if failed != nil {
			return result, failed
		}
		if done && triggerDone {
			f, e := os.Open(filepath.Join(dir, id))
			if e != nil {
				return result, e
			}
			defer f.Close()
			data, e := io.ReadAll(io.LimitReader(f, maxDownloadBytes+1))
			if e != nil {
				return result, e
			}
			if len(data) > maxDownloadBytes {
				return result, fmt.Errorf("download exceeds 128 MiB")
			}
			if e = ctx.Err(); e != nil {
				return result, e
			}
			return Download{Data: data, Filename: name}, nil
		}
		select {
		case <-ctx.Done():
			return result, ctx.Err()
		case e := <-triggered:
			triggerDone = true
			triggered = nil
			if e != nil {
				return result, e
			}
		case <-changed:
		}
	}
}
