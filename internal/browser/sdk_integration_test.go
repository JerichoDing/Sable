package browser

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sable/internal/pi"
	"sable/internal/protocol"
	"sable/internal/workspace"
)

// TestBrowserNativeCallJSONWireTransport exercises Service.Handle using exact
// JSON-decoded protocol.NativeCall payloads (matching internal/pi's wire path
// to the sidecar) without relying on Chrome/CDP or unrelated sidecar modules.
func TestBrowserNativeCallJSONWireTransport(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "project")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	host, _ := newTestService(t, workspace.New(filepath.Join(dir, "workbench")))
	scope := pi.NativeScope{SessionID: "wire-browser", ProjectRoot: root}

	invokeWire := func(action string, rawArgsJSON string) (map[string]any, error) {
		wire := `{"sessionId":"wire-browser","projectRoot":` + mustJSON(t, root) + `,"runId":"run-1","capability":"browser","action":` + mustJSON(t, action) + `,"args":` + rawArgsJSON + `}`
		var call protocol.NativeCall
		if err := json.Unmarshal([]byte(wire), &call); err != nil {
			t.Fatalf("unmarshal NativeCall: %v", err)
		}
		val, err := host.Handle(context.Background(), scope, call)
		if err != nil {
			return nil, err
		}
		b, err := json.Marshal(val)
		if err != nil {
			t.Fatalf("marshal result: %v", err)
		}
		var out map[string]any
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatalf("unmarshal result: %v", err)
		}
		return out, nil
	}

	// 1. Unknown argument field must be rejected strictly.
	if _, err := invokeWire("new_tab", `{"unknownField":true}`); err == nil || !strings.Contains(err.Error(), "invalid browser arguments") {
		t.Fatalf("expected unknown field error, got: %v", err)
	}

	// 2. Quiet draft tab creation returns retained=false and openedByAgent=true over JSON wire.
	created, err := invokeWire("new_tab", `{"url":"example.com"}`)
	if err != nil {
		t.Fatalf("new_tab wire: %v", err)
	}
	tabObj := created["tab"].(map[string]any)
	if tabObj["retained"] != false || tabObj["openedByAgent"] != true {
		t.Fatalf("unexpected wire tab metadata: %+v", tabObj)
	}

	// 3. Observe returns generation + editable element without legacy 30KB text dump.
	obsOut, err := invokeWire("observe", `{"maxElements":240}`)
	if err != nil {
		t.Fatalf("observe wire: %v", err)
	}
	obs := obsOut["observation"].(map[string]any)
	elems := obs["elements"].([]any)
	if len(elems) == 0 {
		t.Fatalf("expected observed elements: %+v", obs)
	}
	firstElem := elems[0].(map[string]any)
	if firstElem["editable"] != true {
		t.Fatalf("expected editable=true on observed textbox: %+v", firstElem)
	}
	ref := firstElem["ref"].(string)

	// 4. Unsupported cross-frame targeting is rejected cleanly.
	if _, err := invokeWire("find", `{"frameId":"unsupported-frame","selector":"#inside"}`); err == nil {
		t.Fatal("accepted unsupported frameId over wire")
	}

	// 5. Fill using observed ref succeeds.
	if _, err := invokeWire("fill", `{"ref":`+mustJSON(t, ref)+`,"text":"原生通道"}`); err != nil {
		t.Fatalf("fill wire: %v", err)
	}

	// 6. Script exceeding 20,000 chars is rejected.
	if _, err := invokeWire("script", `{"script":`+mustJSON(t, strings.Repeat("a", MaxScriptLength+1))+`}`); err == nil {
		t.Fatal("accepted oversized script over wire")
	}

	// 7. Screenshot saves artifact inside workbench and returns imageBase64 + mimeType.
	shot, err := invokeWire("screenshot", `{}`)
	if err != nil {
		t.Fatalf("screenshot wire: %v", err)
	}
	artifactPath, _ := shot["artifactPath"].(string)
	if artifactPath == "" {
		t.Fatalf("missing artifactPath: %+v", shot)
	}
	if _, err := os.Stat(artifactPath); err != nil {
		t.Fatalf("artifact file missing: %v", err)
	}
	if shot["mimeType"] != "image/png" || shot["imageBase64"] == "" {
		t.Fatalf("missing image payload: %+v", shot)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
