package chat

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"

	"sable/internal/business"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/theme"
)

type composerState struct {
	plusOpen, picking, refocus       bool
	plusRefocus                      bool
	workspace                        workspaceContextState
	mentionFiles                     mentionFileState
	modeOpen, modeRefocus, modeFocus bool
	editorFocused, composing         bool
	menuFocus                        int
	focusMenu                        bool
	loading                          int
	notice                           string
	quote                            string
	document                         composerDocument
	highlight                        int
	dismissed                        string
	queryKey                         string
	pasteSeq                         int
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

// A nil source leaves unwired triggers available for ordinary text input.
func (ch *Chat) mentionQuery(text string, caret int) (rune, string, func(string) []business.MentionOption) {
	trigger, _, query, _ := business.ParseTypedMentionRange(text, caret)
	switch trigger {
	case '@':
		return trigger, query, ch.mentionOptions
	case '~':
		return trigger, query, ch.PlanningMentionsFor
	case '/':
		return trigger, query, func(q string) []business.MentionOption {
			var options []business.MentionOption
			for _, cmd := range []string{"plan", "auto", "context"} {
				if strings.HasPrefix(cmd, strings.ToLower(q)) {
					options = append(options, business.MentionOption{Token: "/" + cmd, Label: "/" + cmd})
				}
			}
			if ch.SkillMentionsFor != nil {
				options = append(options, ch.SkillMentionsFor(q)...)
			}
			return options
		}
	case '#':
		return trigger, query, ch.MCPMentionsFor
	}
	return 0, "", nil
}

func (ch *Chat) mentionOptions(query string) []business.MentionOption {
	var sources business.MentionEngine
	if ch.MentionMembers != nil {
		sources.Members = ch.MentionMembers()
	}
	if ch.files != nil {
		sources.Files = ch.files.paths
	}
	return sources.Options(query)
}

func (ch *Chat) insertMentionTrigger() {
	doc := ch.draftDocument()
	a, b := doc.Selection()
	edit := business.MentionTriggerEdit([]rune(doc.Text().String()), a, b)
	ch.applyMentionEdit(doc, edit, richtext.NewText(edit.Text))
}

func (ch *Chat) completeTypedMention(trigger rune, opt business.MentionOption, caret int) {
	doc := ch.draftDocument()
	edit, ok := business.TypedMentionEdit([]rune(doc.Text().String()), caret, trigger, opt.Token)
	if !ok {
		return
	}
	if trigger == '/' && strings.HasPrefix(opt.Token, "/") {
		switch opt.Token {
		case "/plan", "/auto":
			if ch.streaming() || ch.preparing || ch.modelChanging || ch.attachmentReadPending() || ch.hasQueuedModelWork() {
				ch.composer.notice = "当前会话正忙，稍后可切换模式"
				return
			}
			ch.setExecutionMode(opt.Token == "/plan", false)
		case "/context":
			ch.openWorkspaceContext()
		}
		ch.applyMentionEdit(doc, edit, richtext.NewText(""))
		return
	}
	if trigger == '@' && !opt.Bot {
		ch.ReferenceProjectFile(opt.Token)
		ch.applyMentionEdit(doc, edit, richtext.NewText(""))
		return
	}
	insert := richtext.NewText(edit.Text)
	if trigger == '@' && opt.Bot {
		insert = botReference(strings.TrimSuffix(edit.Text, " ")).Append(" ", richtext.Attributes{})
	}
	ch.applyMentionEdit(doc, edit, insert)
}

func (ch *Chat) applyMentionEdit(doc *richtext.Document, edit business.MentionEdit, insert richtext.Text) {
	doc.Edit(func(e *richtext.Edit) {
		e.Replace(edit.Start, edit.End, insert)
		caret := edit.Start + insert.Len()
		e.Select(caret, caret)
	})
	ch.draftDocument()
	ch.composer.refocus, ch.composer.dismissed = true, ""
}

// composerPlus mirrors the reference's 28-DIP circle and upward menu.
// States: neutral default, Hover, immediate Press fill, native focus ring,
// expanded=Press/rotated plus; disabled while the file picker is active.
func (ch *Chat) composerPlus(c *ui.Context) {
	s, p := &ch.composer, ch.pal
	button := ui.ButtonBase(c.Key("composer-plus")).Label("添加").Tooltip("添加附件、图片或引用助手与文件").
		Size(theme.ComposerActionSize, theme.ComposerActionSize).Radius(theme.RadiusControl).Center().Shrink(0).
		Role(ui.RolePopUpButton).Expanded(s.plusOpen).Disabled(s.picking)
	if s.plusRefocus {
		button.Focus()
		s.plusRefocus = false
	}
	bg := ui.Transparent
	if button.Hovered() {
		bg = p.Hover
	}
	if s.plusOpen || button.Pressed() {
		bg = p.Press
	}
	button.Background(bg)
	button.Children(func() {
		icon := ui.Icon(c, iconComposerPlus).Size(theme.IconBody, theme.IconBody).TextColor(p.Text)
		angle := float32(0)
		if s.plusOpen {
			angle = theme.ComposerPlusOpenAngle
		}
		icon.Rotate(angle)
	})
	if button.Clicked() {
		components.EmitAudio(ch.Sound, components.EventPress)
		s.plusOpen = !s.plusOpen
		s.menuFocus, s.focusMenu = 0, s.plusOpen
		ch.modelSelector.open = false
	}
	ui.PopoverBase(c.Key("composer-add-menu"), button, &s.plusOpen, func(panel ui.Element) {
		ch.composerAddMenuSurface(c, panel, button)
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
			{"添加工作区上下文", "添加工作区上下文", "", icons.Folder, ch.openWorkspaceContext},
		}
		enabled := []bool{!filesUnavailable && !s.picking, !filesUnavailable && !s.picking, !s.picking, !s.picking && s.loading == 0}
		if s.focusMenu && !enabled[s.menuFocus] {
			for i, available := range enabled {
				if available {
					s.menuFocus = i
					break
				}
			}
		}
		moveFocus := func(from, direction int) {
			for step := 1; step <= len(items); step++ {
				next := (from + direction*step + len(items)) % len(items)
				if enabled[next] {
					s.menuFocus, s.focusMenu = next, true
					return
				}
			}
		}
		for i, item := range items {
			var row ui.Element
			if item.detail != "" {
				row = ch.attachmentMenuRow(c, item.label, item.title, item.detail, item.icon, filesUnavailable || s.picking)
			} else {
				ui.Box(c).Height(theme.BorderHairline).FillWidth().Background(p.Hairline)
				row = ch.composerAddMenuRow(c, item.label, item.title, item.icon, s.picking || (i == 3 && s.loading > 0))
			}
			if s.focusMenu && i == s.menuFocus && enabled[i] {
				row.Focus()
				s.focusMenu = false
			}
			if row.Shortcut(0, ui.KeyDown) {
				moveFocus(i, 1)
			}
			if row.Shortcut(0, ui.KeyUp) {
				moveFocus(i, -1)
			}
			if row.Clicked() {
				s.plusOpen = false
				item.action()
			}
		}
		usage := "暂无数据"
		if ch.contextUsageRatio != nil {
			usage = fmt.Sprintf("%.1f%%", *ch.contextUsageRatio*100)
		}
		ui.Text(c, "上下文用量 · "+usage).PaddingX(theme.Space2).FontSize(theme.FontCaption).TextColor(p.Muted)
		ui.Text(c, "语音输入未接入转写服务，可键入或粘贴正文。").PaddingX(theme.Space2).FontSize(theme.FontCaption).TextColor(p.Muted).Wrap()
		ui.Text(c, fmt.Sprintf("每条最多 %d 项，合计 %s", maxAttachments, attachmentSizeLabel(maxAttachmentTotal))).PaddingX(theme.Space2).PaddingY(theme.Space1).FontSize(theme.FontCaption).TextColor(p.Muted)
		if panel.OverlayShortcut(0, ui.KeyEscape) {
			s.plusOpen, s.plusRefocus = false, true
		}
	})
}

// Mention rows: transparent default, animated hover, immediate selected/press,
// native focus, immediate press fill; they are interactive unless their caller omits them.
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
	trigger, q, source := ch.mentionQuery(text, b)
	key := fmt.Sprintf("%s:%d", text, b)
	if key != s.queryKey {
		s.highlight = 0
		s.queryKey = key
	}
	open := source != nil && a == b && s.dismissed != key && !s.plusOpen
	fileOpen := open && trigger == '@'
	if fileOpen && (!s.mentionFiles.active || s.mentionFiles.root != ch.projectRoot) {
		s.mentionFiles.active = true
		ch.refreshMentionFiles()
	} else if !fileOpen && s.mentionFiles.active {
		ch.stopMentionFiles()
	}
	var options []business.MentionOption
	if open {
		options = source(q)
	}
	count := len(options)
	if fileOpen && s.mentionFiles.err != "" {
		count++
	}
	if count == 0 || s.highlight >= count {
		s.highlight = 0
	}
	ui.PopoverBase(c.Key("composer-mentions"), area, &open, func(panel ui.Element) {
		components.StylePopoverPanel(c, panel).AttachTo(area, ui.AnchorTopStart, ui.AnchorBottomStart).
			Margin(0, 0, theme.Space2, 0).Label("引用候选").Width(theme.ComposerMenuWidth)
		if trigger == '@' && ch.projectRoot != "" && ch.ActiveSessionGroup() != ch.projectRoot {
			ui.Text(c, "文件目录："+ch.projectRoot).FontSize(theme.FontCaption).TextColor(ch.pal.Muted).
				PaddingX(theme.Space2).FillWidth().SingleLine().Ellipsis("…").Tooltip(ch.projectRoot)
		}
		ui.Scroll(c.Key("mention-options")).Scrollbars(false).FillWidth().MaxHeight(3 * theme.ControlHeightPill).Children(func() {
			if fileOpen && s.mentionFiles.loading {
				ui.Text(c, "正在读取工作区文件…").FontSize(theme.FontCaption).TextColor(ch.pal.Muted).Padding(theme.Space2)
			} else if fileOpen && s.mentionFiles.err != "" {
				ui.Text(c, "无法读取工作区文件").FontSize(theme.FontCaption).TextColor(ch.pal.Danger).Padding(theme.Space2).SingleLine().Tooltip(s.mentionFiles.err)
			} else if len(options) == 0 {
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
			if fileOpen && s.mentionFiles.err != "" {
				row := ch.composerMenuRow(c, "重试读取文件引用", s.highlight == len(options)).KeepFocus()
				if s.highlight == len(options) {
					area.ActiveDescendant(row)
					row.ScrollIntoView()
				}
				if row.Clicked() {
					ch.refreshMentionFiles()
					s.refocus = true
				}
			}
		})
		if panel.OverlayShortcut(0, ui.KeyEscape) {
			s.dismissed = key
			s.refocus = true
		}
	})
	if source != nil && !open && !s.plusOpen {
		s.dismissed = key
	}
}

func (ch *Chat) composerKey(keyCode ui.Key, mods ui.Modifiers) bool {
	s := &ch.composer
	doc := ch.draftDocument()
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
	trigger, q, source := ch.mentionQuery(text, b)
	key := fmt.Sprintf("%s:%d", text, b)
	if source != nil && a == b && s.dismissed != key && !s.plusOpen {
		options := source(q)
		canRetry := trigger == '@' && s.mentionFiles.err != ""
		count := len(options)
		if canRetry {
			count++
		}
		switch keyCode {
		case ui.KeyEscape:
			s.dismissed = key
			return true
		case ui.KeyDown:
			if count > 0 {
				s.highlight = (s.highlight + 1) % count
			}
			return true
		case ui.KeyUp:
			if count > 0 {
				s.highlight = (s.highlight + count - 1) % count
			}
			return true
		case ui.KeyEnter, ui.KeyTab:
			if canRetry && s.highlight >= len(options) {
				ch.refreshMentionFiles()
			} else if len(options) > 0 {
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
