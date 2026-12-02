// Package turnrail implements a compact, Proma-inspired conversation turn
// navigation rail for the Beautiful UI component layer.
//
// Each turn is rendered as a slim horizontal tick mark on the leading edge of
// the transcript:
//   - resting: 12-DIP neutral tick
//   - hovered / keyboard-focused (preview): 18-DIP elevated tick + floating preview card
//   - active (current viewport turn): 20-DIP accent-highlighted tick
//   - busy (in-flight streaming latest turn): subtle pulse opacity (static under ReduceMotion)
//
// Clicking a mark or pressing Enter/Space jumps to the turn; ArrowUp, ArrowDown,
// Home and End navigate between marks with full keyboard focus support.
package turnrail

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/ui"

	"sable/internal/components"
	"sable/internal/theme"
)

// Turn summarizes one user-initiated conversation turn for navigation.
type Turn struct {
	ID           string // Stable key (e.g. message ID)
	TurnNumber   int    // 1-based user turn number
	MessageIndex int    // Row index in the transcript ui.List
	Prompt       string // User prompt excerpt
	Detail       string // Assistant reply excerpt (optional)
	Busy         bool   // True while the turn's assistant reply is still streaming
}

// Model holds pure display data for the Turn Rail.
type Model struct {
	Key         string
	Turns       []Turn
	ActiveIndex int // Index into Turns currently visible in viewport (-1 for none)
}

// State holds UI-owned hover/focus preview tracking for one rail instance.
type State struct {
	PreviewIndex int // -1 when no turn is previewed
	FocusIndex   int // >= 0 requests keyboard focus on that turn index next frame
	Scroll       ui.ScrollState
}

// NewState initializes a Turn Rail state with no active preview or pending focus.
func NewState() State {
	return State{PreviewIndex: -1, FocusIndex: -1}
}

// Props binds model, interaction state, and jump callback.
type Props struct {
	Model  Model
	State  *State
	Sound  *components.AudioService
	OnJump func(turn Turn)
}

// View renders the floating left-edge Turn Rail and its hover/focus preview card.
// Returns an empty box when fewer than 2 turns are present (a single turn needs no jump rail).
func View(c *ui.Context, props Props) ui.Element {
	m := props.Model
	if len(m.Turns) < 2 {
		if props.State != nil {
			props.State.PreviewIndex = -1
		}
		return ui.Box(c)
	}
	p := theme.PaletteFor(c.Theme())
	st := props.State
	if st == nil {
		local := NewState()
		st = &local
	}
	if st.PreviewIndex >= len(m.Turns) {
		st.PreviewIndex = -1
	}

	ctx := c
	if m.Key != "" {
		ctx = c.Key(m.Key)
	}

	// Track whether any mark is currently hovered or keyboard-focused this frame.
	hoveredIdx := -1
	focusedIdx := -1

	// Cap visible rail height cleanly while allowing long conversations to scroll.
	maxMarks := min(len(m.Turns), 18)
	railH := float32(maxMarks)*theme.TurnRailRowHeight + theme.Space2

	root := ui.Row(ctx).AlignItems(ui.Center).Gap(theme.Space2).Label("消息轮次导航")
	root.Children(func() {
		ui.Scroll(c.Key("turn-rail-scroll")).Scrollbars(false).TrackScroll(&st.Scroll).
			Width(theme.TurnRailWidth).Height(railH).Padding(theme.Space1, 0).
			Children(func() {
				ui.Column(c).FillWidth().Children(func() {
					for i, turn := range m.Turns {
						i, turn := i, turn
						active := i == m.ActiveIndex
						preview := i == st.PreviewIndex
						turnTitle := fmt.Sprintf("第 %d 轮", turn.TurnNumber)
						if turn.TurnNumber <= 0 {
							turnTitle = fmt.Sprintf("第 %d 轮", i+1)
						}
						excerpt := truncateExcerpt(turn.Prompt, 60)
						if excerpt == "" {
							excerpt = "空消息"
						}
						ariaLabel := turnTitle + "：" + excerpt

						mark := ui.ButtonBase(c.Key("turn-mark-" + turnKey(turn, i))).
							FillWidth().Height(theme.TurnRailRowHeight).
							AlignItems(ui.Center).Justify(ui.Start).
							PaddingX(theme.Space1).Radius(theme.RadiusSmall).
							FocusRing(false).Label(ariaLabel).Checked(active)

						if st.FocusIndex == i {
							mark.Focus()
							st.FocusIndex = -1
						}
						if mark.Hovered() {
							hoveredIdx = i
						}
						if mark.Focused() {
							focusedIdx = i
						}

						// Keyboard navigation within the rail (ArrowUp/ArrowDown/Home/End).
						if mark.Shortcut(0, ui.KeyDown) && i+1 < len(m.Turns) {
							st.FocusIndex = i + 1
							st.PreviewIndex = i + 1
						}
						if mark.Shortcut(0, ui.KeyUp) && i > 0 {
							st.FocusIndex = i - 1
							st.PreviewIndex = i - 1
						}
						if mark.Shortcut(0, ui.KeyHome) {
							st.FocusIndex = 0
							st.PreviewIndex = 0
						}
						if mark.Shortcut(0, ui.KeyEnd) {
							last := len(m.Turns) - 1
							st.FocusIndex = last
							st.PreviewIndex = last
						}

						if mark.FocusVisible() {
							mark.Border(theme.BorderHairline, p.FocusRing)
						}

						barW := theme.TurnRailMarkIdleWidth
						barColor := p.LineStrong
						if preview || mark.Hovered() {
							barW = theme.TurnRailMarkHoverWidth
							barColor = p.Muted
						}
						if active || mark.FocusVisible() {
							barW = theme.TurnRailMarkWidth
							barColor = p.AccentInk
						}
						if turn.Busy {
							barColor = p.Accent
						}

						alpha := float32(1)
						if turn.Busy && !c.Preferences().ReduceMotion {
							phase := float64(c.Now().UnixNano()%int64(theme.TurnRailBusyPeriod)) / float64(theme.TurnRailBusyPeriod)
							alpha = float32(0.45 + 0.55*(0.5+0.5*math.Cos(2*math.Pi*phase)))
							c.AnimationFrame()
						}

						mark.Children(func() {
							bar := ui.Box(c.Key("bar")).
								Width(barW).Height(theme.TurnRailMarkHeight).
								Radius(theme.RadiusPill).
								Background(components.ColorFade(c, mark, "bar-col", barColor))
							if alpha < 0.99 {
								bar.Opacity(alpha)
							}
						})

						if mark.Clicked() {
							components.EmitAudio(props.Sound, components.EventPress)
							st.PreviewIndex = i
							if props.OnJump != nil {
								props.OnJump(turn)
							}
						}
					}
				})
			})

		// Synchronize preview index with live pointer/keyboard state.
		if hoveredIdx >= 0 {
			st.PreviewIndex = hoveredIdx
		} else if focusedIdx >= 0 {
			st.PreviewIndex = focusedIdx
		} else {
			st.PreviewIndex = -1
		}

		// Floating preview card shown beside the rail on hover or keyboard focus.
		if st.PreviewIndex >= 0 && st.PreviewIndex < len(m.Turns) {
			turn := m.Turns[st.PreviewIndex]
			turnLabel := fmt.Sprintf("第 %d 轮", turn.TurnNumber)
			if turn.TurnNumber <= 0 {
				turnLabel = fmt.Sprintf("第 %d 轮", st.PreviewIndex+1)
			}
			promptText := truncateExcerpt(turn.Prompt, 96)
			if promptText == "" {
				promptText = "空消息"
			}
			detailText := truncateExcerpt(turn.Detail, 96)

			card := ui.Column(c.Key("turn-rail-preview")).
				Width(theme.TurnRailPreviewWidth).Padding(theme.Space2, theme.Space3).Gap(theme.Space1).
				Radius(theme.RadiusCard).Background(p.PopoverFill).
				Border(theme.PopoverBorderWidth, p.PopoverEdge).
				Shadow(0, 8, 24, -4, p.PopoverShadow).
				Label("轮次预览")
			card.Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(theme.Space2).Children(func() {
					ui.Text(c, turnLabel).FontSize(theme.FontCaption).FontWeight(theme.WeightLabel).
						TextColor(p.AccentInk).SingleLine()
					if turn.Busy {
						ui.Text(c, "回复中…").FontSize(theme.FontCaption).TextColor(p.Muted).SingleLine()
					}
				})
				ui.Text(c, promptText).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).
					TextColor(p.Text).Wrap()
				if detailText != "" {
					ui.Text(c, detailText).FontSize(theme.FontCaption).TextColor(p.Muted).Wrap()
				}
			})
		}
	})
	return root
}

func turnKey(t Turn, index int) string {
	if t.ID != "" {
		return t.ID
	}
	return fmt.Sprintf("%d", index)
}

func truncateExcerpt(s string, maxRunes int) string {
	s = strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	if s == "" || maxRunes <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes-1]) + "…"
}
