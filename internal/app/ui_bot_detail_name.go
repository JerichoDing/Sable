package app

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/chat"
	"mygo-pilot/internal/team"
	"mygo-pilot/internal/theme"
)

// Name states: transparent button, hover/press feedback and native focus;
// editing uses a focused native input, busy disables it, and errors retain the
// draft. There is no selected state. A pending form draft takes precedence.
func (a *App) botDetailName(c *ui.Context, ch *chat.Chat, s *botSessionSettings, name string) {
	u := &s.form
	if s.nameEditing {
		in := ui.TextInputBase(c.Key("detail-bot-name-input"), &s.nameDraft).
			Width(theme.SettingsDefaultModelWidth).MaxWidthPercent(100).MinWidth(0).
			Padding(theme.Space1, theme.Space2).Radius(theme.RadiusInput).Background(a.pal.Surface).
			FontSize(theme.FontTitle).FontWeight(theme.WeightMedium).TextColor(a.pal.Text).TextAlign(ui.Center).
			Label("Bot 详情名称").Disabled(u.busy).AutoFocus()
		if s.nameFocusInput && !u.busy {
			in.Focus()
			s.nameFocusInput = false
		}
		if !u.busy {
			switch {
			case in.Shortcut(0, ui.KeyEscape):
				s.nameEditing, s.nameFocused, s.nameRefocus, s.nameError, s.nameCanReload = false, false, true, "", false
			case in.Submitted():
				a.saveBotDetailName(s, true)
			case in.Focused():
				s.nameFocused = true
			case s.nameFocused:
				s.nameFocused = false
				a.saveBotDetailName(s, false)
			}
		}
	} else {
		b := ui.ButtonBase(c.Key("detail-bot-name-button")).MaxWidthPercent(100).MinWidth(0).
			Padding(theme.Space1, theme.Space2).Radius(theme.RadiusInput).Label("重命名 Bot").Tooltip("重命名 " + name).Disabled(u.busy)
		listRowFeedback(c, b, a.pal, false)
		b.Children(func() {
			ui.Text(c, name).FontSize(theme.FontTitle).FontWeight(theme.WeightMedium).FixedLineHeight(theme.ComposerLineHeight).
				TextColor(a.pal.Text).SingleLine().Ellipsis("…").MinWidth(0).Label("detail-session-title")
		})
		if s.nameRefocus {
			b.Focus()
			s.nameRefocus = false
		}
		if b.Clicked() {
			if s.dirty() {
				ch.OpenBotSettings()
			} else {
				s.nameError, s.pendingName, s.nameReload = "", true, false
				a.loadBotSessionSettings(s)
			}
		}
	}
	if s.nameError != "" {
		a.settingsNote(c, s.nameError, a.pal.Danger).Label("Bot 名称错误")
		if s.nameCanReload {
			b := ui.ButtonBase(c.Key("detail-bot-name-reload")).Label("重新读取 Bot 名称").Padding(theme.Space1, theme.Space2).
				Radius(theme.RadiusInput).Disabled(u.busy).KeepFocus()
			listRowFeedback(c, b, a.pal, false)
			b.Children(func() { ui.Text(c, "重新读取配置").FontSize(theme.FontSecondary).TextColor(a.pal.Text) })
			if b.Clicked() {
				s.pendingName, s.nameReload = true, s.nameEditing
				a.loadBotSessionSettings(s)
			}
		}
	}
}

// Only the name is changed against the revision read on entry. A failed write
// retains the inline draft; a concurrent configuration is never overwritten.
func (a *App) saveBotDetailName(s *botSessionSettings, refocus bool) {
	u := &s.form
	if u.busy || !s.loaded {
		return
	}
	if s.dirty() {
		s.nameError, s.nameFocused, s.nameCanReload = "请先保存或取消 Bot 配置中的其他修改。", false, false
		return
	}
	name := strings.TrimSpace(s.nameDraft)
	if name == "" {
		s.nameError, s.nameFocused, s.nameCanReload = "请填写 Bot 名称。", false, false
		return
	}
	if name == s.original.Name {
		s.nameEditing, s.nameFocused, s.nameRefocus, s.nameError, s.nameCanReload = false, false, refocus, "", false
		return
	}
	if u.actor == "" {
		s.nameError, s.nameFocused, s.nameCanReload = "当前身份没有权限执行此操作。", false, false
		return
	}
	b, actor := s.original, u.actor
	b.Name = name
	u.busy, s.nameError, s.nameCanReload = true, "", false
	a.botSettingsWork(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		store, err := a.teamRuntime.Repository(ctx)
		saved := false
		var updated team.Bot
		if err == nil {
			err = store.UpdateBot(ctx, actor, b)
			saved = err == nil
		}
		if err == nil {
			updated, err = store.Bot(ctx, b.Team, b.ID)
		}
		a.onMain(func() {
			u.busy = false
			if err != nil {
				if saved {
					s.loaded = false
					s.nameError = "名称已保存，但读取最新版本失败；请重新打开配置。"
				} else {
					s.nameError = teamMessage(err)
				}
				s.nameFocused = false
				s.nameCanReload = true
				a.invalidate()
				return
			}
			u.draft, s.original, s.loaded = updated, updated, true
			if a.sessionManager != nil {
				for _, view := range a.sessionManager.All() {
					view.UpdateTeamBot(updated)
				}
			}
			s.nameEditing, s.nameFocused, s.nameRefocus = false, false, refocus && s.modelVisible != nil && s.modelVisible()
			a.refreshTeamAfterRun()
			a.invalidate()
		})
	})
}
