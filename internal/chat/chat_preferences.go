package chat

import "sable/internal/theme"

// DisplayPreferences changes presentation/input only, never model reasoning or
// session configuration. Zero values match DS: Bubble 80%, Flat 100%, thinking
// hidden, Enter sends. The original thinking text remains in history.
type DisplayPreferences struct {
	ContentFontSize     int
	CodeFontSize        int
	FontFamily          string
	CodeFontFamily      string
	HideToolCalls       bool
	ShowThinking        bool
	EnterInsertsNewline bool
	BubbleWidth         int
	FlatWidth           int
}

func (p DisplayPreferences) Normalized() DisplayPreferences {
	p.ContentFontSize = theme.NormalizeUserFont(p.ContentFontSize, theme.ContentFontDefault)
	p.CodeFontSize = theme.NormalizeUserFont(p.CodeFontSize, theme.CodeFontDefault)
	if p.BubbleWidth < theme.MessageWidthMin || p.BubbleWidth > theme.MessageWidthMax {
		p.BubbleWidth = theme.BubbleWidthDefault
	}
	if p.FlatWidth < theme.MessageWidthMin || p.FlatWidth > theme.MessageWidthMax {
		p.FlatWidth = theme.FlatWidthDefault
	}
	return p
}

func (ch *Chat) SetDisplayPreferences(p DisplayPreferences) { ch.displayPrefs = p.Normalized() }
func (ch *Chat) DisplayPreferences() DisplayPreferences     { return ch.displayPrefs.Normalized() }
func (ch *Chat) assistantWidthPercent() float32 {
	p := ch.DisplayPreferences()
	if ch.flatMessages {
		return float32(p.FlatWidth)
	}
	return float32(p.BubbleWidth)
}

func (ch *Chat) contentFontSize() float32 { return float32(ch.DisplayPreferences().ContentFontSize) }
func (ch *Chat) contentLineHeight(base float32) float32 {
	return base + ch.contentFontSize() - theme.FontBody
}
