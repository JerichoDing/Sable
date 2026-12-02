package chat

import (
	"encoding/base64"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/theme"
)

func (f attachment) metadata() string {
	kind := strings.ToUpper(strings.TrimPrefix(filepath.Ext(f.name), "."))
	if f.image != nil {
		kind = strings.ToUpper(strings.TrimPrefix(f.image.MimeType, "image/"))
	} else if kind == "" {
		kind = "文本"
	}
	return kind + " · " + attachmentSizeLabel(f.size)
}

func (ch *Chat) attachmentPreviewButton(c *ui.Context, f attachment) {
	label := "预览附件 " + f.name
	meta := f.metadata()
	btn := ui.ButtonBase(c.Key("preview")).Row().Grow(1).Basis(0).MinWidth(0).AlignItems(ui.Center).Gap(theme.Space2).
		Radius(theme.RadiusSmall).Label(label).Description(meta).Tooltip(label)
	if btn.Pressed() {
		btn.Background(ch.pal.Press)
	} else if btn.Hovered() {
		btn.Background(ch.pal.Hover)
	}
	btn.Children(func() {
		if f.preview != nil {
			ui.Image(c, f.preview).Size(theme.ComposerThumbnailSize, theme.ComposerThumbnailSize).Shrink(0).Fit(ui.Contain).Radius(theme.RadiusSmall).Background(ch.pal.Inset).Clip()
		} else {
			ui.Box(c).Size(theme.ComposerThumbnailSize, theme.ComposerThumbnailSize).Shrink(0).Radius(theme.RadiusSmall).Background(ch.pal.Inset).Center().Children(func() {
				ui.Icon(c, icons.File).Size(theme.IconNav, theme.IconNav).TextColor(ch.pal.Muted)
			})
		}
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(theme.SpaceHalf).Children(func() {
			ui.Text(c, f.name).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(ch.pal.Text).SingleLine().Ellipsis("…")
			ui.Text(c, meta).FontSize(theme.FontCaption).TextColor(ch.pal.Muted).SingleLine().Ellipsis("…")
		})
	})
	if btn.FocusVisible() {
		btn.ScrollIntoView()
	}
	if btn.Clicked() {
		ch.openAttachmentPreview(f)
	}
}

type attachmentPreview struct {
	file   attachment
	owner  string
	text   string
	bitmap *ui.Bitmap
	failed bool
	copied components.CopyFeedback
}

func (ch *Chat) openAttachmentPreview(f attachment) {
	p := &attachmentPreview{file: f, owner: ch.currentSessionID()}
	ch.attachmentPreview = p
	if f.image == nil {
		// Limit native text shaping for large single-line files. Copy uses the entire validated snapshot.
		p.text = truncateRunes(f.content, 4096)
		return
	}
	ch.launchUIWork(func() {
		data, err := base64.StdEncoding.DecodeString(f.image.Data)
		var bitmap *ui.Bitmap
		if err == nil {
			bitmap, err = ui.DecodeBitmapScaled(data, int(2*theme.UserMessageMaxWidth))
		}
		ch.onMain(func() {
			if ch.attachmentPreview == p {
				p.bitmap, p.failed = bitmap, err != nil
				ch.invalidate()
			}
		})
	})
}

func (ch *Chat) attachmentPreviewDialog(c *ui.Context) {
	p := ch.attachmentPreview
	if p == nil {
		return
	}
	if p.owner != ch.currentSessionID() {
		ch.attachmentPreview = nil
		return
	}
	open := true
	opts := components.ModalOptions{Key: "attachment-preview", Title: "附件预览", Subtitle: p.file.name + " · " + p.file.metadata(), Width: theme.UserMessageMaxWidth, Sound: ch.Sound}
	if p.file.content != "" {
		opts.HeaderRight = func() {
			copied := p.copied.ActiveIn(c)
			glyph, tip := icons.Copy, "复制全文"
			if copied {
				glyph, tip = icons.Check, "已复制"
			}
			if ch.messageAction(c, "复制附件全文", tip, glyph, false, copied).Clicked() {
				c.Services().WriteClipboard(p.file.content)
				p.copied.Mark(c)
			}
		}
	}
	components.Modal(c, &open, opts, func() {
		_, h := c.Size()
		height := min(theme.BrowserPreviewHeight, h/2)
		switch {
		case p.file.image == nil && p.text != "":
			ui.Scroll(c.Key("text")).Scrollbars(false).FillWidth().MaxHeight(height).Children(func() {
				ui.Text(c, p.text).FillWidth().Font(ch.DisplayPreferences().CodeFontFamily).FontSize(theme.FontSecondary).TextColor(ch.pal.Text).Wrap().Selectable()
			})
		case p.file.image == nil:
			ui.Text(c, "空文件").FontSize(theme.FontSecondary).TextColor(ch.pal.Muted)
		case p.failed:
			ui.Text(c, "无法显示图片").FontSize(theme.FontSecondary).TextColor(ch.pal.Danger)
		default:
			bitmap := p.bitmap
			if bitmap == nil {
				bitmap = p.file.preview
			}
			if bitmap != nil {
				ui.Image(c, bitmap).FillWidth().Height(height).Fit(ui.Contain).Background(ch.pal.Inset).Radius(theme.RadiusSmall).Clip().Label(p.file.name)
			}
		}
	})
	if !open {
		ch.attachmentPreview = nil
	}
}
