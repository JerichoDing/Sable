package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/protocol"
)

type scopedCLIClient struct {
	*capabilityFixtureClient
	writeErr error
	writes   []protocol.SetCLIIntegrationEnabledRequest
	enabled  map[string]bool
}

func TestIMSettingsDistinguishesChannelFromRealWorkspaceCLI(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a, fixture := capabilityWindow(t, "vendor")
		client := &scopedCLIClient{capabilityFixtureClient: fixture}
		a.sessionManager.UseClient(client)
		a.settingsOpen, a.settingsTab = true, "im"
		a.cliLoaded = true
		a.cliIntegrations = []protocol.CLIIntegrationStatus{{ID: "lark-cli", Name: "飞书 CLI", Command: "lark-cli", Installed: true, Authenticated: true}}
		tt := ui.NewTester(a.view, 1000, 800)
		tt.SetDark(dark)
		tt.Frame()
		if !tt.HasText("IM 渠道尚未接入，当前不能接收飞书消息或绑定 Bot。") || !tt.HasText("飞书 CLI 可供 Agent 在当前工作区使用；它不会连接消息渠道。") {
			t.Fatal("IM channel and CLI tool were not clearly distinguished")
		}
		if dir := os.Getenv("SABLE_IM_SNAPSHOT_DIR"); dir != "" {
			writeBotIdentityPNG(t, filepath.Join(dir, fmt.Sprintf("im-settings-%v.png", dark)), tt.Image())
		}
		if err := tt.Click("启用 飞书 CLI"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if len(client.writes) != 1 || client.writes[0].ProjectRoot != a.projectRoot || client.writes[0].ID != "lark-cli" || !client.writes[0].Enabled || !a.cliIntegrations[0].Enabled {
			t.Fatalf("CLI toggle was not persisted for this workspace: %+v", client.writes)
		}
	}
}

func (f *scopedCLIClient) ListCLIIntegrations(_ context.Context, req protocol.ListCLIIntegrationsRequest) (protocol.ListCLIIntegrationsResponse, error) {
	return protocol.ListCLIIntegrationsResponse{Items: []protocol.CLIIntegrationStatus{{ID: "lark-cli", Name: req.ProjectRoot, Enabled: f.enabled[req.ProjectRoot]}}}, nil
}

func (f *scopedCLIClient) SetCLIIntegrationEnabled(_ context.Context, req protocol.SetCLIIntegrationEnabledRequest) error {
	f.writes = append(f.writes, req)
	if f.writeErr == nil && f.enabled != nil {
		f.enabled[req.ProjectRoot] = req.Enabled
	}
	return f.writeErr
}

func TestCLIWriteReconcilesAfterReturningToWorkspace(t *testing.T) {
	for _, writeFirst := range []bool{false, true} {
		a, fixture := capabilityWindow(t, "vendor")
		client := &scopedCLIClient{capabilityFixtureClient: fixture, enabled: map[string]bool{}}
		a.sessionManager.UseClient(client)
		jobs := queueCapabilityWork(a)
		first := t.TempDir()
		a.projectRoot = first
		a.cliLoaded = true
		a.cliIntegrations = []protocol.CLIIntegrationStatus{{ID: "lark-cli"}}
		a.toggleCLIIntegration("lark-cli", true)
		a.projectRoot = t.TempDir()
		a.invalidateProjectCapabilities()
		a.projectRoot = first
		a.invalidateProjectCapabilities()
		a.loadCLIIntegrations()
		if writeFirst {
			(*jobs)[0]()
			(*jobs)[1]()
		} else {
			(*jobs)[1]()
			(*jobs)[0]()
		}
		if len(*jobs) != 3 {
			t.Fatalf("writeFirst=%v: expected a fresh read after the old write, got %d", writeFirst, len(*jobs))
		}
		(*jobs)[2]()
		if a.cliBusy || !a.cliLoaded || len(a.cliIntegrations) != 1 || !a.cliIntegrations[0].Enabled {
			t.Fatalf("writeFirst=%v: current workspace did not reconcile", writeFirst)
		}
	}
}

func TestCLIIntegrationsRejectStaleWorkspaceResults(t *testing.T) {
	a, fixture := capabilityWindow(t, "vendor")
	client := &scopedCLIClient{capabilityFixtureClient: fixture}
	a.sessionManager.UseClient(client)
	jobs := queueCapabilityWork(a)
	first, second := t.TempDir(), t.TempDir()
	a.projectRoot = first
	a.loadCLIIntegrations()
	a.projectRoot = second
	a.invalidateProjectCapabilities()
	a.loadCLIIntegrations()
	a.projectRoot = first
	a.invalidateProjectCapabilities()
	a.loadCLIIntegrations()
	if len(*jobs) != 3 {
		t.Fatalf("expected three independent requests, got %d", len(*jobs))
	}
	(*jobs)[0]()
	(*jobs)[1]()
	if !a.cliBusy || a.cliLoaded || len(a.cliIntegrations) != 0 {
		t.Fatal("a stale result replaced the current workspace state")
	}
	(*jobs)[2]()
	if a.cliBusy || !a.cliLoaded || len(a.cliIntegrations) != 1 || a.cliIntegrations[0].Name != first {
		t.Fatal("current workspace result was not published")
	}
}

func TestCLIWriteFailureAfterWorkspaceSwitchIsVisible(t *testing.T) {
	a, fixture := capabilityWindow(t, "vendor")
	client := &scopedCLIClient{capabilityFixtureClient: fixture, writeErr: errors.New("写入失败")}
	a.sessionManager.UseClient(client)
	jobs := queueCapabilityWork(a)
	first := t.TempDir()
	a.projectRoot = first
	a.cliLoaded = true
	a.cliIntegrations = []protocol.CLIIntegrationStatus{{ID: "lark-cli", Enabled: false}}
	a.toggleCLIIntegration("lark-cli", true)
	a.projectRoot = t.TempDir()
	a.invalidateProjectCapabilities()
	(*jobs)[0]()
	if len(client.writes) != 1 || client.writes[0].ProjectRoot != first || !strings.Contains(a.actionError, "写入失败") || a.cliBusy || a.cliLoaded || len(a.cliIntegrations) != 0 {
		t.Fatal("stale CLI write changed the new workspace or hid its failure")
	}
}
