package chat

import (
	"github.com/egoist/mygo/ui"
	"math"
	"mygo-pilot/internal/paneresize"
	"mygo-pilot/internal/theme"
)

type detailDrag = paneresize.Drag

func detailWidthPreference(width float32) float32 {
	if math.IsNaN(float64(width)) || math.IsInf(float64(width), 0) || width < theme.DetailPanelWidth {
		return theme.DetailPanelWidth
	}
	return min(width, theme.DetailPanelMaxWidth)
}

// SetDetailWidth preserves the preference separately from the current window
// budget, so shrinking the window does not overwrite the user's wider choice.
func (ch *Chat) SetDetailWidth(width float32) { ch.detailWidth = detailWidthPreference(width) }
func (ch *Chat) SetDetailWidthLimit(width float32) {
	ch.detailWidthLimit = max(theme.DetailPanelWidth, width)
}
func (ch *Chat) PanelWidth() float32 {
	if ch.rightPanel != panelDetails {
		return theme.DetailPanelWidth
	}
	width := detailWidthPreference(ch.detailWidth)
	if ch.detailWidthLimit > 0 {
		width = min(width, ch.detailWidthLimit)
	}
	return width
}

// State matrix: transparent by default; hover/drag shows a semantic divider;
// native focus ring and Left/Right support the same bounded width changes.
// Overlay drawers omit the grip; dragging never starts an agent operation.
func (ch *Chat) detailResize(c *ui.Context) {
	// Native hit testing clips children at their parent; keep the entire
	// handle inside the panel instead of using the reference CSS overhang.
	grip := ui.Box(c.Key("detail-resize")).Absolute().Left(0).Top(0).Bottom(0).
		Width(theme.DetailResizeWidth).Focusable().Role(ui.RoleSplitter).Label("调整详情宽度").Cursor(ui.CursorResizeEW)
	setWidth := func(width float32) {
		ch.detailWidth = min(detailWidthPreference(width), max(theme.DetailPanelWidth, ch.detailWidthLimit))
		if ch.detailWidthLimit == 0 {
			ch.detailWidth = detailWidthPreference(width)
		}
	}
	commit := func() {
		if ch.OnDetailWidthChanged != nil {
			ch.OnDetailWidthChanged(ch.detailWidth)
		}
	}
	grip.Bind(&ch.detailDrag.Handle).HandleInput(func(ev ui.InputEvent) bool {
		return ch.detailDrag.Input(ev, ch.detailDrag.Handle.Bounds(c), ch.PanelWidth(), setWidth, commit)
	})
	delta := float32(0)
	if grip.Shortcut(0, ui.KeyLeft) {
		delta -= theme.Space2
	}
	if grip.Shortcut(0, ui.KeyRight) {
		delta += theme.Space2
	}
	if delta != 0 {
		setWidth(ch.PanelWidth() - delta)
		commit()
	}
	ch.detailResizing = ch.detailDrag.Held
	if grip.Hovered() || ch.detailDrag.Held {
		grip.Draw(func(p *ui.Painter, r ui.Rect) {
			r.X += theme.Space1
			r.W = theme.SpaceHalf
			p.Fill(r, ch.pal.Hairline, 0)
		})
	}
}
