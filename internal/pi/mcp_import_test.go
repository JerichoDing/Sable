package pi

import (
	"context"
	"mygo-pilot/internal/protocol"
	"reflect"
	"testing"
	"time"
)

// Cross-language regression: imported fields survive config write, disk reload,
// and status readback through the compiled sidecar. Disabled fixtures never run
// a local command or connect to an external account.
func TestMCPImportedMetadataRoundTrip(t *testing.T) {
	if _, err := sidecarBinPath(); err != nil {
		t.Skipf("sidecar not built: %v", err)
	}
	t.Setenv("HOME", t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client, err := Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	input := []protocol.McpServerConfig{
		{Name: "local", Description: "本地能力说明", Type: "stdio", Command: "not-executed", Cwd: "/fixture folder", Args: []string{"a path", ""}, Env: map[string]string{"IMPORT_TOKEN": "local-fixture"}, Disabled: true},
		{Name: "remote", Description: "远程能力说明", Type: "http", URL: "https://example.test/mcp", Headers: map[string]string{"Authorization": "Bearer fixture"}, Disabled: true},
	}
	if _, err = client.SetMCPConfig(ctx, input); err != nil {
		t.Fatal(err)
	}
	result, err := client.ReloadMCP(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Servers) != 2 {
		t.Fatal("saved entries missing")
	}
	local, remote := result.Servers[0].Config, result.Servers[1].Config
	if local == nil || remote == nil || local.Description != input[0].Description || remote.Description != input[1].Description || local.Cwd != input[0].Cwd || !reflect.DeepEqual(local.Args, input[0].Args) || !reflect.DeepEqual(local.Env, input[0].Env) || !reflect.DeepEqual(remote.Headers, input[1].Headers) {
		t.Fatal("imported metadata lost across RPC or reload")
	}
}
