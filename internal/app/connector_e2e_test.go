package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"sable/internal/pi"
)

// This drives the same native form and the compiled sidecar against a local,
// credential-free MCP endpoint. No external connector is contacted.
func TestConnectorFormRealSidecarLifecycle(t *testing.T) {
	if os.Getenv("MYGO_PI_SIDECAR") == "" {
		t.Skip("requires compiled sidecar")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("SABLE_ENV", "test")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request", 400)
			return
		}
		if len(req.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		var result any
		switch req.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": "2025-11-25", "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]string{"name": "fixture", "version": "1"}}
		case "tools/list":
			result = map[string]any{"tools": []any{map[string]any{"name": "inspect", "description": "Local fixture", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{}}}}}
		default:
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}))
	t.Cleanup(server.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client, err := pi.Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close() })
	a := newDialogTestApp()
	a.projectRoot, a.mcpWriterOverride = t.TempDir(), client
	a.capabilityWork = func(work func()) { work() }
	tt := foundationTester(a, 1000, 850, a.mcpSection)
	tt.Frame()
	connectorClick(t, tt, "自定义连接器")
	connectorClick(t, tt, "添加自定义连接器")
	connectorClick(t, tt, "连接器名称")
	tt.Type("Local fixture")
	connectorClick(t, tt, "mcp-url")
	tt.Type(server.URL)
	connectorClick(t, tt, "mcp-add")
	if a.mcpErr != "" || a.connectorUI.creating {
		t.Fatalf("create failed: %s", a.mcpErr)
	}
	res, err := client.ListMCPServers(ctx)
	if err != nil || len(res.Servers) != 1 || res.Servers[0].Name != "Local fixture" || res.Servers[0].Config == nil || res.Servers[0].Config.URL != server.URL {
		t.Fatalf("saved configuration: %+v, %v", res.Servers, err)
	}
	tt.Frame()
	if !tt.Focused("连接器管理 Local fixture") {
		t.Fatal("save did not focus the saved connector")
	}
	connectorClick(t, tt, "mcp-edit-Local fixture")
	if a.mcpDraft.url != server.URL {
		t.Fatal("edit did not load saved address")
	}
	connectorClick(t, tt, "连接器名称")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Renamed fixture")
	connectorClick(t, tt, "mcp-add")
	res, err = client.ListMCPServers(ctx)
	if err != nil || len(res.Servers) != 1 || res.Servers[0].Name != "Renamed fixture" || res.Servers[0].Config == nil || res.Servers[0].Config.URL != server.URL {
		t.Fatalf("edit failed: %+v, %v", res.Servers, err)
	}
	tt.Frame()
	if !tt.Focused("连接器管理 Renamed fixture") {
		t.Fatal("edit did not focus renamed connector")
	}
	connectorClick(t, tt, "mcp-delete-Renamed fixture")
	connectorClick(t, tt, "mcp-delete-confirm-Renamed fixture")
	res, err = client.ListMCPServers(ctx)
	if err != nil || len(res.Servers) != 0 || a.mcpErr != "" {
		t.Fatalf("delete failed: %+v, %v, %s", res.Servers, err, a.mcpErr)
	}
}
