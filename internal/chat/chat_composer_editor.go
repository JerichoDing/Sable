package chat

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
	"sable/internal/theme"
)

// The document owns selection, atomic references and undo. input is its plain
// text projection used by prompts, queueing and existing draft actions.
type composerDocument struct {
	doc       *richtext.Document
	projected string
	version   uint64
}

func (ch *Chat) draftDocument() *richtext.Document {
	d := &ch.composer.document
	if d.doc == nil {
		d.doc = richtext.NewDocument(richtext.NewText(ch.input))
		d.doc.SetSelection(d.doc.Text().Len(), d.doc.Text().Len())
		d.projected, d.version = ch.input, d.doc.Version()
	} else if d.projected != ch.input {
		d.doc.SetText(richtext.NewText(ch.input))
		d.projected, d.version = ch.input, d.doc.Version()
	} else if v := d.doc.Version(); v != d.version {
		text := d.doc.Text()
		ch.input, _ = projectPrompt(text, false)
		d.projected, d.version = ch.input, v
	}
	return d.doc
}

func (ch *Chat) restoreDraft(submitted richtext.Text) {
	if submitted.Len() == 0 {
		return
	}
	doc := ch.draftDocument()
	if current := doc.Text(); current.Len() > 0 {
		submitted = submitted.Append("\n", richtext.Attributes{})
		submitted = submitted.Insert(submitted.Len(), current)
	}
	doc.SetText(submitted)
	ch.draftDocument()
}

// projectPrompt expands inline objects in document order. The clipboard also
// needs their byte ranges in this same plain text.
func projectPrompt(text richtext.Text, withRanges bool) (string, [][2]int) {
	var b strings.Builder
	var spans [][2]int
	for _, run := range text.Runs(0, text.Len()) {
		if at := run.Attributes.Attachment; at != nil {
			start := b.Len()
			b.WriteString(at.Name)
			if withRanges {
				spans = append(spans, [2]int{start, b.Len()})
			}
		} else {
			b.WriteString(run.Text)
		}
	}
	return b.String(), spans
}

func botReference(label string) richtext.Text {
	width, height := ui.ShapeText(label, ui.Font{Size: theme.FontSecondary}, 0).Size()
	at := &richtext.Attachment{Name: label, Width: width + 2*theme.Space1, Height: max(height, theme.IconBody)}
	at.Draw = func(p *ui.Painter, r ui.Rect) {
		// MyGo seats inline objects on the text baseline. Extend the badge into
		// the descender space so the label aligns with the surrounding body.
		r.Y += theme.SpaceHalf
		pal := theme.PaletteFor(p.Theme())
		p.Fill(r, pal.AccentTint, theme.RadiusSmall)
		p.Clip(r, theme.RadiusSmall, func() {
			p.Text(r.X+theme.Space1, r.Y+(r.H-height)/2, label, theme.FontSecondary, pal.AccentInk)
		})
	}
	return richtext.Text{}.Append(string(richtext.ObjectReplacement), richtext.Attributes{Attachment: at})
}

// Other applications receive the readable text. A second representation keeps
// the byte ranges of confirmed Bot names when pasted into a Sable composer.
const mentionClipboard transfer.Format = "application/x-sable-bot-references"

func copyPrompt(services ui.Services, selected richtext.Text) {
	plain, spans := projectPrompt(selected, true)
	if len(spans) == 0 {
		services.WriteClipboard(plain)
		return
	}
	encoded, _ := json.Marshal(spans)
	services.WriteClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.Text, []byte(plain)), transfer.Bytes(mentionClipboard, encoded))))
}

func pastedPrompt(plain string, data transfer.Data) (richtext.Text, bool) {
	raw, err := data.Read(mentionClipboard)
	var spans [][2]int
	if err != nil || json.Unmarshal(raw, &spans) != nil || len(spans) == 0 {
		return richtext.Text{}, false
	}
	var text richtext.Text
	pos := 0
	for _, span := range spans {
		a, b := span[0], span[1]
		if a < pos || b <= a || b > len(plain) {
			return richtext.Text{}, false
		}
		label := plain[a:b]
		if len(label) < 2 || label[0] != '@' || !utf8.ValidString(label) || strings.ContainsAny(label, "\r\n") {
			return richtext.Text{}, false
		}
		text = text.Append(plain[pos:a], richtext.Attributes{})
		text = text.Insert(text.Len(), botReference(label))
		pos = b
	}
	return text.Append(plain[pos:], richtext.Attributes{}), true
}

func (ch *Chat) editorCommand(name string, services ui.Services) bool {
	doc := ch.draftDocument()
	switch name {
	case "selectAll":
		// Selecting a new range ends an IME transaction, including a cancelled
		// composition whose replacement has not arrived yet.
		doc.SetSelection(0, doc.Text().Len())
	case "paste", "pasteAndMatchStyle":
		if !ch.pasteClipboardAttachment(false) {
			if text := services.ReadClipboard(); text != "" {
				if name == "paste" {
					if refs, ok := pastedPrompt(text, services.ReadClipboardData(mentionClipboard)); ok {
						doc.Insert(refs)
						break
					}
				}
				doc.InsertText(text)
			}
		}
	case "copy", "cut":
		a, b := doc.Selection()
		if a != b {
			copyPrompt(services, doc.Text().Slice(min(a, b), max(a, b)))
			if name == "cut" {
				doc.Insert(richtext.Text{})
			}
		}
	default:
		return false
	}
	ch.draftDocument()
	return true
}

func (ch *Chat) messageEditor(c *ui.Context, welcome bool, minHeight float32) ui.Element {
	doc := ch.draftDocument()
	services := c.Services()
	placeholder := "输入消息…"
	if welcome {
		placeholder = "你好，Sable！"
	}
	opts := richtext.EditorOptions{Label: "消息输入", Placeholder: placeholder, Font: ui.Font{Size: theme.FontBody, LineHeight: theme.ComposerLineHeight / theme.FontBody}, NoMarkdown: true, NoScrollbar: true,
		Theme:     &richtext.Theme{Text: ch.pal.Text, Muted: ch.pal.Muted, Caret: ch.pal.Text},
		OnCommand: func(name string) bool { return ch.editorCommand(name, services) },
		OnKey: func(key ui.Key, mods ui.Modifiers) bool {
			if key == ui.KeyEnter && ch.composer.composing {
				return true
			}
			if mods == ui.Cmd || mods == ui.Ctrl {
				switch key {
				case ui.KeyA:
					if mods == ui.Cmd {
						return ch.editorCommand("selectAll", services)
					}
				case ui.KeyV:
					return ch.editorCommand("paste", services)
				case ui.KeyC:
					return ch.editorCommand("copy", services)
				case ui.KeyX:
					return ch.editorCommand("cut", services)
				}
			}
			return ch.composerKey(key, mods)
		},
	}
	// The surrounding composer card draws the neutral focus outline.
	area := richtext.EditorBase(c.Key("message-editor"), doc, opts).FocusRing(false)
	if !area.Focused() {
		ch.composer.composing = false
	}
	area.ObserveInput(func(ev ui.InputEvent) {
		switch ev.Kind {
		case ui.InputCompose:
			ch.composer.composing = ev.Text != ""
		case ui.InputText:
			ch.composer.composing = false
		}
	})
	// The native accessible value uses U+FFFC for embedded objects. Give the
	// reader their names in the context of the same sentence.
	if doc.Text().Len() != utf8.RuneCountInString(ch.input) {
		area.Description(ch.input)
	}
	h, _ := doc.ContentHeight()
	_, windowHeight := c.Size()
	minEditor := minHeight - 3*theme.Space2 - theme.ComposerActionSize - 2*theme.ChatGlassBorder
	limit := max(minEditor, min(12*theme.ComposerLineHeight, windowHeight/3))
	return area.Height(min(limit, max(minEditor, h))).FillWidth().Shrink(0).MinWidth(0)
}
