package app

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"sable/internal/chat"
	"sable/internal/components"
	"sable/internal/notification"
	"sable/internal/services/settings"
	"sable/internal/theme"
)

func (a *App) clickAudioService() *components.AudioService {
	if a.clickAudio == nil {
		a.clickAudio = components.NewAudio(components.NewNativePlayer(), components.AudioOptions{Enabled: a.clickSounds})
	}
	return a.clickAudio
}

func (a *App) closeClickAudio() {
	if a.clickAudio != nil {
		_ = a.clickAudio.Close()
	}
}

func (a *App) setClickSounds(enabled bool) {
	a.clickAudioError = ""
	if a.saveAppearance(func(s *settings.Settings) { s.ClickSounds = enabled }) {
		a.clickSounds = enabled
		a.clickAudioService().SetEnabled(enabled)
	}
}

func (a *App) previewClickSound() {
	a.clickAudioError = ""
	if err := a.clickAudioService().Audition(components.EventPress); err != nil {
		a.clickAudioError = err.Error()
	}
}

// clickSoundRows renders the Beautiful UI click-sound toggle (default OFF)
// plus an explicit audition action. The toggle itself stays silent so enabling
// never double-fires alongside explicit audition.
func (a *App) clickSoundRows(c *ui.Context) {
	a.settingsRow(c, "界面点击音效", "默认关闭；本地合成短音效，开启后为按钮/切换/发送提供轻触反馈", func() {
		v := a.clickSounds
		if components.Switch(c, &v, components.SwitchOptions{
			Key:   "click-sounds-toggle",
			Label: "界面点击音效开关",
		}).Changed() {
			a.setClickSounds(v)
		}
		if a.settingsAction(c, "试听点击音效", "试听", settingsNeutral, false).Label("试听界面点击音效").Clicked() {
			a.previewClickSound()
		}
	})
	if a.clickAudioError != "" {
		ui.Text(c, "点击音效暂不可用："+a.clickAudioError).FontSize(theme.FontCaption).TextColor(a.pal.Danger).Wrap()
	}
}

func (a *App) soundPreferences() notification.Preferences {
	if a.completionSound == nil {
		return notification.Defaults()
	}
	return a.completionSound.Normalized()
}
func (a *App) saveSoundPreferences(p notification.Preferences) {
	p = p.Normalized()
	if a.saveAppearance(func(s *settings.Settings) { s.CompletionSound = &p }) {
		a.completionSound = &p
	}
}
func (a *App) completionSounds() *notification.Sounds {
	if a.sounds == nil {
		a.sounds = notification.New(nil)
	}
	return a.sounds
}
func (a *App) runFinished(run chat.RunCompletion) {
	a.computerMu.Lock()
	desktop := a.desktop
	a.computerMu.Unlock()
	if desktop != nil {
		desktop.EndRun(run.SessionID, run.RunID)
	}
	a.browserMu.Lock()
	bhost := a.managedBrowser
	a.browserMu.Unlock()
	if bhost != nil && run.SessionID != "" {
		bhost.ReclaimDraftTabs(run.SessionID)
	}
	switch run.Outcome {
	case "succeeded":
		a.trayCompletedUnread = true
		a.trayFailedUnread = false
	case "failed":
		a.trayFailedUnread = true
		a.trayCompletedUnread = false
	}
	a.syncTrayStatus()
	if err := a.completionSounds().Completed(run.Outcome, a.soundPreferences()); err != nil {
		a.soundError = err.Error()
	}
}
func (a *App) previewCompletionSound(outcome string) {
	a.soundError = ""
	if err := a.completionSounds().Preview(outcome, a.soundPreferences()); err != nil {
		a.soundError = err.Error()
	}
}

// Native switches/sliders/buttons provide default, hover, press, focus and
// disabled states; audition deliberately works even when reminders are off.
func (a *App) completionSoundRows(c *ui.Context) {
	p := a.soundPreferences()
	a.settingsRow(c, "任务结束声音", "前台和后台任务均提醒；停止任务不播放", func() {
		v := p.Enabled
		if components.Switch(c, &v, components.SwitchOptions{Key: "task-sound-master", Label: "任务声音总开关", Sound: a.clickAudioService()}).Changed() {
			p.Enabled = v
			a.saveSoundPreferences(p)
		}
	})
	for _, item := range []struct {
		label, kind string
		enabled     bool
	}{{"成功提醒", "succeeded", p.Success}, {"失败提醒", "failed", p.Failure}} {
		a.settingsRow(c, item.label, "", func() {
			v := item.enabled
			if components.Switch(c, &v, components.SwitchOptions{
				Key:      "task-sound-" + item.kind,
				Label:    item.label + "开关",
				Disabled: !p.Enabled,
				Sound:    a.clickAudioService(),
			}).Changed() {
				if item.kind == "succeeded" {
					p.Success = v
				} else {
					p.Failure = v
				}
				a.saveSoundPreferences(p)
			}
			if a.settingsAction(c, "试听"+item.label, "试听", settingsNeutral, false).Clicked() {
				a.previewCompletionSound(item.kind)
			}
		})
	}
	a.settingsRow(c, volumePreference, fmt.Sprintf("%d%%", int(p.Volume*100)), func() {
		volume := p.Volume * 100
		if a.focusSetting(volumePreference, components.Slider(c, &volume, components.SliderOptions{
			Key: "task-sound-vol", Label: "任务声音音量", Min: 0, Max: 100, Step: 5, Width: theme.SettingsSliderWidth,
		})).Changed() {
			p.Volume = volume / 100
			a.saveSoundPreferences(p)
		}
	})
	if a.soundError != "" {
		ui.Text(c, "声音暂不可用："+a.soundError).FontSize(theme.FontCaption).TextColor(a.pal.Danger).Wrap()
	}
}
