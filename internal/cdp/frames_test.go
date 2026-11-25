package cdp

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

func TestBrowserSameAndCrossSiteFrames(t *testing.T) {
	tab, _ := fixtureTab(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/download" {
			w.Header().Set("Content-Disposition", `attachment; filename="frame.txt"`)
			fmt.Fprint(w, "frame download")
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.URL.Path == "/" {
			cross := "http://localhost:" + strings.Split(r.Host, ":")[1]
			fmt.Fprintf(w, `<style>body{margin:40px}iframe{width:600px;height:250px;border:7px solid gray;transform:scale(.8);transform-origin:top left;display:block}</style><iframe name="same" src="/form"></iframe><iframe name="cross" src="%s/form?nested=1"></iframe>`, cross)
		} else if r.URL.Path == "/nested" {
			fmt.Fprint(w, `<label>Deep<input id="name"></label><button id="submit" onclick="this.textContent=document.querySelector('input').value">Commit</button>`)
		} else {
			fmt.Fprint(w, `<label>Name<input id="name"></label><button id="submit" onclick="this.textContent=document.querySelector('input').value">Commit</button>`)
			fmt.Fprint(w, `<input type="file" id="file" onchange="document.querySelector('#filename').textContent=this.files[0].name"><p id="filename"></p><a href="/download" id="download">Download</a>`)
			if r.URL.Query().Get("nested") == "1" {
				fmt.Fprint(w, `<iframe name="nested" src="/nested" style="width:400px;height:80px;margin:20px;border:4px solid blue;transform:scale(.9);transform-origin:top left"></iframe>`)
			}
		}
	}))
	defer server.Close()
	runBrowser(t, tab, "navigate", Operation{URL: server.URL})
	obs := runBrowser(t, tab, "observe", Operation{}).Observation
	deadline := time.Now().Add(5 * time.Second)
	for len(obs.Frames) < 4 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
		obs = runBrowser(t, tab, "observe", Operation{}).Observation
	}
	if len(obs.Frames) != 4 {
		t.Fatalf("want root, same, cross and nested frames: %+v", obs.Frames)
	}
	remote, _ := chromedp.Targets(tab.ctx)
	isolated := false
	for _, info := range remote {
		if info.Type == "iframe" && strings.Contains(info.URL, "localhost") {
			isolated = true
		}
	}
	if !isolated {
		t.Fatal("fixture did not create an OOPIF; site isolation must stay enabled")
	}
	var stale, crossID string
	file := filepath.Join(t.TempDir(), "uploaded.txt")
	if err := os.WriteFile(file, []byte("frame upload"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, frame := range obs.Frames {
		if frame.ParentID == "" {
			continue
		}
		input := runBrowser(t, tab, "find", Operation{FrameID: frame.ID, Selector: "#name"}).Observation.Elements[0]
		if input.FrameID != frame.ID {
			t.Fatal("reference missing frame identity")
		}
		text := "中文 " + frame.Name
		runBrowser(t, tab, "fill", Operation{Ref: input.Ref, Text: text})
		runBrowser(t, tab, "key", Operation{Ref: input.Ref, Key: "End"})
		runBrowser(t, tab, "key", Operation{FrameID: frame.ID, Key: "!"})
		button := runBrowser(t, tab, "find", Operation{FrameID: frame.ID, Selector: "#submit"}).Observation.Elements[0]
		runBrowser(t, tab, "click", Operation{Ref: button.Ref})
		if got := runBrowser(t, tab, "extract", Operation{Ref: button.Ref}).Text; got != text+"!" {
			t.Fatalf("%s input/click coordinates wrong: %q", frame.Name, got)
		}
		if frame.Name == "cross" {
			stale, crossID = input.Ref, frame.ID
			upload := runBrowser(t, tab, "find", Operation{FrameID: frame.ID, Selector: "#file"}).Observation.Elements[0].Ref
			runBrowser(t, tab, "upload", Operation{Ref: upload, Paths: []string{file}})
			if got := runBrowser(t, tab, "extract", Operation{FrameID: frame.ID, Selector: "#filename"}).Text; got != "uploaded.txt" {
				t.Fatalf("frame upload: %q", got)
			}
			link := runBrowser(t, tab, "find", Operation{FrameID: frame.ID, Selector: "#download"}).Observation.Elements[0].Ref
			download, err := tab.Download(context.Background(), Operation{Ref: link})
			if err != nil || string(download.Data) != "frame download" {
				t.Fatalf("frame download: %+v %v", download, err)
			}
		}
	}
	// The native host may select a document only inside the already-owned tab.
	other, err := tab.b.NewTab()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = other.Execute(context.Background(), "find", Operation{FrameID: obs.Frames[1].ID, Selector: "input"}); err == nil {
		t.Fatal("foreign frame accepted")
	}
	runBrowser(t, tab, "script", Operation{Script: `(()=>{const e=document.createElement('div');e.id='cover';Object.assign(e.style,{position:'fixed',inset:0,zIndex:999,background:'white'});document.body.append(e);return true})()`})
	if _, err = tab.Execute(context.Background(), "click", Operation{Ref: stale}); err == nil {
		t.Fatal("obscured frame accepted")
	}
	runBrowser(t, tab, "script", Operation{Script: `document.querySelector('#cover').remove()`})
	// A process swap keeps the frame ID, but must discard old execution worlds.
	runBrowser(t, tab, "script", Operation{Script: `new Promise(resolve=>{const f=document.querySelector('iframe[name=cross]');f.onload=()=>resolve(true);f.src='/form?changed=1'})`})
	if _, err = tab.Execute(context.Background(), "fill", Operation{Ref: stale, Text: "bad"}); err == nil {
		t.Fatal("pre-navigation frame reference accepted")
	}
	fresh := runBrowser(t, tab, "find", Operation{FrameID: crossID, Selector: "#name"}).Observation.Elements[0].Ref
	runBrowser(t, tab, "fill", Operation{Ref: fresh, Text: "new document"})
	runBrowser(t, tab, "script", Operation{Script: `new Promise(resolve=>{const f=document.querySelector('iframe[name=cross]');f.onload=()=>resolve(true);f.src='http://localhost:'+location.port+'/form?again=1'})`})
	if _, err = tab.Execute(context.Background(), "fill", Operation{Ref: fresh, Text: "bad"}); err == nil {
		t.Fatal("pre-process-swap reference accepted")
	}
	fresh = runBrowser(t, tab, "find", Operation{FrameID: crossID, Selector: "#name"}).Observation.Elements[0].Ref
	runBrowser(t, tab, "fill", Operation{Ref: fresh, Text: "back in remote frame"})
	runBrowser(t, tab, "script", Operation{Script: `document.querySelector('iframe[name=cross]').remove()`})
	if _, err = tab.Execute(context.Background(), "fill", Operation{Ref: stale, Text: "bad"}); err == nil {
		t.Fatal("removed frame ref accepted")
	}
}
