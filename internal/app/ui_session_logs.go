package app

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	bizcomponents "sable/internal/business/components"
	"sable/internal/chat"
	"sable/internal/components"
	"sable/internal/protocol"
	"sable/internal/theme"
)

type sessionTransportLogsState struct {
	open, loaded, busy                           bool
	sessionID, selectedID, detail, err, feedback string
	response                                     protocol.TransportPluginsResponse
	target                                       *chat.Chat
}

func (a *App) openSessionTransportLogs(target *chat.Chat) {
	// A fresh state also invalidates requests from a previously opened session.
	s := &sessionTransportLogsState{open: true, sessionID: target.SessionID(), target: target}
	a.transportLogs = s
	a.settingsOpen = false
	a.requestSessionTransportLogs(s, "logs")
}

// Dialog belongs to the details entry's session, not a.chat (which can be the
// other split). Loading/error/off/empty/selected states retain native feedback.
func (a *App) sessionTransportLogsDialog(c *ui.Context) {
	s := a.transportLogs
	if s == nil || !s.open {
		return
	}
	w, h := c.Size()
	topSafe := max(theme.ModalTopInset, topBar(c)+theme.Space3)
	ui.DialogBase(c.Key("session-call-logs"), &s.open, func(backdrop, panel ui.Element) {
		backdrop.Background(a.pal.SettingsScrim).Padding(topSafe, theme.SettingsInsetX, theme.SettingsInsetY, theme.SettingsInsetX)

		panel.Width(min(theme.SettingsWidth, w-2*theme.SettingsInsetX)).Height(min(theme.SettingsHeight, h-topSafe-theme.SettingsInsetY)).
			Background(a.pal.Bg).Radius(theme.SettingsDialogRadius).Border(theme.SettingsRule, a.pal.Hairline).Clip().Label("会话调用日志面板")
		ui.Column(c).Fill().Padding(theme.Space4).Gap(theme.Space3).Children(func() {
			ui.Row(c).FillWidth().Gap(theme.Space2).Children(func() {
				ui.Text(c, "会话调用日志").FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(a.pal.Text).Grow(1)
				components.ModalActions(c, components.ModalActionsOptions{CloseLabel: "关闭会话调用日志", OnClose: func() { s.open = false }, Sound: a.clickAudioService()})
			})
			ui.Text(c, s.sessionID).FontSize(theme.FontCaption).TextColor(a.pal.Muted).Selectable().Label("日志所属会话")
			ui.Scroll(c.Key("session-call-log-content")).Scrollbars(false).FillWidth().Grow(1).MinHeight(0).Children(func() {
				ui.Column(c).FillWidth().Gap(theme.Space3).Children(func() { a.transportLogViewer(c) })
			})
		})
	})
}

func (a *App) requestSessionTransportLogs(s *sessionTransportLogsState, action string) {
	// Never let an empty session ID become the protocol's all-session query.
	if s == nil || !s.open || s.busy || s.sessionID == "" {
		return
	}
	client, _ := s.target.PI().(transportPluginsAPI)
	if client == nil {
		client = transportPluginsClientFor(a)
	}
	if client == nil {
		s.err = "本地 Agent 尚未连接"
		a.invalidate()
		return
	}
	s.busy, s.err, s.feedback = true, "", ""
	a.invalidate()
	transportPluginsLaunch(a, func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		result, err := client.TransportPlugins(ctx, protocol.TransportPluginsRequest{Action: action, SessionID: s.sessionID})
		return func() {
			if a.transportLogs != s || !s.open {
				return
			}
			s.busy = false
			if err != nil {
				s.err = err.Error()
			} else {
				// Defense in depth: viewing/copying is scoped even if a provider returns
				// more records than requested. Nothing from another session is retained.
				scoped := make([]protocol.TransportLog, 0, len(result.Logs))
				for _, log := range result.Logs {
					if log.SessionID == s.sessionID {
						scoped = append(scoped, log)
					}
				}
				result.Logs = scoped
				s.response, s.loaded = result, true
				s.detail = ""
				for _, log := range scoped {
					if log.ID == s.selectedID {
						s.detail = log.Data
					}
				}
				if s.detail == "" {
					s.selectedID = ""
					if len(scoped) > 0 {
						s.selectedID = scoped[0].ID
						s.detail = scoped[0].Data
					}
				}
			}
			a.invalidate()
		}
	})
}
func (a *App) transportLogViewer(c *ui.Context) {
	s := a.transportLogs
	ui.Row(c).Gap(theme.Space2).Children(func() {
		if a.settingsAction(c, "刷新会话调用日志", "刷新", settingsNeutral, s.busy || s.sessionID == "").Clicked() {
			a.requestSessionTransportLogs(s, "logs")
		}
		if a.settingsAction(c, "清空调用日志", "清空本会话日志", settingsNeutral, s.busy || len(s.response.Logs) == 0).Clicked() {
			a.requestSessionTransportLogs(s, "clear")
		}
	})
	if s.err != "" {
		a.settingsNote(c, s.err, a.pal.Danger)
	}
	if s.busy {
		bizcomponents.Loading(c, bizcomponents.LoadingProps{
			Model: bizcomponents.LoadingModel{Key: "session-logs-loading", Mode: bizcomponents.LoadingModeDrive, Status: bizcomponents.LoadingStatusRunning, Label: "读取中…"},
			Sound: a.clickAudioService(),
		})
	}
	if s.sessionID == "" {
		a.settingsNote(c, "尚未开始会话", a.pal.Muted)
		return
	}
	if !s.loaded {
		return
	}
	if !s.response.Config.Enabled["call-log"] {
		a.settingsNote(c, "调用日志插件已关闭，可在设置 → 插件中开启；开启后记录后续调用。", a.pal.Muted)
		return
	}
	if len(s.response.Logs) == 0 {
		a.settingsNote(c, "暂无调用记录；启用后发送一条消息，再刷新查看", a.pal.Muted)
	}
	if len(s.response.Logs) > 0 {
		ui.Scroll(c.Key("plugin-log-list")).Scrollbars(false).FillWidth().Height(theme.PluginLogListHeight).Children(func() {
			ui.Column(c).FillWidth().Gap(theme.Space1).Children(func() {
				for _, log := range s.response.Logs {
					title := fmt.Sprintf("%s · %s/%s · %s · %d ms", log.StartedAt, log.Provider, log.Model, log.Status, log.DurationMs)
					if log.Truncated {
						title += " · 已截断"
					}
					b := a.transportLogRow(c, "查看调用-"+log.ID, title, s.selectedID == log.ID, s.busy)
					if b.Clicked() {
						s.selectedID = log.ID
						s.detail = log.Data
						s.feedback = ""
					}
				}
			})
		})
	}
	ui.Row(c).Gap(theme.Space2).Children(func() {
		if a.settingsAction(c, "复制当前调用日志", "复制当前日志", settingsNeutral, s.detail == "").Clicked() {
			c.Services().WriteClipboard(s.detail)
			s.feedback = "已复制当前日志"
		}
		if a.settingsAction(c, "复制会话调用日志", "复制本会话日志", settingsNeutral, len(s.response.Logs) == 0).Clicked() {
			c.Services().WriteClipboard(transportLogExport(s.response.Logs))
			s.feedback = "已复制本会话日志"
		}
	})
	if s.feedback != "" {
		a.settingsNote(c, s.feedback, a.pal.Muted)
	}
	if s.detail != "" {
		filename := "call-log.json"
		if s.selectedID != "" {
			filename = s.selectedID + ".json"
		}
		bizcomponents.CodeBlock(c, bizcomponents.CodeBlockProps{
			Model: bizcomponents.CodeBlockModel{
				Key:       "plugin-call-detail",
				Filename:  filename,
				Language:  "json",
				Mode:      bizcomponents.CodeBlockModeCode,
				Source:    s.detail,
				ShowCopy:  true,
				MaxHeight: theme.PluginLogDetailHeight,
			},
			Sound: a.clickAudioService(),
		}).Label("格式化调用日志")
	}
}

// Shared session/call row: bounded width, ellipsis + full tooltip, selected
// surface and native hover/press/focus/disabled feedback.
func (a *App) transportLogRow(c *ui.Context, key, title string, selected, disabled bool) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Label(key).Tooltip(title).FillWidth().MinWidth(0).Height(theme.SettingsActionHeight).PaddingX(theme.Space3).Radius(theme.RadiusInput).Disabled(disabled).Checked(selected)
	listRowFeedback(c, b, a.pal, selected)
	b.Children(func() {
		ui.Text(c, title).FontSize(theme.FontSecondary).TextColor(a.pal.Text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
	})
	return b
}
func transportLogExport(logs []protocol.TransportLog) string {
	values := make([]json.RawMessage, 0, len(logs))
	for _, log := range logs {
		if json.Valid([]byte(log.Data)) {
			values = append(values, json.RawMessage(log.Data))
		}
	}
	data, _ := json.MarshalIndent(values, "", "  ")
	return string(data)
}
