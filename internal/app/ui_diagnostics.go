// Redacted runtime diagnostics snapshot & export in Settings -> Advanced
// (inspired by EverMe diagnostics-bundle.cjs and Proma diagnostics export).
package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"sable/internal/appenv"
	"sable/internal/diagnostics"
	"sable/internal/protocol"
	"sable/internal/services/settings"
	"sable/internal/theme"
)

type telemetryDiagnosticsAPI interface {
	TelemetryDiagnostics(context.Context, protocol.TelemetryDiagnosticsRequest) (protocol.TelemetryDiagnosticsResponse, error)
}

var telemetryDiagnosticsClientFor = func(a *App) telemetryDiagnosticsAPI {
	client, _ := a.piClient().(telemetryDiagnosticsAPI)
	return client
}

var diagnosticsLaunch = func(a *App, work func() func()) {
	go func() { a.onMain(work()) }()
}

func formatTelemetrySummary(res protocol.TelemetryDiagnosticsResponse) string {
	parts := []string{fmt.Sprintf("traces=%d, errors=%d", res.TraceCount, res.ErrorTraceCount)}
	if res.RequestDuration != nil && res.RequestDuration.Count > 0 {
		parts = append(parts, fmt.Sprintf("reqAvg=%.1fms (max %.1fms, n=%d)", res.RequestDuration.AvgMs, res.RequestDuration.MaxMs, res.RequestDuration.Count))
	}
	if res.FirstChunkDuration != nil && res.FirstChunkDuration.Count > 0 {
		parts = append(parts, fmt.Sprintf("ttftAvg=%.1fms (max %.1fms, n=%d)", res.FirstChunkDuration.AvgMs, res.FirstChunkDuration.MaxMs, res.FirstChunkDuration.Count))
	}
	if res.Truncated {
		parts = append(parts, "truncated")
	}
	return strings.Join(parts, ", ")
}

func applyTelemetryToSnapshot(snap *diagnostics.Snapshot, res protocol.TelemetryDiagnosticsResponse, err error) {
	if err != nil {
		snap.TelemetrySummary = "unavailable (" + err.Error() + ")"
		return
	}
	snap.TelemetrySummary = formatTelemetrySummary(res)
	snap.TelemetryTraces = res.RenderedTraces
}

func (a *App) buildDiagnosticsSnapshot() diagnostics.Snapshot {
	home, _ := os.UserHomeDir()
	a.muStatus.RLock()
	st := a.sidecarState
	a.muStatus.RUnlock()

	var recentErrs []string
	for _, msg := range []string{a.settingsLoadError, a.teamError, a.appearanceError, a.soundError, a.clickAudioError} {
		if strings.TrimSpace(msg) != "" {
			recentErrs = append(recentErrs, msg)
		}
	}
	if a.chat != nil {
		if errText := strings.TrimSpace(a.chat.ConnErr()); errText != "" {
			recentErrs = append(recentErrs, "chat: "+errText)
		}
	}

	sessionID := ""
	if a.chat != nil {
		sessionID = a.chat.SessionID()
	}

	name := "Sable"
	if mygo.App.IsReady() {
		if n := strings.TrimSpace(mygo.App.Name()); n != "" {
			name = n
		}
	}

	return diagnostics.Snapshot{
		GeneratedAt:    time.Now(),
		AppName:        name,
		AppEnv:         string(appenv.Current()),
		HomeDir:        home,
		DataDir:        settings.DataRoot(home),
		ConfigDir:      settings.AppConfigDir(home),
		ProjectRoot:    a.projectRoot,
		ProjectCount:   len(a.projectRoots),
		SidecarStatus:  statusLabel(st),
		SidecarPath:    a.sidecarPathOverride,
		ActiveModel:    a.model,
		ModelCount:     len(a.channelModels),
		MCPServerCount: len(a.mcpConfig),
		SkillCount:     len(a.agentSkills),
		SessionID:      sessionID,
		MessageStyle:   orDefaultText(a.messageStyle, "bubble"),
		Appearance:     orDefaultText(a.appearance, "system"),
		ColorTheme:     orDefaultText(a.colorTheme, "deepseek"),
		RecentErrors:   recentErrs,
	}
}

func orDefaultText(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

func diagnosticsExportDir(home string) string {
	if strings.TrimSpace(home) != "" {
		dl := filepath.Join(home, "Downloads")
		if info, err := os.Stat(dl); err == nil && info.IsDir() {
			return dl
		}
	}
	return settings.DataRoot(home)
}

func (a *App) runDiagnosticsAction(c *ui.Context, export bool) {
	if a.diagnosticsBusy {
		return
	}
	snap := a.buildDiagnosticsSnapshot()
	outDir := a.diagnosticsExportDirOverride
	if strings.TrimSpace(outDir) == "" {
		outDir = diagnosticsExportDir(snap.HomeDir)
	}
	writeClipboard := c.Services().WriteClipboard
	finish := func(finalSnap diagnostics.Snapshot) {
		if !export {
			writeClipboard(diagnostics.Format(finalSnap))
			a.diagnosticsMsg = "已复制脱敏诊断摘要到剪贴板"
			a.diagnosticsErr = false
			return
		}
		path, err := diagnostics.Export(finalSnap, outDir)
		if err != nil {
			a.diagnosticsMsg = "导出失败：" + err.Error()
			a.diagnosticsErr = true
			return
		}
		a.diagnosticsMsg = "已导出：" + diagnostics.CleanLine(path, finalSnap.HomeDir)
		a.diagnosticsErr = false
	}

	client := telemetryDiagnosticsClientFor(a)
	if client == nil {
		finish(snap)
		return
	}

	a.diagnosticsBusy = true
	a.diagnosticsMsg = "正在收集脱敏诊断报告…"
	a.diagnosticsErr = false
	a.invalidate()
	diagnosticsLaunch(a, func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		res, err := client.TelemetryDiagnostics(ctx, protocol.TelemetryDiagnosticsRequest{Limit: 10})
		applyTelemetryToSnapshot(&snap, res, err)
		return func() {
			a.diagnosticsBusy = false
			finish(snap)
			a.invalidate()
		}
	})
}

func (a *App) diagnosticsRows(c *ui.Context) {
	a.settingsRow(c, "脱敏诊断报告", "自动隐藏主目录、密钥、聊天与记忆正文，并附带脱敏 Trace 耗时摘要", func() {
		if a.settingsAction(c, "advanced-copy-diagnostics", "复制摘要", settingsNeutral, a.diagnosticsBusy).Label("复制脱敏诊断摘要").Clicked() {
			a.runDiagnosticsAction(c, false)
		}
		if a.settingsAction(c, "advanced-export-diagnostics", "导出文件", settingsNeutral, a.diagnosticsBusy).Label("导出脱敏诊断报告").Clicked() {
			a.runDiagnosticsAction(c, true)
		}
	})
	if a.diagnosticsMsg != "" {
		a.settingsGroupedRow(c, func() {
			col := a.pal.Muted
			if a.diagnosticsErr {
				col = a.pal.Danger
			}
			ui.Text(c, a.diagnosticsMsg).Label("诊断导出反馈").FontSize(theme.FontCaption).TextColor(col).Wrap()
		})
	}
}
