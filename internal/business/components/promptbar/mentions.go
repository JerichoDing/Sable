package promptbar

import (
	"github.com/egoist/mygo/ui"
	"sable/internal/components"
	"sable/internal/theme"
)

// MentionTokens shows the Bot references belonging to the current draft. A nil
// callback keeps the recipients visible while the host is submitting the draft.
func MentionTokens(c *ui.Context, names []string, onRemove func(int)) {
	if len(names) == 0 {
		return
	}
	remove := -1
	ui.ScrollHorizontal(c.Key("bot-mentions")).Scrollbars(false).Label("已引用的 Bot").FillWidth().Height(theme.ControlHeightRow).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(theme.Space1).Children(func() {
			for i, name := range names {
				components.Chip(c, components.ChipOptions{
					Key: name, Label: "@" + name, Variant: components.BadgeAccent,
					Removable: true, Disabled: onRemove == nil, OnRemove: func() { remove = i },
				}).MaxWidth(theme.ComposerMenuWidth).Shrink(0).Tooltip("@" + name)
			}
		})
	})
	if remove >= 0 && onRemove != nil {
		onRemove(remove)
	}
}
