// Package diagnostics builds redacted, privacy-preserving runtime diagnostic
// snapshots for Sable (inspired by EverMe diagnostics-bundle.cjs and Proma
// diagnostics export).
//
// Privacy invariants:
//   - Home directory prefixes are always replaced with "~".
//   - Secret/token/API-key patterns are scrubbed before emission.
//   - Message bodies, memory contents, and raw credentials are never accepted
//     into Snapshot fields.
//   - Overlong lines are truncated with an explicit marker.
package diagnostics

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const maxLineRunes = 1024

// Snapshot holds strictly non-sensitive runtime status metadata.
type Snapshot struct {
	GeneratedAt      time.Time
	AppName          string
	AppEnv           string
	GoVersion        string
	GOOS             string
	GOARCH           string
	HomeDir          string
	DataDir          string
	ConfigDir        string
	ProjectRoot      string
	ProjectCount     int
	SidecarStatus    string
	SidecarPath      string
	ActiveModel      string
	ModelCount       int
	MCPServerCount   int
	SkillCount       int
	SessionID        string
	MessageStyle     string
	Appearance       string
	ColorTheme       string
	RecentErrors     []string
	TelemetrySummary string
	TelemetryTraces  string
}

var secretPattern = regexp.MustCompile(`(?i)\b(sk-[a-z0-9_-]{8,}|ghp_[a-z0-9]{16,}|gho_[a-z0-9]{16,}|xox[baprs]-[a-z0-9-]{10,}|Bearer\s+[A-Za-z0-9._~+/-]{12,})`)
var credentialField = regexp.MustCompile(`(?i)["']?\b(?:api[_-]?key|(?:access[_-]?|refresh[_-]?)?token|(?:client[_-]?)?secret|password)["']?\s*[=:]\s*(?:"(?:\\.|[^"\\])*(?:"|$)|'(?:\\.|[^'\\])*(?:'|$)|[^\s,"';}]+)`)

// CleanLine scrubs the user's home directory, secret-like tokens, control
// characters, and caps line length.
func CleanLine(line, home string) string {
	s := strings.ReplaceAll(line, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	if home = strings.TrimRight(strings.TrimSpace(home), string(filepath.Separator)); home != "" {
		s = strings.ReplaceAll(s, home, "~")
	}
	s = secretPattern.ReplaceAllString(s, "[REDACTED]")
	s = credentialField.ReplaceAllString(s, "[REDACTED]")
	r := []rune(s)
	if len(r) > maxLineRunes {
		return string(r[:maxLineRunes]) + " …[cut]"
	}
	return s
}

// Format renders a deterministic, human-readable redacted diagnostic report.
func Format(s Snapshot) string {
	now := s.GeneratedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}
	goVer := s.GoVersion
	if goVer == "" {
		goVer = runtime.Version()
	}
	goos := s.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	goarch := s.GOARCH
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	appName := s.AppName
	if appName == "" {
		appName = "Sable"
	}
	clean := func(v string) string {
		if strings.TrimSpace(v) == "" {
			return "(none)"
		}
		return CleanLine(v, s.HomeDir)
	}

	lines := []string{
		fmt.Sprintf("%s Diagnostics — %s", appName, now.UTC().Format(time.RFC3339)),
		"Note: Home directory paths are masked as ~; API keys, secrets, chat messages and memories are excluded.",
		"",
		"[Runtime]",
		"  Environment:     " + clean(s.AppEnv),
		"  Platform:        " + clean(goos+"/"+goarch),
		"  Go:              " + clean(goVer),
		"  Sidecar Status:  " + clean(s.SidecarStatus),
		"  Sidecar Path:    " + clean(s.SidecarPath),
		"",
		"[Workspace & Storage]",
		"  Active Project:  " + clean(s.ProjectRoot),
		fmt.Sprintf("  Workspace Count: %d", s.ProjectCount),
		"  Data Directory:  " + clean(s.DataDir),
		"  Config Dir:      " + clean(s.ConfigDir),
		"",
		"[Capabilities & UI]",
		"  Active Model:    " + clean(s.ActiveModel),
		fmt.Sprintf("  Models Loaded:   %d", s.ModelCount),
		fmt.Sprintf("  MCP Servers:     %d", s.MCPServerCount),
		fmt.Sprintf("  Skills Loaded:   %d", s.SkillCount),
		"  Active Session:  " + clean(s.SessionID),
		"  Appearance:      " + clean(s.Appearance),
		"  Color Theme:     " + clean(s.ColorTheme),
		"  Message Style:   " + clean(s.MessageStyle),
		"",
		"[Recent Errors]",
	}
	if len(s.RecentErrors) == 0 {
		lines = append(lines, "  (none)")
	} else {
		for _, e := range s.RecentErrors {
			if strings.TrimSpace(e) == "" {
				continue
			}
			lines = append(lines, "  - "+CleanLine(e, s.HomeDir))
		}
	}
	if strings.TrimSpace(s.TelemetrySummary) != "" || strings.TrimSpace(s.TelemetryTraces) != "" {
		lines = append(lines, "", "[Telemetry]")
		if strings.TrimSpace(s.TelemetrySummary) != "" {
			lines = append(lines, "  Summary: "+CleanLine(s.TelemetrySummary, s.HomeDir))
		}
		if strings.TrimSpace(s.TelemetryTraces) != "" {
			lines = append(lines, "  Recent Traces:")
			for _, rawLine := range strings.Split(strings.ReplaceAll(s.TelemetryTraces, "\r\n", "\n"), "\n") {
				if strings.TrimSpace(rawLine) == "" {
					lines = append(lines, "")
					continue
				}
				lines = append(lines, "    "+CleanLine(rawLine, s.HomeDir))
			}
		}
	}
	return strings.Join(lines, "\n") + "\n"
}

// Export writes the formatted redacted diagnostic report to a timestamped file
// inside outDir and returns the written path.
func Export(s Snapshot, outDir string) (string, error) {
	if strings.TrimSpace(outDir) == "" {
		return "", fmt.Errorf("导出目录为空")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", fmt.Errorf("创建导出目录失败：%w", err)
	}
	now := s.GeneratedAt
	if now.IsZero() {
		now = time.Now()
	}
	s.GeneratedAt = now
	file, err := os.CreateTemp(outDir, "Sable-diagnostics-"+now.Format("20060102-150405")+"-*.txt")
	if err != nil {
		return "", fmt.Errorf("创建诊断文件失败：%w", err)
	}
	_, writeErr := file.WriteString(Format(s))
	closeErr := file.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		_ = os.Remove(file.Name())
		return "", fmt.Errorf("写入诊断文件失败：%w", err)
	}
	return file.Name(), nil
}
