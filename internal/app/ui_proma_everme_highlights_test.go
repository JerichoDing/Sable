package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"sable/internal/protocol"
	"sable/internal/theme"
)

func TestMemoryHealthBarAndDualPreviewEditMode(t *testing.T) {
	a := newDialogTestApp()
	seedWorkspaceResult(t, &a.memFiles, a.projectRoot, []protocol.MemoryFile{
		{Scope: "global", Name: "user_profile.md", Chars: 5200, Rev: "r1"},
		{Scope: "project", Name: "MEMORY.md", Chars: 320, Rev: "r2"},
	})
	a.memSelScope, a.memSelName = "project", "MEMORY.md"
	a.memDraft.Open("# 项目索引")
	a.memDraft.Value = "# 项目索引\n\n- 核心架构边界"
	a.nav = "memory"
	tt := ui.NewTester(a.view, theme.WindowWidth, theme.WindowHeight)
	tt.Frame()

	if _, ok := tt.Find("记忆健康概览"); !ok {
		t.Fatal("expected Memory Health summary bar")
	}
	if !tt.HasText("1 项超出预算") {
		t.Fatal("expected over-budget warning badge in Memory Health bar")
	}
	if !tt.HasText("未保存") {
		t.Fatal("expected dirty unsaved badge when draft differs from saved text")
	}
	if _, ok := tt.Find("memory-editor"); !ok {
		t.Fatal("memory editor should be visible in default edit mode")
	}

	// Switch to Markdown Preview mode.
	if err := tt.Click("预览"); err != nil {
		t.Fatalf("click preview segment failed: %v", err)
	}
	tt.Frame()
	if !a.memPreviewMode {
		t.Fatal("expected memPreviewMode=true after clicking 预览")
	}
	if _, ok := tt.Find("memory-preview"); !ok {
		t.Fatal("expected markdown preview surface")
	}
	if _, ok := tt.Find("memory-editor"); ok {
		t.Fatal("editor should hide while in preview mode")
	}

	// Switch back to Edit mode.
	if err := tt.Click("编辑"); err != nil {
		t.Fatalf("click edit segment failed: %v", err)
	}
	tt.Frame()
	if a.memPreviewMode {
		t.Fatal("expected memPreviewMode=false after clicking 编辑")
	}
	if _, ok := tt.Find("memory-editor"); !ok {
		t.Fatal("editor should return in edit mode")
	}
}

func TestPowerShortcutsSidebarFontScaleAndNewSession(t *testing.T) {
	a := newDialogTestApp()
	a.nav = "files"
	a.displayPrefs = a.displayPrefs.Normalized()
	baseBody := a.displayPrefs.ContentFontSize
	baseCode := a.displayPrefs.CodeFontSize
	baseTerm := theme.NormalizeUserFont(a.terminalFontSize, theme.TerminalFontDefault)

	tt := ui.NewTester(a.view, theme.WindowWidth, theme.WindowHeight)
	tt.Frame()

	// Cmd+B toggles sidebar rail.
	initialRail := a.frame.rail
	tt.Key(ui.Cmd, ui.KeyB)
	tt.Frame()
	if a.frame.rail == initialRail {
		t.Fatal("Cmd+B did not toggle sidebar rail state")
	}

	// Cmd+= increases content, code, and terminal font sizes independently of UI chrome.
	tt.Key(ui.Cmd, ui.KeyEqual)
	tt.Frame()
	if a.displayPrefs.ContentFontSize != baseBody+1 || a.displayPrefs.CodeFontSize != baseCode+1 || a.terminalFontSize != baseTerm+1 {
		t.Fatalf("Cmd+= font sizes = (%d,%d,%d), want (%d,%d,%d)",
			a.displayPrefs.ContentFontSize, a.displayPrefs.CodeFontSize, a.terminalFontSize,
			baseBody+1, baseCode+1, baseTerm+1)
	}

	// Cmd+- decreases font sizes back.
	tt.Key(ui.Cmd, ui.KeyMinus)
	tt.Frame()
	if a.displayPrefs.ContentFontSize != baseBody {
		t.Fatalf("Cmd+- body size = %d, want %d", a.displayPrefs.ContentFontSize, baseBody)
	}

	// Cmd+= twice then Cmd+0 resets to defaults.
	tt.Key(ui.Cmd, ui.KeyEqual)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyEqual)
	tt.Frame()
	tt.Key(ui.Cmd, ui.Key0)
	tt.Frame()
	if a.displayPrefs.ContentFontSize != theme.ContentFontDefault ||
		a.displayPrefs.CodeFontSize != theme.CodeFontDefault ||
		a.terminalFontSize != theme.TerminalFontDefault {
		t.Fatalf("Cmd+0 did not reset font sizes to defaults: (%d,%d,%d)",
			a.displayPrefs.ContentFontSize, a.displayPrefs.CodeFontSize, a.terminalFontSize)
	}

	// Cmd+N navigates back to chat.
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Frame()
	if a.nav != "chat" {
		t.Fatalf("Cmd+N nav = %q, want chat", a.nav)
	}
}

func TestSettingsAdvancedRedactedDiagnosticsCopyAndExport(t *testing.T) {
	a := newDialogTestApp()
	exportDir := t.TempDir()
	a.diagnosticsExportDirOverride = exportDir
	a.settingsOpen = true
	a.settingsTab = "advanced"
	a.appearanceError = "failed with token=sk-supersecret99999999"

	tt := ui.NewTester(a.view, theme.WindowWidth, theme.WindowHeight)
	tt.Frame()

	if err := tt.Click("复制脱敏诊断摘要"); err != nil {
		t.Fatalf("click copy diagnostics failed: %v", err)
	}
	tt.Frame()
	if !strings.Contains(a.diagnosticsMsg, "已复制") || a.diagnosticsErr {
		t.Fatalf("unexpected copy diagnostics feedback: msg=%q err=%v", a.diagnosticsMsg, a.diagnosticsErr)
	}

	if err := tt.Click("导出脱敏诊断报告"); err != nil {
		t.Fatalf("click export diagnostics failed: %v", err)
	}
	tt.Frame()
	if a.diagnosticsErr || !strings.Contains(a.diagnosticsMsg, "已导出") {
		t.Fatalf("unexpected export diagnostics feedback: msg=%q err=%v", a.diagnosticsMsg, a.diagnosticsErr)
	}

	entries, err := os.ReadDir(exportDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected 1 exported diagnostic file in %s, got %d (err=%v)", exportDir, len(entries), err)
	}
	raw, err := os.ReadFile(filepath.Join(exportDir, entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if strings.Contains(text, "sk-supersecret99999999") {
		t.Fatal("exported diagnostics leaked secret token")
	}
	if !strings.Contains(text, "[REDACTED]") {
		t.Fatal("exported diagnostics did not redact secret token")
	}
}

type fakeTelemetryDiagnosticsClient struct {
	res protocol.TelemetryDiagnosticsResponse
	err error
}

func (f fakeTelemetryDiagnosticsClient) TelemetryDiagnostics(context.Context, protocol.TelemetryDiagnosticsRequest) (protocol.TelemetryDiagnosticsResponse, error) {
	return f.res, f.err
}

func TestSettingsAdvancedDiagnosticsIncludesRedactedTelemetry(t *testing.T) {
	origClientFor := telemetryDiagnosticsClientFor
	origLaunch := diagnosticsLaunch
	t.Cleanup(func() {
		telemetryDiagnosticsClientFor = origClientFor
		diagnosticsLaunch = origLaunch
	})

	home, _ := os.UserHomeDir()
	telemetryDiagnosticsClientFor = func(*App) telemetryDiagnosticsAPI {
		return fakeTelemetryDiagnosticsClient{
			res: protocol.TelemetryDiagnosticsResponse{
				TraceCount:         3,
				ErrorTraceCount:    1,
				RequestDuration:    &protocol.TelemetryMetricSummary{Count: 3, AvgMs: 150.0, MaxMs: 240.5},
				FirstChunkDuration: &protocol.TelemetryMetricSummary{Count: 3, AvgMs: 35.5, MaxMs: 60.0},
				RenderedTraces:     "sable.session.prompt 150ms [ok]\n  pi.ai.request 148ms [error] path=" + filepath.Join(home, "secret-dir") + " key=sk-telemetrytoken9999",
			},
		}
	}
	diagnosticsLaunch = func(a *App, work func() func()) {
		a.onMain(work())
	}

	a := newDialogTestApp()
	exportDir := t.TempDir()
	a.diagnosticsExportDirOverride = exportDir
	a.settingsOpen = true
	a.settingsTab = "advanced"

	tt := ui.NewTester(a.view, theme.WindowWidth, theme.WindowHeight)
	tt.Frame()

	if err := tt.Click("导出脱敏诊断报告"); err != nil {
		t.Fatalf("click export diagnostics failed: %v", err)
	}
	tt.Frame()
	if a.diagnosticsBusy || a.diagnosticsErr || !strings.Contains(a.diagnosticsMsg, "已导出") {
		t.Fatalf("unexpected diagnostics export state: busy=%v err=%v msg=%q", a.diagnosticsBusy, a.diagnosticsErr, a.diagnosticsMsg)
	}

	entries, err := os.ReadDir(exportDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected 1 exported file, got %d (err=%v)", len(entries), err)
	}
	raw, err := os.ReadFile(filepath.Join(exportDir, entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{"[Telemetry]", "traces=3, errors=1", "reqAvg=150.0ms", "ttftAvg=35.5ms", "sable.session.prompt", "[REDACTED]"} {
		if !strings.Contains(text, want) {
			t.Fatalf("expected %q in exported diagnostics:\n%s", want, text)
		}
	}
	if strings.Contains(text, "sk-telemetrytoken9999") {
		t.Fatalf("telemetry token leaked in exported diagnostics:\n%s", text)
	}
	if home != "" && strings.Contains(text, filepath.Join(home, "secret-dir")) {
		t.Fatalf("home directory leaked in exported telemetry:\n%s", text)
	}
}
