package chat

import (
	"fmt"
	"github.com/egoist/mygo/ui/richtext"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"sable/internal/business"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/theme"
)

type composerState struct {
	plusOpen, picking, refocus bool
	editorFocused, composing   bool
	menuFocus                  int
	focusMenu                  bool
	loading                    int
	notice                     string
	document                   composerDocument
	highlight                  int
	dismissed                  string
	queryKey                   string
	pasteSeq                   int
}

var clipboardReadFiles = func() ([]string, error) {
	if !mygo.App.IsReady() {
		return nil, nil
	}
	return mygo.Clipboard.ReadFiles()
}

var clipboardReadImage = func() []byte {
	if !mygo.App.IsReady() {
		return nil
	}
	return mygo.Clipboard.ReadImage()
}

var clipboardReadFormat = func(format transfer.Format) ([]byte, error) {
	if !mygo.App.IsReady() {
		return nil, transfer.ErrFormat
	}
	return mygo.Clipboard.ReadFormat(format)
}

func mentionRange(text string, caret int) (int, string, bool) {
	return business.ParseMentionRange(text, caret)
}

func typedMentionRange(text string, caret int) (rune, int, string, bool) {
	return business.ParseTypedMentionRange(text, caret)
}

func (ch *Chat) mentionOptions(query string) []business.MentionOption {
	return ch.typedMentionOptions('@', query)
}

func (ch *Chat) typedMentionOptions(trigger rune, query string) []business.MentionOption {
	switch trigger {
	case '~':
		if ch.PlanningMentionsFor != nil {
			return ch.PlanningMentionsFor(query)
		}
		return nil
	case '/':
		if ch.SkillMentionsFor != nil {
			return ch.SkillMentionsFor(query)
		}
		return nil
	case '#':
		if ch.MCPMentionsFor != nil {
			return ch.MCPMentionsFor(query)
		}
		return nil
	default:
		var sources business.MentionEngine
		if ch.MentionMembers != nil {
			sources.Members = ch.MentionMembers()
		}
		ch.ensureFileIndex()
		if ch.files != nil {
			sources.Files = ch.files.paths
		}
		return sources.Options(query)
	}
}

func (ch *Chat) insertMentionTrigger() {
	doc := ch.draftDocument()
	a, b := doc.Selection()
	start, end := min(a, b), max(a, b)
	updated, next := business.InsertMentionTrigger(doc.Text().String(), start, end)
	doc.Edit(func(e *richtext.Edit) {
		e.ReplaceString(start, end, string([]rune(updated)[start:next]), richtext.Attributes{})
		e.Select(next, next)
	})
	ch.composer.refocus, ch.composer.dismissed = true, ""
	ch.draftDocument()
}

func (ch *Chat) completeTypedMention(trigger rune, opt business.MentionOption, caret int) {
	doc := ch.draftDocument()
	text := doc.Text().String()
	got, start, _, active := typedMentionRange(text, caret)
	if !active || got != trigger {
		return
	}
	updated, next, ok := business.BuildTypedMentionCompletion(text, caret, trigger, opt.Token)
	if !ok {
		return
	}
	end := caret
	runes := []rune(text)
	if end < len(runes) && runes[end] == ' ' {
		end++
	}
	insert := richtext.NewText(string([]rune(updated)[start:next]))
	if trigger == '@' && opt.Bot {
		insert = botReference("@"+opt.Token).Append(" ", richtext.Attributes{})
	}
	doc.Edit(func(e *richtext.Edit) {
		e.Replace(start, end, insert)
		e.Select(start+insert.Len(), start+insert.Len())
	})
	ch.draftDocument()
	ch.composer.refocus, ch.composer.dismissed = true, ""
}

// composerPlus mirrors the reference's 28-DIP circle and upward menu.
// States: neutral default, Hover, Press + scale, native focus ring,
// expanded=Press/rotated plus; disabled while the file picker is active.
func (ch *Chat) composerPlus(c *ui.Context) {
	s, p := &ch.composer, ch.pal
	button := ui.ButtonBase(c.Key("composer-plus")).Label("添加").Tooltip("添加附件、图片或引用助手与文件").
		Size(theme.ComposerActionSize, theme.ComposerActionSize).Radius(theme.RadiusPill).Center().Shrink(0).
		Role(ui.RolePopUpButton).Expanded(s.plusOpen).Disabled(s.picking)
	bg := p.Hover
	if button.Hovered() || s.plusOpen || button.Pressed() {
		bg = p.Press
	}
	button.Background(components.ColorFade(c, button, "composer-plus-bg", bg)).Border(theme.BorderHairline, p.Hairline)
	if !c.Preferences().ReduceMotion {
		pose := ui.Pose{}
		if button.Pressed() {
			pose.Scale = theme.PressScaleIcon
		}
		button.AnimatePose(pose, ui.Snappy)
	}
	button.Children(func() {
		icon := ui.Icon(c, iconComposerPlus).Size(theme.IconSmall, theme.IconSmall).TextColor(p.Muted)
		angle := float32(0)
		if s.plusOpen {
			angle = theme.ComposerPlusOpenAngle
		}
		icon.Rotate(components.Rotation(c, icon, "composer-plus-angle", angle))
	})
	if button.Clicked() {
		components.EmitAudio(ch.Sound, components.EventPress)
		s.plusOpen = !s.plusOpen
		s.menuFocus, s.focusMenu = 0, s.plusOpen
		ch.modelSelector.open = false
	}
	ui.PopoverBase(c.Key("composer-add-menu"), button, &s.plusOpen, func(panel ui.Element) {
		ch.composerAddMenuSurface(c, panel, button, theme.Space1)
		panel.Width(theme.ComposerMenuWidth)
		filesUnavailable := s.loading > 0 || len(ch.pending) >= maxAttachments || ch.pendingAttachmentBytes() >= maxAttachmentTotal
		items := []struct {
			label, title, detail string
			icon                 *ui.SVG
			action               func()
		}{
			{"添加文件", "添加附件", "UTF-8 文本 · 每个 " + attachmentSizeLabel(maxTextAttachmentBytes), iconComposerFile, func() { ch.chooseAttachments(false) }},
			{"添加图片", "添加图片", "PNG/JPEG/GIF/WebP · " + attachmentSizeLabel(maxAttachmentBytes), iconComposerImage, func() { ch.chooseAttachments(true) }},
			{"@bot / 引用文件", "引用助手或文件", "", iconComposerMention, ch.insertMentionTrigger},
		}
		if filesUnavailable {
			s.menuFocus = len(items) - 1 // The reference action stays available at the attachment limit.
		}
		for i, item := range items {
			var row ui.Element
			if item.detail != "" {
				row = ch.attachmentMenuRow(c, item.label, item.title, item.detail, item.icon, filesUnavailable || s.picking)
			} else {
				ui.Box(c).Height(theme.BorderHairline).FillWidth().Background(p.Hairline)
				row = ch.composerAddMenuRow(c, item.label, item.title, item.icon, s.picking)
			}
			if s.focusMenu && i == s.menuFocus {
				row.Focus()
				s.focusMenu = false
			}
			if row.Shortcut(0, ui.KeyDown) {
				s.menuFocus, s.focusMenu = (i+1)%len(items), true
			}
			if row.Shortcut(0, ui.KeyUp) {
				s.menuFocus, s.focusMenu = (i+len(items)-1)%len(items), true
			}
			if row.Clicked() {
				s.plusOpen = false
				item.action()
			}
		}
		ui.Text(c, fmt.Sprintf("每条最多 %d 项，合计 %s", maxAttachments, attachmentSizeLabel(maxAttachmentTotal))).PaddingX(theme.Space2).PaddingY(theme.Space1).FontSize(theme.FontCaption).TextColor(p.Muted)
		if panel.OverlayShortcut(0, ui.KeyEscape) {
			s.plusOpen, s.refocus = false, true
		}
	})
}

// Mention rows: transparent default, animated hover, immediate selected/press,
// native focus, press scale; they are interactive unless their caller omits them.
func (ch *Chat) composerMenuRow(c *ui.Context, label string, selected bool) ui.Element {
	row := ui.ButtonBase(c.Key(label)).Label(label).FillWidth().Height(theme.ControlHeightPill).
		PaddingX(theme.Space2).Radius(theme.RadiusSmall).AlignItems(ui.Center).Checked(selected)
	bg := ui.Transparent
	if row.Hovered() {
		bg = ch.pal.Hover
	}
	row.Background(components.ColorFade(c, row, "mention-bg", bg))
	if selected || row.Pressed() {
		row.Background(ch.pal.Press)
	}
	if !c.Preferences().ReduceMotion {
		pose := ui.Pose{}
		if row.Pressed() {
			pose.Scale = theme.PressScalePill
		}
		row.AnimatePose(pose, ui.Snappy)
	}
	row.Children(func() {
		ui.Text(c, label).FontSize(theme.FontSecondary).TextColor(ch.pal.Text).SingleLine().Ellipsis("…").Tooltip(label).MinWidth(0)
	})
	return row
}

func (ch *Chat) composerMentions(c *ui.Context, area ui.Element) {
	s := &ch.composer
	doc := ch.draftDocument()
	a, b := doc.Selection()
	text := doc.Text().String()
	if s.refocus {
		area.Focus()
		s.refocus = false
	}
	trigger, _, q, active := typedMentionRange(text, b)
	// Non-@ triggers only open when a corresponding provider is wired so plain
	// paths or URLs never show an empty popover.
	if active && trigger != '@' {
		switch trigger {
		case '~':
			active = ch.PlanningMentionsFor != nil
		case '/':
			active = ch.SkillMentionsFor != nil
		case '#':
			active = ch.MCPMentionsFor != nil
		}
	}
	key := fmt.Sprintf("%s:%d", text, b)
	if key != s.queryKey {
		s.highlight = 0
		s.queryKey = key
	}
	open := active && a == b && s.dismissed != key && !s.plusOpen
	var options []business.MentionOption
	if open {
		options = ch.typedMentionOptions(trigger, q)
	}
	ui.PopoverBase(c.Key("composer-mentions"), area, &open, func(panel ui.Element) {
		components.StylePopoverPanel(c, panel, theme.Space1).AttachTo(area, ui.AnchorTopStart, ui.AnchorBottomStart).
			Margin(0, 0, theme.Space2, 0).Label("引用候选").Width(theme.ComposerMenuWidth)
		ui.Scroll(c.Key("mention-options")).FillWidth().MaxHeight(3 * theme.ControlHeightPill).Children(func() {
			if len(options) == 0 {
				ui.Text(c, "没有匹配的助手或文件").FontSize(theme.FontSecondary).TextColor(ch.pal.Muted).Padding(theme.Space2)
			}
			for i, opt := range options {
				row := ch.composerMenuRow(c, opt.Label, i == s.highlight).KeepFocus()
				if i == s.highlight {
					area.ActiveDescendant(row)
					row.ScrollIntoView()
				}
				if row.Clicked() {
					ch.completeTypedMention(trigger, opt, b)
				}
			}
		})
		if panel.OverlayShortcut(0, ui.KeyEscape) {
			s.dismissed = key
			s.refocus = true
		}
	})
	if active && !open && !s.plusOpen {
		s.dismissed = key
	}
}

func (ch *Chat) composerKey(keyCode ui.Key, mods ui.Modifiers) bool {
	s := &ch.composer
	doc := ch.draftDocument()
	if keyCode == ui.KeyEnter && (mods == ui.Cmd || mods == ui.Ctrl) {
		ch.send()
		return true
	}
	if mods != 0 {
		return false
	}
	a, b := doc.Selection()
	rich := doc.Text()
	if keyCode == ui.KeyBackspace && a == b && b >= 2 && rich.AttributesAt(b-2).Attachment != nil && rich.Slice(b-1, b).String() == " " {
		doc.Edit(func(e *richtext.Edit) { e.Replace(b-2, b, richtext.Text{}); e.Select(b-2, b-2) })
		ch.draftDocument()
		return true
	}
	text := rich.String()
	trigger, _, q, active := typedMentionRange(text, b)
	if active && trigger != '@' {
		switch trigger {
		case '~':
			active = ch.PlanningMentionsFor != nil
		case '/':
			active = ch.SkillMentionsFor != nil
		case '#':
			active = ch.MCPMentionsFor != nil
		}
	}
	key := fmt.Sprintf("%s:%d", text, b)
	if active && a == b && s.dismissed != key && !s.plusOpen {
		options := ch.typedMentionOptions(trigger, q)
		switch keyCode {
		case ui.KeyEscape:
			s.dismissed = key
			return true
		case ui.KeyDown:
			if len(options) > 0 {
				s.highlight = (s.highlight + 1) % len(options)
			}
			return true
		case ui.KeyUp:
			if len(options) > 0 {
				s.highlight = (s.highlight + len(options) - 1) % len(options)
			}
			return true
		case ui.KeyEnter, ui.KeyTab:
			if len(options) > 0 {
				ch.completeTypedMention(trigger, options[min(s.highlight, len(options)-1)], b)
			}
			return true
		}
	}
	if keyCode == ui.KeyEnter && !ch.displayPrefs.EnterInsertsNewline {
		ch.send()
		return true
	}
	return false
}

func readClipboardImageBytes() (data []byte, ext string) {
	for _, item := range []struct {
		format transfer.Format
		ext    string
	}{
		{"image/gif", "gif"},
		{"image/webp", "webp"},
		{transfer.PNG, "png"},
		{"image/jpeg", "jpg"},
	} {
		raw, err := clipboardReadFormat(item.format)
		if err == nil && len(raw) > 0 {
			return raw, item.ext
		}
	}
	if pngBytes := clipboardReadImage(); len(pngBytes) > 0 {
		return pngBytes, "png"
	}
	return nil, ""
}

// pasteClipboardAttachment checks the system clipboard for copied local files
// (e.g. Finder ⌘C on images/documents) or bitmap image data (screenshots,
// browser/Preview copy) and attaches them directly to ch.pending.
// Returns true when an attachment or validation notice consumed the paste so
// accompanying filename/URL strings on NSPasteboard do not pollute the draft.
func (ch *Chat) pasteClipboardAttachment(explicit bool) bool {
	if ch.history.only {
		return false
	}
	if paths, err := clipboardReadFiles(); err == nil && len(paths) > 0 {
		ch.attachFiles(paths)
		ch.composer.refocus = true
		return true
	}
	// Format discovery does not materialize a screenshot or convert TIFF to
	// PNG. At capacity, consume an image paste while letting text paste through.
	if mygo.App.IsReady() {
		for _, format := range mygo.Clipboard.Formats() {
			switch format {
			case transfer.PNG, "image/jpeg", "image/gif", "image/webp":
				if !ch.attachmentIntakeReady() {
					ch.composer.refocus = true
					return true
				}
			}
		}
	}
	if data, ext := readClipboardImageBytes(); len(data) > 0 {
		ch.composer.refocus = true
		if err := remainingAttachmentBudget(ch.pending).check(int64(len(data)), 0); err != nil {
			ch.composer.notice = err.Error()
			ch.invalidate()
			return true
		}
		ch.composer.pasteSeq++
		name := fmt.Sprintf("粘贴图片-%d.%s", ch.composer.pasteSeq, ext)
		ch.loadAttachments(1, func(_ int, b attachmentBudget) (attachment, string, error) {
			f, err := b.image(name, data)
			return f, name, err
		})
		return true
	}
	if explicit {
		ch.composer.notice = "剪贴板中没有可用的图片"
	}
	return false
}

func (ch *Chat) pasteImage() {
	ch.pasteClipboardAttachment(true)
}

var iconComposerPlus = icons.Plus
