package app

import (
	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/services/settings"
	"mygo-pilot/internal/whale"
)

// The native segmented control owns focus, selected and disabled behavior;
// system ReduceMotion always overrides this preference inside whale.View.
func (a *App) botMotionRow(c *ui.Context) {
	a.settingsRow(c, "角色动效", "系统减少动态效果时自动停止", func() {
		choices := [...]whale.Motion{whale.Quiet, whale.Normal, whale.Lively}
		selected := 1
		for i, choice := range choices {
			if a.botMotion == choice {
				selected = i
			}
		}
		if a.settingsSegment(c, &selected, "安静", "标准", "活泼") {
			a.setBotMotion(choices[selected])
		}
	})
}

func (a *App) setBotMotion(m whale.Motion) {
	m = whale.MotionPreference(m.Preference())
	if m == a.botMotion {
		return
	}
	if !a.saveAppearance(func(s *settings.Settings) { s.BotMotion = m.Preference() }) {
		return
	}
	a.botMotion = m
	if a.chat != nil {
		a.chat.SetCharacterMotion(m)
	}
	for _, ch := range a.openChats() {
		if ch != nil && ch != a.chat {
			ch.SetCharacterMotion(m)
		}
	}
	a.invalidate()
}
