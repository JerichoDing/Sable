package chat

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/theme"
)

func attachmentSizeLabel(n int) string {
	const kib = 1024
	if n < kib {
		return fmt.Sprintf("%d B", n)
	}
	unit, divisor := "KiB", kib
	if n >= kib*kib {
		unit, divisor = "MiB", kib*kib
	}
	if n%divisor == 0 {
		return fmt.Sprintf("%d %s", n/divisor, unit)
	}
	return fmt.Sprintf("%.1f %s", float64(n)/float64(divisor), unit)
}

func (ch *Chat) attachmentUsage() string {
	return fmt.Sprintf("%d/%d 项 · %s / %s", len(ch.pending), maxAttachments, attachmentSizeLabel(ch.pendingAttachmentBytes()), attachmentSizeLabel(maxAttachmentTotal))
}

func (ch *Chat) attachmentReadPending() bool {
	return ch.composer.picking || ch.composer.loading != 0
}

func (ch *Chat) unsupportedDraftImages() bool {
	ch.mu.RLock()
	textOnly := ch.textOnlyModel
	ch.mu.RUnlock()
	if textOnly {
		for _, file := range ch.pending {
			if file.image != nil {
				return true
			}
		}
	}
	return false
}

func (ch *Chat) attachmentTray(c *ui.Context) {
	if len(ch.pending) == 0 {
		return
	}
	remove := -1
	ui.ScrollHorizontal(c.Key("pending-attachments")).Label("附件列表").FillWidth().Height(theme.ComposerAttachmentHeight + theme.Space1).Shrink(0).Children(func() {
		ui.Row(c).Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
			for i, f := range ch.pending {
				card := ui.Row(c.Key(i)).Width(theme.ComposerAttachmentWidth).Height(theme.ComposerAttachmentHeight).Shrink(0).
					Padding(theme.Space1).Gap(theme.Space2).AlignItems(ui.Center).Radius(theme.RadiusInput).
					Background(ch.pal.Field).Border(theme.BorderHairline, ch.pal.Hairline)
				card.Children(func() {
					kind := strings.ToUpper(strings.TrimPrefix(filepath.Ext(f.name), "."))
					if kind == "" {
						kind = "文本"
					}
					if f.image != nil {
						kind = strings.ToUpper(strings.TrimPrefix(f.image.MimeType, "image/"))
					}
					if f.preview != nil {
						ui.Image(c, f.preview).Size(theme.ComposerThumbnailSize, theme.ComposerThumbnailSize).Shrink(0).Fit(ui.Contain).Radius(theme.RadiusSmall).Background(ch.pal.Inset).Clip()
					} else {
						ui.Box(c).Size(theme.ComposerThumbnailSize, theme.ComposerThumbnailSize).Shrink(0).Radius(theme.RadiusSmall).Background(ch.pal.Inset).Center().Children(func() {
							ui.Icon(c, icons.File).Size(theme.IconNav, theme.IconNav).TextColor(ch.pal.Muted)
						})
					}
					ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(theme.SpaceHalf).Children(func() {
						ui.Text(c, f.name).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(ch.pal.Text).SingleLine().Ellipsis("…").Tooltip(f.name)
						ui.Text(c, kind+" · "+attachmentSizeLabel(f.size)).FontSize(theme.FontCaption).TextColor(ch.pal.Muted).SingleLine().Ellipsis("…")
					})
					label := "移除附件 " + f.name
					b := components.IconButton(c, components.IconButtonOptions{Key: "remove", Label: label, Tooltip: label, Icon: icons.Close, Sound: ch.Sound, OnClick: func() { remove = i }})
					if b.Focused() {
						b.ScrollIntoView()
					}
				})
			}
		})
	})
	if remove >= 0 {
		ch.removeAttachment(remove)
		ch.FocusComposer()
	}
}
