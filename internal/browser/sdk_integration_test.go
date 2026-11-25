package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"mygo-pilot/internal/cdp"
	"mygo-pilot/internal/pi"
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/workspace"
)

func TestBrowserRealSDKTransportAndChrome(t *testing.T) {
	if _, err := cdp.FindChrome(); err != nil {
		t.Skip(err)
	}
	bun, err := exec.LookPath("bun")
	if err != nil {
		t.Skip("Bun required for offline SDK fixture")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	dir := t.TempDir()
	binary := filepath.Join(dir, "browser-sdk-sidecar")
	source, err := filepath.Abs("../../sidecar/test-fixtures/browser-sdk-sidecar.ts")
	if err != nil {
		t.Fatal(err)
	}
	build := exec.CommandContext(ctx, bun, "build", source, "--compile", "--outfile", binary)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("fixture build: %v\n%s", err, out)
	}
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("MYGO_PI_SIDECAR", binary)
	c, err := pi.Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	host := New(true, workspace.New(filepath.Join(dir, "workbench")))
	defer host.Close()
	entered := make(chan string, 32)
	if err = c.SetNativeHandler(ctx, []string{"browser"}, func(ctx context.Context, scope pi.NativeScope, call protocol.NativeCall) (any, error) {
		entered <- call.Action
		return host.Handle(ctx, scope, call)
	}); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(dir, "project")
	if err = os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err = c.CreateSession(ctx, protocol.SessionRequest{SessionID: "sdk-browser", ProjectRoot: root}); err != nil {
		t.Fatal(err)
	}
	var seq int
	run := func(action string, args protocol.BrowserOperation, approve *bool) (protocol.Event, protocol.Event) {
		t.Helper()
		seq++
		request, _ := json.Marshal(map[string]any{"action": action, "args": args})
		runID := fmt.Sprint(seq)
		if err := c.Prompt(ctx, protocol.PromptRequest{SessionID: "sdk-browser", RunID: runID, Text: string(request)}); err != nil {
			t.Fatal(err)
		}
		var tool protocol.Event
		for {
			select {
			case event := <-c.Events():
				if event.Type == protocol.EventPermissionRequest {
					if approve == nil {
						t.Fatal("unexpected approval")
					}
					if err := c.ResolvePermission(ctx, protocol.ResolvePermissionRequest{SessionID: event.SessionID, RequestID: event.RequestID, Allow: *approve}); err != nil {
						t.Fatal(err)
					}
				}
				if event.Type == protocol.EventToolEnd {
					tool = event
				}
				if event.Type == protocol.EventSessionEnd {
					return tool, event
				}
			case <-ctx.Done():
				t.Fatal("SDK browser run did not end")
			}
		}
	}
	decode := func(event protocol.Event) protocol.BrowserResult {
		t.Helper()
		if event.ToolIsError {
			t.Fatalf("tool error: %s", event.ToolResult)
		}
		var result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		}
		if err := json.Unmarshal([]byte(event.ToolResult), &result); err != nil || len(result.Content) == 0 {
			t.Fatalf("tool result: %s %v", event.ToolResult, err)
		}
		var browser protocol.BrowserResult
		if err := json.Unmarshal([]byte(result.Content[0].Text), &browser); err != nil {
			t.Fatalf("browser result: %q: %v", result.Content[0].Text, err)
		}
		return browser
	}
	allow := true
	tool, end := run("new", protocol.BrowserOperation{}, &allow)
	tab := decode(tool).Tab
	if tab == nil || end.Outcome != "succeeded" {
		t.Fatalf("new: %+v %+v", tool, end)
	}
	tool, _ = run("preview", protocol.BrowserOperation{HTML: `<!doctype html><title>SDK fixture</title><label>姓名<input id="name"></label><button>Submit</button><iframe name="sdk-frame" srcdoc="<label>Frame<input id='inside'></label><button onclick='this.textContent=document.querySelector(&quot;input&quot;).value'>Commit</button>"></iframe>`}, &allow)
	decode(tool)
	tool, _ = run("observe", protocol.BrowserOperation{Selector: "#name"}, nil)
	observed := decode(tool)
	if observed.Observation == nil || len(observed.Observation.Elements) != 1 {
		t.Fatalf("observe: %+v", observed)
	}
	// Native WebView exposes top-level DOM tools. Cross-frame CDP coverage
	// remains in internal/cdp; the SDK must not advertise unsupported targeting.
	tool, _ = run("find", protocol.BrowserOperation{FrameID: "unsupported-frame", Selector: "#inside"}, nil)
	if !tool.ToolIsError {
		t.Fatal("SDK accepted unsupported frame targeting")
	}
	tool, _ = run("fill", protocol.BrowserOperation{Ref: observed.Observation.Elements[0].Ref, Text: "原生通道"}, &allow)
	decode(tool)
	deny := false
	tool, _ = run("script", protocol.BrowserOperation{Script: `document.querySelector('#name').value='unauthorized'`}, &deny)
	if !tool.ToolIsError {
		t.Fatal("denied script executed")
	}
	for len(entered) > 0 {
		if action := <-entered; action == "script" {
			t.Fatal("denied script reached host")
		}
	}
	tool, _ = run("script", protocol.BrowserOperation{Script: `document.querySelector('#name').value`}, &allow)
	if got := decode(tool).Value; got != "原生通道" {
		t.Fatalf("approved script: %v", got)
	}
	tool, _ = run("screenshot", protocol.BrowserOperation{}, nil)
	shot := decode(tool)
	if _, err = os.Stat(shot.ArtifactPath); err != nil {
		t.Fatal(err)
	}
}
