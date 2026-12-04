// Package doceditor implements the Beautiful UI Obsidian Document Editor &
// Reader: inline title rename, save-state badge, Read/Edit mode switcher,
// external conflict banner, [[WikiLink#heading|alias]] and ![[image]] rendering
// in Read mode, and Quote-to-Chat selection action.
package doceditor

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"

	"sable/internal/components"
	"sable/internal/theme"
)

// Mode selects Reading or Editing view.
type Mode int

const (
	ModeRead Mode = iota
	ModeEdit
)

// SaveState reports document persistence status.
type SaveState string

const (
	SaveSaved   SaveState = "saved"
	SaveSaving  SaveState = "saving"
	SaveDirty   SaveState = "dirty"
	SaveErrored SaveState = "error"
)

// Model holds pure display data for doceditor.
type Model struct {
	Key          string
	Title        string
	RelativePath string
	Content      string
	Mode         Mode
	SaveState    SaveState
	Conflict     bool
	ErrorMessage string
	Selection    string // Non-empty when user selected a passage to quote into chat
	ReadOnly     bool
	Disabled     bool
}

// Props binds callbacks for editing, wikilinks, conflict resolution, and quoting.
type Props struct {
	Model            Model
	Sound            *components.AudioService
	OnModeChange     func(Mode)
	OnContentChange  func(string)
	OnSaveNow        func()
	OnWikiLink       func(target, heading string)
	OnLoadImage      func(url string) (ui.ImageSource, error)
	OnCopyDraft      func()
	OnReloadExternal func()
	OnQuoteToChat    func(quote string)
	OnOpenExternal   func()
}

var (
	reEmbedImage = regexp.MustCompile(`!\[\[([^\[\]\r\n]+)\]\]`)
	reWikiLink   = regexp.MustCompile(`\[\[([^\[\]\r\n]+)\]\]`)
)

// PreprocessWikiLinks expands Obsidian links only in the Markdown body.
// The renderer's parser supplies the original byte ranges of metadata and code.
func PreprocessWikiLinks(raw string) string {
	if !strings.Contains(raw, "[[") {
		return raw
	}
	doc := parser.New(parser.Default | parser.ExtFrontmatter)
	doc.Set(raw)
	var out strings.Builder
	pos := 0
	for i := 1; i < doc.Len(); i++ {
		block := doc.Block(i)
		if block.Kind != parser.Frontmatter && block.Kind != parser.CodeBlock {
			continue
		}
		out.WriteString(expandWikiLinks(raw[pos:block.Start]))
		out.WriteString(raw[block.Start:block.End])
		pos = block.End
	}
	out.WriteString(expandWikiLinks(raw[pos:]))
	return out.String()
}

func expandWikiLinks(line string) string {
	line = reEmbedImage.ReplaceAllStringFunc(line, func(m string) string {
		inner := m[3 : len(m)-2]
		target, alt := inner, inner
		if pipe := strings.Index(inner, "|"); pipe >= 0 {
			target = strings.TrimSpace(inner[:pipe])
			alt = strings.TrimSpace(inner[pipe+1:])
		}
		return "![" + alt + "](" + target + ")"
	})
	line = reWikiLink.ReplaceAllStringFunc(line, func(m string) string {
		inner := m[2 : len(m)-2]
		targetPart := inner
		alias := ""
		if pipe := strings.Index(inner, "|"); pipe >= 0 {
			targetPart = strings.TrimSpace(inner[:pipe])
			alias = strings.TrimSpace(inner[pipe+1:])
		}
		target, heading := targetPart, ""
		if hash := strings.Index(targetPart, "#"); hash >= 0 {
			target = strings.TrimSpace(targetPart[:hash])
			heading = strings.TrimSpace(targetPart[hash+1:])
		}
		label := alias
		if label == "" {
			label = targetPart
		}
		q := url.Values{}
		q.Set("target", target)
		if heading != "" {
			q.Set("heading", heading)
		}
		return "[" + label + "](sable-vault://wikilink?" + q.Encode() + ")"
	})
	return line
}

// ParseWikiLinkURL extracts target and heading from a sable-vault://wikilink URL.
func ParseWikiLinkURL(raw string) (target, heading string, ok bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "sable-vault" || u.Host != "wikilink" {
		return "", "", false
	}
	return u.Query().Get("target"), u.Query().Get("heading"), true
}

// View renders the Beautiful UI Obsidian Document Editor/Reader.
func View(c *ui.Context, props Props) ui.Element {
	p := theme.PaletteFor(c.Theme())
	m := props.Model
	key := m.Key
	if key == "" {
		key = "doceditor"
	}

	root := ui.Column(c.Key(key)).FillWidth().FillHeight().Gap(theme.Space2).
		Padding(theme.Space3, theme.Space3).Background(p.Bg)

	root.Children(func() {
		// Top toolbar: title + save state badge + Read/Edit segmented + external open.
		ui.Row(c.Key(key + "-bar")).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(theme.Space2).Children(func() {
			ui.Row(c.Key(key + "-title-wrap")).AlignItems(ui.Center).Gap(theme.Space2).Grow(1).Basis(0).MinWidth(0).Children(func() {
				title := m.Title
				if title == "" {
					title = "未选择文档"
				}
				ui.Text(c, title).FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(p.Text)
				renderSaveBadge(c, m.SaveState)
			})
			ui.Row(c.Key(key + "-tools")).AlignItems(ui.Center).Gap(theme.Space1).Children(func() {
				modeIdx := int(m.Mode)
				if components.Segmented(c, &modeIdx, components.SegmentedOptions{
					Key:      key + "-mode",
					Labels:   []string{"阅读", "编辑"},
					Disabled: m.Disabled || m.ReadOnly,
					Sound:    props.Sound,
				}) && props.OnModeChange != nil {
					props.OnModeChange(Mode(modeIdx))
				}
				if m.Mode == ModeEdit && props.OnSaveNow != nil {
					components.Button(c, components.ButtonOptions{
						Key:       key + "-save",
						Label:     "保存",
						AriaLabel: "立即保存文档",
						Variant:   components.VariantPrimary,
						Size:      components.SizeCompact,
						Disabled:  m.Disabled || m.ReadOnly,
						Sound:     props.Sound,
						OnClick:   props.OnSaveNow,
					})
				}
				if props.OnOpenExternal != nil && m.RelativePath != "" {
					components.Button(c, components.ButtonOptions{
						Key:      key + "-ext",
						Label:    "外部打开",
						Variant:  components.VariantGhost,
						Size:     components.SizeCompact,
						Disabled: m.Disabled,
						Sound:    props.Sound,
						OnClick:  props.OnOpenExternal,
					})
				}
			})
		})

		if m.ErrorMessage != "" {
			ui.Row(c.Key(key+"-err")).FillWidth().Padding(theme.Space2, theme.Space3).Radius(theme.RadiusControl).
				Background(p.DangerTint).Border(theme.BorderHairline, p.DangerBorder).Children(func() {
				ui.Text(c, m.ErrorMessage).FontSize(theme.FontCaption).TextColor(p.Danger)
			})
		}

		// External conflict banner.
		if m.Conflict {
			ui.Row(c.Key(key+"-conflict")).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(theme.Space2).
				Padding(theme.Space2, theme.Space3).Radius(theme.RadiusControl).
				Background(p.WarningTint).Border(theme.BorderHairline, p.WarningBorder).Children(func() {
				ui.Text(c, "检测到外部修改，与当前未保存草稿存在冲突").FontSize(theme.FontCaption).TextColor(p.Text).Grow(1).Basis(0).MinWidth(0)
				ui.Row(c.Key(key + "-cf-acts")).Gap(theme.Space1).Children(func() {
					if props.OnCopyDraft != nil {
						components.Button(c, components.ButtonOptions{
							Key:      key + "-copy-draft",
							Label:    "复制本地草稿",
							Variant:  components.VariantNeutral,
							Size:     components.SizeCompact,
							Disabled: m.Disabled,
							Sound:    props.Sound,
							OnClick:  props.OnCopyDraft,
						})
					}
					if props.OnReloadExternal != nil {
						components.Button(c, components.ButtonOptions{
							Key:      key + "-reload",
							Label:    "丢弃并重载",
							Variant:  components.VariantDanger,
							Size:     components.SizeCompact,
							Disabled: m.Disabled,
							Sound:    props.Sound,
							OnClick:  props.OnReloadExternal,
						})
					}
				})
			})
		}

		// Quote-to-chat bar when selection is non-empty.
		if strings.TrimSpace(m.Selection) != "" && props.OnQuoteToChat != nil {
			ui.Row(c.Key(key+"-quote")).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(theme.Space2).
				Padding(theme.Space1+theme.SpaceHalf, theme.Space2).Radius(theme.RadiusControl).
				Background(p.AccentTint).Border(theme.BorderHairline, p.AccentBorder).Children(func() {
				ui.Text(c, "已选片段可引用到当前对话").FontSize(theme.FontCaption).TextColor(p.AccentInk).Grow(1).Basis(0).MinWidth(0)
				components.Button(c, components.ButtonOptions{
					Key:       key + "-quote-btn",
					Label:     "引用到对话",
					AriaLabel: "引用选中内容到对话",
					Variant:   components.VariantPrimary,
					Size:      components.SizeCompact,
					Disabled:  m.Disabled,
					Sound:     props.Sound,
					OnClick:   func() { props.OnQuoteToChat(m.Selection) },
				})
			})
		}

		// Body: Read mode (Markdown with WikiLinks) vs Edit mode (TextArea).
		if m.Mode == ModeRead {
			type readingSource struct{ raw, rendered string }
			source := ui.Local(root, "wiki-source", func() readingSource { return readingSource{} })
			if source.raw != m.Content {
				source.raw, source.rendered = m.Content, PreprocessWikiLinks(m.Content)
			}
			opts := markdown.Options{
				OnLink: func(href string) {
					if target, heading, ok := ParseWikiLinkURL(href); ok && props.OnWikiLink != nil {
						props.OnWikiLink(target, heading)
					}
				},
				LoadImage: props.OnLoadImage,
				LinkColor: func(dest string) (ui.Color, bool) {
					return p.SecondaryInk, strings.HasPrefix(dest, "sable-vault://wikilink?")
				},
			}
			opts.EnableFrontmatter()
			ui.Column(c.Key(key+"-read")).FillWidth().Grow(1).Basis(0).MinWidth(0).Padding(theme.Space2, theme.Space2).
				Radius(theme.RadiusControl).Background(p.Card).Border(theme.BorderHairline, p.LineSoft).Children(func() {
				markdown.View(c.Key(m.RelativePath), source.rendered, &opts)
			})
		} else {
			draft := m.Content
			components.TextArea(c, &draft, components.TextFieldOptions{
				Key:         key + "-editor",
				Placeholder: "在此编辑 Markdown 文档…",
				Label:       "文档内容编辑器",
				Disabled:    m.Disabled || m.ReadOnly,
				OnChange: func(next string) {
					if props.OnContentChange != nil {
						props.OnContentChange(next)
					}
				},
			})
		}
	})
	return root
}

func renderSaveBadge(c *ui.Context, state SaveState) {
	switch state {
	case SaveSaved:
		components.Badge(c, components.BadgeOptions{Text: "已保存", Variant: components.BadgeSuccess, Pill: true})
	case SaveSaving:
		components.Badge(c, components.BadgeOptions{Text: "保存中…", Variant: components.BadgeAccent, Pill: true})
	case SaveDirty:
		components.Badge(c, components.BadgeOptions{Text: "未保存", Variant: components.BadgeWarning, Pill: true})
	case SaveErrored:
		components.Badge(c, components.BadgeOptions{Text: "保存失败", Variant: components.BadgeDanger, Pill: true})
	}
}
