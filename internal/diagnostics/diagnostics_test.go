package diagnostics

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFormatRedactsHomeAndSecrets(t *testing.T) {
	snap := Snapshot{
		GeneratedAt:   time.Date(2026, 11, 24, 18, 0, 0, 0, time.UTC),
		AppName:       "Sable",
		AppEnv:        "dev",
		HomeDir:       "/Users/alice",
		DataDir:       "/Users/alice/.sable-dev",
		ConfigDir:     "/Users/alice/.sable-dev/config",
		ProjectRoot:   "/Users/alice/workspace/app",
		ProjectCount:  2,
		SidecarStatus: "已连接",
		SidecarPath:   "/Users/alice/bin/sidecar",
		ActiveModel:   "claude-sonnet",
		RecentErrors: []string{
			"failed reading /Users/alice/.sable-dev/settings.json with api_key=sk-secret1234567890",
			"auth header Bearer eyJhbGciOiJIUzI1NiJ9.payload.sig rejected",
		},
	}

	out := Format(snap)
	if strings.Contains(out, "/Users/alice") {
		t.Fatalf("home directory leaked in diagnostics:\n%s", out)
	}
	if strings.Contains(out, "sk-secret1234567890") || strings.Contains(out, "eyJhbGciOiJIUzI1NiJ9") {
		t.Fatalf("secret leaked in diagnostics:\n%s", out)
	}
	if !strings.Contains(out, "~/workspace/app") {
		t.Fatalf("expected masked workspace path in diagnostics:\n%s", out)
	}
	if !strings.Contains(out, "[REDACTED]") {
		t.Fatalf("expected redaction marker in diagnostics:\n%s", out)
	}
}

func TestCleanLineTruncatesOverlongLines(t *testing.T) {
	long := strings.Repeat("a", maxLineRunes+50)
	got := CleanLine(long, "")
	if !strings.HasSuffix(got, " …[cut]") {
		t.Fatalf("expected truncation suffix, got len=%d", len(got))
	}
}

func TestExportWritesRedactedFile(t *testing.T) {
	dir := t.TempDir()
	snap := Snapshot{
		GeneratedAt: time.Date(2026, 11, 24, 18, 30, 0, 0, time.UTC),
		HomeDir:     "/Users/bob",
		ProjectRoot: "/Users/bob/proj",
	}
	path, err := Export(snap, dir)
	if err != nil {
		t.Fatalf("Export failed: %v", err)
	}
	firstBody := Format(snap)
	snap.SidecarStatus = "connected"
	second, err := Export(snap, dir)
	if err != nil || second == path {
		t.Fatalf("second export should have its own file: %q, %v", second, err)
	}
	if filepath.Dir(path) != dir {
		t.Fatalf("unexpected export dir: %s", path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read exported file: %v", err)
	}
	if string(raw) != firstBody {
		t.Fatal("second export replaced the first report")
	}
	if strings.Contains(string(raw), "/Users/bob") {
		t.Fatalf("exported file leaked home directory")
	}
}

func TestFormatIncludesAndRedactsTelemetry(t *testing.T) {
	snap := Snapshot{
		GeneratedAt:      time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC),
		HomeDir:          "/Users/carol",
		TelemetrySummary: "traces=2, errors=1, reqAvg=120.5ms (max 200ms, n=2), ttftAvg=40ms (max 50ms, n=2)",
		TelemetryTraces: strings.Join([]string{
			"sable.session.prompt 120ms [ok]",
			"  pi.ai.request 118ms [ok] error_path=/Users/carol/work token=sk-telemetrysecret1234",
		}, "\n"),
	}
	out := Format(snap)
	if !strings.Contains(out, "[Telemetry]") {
		t.Fatalf("expected [Telemetry] section:\n%s", out)
	}
	if !strings.Contains(out, "traces=2, errors=1") || !strings.Contains(out, "sable.session.prompt 120ms [ok]") {
		t.Fatalf("missing telemetry content:\n%s", out)
	}
	if strings.Contains(out, "/Users/carol") {
		t.Fatalf("home directory leaked in telemetry:\n%s", out)
	}
	if strings.Contains(out, "sk-telemetrysecret1234") {
		t.Fatalf("secret leaked in telemetry:\n%s", out)
	}
	if !strings.Contains(out, "~/work") || !strings.Contains(out, "[REDACTED]") {
		t.Fatalf("expected path masking and secret redaction in telemetry:\n%s", out)
	}
}

func TestCleanLineRedactsStructuredCredentials(t *testing.T) {
	for _, input := range []string{
		`{"access_token":"value with spaces", "status":"ok"}`,
		`client_secret='value with spaces' status=ok`,
		`password=x status=ok`,
		`{"apiKey":"value\"with quotes","status":"ok"}`,
	} {
		got := CleanLine(input, "")
		if strings.Contains(got, "value") || strings.Contains(got, "quotes") || strings.Contains(got, "=x") || !strings.Contains(got, "ok") || !strings.Contains(got, "[REDACTED]") {
			t.Errorf("unexpected redaction: %q", got)
		}
	}
}
