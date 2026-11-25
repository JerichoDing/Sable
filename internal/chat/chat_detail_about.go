package chat

import (
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/components"
	"mygo-pilot/internal/icons"
	"mygo-pilot/internal/theme"
)

// The reference folds descriptions over five explicit lines or 240 characters.
// Short descriptions remain untruncated even when a narrow window wraps them.
const detailAboutLines, detailAboutRunes = 5, 240

func (ch *Chat) detailBotAbout(c *ui.Context) {
	text := ch.team.binding.Instructions
	if strings.TrimSpace(text) == "" {
		if ch.OnBotDetails != nil {
			ch.detailSection(c, "说明", func() {
				if ch.detailLink(c, "detail-add-instructions", "添加 Bot 说明", "在 Bot 设置中添加说明").Clicked() {
					ch.OnBotDetails()
				}
			})
		}
		return
	}
	long := strings.Count(text, "\n") >= detailAboutLines || utf8.RuneCountInString(text) > detailAboutRunes
	ch.detailSection(c, "说明", func() {
		ui.Column(c.Key("detail-bot-about")).FillWidth().MinWidth(0).Label("Bot 说明内容").
			Transition(ui.ElementTransition{Size: true, Animation: &ui.Snappy}).Clip().Children(func() {
			body := ui.Text(c, text).FillWidth().MinWidth(0).Wrap().FontSize(theme.FontSecondary).TextColor(ch.pal.Text)
			if long && !ch.detailAboutOpen {
				body.MaxLines(detailAboutLines).Ellipsis("…")
			}
		})
		if long {
			label, caption, angle := "展开 Bot 说明", "展开", float32(0)
			if ch.detailAboutOpen {
				label, caption, angle = "收起 Bot 说明", "收起", 180
			}
			b := ui.ButtonBase(c.Key("detail-bot-about-toggle")).Label(label).Expanded(ch.detailAboutOpen).
				Padding(theme.Space1, theme.Space2).Gap(theme.Space1).AlignItems(ui.Center).Radius(theme.RadiusInput)
			bg := ui.Transparent
			if b.Hovered() {
				bg = ch.pal.Hover
			}
			if b.Pressed() {
				bg = ch.pal.Press
			}
			b.Background(components.ColorFade(c, b, "bg", bg))
			if !c.Preferences().ReduceMotion {
				pose := ui.Pose{}
				if b.Pressed() {
					pose.Scale = theme.PressScalePill
				}
				b.AnimatePose(pose, ui.Snappy)
			}
			b.Children(func() {
				ui.Text(c, caption).FontSize(theme.FontSecondary).TextColor(ch.pal.Muted)
				arrow := ui.Icon(c, icons.ChevronDown).Size(theme.IconSmall, theme.IconSmall).TextColor(ch.pal.Muted)
				arrow.Rotate(components.Rotation(c, arrow, "angle", angle))
			})
			if b.Clicked() {
				ch.detailAboutOpen = !ch.detailAboutOpen
			}
		}
	})
}
