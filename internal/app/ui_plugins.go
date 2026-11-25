package app

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/theme"
)

type transportPluginsAPI interface {
	TransportPlugins(context.Context, protocol.TransportPluginsRequest) (protocol.TransportPluginsResponse, error)
}

var transportPluginsClientFor = func(a *App) transportPluginsAPI { client, _ := a.piClient().(transportPluginsAPI); return client }

var transportPluginsLaunch = func(a *App, work func() func()) {
	go func() { a.onMain(work()) }()
}

type transportPluginsState struct {
	loaded, busy        bool
	response            protocol.TransportPluginsResponse
	words, err, refocus string
}

// State matrix: disconnected/unloaded=load; loading/saving=disabled;
// toggles=checked/off; failure keeps committed configuration and returns focus
// to the triggering action once async work settles.
func (a *App) transportPluginsContent(c *ui.Context) {
	s := &a.plugins
	restoreFocus := func(key string, el ui.Element) {
		if !s.busy && s.refocus == key {
			el.Focus()
			s.refocus = ""
		}
	}
	refreshBar := func() {
		ui.Row(c).Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
			if s.busy {
				a.settingsNote(c, "读取中…", a.pal.Muted)
			}
			btn := a.settingsAction(c, "刷新插件设置", "刷新", settingsNeutral, s.busy)
			restoreFocus("刷新插件设置", btn)
			if btn.Clicked() {
				s.refocus = "刷新插件设置"
				a.requestTransportPlugins(protocol.TransportPluginsRequest{Action: "get"})
			}
		})
	}
	if !s.loaded {
		a.settingsSectionWithAction(c, "传输插件", refreshBar, func() {
			if s.err != "" {
				a.settingsError(c, "插件设置错误", s.err)
			}
			a.settingsNote(c, "连接本地 Agent 后读取传输脱敏与调用日志插件配置。", a.pal.Muted)
		})
		return
	}
	if s.err != "" {
		a.settingsError(c, "插件设置错误", s.err)
	}
	a.settingsSectionWithAction(c, "插件同步", refreshBar, func() {
		a.settingsNote(c, "管理模型传输链路上的隐私词脱敏与调用日志记录。", a.pal.Muted)
	})
	a.settingsListSection(c, "内置传输插件", func() {
		if len(s.response.Plugins) == 0 {
			a.settingsGroupedRow(c, func() {
				a.settingsNote(c, "暂无可用内置传输插件。", a.pal.Muted)
			})
			return
		}
		for _, plugin := range s.response.Plugins {
			description := plugin.Description
			if plugin.ID == "call-log" {
				description = "记录后续模型调用，在会话详情中查看和复制日志"
			}
			a.settingsRow(c, plugin.Name, description, func() {
				enabled := plugin.Enabled
				swLabel := "切换" + plugin.Name
				sw := a.settingsSwitch(c, &enabled, swLabel, s.busy)
				restoreFocus(swLabel, sw)
				if sw.Changed() {
					s.refocus = swLabel
					config := cloneTransportConfig(s.response.Config)
					config.Enabled[plugin.ID] = enabled
					a.requestTransportPlugins(protocol.TransportPluginsRequest{Action: "configure", Config: &config})
				}
			})
		}
	})
	a.settingsSection(c, "自定义脱敏词", func() {
		a.settingsNote(c, "每行一个，区分大小写；替换所有匹配。图片、附件二进制及签名推理块不做识别。", a.pal.Muted)
		a.settingsTextArea(c, "plugin-privacy-words", &s.words, "编辑自定义脱敏词", "", theme.PluginWordsHeight, s.busy, false)
		ui.Row(c).FillWidth().Justify(ui.Start).Children(func() {
			saveBtn := a.settingsAction(c, "保存脱敏词", "保存", settingsNeutral, s.busy)
			restoreFocus("保存脱敏词", saveBtn)
			if saveBtn.Clicked() {
				s.refocus = "保存脱敏词"
				config := cloneTransportConfig(s.response.Config)
				config.Words = []string{}
				for _, word := range strings.Split(s.words, "\n") {
					if word = strings.TrimSpace(word); word != "" {
						config.Words = append(config.Words, word)
					}
				}
				a.requestTransportPlugins(protocol.TransportPluginsRequest{Action: "configure", Config: &config})
			}
		})
	})
}
func cloneTransportConfig(v protocol.TransportPluginConfig) protocol.TransportPluginConfig {
	out := protocol.TransportPluginConfig{Enabled: map[string]bool{}, Words: append([]string{}, v.Words...)}
	for k, v := range v.Enabled {
		out.Enabled[k] = v
	}
	return out
}
func (a *App) requestTransportPlugins(req protocol.TransportPluginsRequest) {
	s := &a.plugins
	if s.busy {
		return
	}
	client := transportPluginsClientFor(a)
	if client == nil {
		s.err = "本地 Agent 尚未连接"
		return
	}
	wasLoaded := s.loaded
	s.busy, s.err = true, ""
	a.invalidate()
	transportPluginsLaunch(a, func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		result, err := client.TransportPlugins(ctx, req)
		return func() {
			s.busy = false
			if err != nil {
				s.err = err.Error()
			} else {
				s.response = result
				s.loaded = true
				if req.Action == "configure" || !wasLoaded {
					s.words = strings.Join(result.Config.Words, "\n")
				}
				if !result.Config.Enabled["call-log"] {
					// Invalidate any pending log read as well as its displayed copy.
					a.transportLogs = nil
				}
			}
			a.invalidate()
		}
	})
}
