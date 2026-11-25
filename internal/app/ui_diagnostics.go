// Redacted runtime diagnostics snapshot & export in Settings -> Advanced
// (inspired by EverMe diagnostics-bundle.cjs and Proma diagnostics export).
package app

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/appenv"
	"mygo-pilot/internal/diagnostics"
	"mygo-pilot/internal/services/settings"
	"mygo-pilot/internal/theme"
)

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

func (a *App) diagnosticsRows(c *ui.Context) {
	a.settingsRow(c, "脱敏诊断报告", "自动隐藏主目录、密钥、聊天与记忆正文，用于排障反馈", func() {
		if a.settingsAction(c, "advanced-copy-diagnostics", "复制摘要", settingsNeutral, false).Label("复制脱敏诊断摘要").Clicked() {
			snap := a.buildDiagnosticsSnapshot()
			c.Services().WriteClipboard(diagnostics.Format(snap))
			a.diagnosticsMsg = "已复制脱敏诊断摘要到剪贴板"
			a.diagnosticsErr = false
		}
		if a.settingsAction(c, "advanced-export-diagnostics", "导出文件", settingsNeutral, false).Label("导出脱敏诊断报告").Clicked() {
			snap := a.buildDiagnosticsSnapshot()
			outDir := a.diagnosticsExportDirOverride
			if strings.TrimSpace(outDir) == "" {
				outDir = diagnosticsExportDir(snap.HomeDir)
			}
			path, err := diagnostics.Export(snap, outDir)
			if err != nil {
				a.diagnosticsMsg = "导出失败：" + err.Error()
				a.diagnosticsErr = true
			} else {
				a.diagnosticsMsg = "已导出：" + diagnostics.CleanLine(path, snap.HomeDir)
				a.diagnosticsErr = false
			}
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
