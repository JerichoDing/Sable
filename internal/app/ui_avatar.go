package app

import (
	"crypto/rand"
	"fmt"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/chat"
	"mygo-pilot/internal/services/settings"
	"mygo-pilot/internal/theme"
	"mygo-pilot/internal/whale"
)

// Picker state matrix: default=card, hover=Hover, press=Press, focus=native
// ring, selected=outline + Checked.
// Changing color preserves shape; changing shape preserves color. A random
// choice is persisted once, so redraws, theme changes and restarts keep it.
func (a *App) avatarAppearanceRow(c *ui.Context) {
	target := a.chat
	if target != nil && target.IsTeam() {
		if ord := a.projectChats[a.projectRoot]; ord != nil && !ord.IsTeam() {
			target = ord
		} else {
			a.settingsRow(c, "会话角色", "当前正在查看团队会话；Bot 形象请在会话详情或团队管理中配置", func() {
				if a.chat.OnBotDetails != nil {
					if a.settingsAction(c, "avatar-open-bot-details", "编辑 Bot 形象", settingsNeutral, false).Clicked() {
						a.settingsOpen = false
						a.chat.OnBotDetails()
					}
				}
			})
			return
		}
	}
	a.avatarAppearanceRowFor(c, target, &a.avatarPickerOpen)
}

func (a *App) avatarAppearanceRowFor(c *ui.Context, target *chat.Chat, open *bool) {
	if target == nil {
		return
	}
	var anchor ui.Element
	a.settingsRow(c, "会话角色", "外观与用途仅应用于此会话", func() {
		anchor = ui.ButtonBase(c.Key("avatar-picker-trigger")).Height(theme.ControlHeightPill).
			PaddingX(theme.Space3).Gap(theme.Space2).AlignItems(ui.Center).Radius(theme.RadiusInput).Label("更换角色")
		listRowFeedback(c, anchor, a.pal, *open)
		anchor.Children(func() {
			whale.View(c, whale.Options{Size: theme.BotAvatarSize, Look: target.AvatarLook(), State: target.AvatarState(), Motion: target.CharacterMotion(), Live: true, Pet: true, ID: target.SessionID()})
			ui.Text(c, "更换角色").FontSize(theme.FontBody).TextColor(a.pal.Text)
		})
		if anchor.Clicked() {
			*open = !*open
		}
	})
	ui.PopoverBase(c.Key("avatar-picker"), anchor, open, func(panel ui.Element) {
		_, height := c.Size()
		topSafe := max(theme.ModalTopInset, topBar(c)+theme.Space2)
		maxH := max(float32(280), height-topSafe-theme.Space6)
		popoverSurface(c, panel, -theme.Space1).Width(theme.CharacterPickerWidth).MaxHeight(maxH).Padding(theme.Space3)
		ui.Scroll(c.Key("avatar-picker-scroll")).FillWidth().MaxHeight(maxH - theme.Space6).Gap(theme.Space3).Children(func() {
			a.avatarPickerContents(c, target)
		})
	})
}

// sessionCharacterSettingsView renders the right-hand "角色设置" panel for an
// ordinary conversation using unified mygo-music grouped cards.
func (a *App) sessionCharacterSettingsView(c *ui.Context, target *chat.Chat) {
	if target == nil {
		return
	}
	look, _ := whale.NormalizeLook(target.AvatarLook())
	ui.Column(c).FillWidth().Gap(theme.Space4).Children(func() {
		ui.Column(c).FillWidth().Gap(theme.Space2).Children(func() {
			ui.Text(c, "形象与配色").PaddingX(theme.Space1).FontSize(theme.FontCaption).FontWeight(theme.WeightLabel).TextColor(a.pal.Muted)
			ui.Column(c).FillWidth().Padding(theme.Space3, theme.Space2).Gap(theme.Space3).
				Radius(theme.RadiusCard).Background(a.pal.Card).Border(theme.BorderHairline, a.pal.Hairline).Children(func() {
				a.characterPicker(c, look, func(next whale.Look) { a.setSessionAvatarLook(target, next) })
			})
		})
		a.settingsListSection(c, "角色用途", func() {
			a.settingsGroupedRow(c, func() {
				a.rolePurposePicker(c, target)
			})
		})
		a.settingsListSection(c, "动效偏好", func() {
			a.botMotionRow(c)
		})
		if a.appearanceError != "" {
			ui.Text(c, a.appearanceError).FontSize(theme.FontCaption).TextColor(a.pal.Danger).Wrap()
		}
	})
}

func (a *App) avatarPickerContents(c *ui.Context, target *chat.Chat) {
	look, _ := whale.NormalizeLook(target.AvatarLook())
	a.characterPicker(c, look, func(next whale.Look) { a.setSessionAvatarLook(target, next) })
	a.rolePurposePicker(c, target)
	if a.appearanceError != "" {
		ui.Text(c, a.appearanceError).FontSize(theme.FontCaption).TextColor(a.pal.Danger).Wrap()
	}
}

// Shared by ordinary sessions and Bot configuration drafts. The caller owns
// persistence, so a Bot preview never writes the ordinary session preferences.
func (a *App) characterPicker(c *ui.Context, look whale.Look, change func(whale.Look)) {
	ui.Column(c).AlignItems(ui.Center).Gap(theme.Space2).FillWidth().
		Padding(theme.Space3, theme.Space2).Radius(theme.RadiusCard).Background(a.pal.Inset).Children(func() {
		whale.View(c.Key("avatar-preview"), whale.Options{Size: theme.CharacterPreviewSize, Look: look, Motion: a.botMotion, Live: true, Gaze: true, Pokeable: true, Label: "预览角色动效"})
		ui.Row(c).Gap(theme.Space2).Wrap().Justify(ui.Center).Children(func() {
			if a.settingsAction(c, "avatar-random", "随机一个", settingsNeutral, false).Label("随机一个").Clicked() {
				change(randomCharacter(look))
			}
			whaleTone := settingsNeutral
			if look.Shape == "whale" {
				whaleTone = settingsPrimary
			}
			if a.settingsAction(c, "avatar-whale", "使用鲸鱼", whaleTone, false).Label("使用鲸鱼").Checked(look.Shape == "whale").Clicked() {
				next := look
				next.Shape = "whale"
				change(next)
			}
		})
	})
	// The reference's 13 shapes retain their five-column order; whale has its
	// own action above so it does not shift the screenshot's icon grid.
	shapes := whale.Shapes[1:]
	ui.Column(c).Gap(theme.Space1 + theme.SpaceHalf).AlignItems(ui.Center).FillWidth().Children(func() {
		ui.Text(c, "形状").FontSize(theme.FontCaption).FontWeight(theme.WeightLabel).TextColor(a.pal.Muted)
		for start := 0; start < len(shapes); start += theme.CharacterPickerColumns {
			ui.Row(c).Gap(theme.Space1 + theme.SpaceHalf).Children(func() {
				for _, shape := range shapes[start:min(start+theme.CharacterPickerColumns, len(shapes))] {
					selected := look.Shape == shape.ID
					b := ui.ButtonBase(c.Key("shape-"+shape.ID)).Size(theme.CharacterChoiceSize, theme.CharacterChoiceSize).
						Radius(theme.RadiusCard).Center().Label("角色形状：" + shape.Label).Tooltip(shape.Label).Checked(selected)
					listRowFeedback(c, b, a.pal, selected)
					border := a.pal.Hairline
					bw := theme.BorderHairline
					if selected {
						border = a.pal.Accent
						bw = theme.CharacterSelectionWidth
					}
					b.Border(bw, border).Children(func() {
						whale.View(c, whale.Options{Size: theme.BotAvatarSize, Look: whale.Look{Shape: shape.ID, Color: look.Color}})
					})
					if b.Clicked() {
						next := look
						next.Shape = shape.ID
						change(next)
					}
				}
			})
		}
	})
	ui.Column(c).Gap(theme.Space2).AlignItems(ui.Center).FillWidth().Children(func() {
		ui.Text(c, "颜色").FontSize(theme.FontCaption).FontWeight(theme.WeightLabel).TextColor(a.pal.Muted)
		for start := 0; start < len(theme.CharacterColors); start += theme.CharacterColorColumns {
			ui.Row(c).Gap(theme.Space2).Children(func() {
				for _, color := range theme.CharacterColors[start:min(start+theme.CharacterColorColumns, len(theme.CharacterColors))] {
					paint := a.pal.CharacterPaint(color.ID)
					b := ui.ButtonBase(c.Key("character-color-"+color.ID)).Size(theme.AccentSwatchSize, theme.AccentSwatchSize).
						Radius(theme.RadiusPill).Background(paint.Color).Label("角色颜色：" + color.Label).Tooltip(color.Label).Checked(look.Color == color.ID)
					if paint.Gradient {
						b.Draw(func(p *ui.Painter, r ui.Rect) {
							r.X += theme.CharacterSelectionWidth
							r.Y += theme.CharacterSelectionWidth
							r.W -= 2 * theme.CharacterSelectionWidth
							r.H -= 2 * theme.CharacterSelectionWidth
							p.FillGradient(r, ui.LinearGradient{Angle: 135, Stops: []ui.GradientStop{{Color: paint.Stops[0], At: 0}, {Color: paint.Stops[1], At: theme.CharacterGradientMiddle}, {Color: paint.Stops[2], At: 1}}}, theme.RadiusPill)
						})
					}
					border := a.pal.Hairline
					width := theme.BorderHairline
					if b.Hovered() {
						border = a.pal.Text
					}
					if look.Color == color.ID || b.Pressed() {
						border = a.pal.Text
						width = theme.CharacterSelectionWidth
					}
					b.Border(width, border)
					if b.Clicked() {
						next := look
						next.Color = color.ID
						change(next)
					}
				}
			})
		}
		ui.Row(c).Gap(theme.Space2).AlignItems(ui.Center).Wrap().Justify(ui.Center).Children(func() {
			custom := a.pal.CharacterPaint(look.Color).Color
			if ui.ColorWell(c, &custom).Label("自定义角色颜色").Tooltip("自定义角色颜色").Changed() {
				next := look
				next.Color = fmt.Sprintf("#%02x%02x%02x", custom.R, custom.G, custom.B)
				change(next)
			}
			followTone := settingsNeutral
			if look.Color == "" {
				followTone = settingsPrimary
			}
			if a.settingsAction(c, "avatar-follow-accent", "跟随强调色", followTone, false).Label("跟随强调色").Checked(look.Color == "").Clicked() {
				next := look
				next.Color = ""
				change(next)
			}
		})
	})
}

func (a *App) setSessionAvatarLook(target *chat.Chat, look whale.Look) {
	next, ok := whale.NormalizeLook(look)
	if !ok {
		a.appearanceError = "角色形状或颜色无效"
		a.invalidate()
		return
	}
	if !a.saveSessionCharacter(target, settings.SessionCharacter{Shape: next.Shape, Color: next.Color, Purpose: target.RolePurpose()}) {
		return
	}
	target.SetAvatarLook(next)
	a.invalidate()
}

func (a *App) randomAvatar(target *chat.Chat) {
	a.setSessionAvatarLook(target, randomCharacter(target.AvatarLook()))
}

func randomCharacter(look whale.Look) whale.Look {
	next := whale.RandomLook(rand.Text())
	// Ensure the explicit action changes the icon, without any draw-time RNG.
	if next.Shape == look.Shape {
		for i, s := range whale.Shapes[1:] {
			if s.ID == next.Shape {
				next.Shape = whale.Shapes[1+(i+1)%(len(whale.Shapes)-1)].ID
				break
			}
		}
	}
	return next
}
