package app

import (
	"context"
	"fmt"

	"github.com/egoist/mygo/ui"

	"sable/internal/protocol"
	"sable/internal/theme"
)

type memoryPreferencesAPI interface {
	GetMemoryPreferences(context.Context) (protocol.MemoryPreferences, error)
	SetMemoryPreferences(context.Context, protocol.MemoryPreferences) (protocol.MemoryPreferences, error)
}

type memoryPreferencesState struct {
	current, draft protocol.MemoryPreferences
	loaded, busy   bool
	err            string
}

var memoryPreferencesClientFor = func(a *App) memoryPreferencesAPI { return a.piClient() }

// State matrix: unloaded/disconnected=refresh only; loading/saving=disabled;
// dirty=save available; failure=keep draft/current separately; success=clean.
// All controls retain native hover/press/focus/disabled feedback.
func (a *App) memoryPreferencesRows(c *ui.Context) {
	s := &a.memoryPrefs
	if s.err != "" {
		note := func() { ui.Text(c, s.err).FontSize(theme.FontCaption).TextColor(a.pal.Danger).Wrap() }
		if a.settingsGrouped {
			a.settingsGroupedRow(c, note)
		} else {
			note()
		}
	}
	if !s.loaded {
		a.settingsRow(c, "记忆偏好", "从本地 Agent 读取当前设置", func() {
			if a.settingsAction(c, "memory-prefs-load", "读取设置", settingsNeutral, s.busy).Label("memory-prefs-load").Clicked() {
				a.loadMemoryPreferences()
			}
		})
		return
	}
	body := func() {
		a.settingsRow(c, "随对话更新项目记忆", "普通项目对话可记录长期决定和偏好；关闭后仍可在记忆页手动编辑", func() {
			a.settingsSwitch(c, &s.draft.AutoUpdateProject, "切换自动更新项目记忆", s.busy)
		})
		a.settingsRow(c, "自动召回相关记忆", "根据当前消息补充相关专题；画像、索引和手动读取仍可用", func() {
			a.settingsSwitch(c, &s.draft.AutoRecall, "切换自动召回", s.busy)
		})
		for _, row := range []struct {
			label string
			value *int
		}{
			{"全局画像容量", &s.draft.GlobalLimit}, {"项目索引容量", &s.draft.ProjectLimit},
		} {
			a.settingsRow(c, row.label, "字符数；控制上下文快照及写入提醒，不删除原文", func() {
				a.settingsStepper(c, "memory-limit-"+row.label, "调整"+row.label, *row.value, protocol.MemoryLimitMin, protocol.MemoryLimitMax, 1000, theme.SettingsSliderWidth, s.busy, func(n int) {
					*row.value = n
				})
			})
		}
		footer := func() {
			ui.Row(c).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
				if s.current != s.draft {
					ui.Text(c, "尚未保存").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
				}
				ui.Box(c).Grow(1)
				if a.settingsAction(c, "memory-prefs-refresh", "重新读取", settingsNeutral, s.busy).Label("memory-prefs-refresh").Clicked() {
					a.loadMemoryPreferences()
				}
				if a.settingsAction(c, "memory-prefs-save", "保存记忆设置", settingsPrimary, s.busy || s.current == s.draft).Label("memory-prefs-save").Clicked() {
					a.saveMemoryPreferencesWith(memoryPreferencesClientFor(a))
				}
			})
		}
		if a.settingsGrouped {
			a.settingsGroupedRow(c, footer)
		} else {
			footer()
		}
	}
	if a.settingsGrouped {
		body()
	} else {
		ui.Column(c).FillWidth().Gap(theme.Space4).Disabled(s.busy).Children(body)
	}
}

func (a *App) loadMemoryPreferences() { a.loadMemoryPreferencesWith(memoryPreferencesClientFor(a)) }
func (a *App) loadMemoryPreferencesWith(client memoryPreferencesAPI) {
	a.requestMemoryPreferences(client, false)
}
func (a *App) saveMemoryPreferencesWith(client memoryPreferencesAPI) {
	a.requestMemoryPreferences(client, true)
}
func (a *App) requestMemoryPreferences(client memoryPreferencesAPI, save bool) {
	s := &a.memoryPrefs
	if s.busy {
		return
	}
	if client == nil {
		s.err = "本地 Agent 尚未连接"
		a.invalidate()
		return
	}
	if save && !s.loaded {
		return
	}
	next := s.draft
	s.busy, s.err = true, ""
	a.invalidate()
	a.launchWorkspaceIO(func() func() {
		var result protocol.MemoryPreferences
		var err error
		if save {
			result, err = client.SetMemoryPreferences(context.Background(), next)
		} else {
			result, err = client.GetMemoryPreferences(context.Background())
		}
		return func() {
			s.busy = false
			if err != nil {
				s.err = fmt.Sprint(err)
			} else {
				s.current, s.draft, s.loaded = result, result, true
			}
			a.invalidate()
		}
	})
}
