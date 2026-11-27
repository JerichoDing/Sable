package chat

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/theme"
)

// Only the currently loaded transcript is searchable. Cache settled rows while
// the bar is open: a streaming tail must not lowercase every earlier answer.
type transcriptFind struct {
	open, focus, returnToTools bool
	owner, query, lastQuery    string
	cache                      []findRow
	hits                       []int
	selected                   transcriptChunkKey
	index                      int
}

type findRow struct {
	text string
	hit  bool
}

func (ch *Chat) OpenTranscriptFind() {
	ch.find.open, ch.find.focus, ch.find.owner = true, true, ch.currentSessionID()
	ch.invalidate()
}

func (f *transcriptFind) update(rows []transcriptRow) (jump bool) {
	q := strings.ToLower(strings.TrimSpace(f.query))
	changed := f.lastQuery != q
	f.lastQuery = q
	f.hits = f.hits[:0]
	if q == "" {
		f.cache, f.index = nil, -1
		return false
	}
	if len(rows) < len(f.cache) {
		// A history reload can shrink then regrow with the same text but a
		// different query. Do not retain matches (or bodies) from removed rows.
		clear(f.cache[len(rows):])
	}
	f.cache = slices.Grow(f.cache, max(0, len(rows)-len(f.cache)))[:len(rows)]
	prior := f.selected
	had := f.index >= 0 && !changed
	f.index = -1
	for i, r := range rows {
		entry := &f.cache[i]
		if changed || entry.text != r.chunkText {
			entry.text, entry.hit = r.chunkText, strings.Contains(strings.ToLower(r.chunkText), q)
		}
		if entry.hit {
			if had && prior == (transcriptChunkKey{r.msg.id, r.chunkIdx}) {
				f.index = len(f.hits)
			}
			f.hits = append(f.hits, i)
		}
	}
	if len(f.hits) == 0 {
		return false
	}
	if f.index >= 0 {
		return false
	}
	f.index = 0
	r := rows[f.hits[0]]
	f.selected = transcriptChunkKey{r.msg.id, r.chunkIdx}
	return true
}

func (ch *Chat) findBar(c *ui.Context, rows []transcriptRow) {
	f := &ch.find
	closeBar := func() {
		ch.find = transcriptFind{}
		if !ch.history.only && !ch.isQueuedConversation() {
			ch.FocusComposer()
		} else {
			ch.find.returnToTools = true
		}
	}
	bar := ui.Row(c.Key("transcript-find")).FillWidth().Height(theme.ChatHeaderHeight).Shrink(0).
		PaddingX(theme.Space3).Gap(theme.Space1).AlignItems(ui.Center).Background(ch.pal.Card).
		Label("对话内查找").OnShortcut(0, ui.KeyEscape, closeBar)
	bar.Children(func() {
		ui.Icon(c, icons.Search).Size(theme.IconSmall, theme.IconSmall).TextColor(ch.pal.Muted).Shrink(0)
		field := components.TextInput(c, &f.query, components.TextFieldOptions{Key: "query", Label: "对话查找词", Placeholder: "查找已加载的消息正文…"}).Grow(1).Basis(0).MinWidth(0)
		components.AutoFocusOnce(field)
		if f.focus {
			field.Focus()
			f.focus = false
		}
		jump := f.update(rows)
		if jump {
			ch.list.ScrollTo(f.hits[f.index], ui.Start)
		}
		step := func(delta int) {
			n := len(f.hits)
			if n == 0 {
				return
			}
			f.index = (f.index + n + delta) % n
			i := f.hits[f.index]
			r := rows[i]
			f.selected = transcriptChunkKey{r.msg.id, r.chunkIdx}
			ch.list.ScrollTo(i, ui.Start)
		}
		if !field.Composing() {
			field.OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyEnter && (k.Mods == 0 || k.Mods == ui.Shift) {
					if k.Mods == ui.Shift {
						step(-1)
					} else {
						step(1)
					}
					return true
				}
				return false
			})
		}
		count := fmt.Sprintf("%d / %d", f.index+1, len(f.hits))
		if len(f.hits) == 0 {
			count = "无匹配"
		}
		if f.lastQuery != "" {
			ui.Text(c, count).SingleLine().FontSize(theme.FontCaption).TextColor(ch.pal.Muted).Tooltip("匹配的消息段落")
		}
		for _, b := range []struct {
			label    string
			glyph    *ui.SVG
			action   func()
			disabled bool
		}{
			{"上一处匹配", icons.ChevronUp, func() { step(-1) }, len(f.hits) < 2},
			{"下一处匹配", icons.ChevronDown, func() { step(1) }, len(f.hits) < 2},
			{"关闭对话查找", icons.Close, closeBar, false},
		} {
			components.IconButton(c, components.IconButtonOptions{Key: b.label, Label: b.label, Icon: b.glyph, OnClick: b.action, Disabled: b.disabled, Sound: ch.Sound})
		}
	})
}
