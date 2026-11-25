package app

import (
	"slices"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/icons"
	"mygo-pilot/internal/team"
	"mygo-pilot/internal/theme"
	"mygo-pilot/internal/whale"
)

func (a *App) teamSidebarGroupAvatar(c *ui.Context, g team.Group) {
	var members []team.Bot
	for _, b := range a.teamUI.bots {
		if b.Team == g.Team && slices.Contains(g.Members, b.ID) {
			members = append(members, b)
			if len(members) == 2 {
				break
			}
		}
	}
	ui.Box(c).Size(theme.BotAvatarSize, theme.BotAvatarSize).Shrink(0).Children(func() {
		if len(members) == 0 {
			ui.Icon(c, icons.Users).Size(theme.ChatTitleAvatarSize, theme.ChatTitleAvatarSize).TextColor(a.pal.Muted)
			return
		}
		for i, b := range members {
			box := ui.Box(c).Absolute().Size(theme.ChatTitleAvatarSize, theme.ChatTitleAvatarSize)
			if i == 0 {
				box.Left(0).Top(0)
			} else {
				box.Right(0).Bottom(0)
			}
			box.Children(func() {
				whale.View(c, whale.Options{Look: teamLook(b), Size: theme.ChatTitleAvatarSize, State: whale.Idle, Motion: a.botMotion, ID: b.Team + "\x00" + b.ID})
			})
		}
	})
}
