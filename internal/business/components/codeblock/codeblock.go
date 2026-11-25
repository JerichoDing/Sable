// Package codeblock implements the Beautiful UI Code Block business component
// covering both required modes: ModeCode and ModeDiff. Callers may fix a single
// mode or allow switching between Code and Diff when both payloads exist.
package codeblock

import (
	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/components"
	"mygo-pilot/internal/theme"
)

// Mode selects Code or Diff display.
type Mode int

const (
	ModeCode Mode = iota
	ModeDiff
)

// String returns the mode name.
func (m Mode) String() string {
	if m == ModeDiff {
		return "Diff"
	}
	return "Code"
}

// Model holds display payloads for Code Block.
type Model struct {
	Key         string
	Filename    string
	Language    string
	Mode        Mode
	Source      string // Full source text for ModeCode
	Unified     string // Unified diff text for ModeDiff
	AllowSwitch bool   // Show Code/Diff switcher when both payloads are provided
	MaxLines    int
	MaxHeight   float32
	ShowCopy    bool
}

// Props binds controlled Mode switching, copy callback and audio service.
type Props struct {
	Model        Model
	Sound        *components.AudioService
	OnModeChange func(mode Mode)
	OnCopy       func(raw string)
}

// View renders the Beautiful UI Code Block in ModeCode or ModeDiff.
func View(c *ui.Context, props Props) ui.Element {
	m := props.Model
	ctx := c
	if m.Key != "" {
		ctx = c.Key(m.Key)
	}
	wrap := ui.Column(ctx).FillWidth().Gap(theme.Space1 + theme.SpaceHalf)
	wrap.Children(func() {
		if m.AllowSwitch && props.OnModeChange != nil {
			idx := int(m.Mode)
			if components.Segmented(c, &idx, components.SegmentedOptions{
				Key:    "cb-mode",
				Labels: []string{"Code", "Diff"},
				Sound:  props.Sound,
			}) {
				props.OnModeChange(Mode(idx))
			}
		}

		if m.Mode == ModeDiff {
			components.DiffView(c, components.DiffOptions{
				Key:       "cb-diff",
				Filename:  m.Filename,
				Unified:   m.Unified,
				MaxLines:  m.MaxLines,
				MaxHeight: m.MaxHeight,
				ShowCopy:  m.ShowCopy,
				Sound:     props.Sound,
				OnCopy:    props.OnCopy,
			})
			return
		}
		components.CodeView(c, components.CodeOptions{
			Key:       "cb-code",
			Filename:  m.Filename,
			Language:  m.Language,
			Source:    m.Source,
			MaxLines:  m.MaxLines,
			MaxHeight: m.MaxHeight,
			ShowCopy:  m.ShowCopy,
			Sound:     props.Sound,
			OnCopy:    props.OnCopy,
		})
	})
	return wrap
}
