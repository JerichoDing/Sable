package computer

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"mygo-pilot/internal/pi"
	"mygo-pilot/internal/protocol"
)

// A real SDK loop and authenticated Go/Bun transport, with a fake desktop so
// regular tests never inject OS input or request system permissions.
func TestComputerRealSDKTransportGrantObserveInputAndStop(t *testing.T) {
	bun, err := exec.LookPath("bun")
	if err != nil {
		t.Skip("Bun required for offline SDK fixture")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	dir := t.TempDir()
	binary := filepath.Join(dir, "computer-sdk-sidecar")
	source, err := filepath.Abs("../../sidecar/test-fixtures/browser-sdk-sidecar.ts")
	if err != nil {
		t.Fatal(err)
	}
	if out, err := exec.CommandContext(ctx, bun, "build", source, "--compile", "--outfile", binary).CombinedOutput(); err != nil {
		t.Fatalf("build fixture: %v\n%s", err, out)
	}
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("MYGO_PI_SIDECAR", binary)
	c, err := pi.Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	backend := fakeBackend(t)
	host := New(backend)
	defer host.Close()
	host.SetStopShortcutReady(true)
	if err = c.SetNativeHandler(ctx, []string{"computer"}, host.Handle); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(dir, "project")
	if err = os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err = c.CreateSession(ctx, protocol.SessionRequest{SessionID: "sdk-computer", ProjectRoot: root}); err != nil {
		t.Fatal(err)
	}
	run := func(id string, steps []map[string]any) []protocol.Event {
		t.Helper()
		data, _ := json.Marshal(map[string]any{"capability": "computer", "steps": steps})
		if err = c.Prompt(ctx, protocol.PromptRequest{SessionID: "sdk-computer", RunID: id, Text: string(data)}); err != nil {
			t.Fatal(err)
		}
		var results []protocol.Event
		for {
			select {
			case e, open := <-c.Events():
				if !open {
					t.Fatal("SDK transport closed before session settlement")
				}
				if e.RunID != id {
					continue
				}
				if e.Type == "tool-end" {
					results = append(results, e)
				}
				// Agent-end can precede lifecycle settlement. Wait for the actual
				// session-end before submitting the next Run.
				if e.Type == protocol.EventSessionEnd {
					host.EndRun("sdk-computer", id)
					return results
				}
			case <-ctx.Done():
				t.Fatal("SDK desktop run timeout")
				return nil
			}
		}
	}
	steps := []map[string]any{{"action": "observe", "args": map[string]any{}}}
	denied := run("denied", steps)
	if len(denied) != 1 || !denied[0].ToolIsError {
		t.Fatalf("default grant rejection: %+v", denied)
	}
	if err = host.Grant(ctx, pi.NativeScope{SessionID: "sdk-computer", ProjectRoot: root}, "display-left"); err != nil {
		t.Fatal(err)
	}
	steps = append(steps, map[string]any{"action": "click", "args": map[string]any{"captureId": "$latest", "x": 200, "y": 100}}, map[string]any{"action": "stop", "args": map[string]any{}})
	results := run("allowed", steps)
	if len(results) != 3 {
		t.Fatalf("tool results: %+v", results)
	}
	for _, r := range results {
		if r.ToolIsError {
			t.Fatalf("tool error: %s", r.ToolResult)
		}
	}
	backend.mu.Lock()
	inputs := append([]Input(nil), backend.calls...)
	backend.mu.Unlock()
	if len(inputs) != 1 || inputs[0].Point != (Point{-300, -50}) {
		t.Fatalf("SDK coordinates: %+v", inputs)
	}
	if host.Status("sdk-computer").Granted {
		t.Fatal("SDK stop retained grant")
	}
}
