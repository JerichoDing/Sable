// Package code provides generic CodeView and DiffView foundation components.
// Diff rendering always pairs semantic color with explicit '+' / '-' / ' '
// markers and dual line-number gutters so information never depends on color
// alone. Neither component executes code.
package code

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"sable/internal/components/audio"
	"sable/internal/components/motion"
	"sable/internal/icons"
	"sable/internal/theme"
)

// DefaultMaxLines caps extremely large inputs to keep frame times bounded.
const DefaultMaxLines = 400

// CodeOptions configures CodeView.
type CodeOptions struct {
	Key       string
	Filename  string
	Language  string
	Source    string
	MaxLines  int
	MaxHeight float32
	ShowCopy  bool
	Sound     *audio.Service
	OnCopy    func(raw string) // Optional custom copy handler; defaults to clipboard
}

// CodeView renders a line-numbered, horizontally scrollable code panel with
// optional filename header and copy action.
func CodeView(c *ui.Context, opts CodeOptions) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	maxLines := opts.MaxLines
	if maxLines <= 0 {
		maxLines = DefaultMaxLines
	}

	root := ui.Column(ctx).FillWidth().Radius(theme.RadiusCard).
		Background(p.CodeBg).Border(theme.BorderHairline, p.CodeBorder).Clip()
	copyFB := ui.Local(root, "code-copy-fb", func() motion.CopyFeedback { return motion.CopyFeedback{} })

	root.Children(func() {
		if opts.Filename != "" || opts.Language != "" || opts.ShowCopy {
			ui.Row(c.Key("code-hdr")).FillWidth().Height(theme.ControlHeightMenuItem+theme.Space1).
				PaddingX(theme.Space3).Gap(theme.Space2).AlignItems(ui.Center).
				Background(p.Canvas).BorderWidth(0, 0, theme.BorderHairline, 0).BorderColor(p.CodeBorder).Children(func() {
				title := opts.Filename
				if title == "" {
					title = opts.Language
				}
				if title != "" {
					ui.Icon(c, icons.Code).Size(theme.IconXS, theme.IconXS).Shrink(0).TextColor(p.Muted)
					ui.Text(c, title).FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).
						TextColor(p.Text).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
				} else {
					ui.Spacer(c)
				}
				if opts.ShowCopy {
					copied := copyFB.ActiveIn(c)
					lbl := "复制"
					ic := icons.Copy
					if copied {
						lbl = "已复制"
						ic = icons.Check
					}
					btn := ui.ButtonBase(c.Key("code-copy")).Height(theme.ControlHeightSegmented).PaddingX(theme.Space2).
						Gap(theme.Space1).Radius(theme.RadiusChip).AlignItems(ui.Center).
						Label("复制代码").Border(theme.BorderHairline, p.Hairline)
					cbg := p.Card
					if btn.Pressed() {
						cbg = p.Press.Over(p.Card)
					} else if btn.Hovered() {
						cbg = p.Hover.Over(p.Card)
					}
					btn.Background(motion.ColorFade(c, btn, "code-copy-bg", cbg))
					btn.Children(func() {
						fg := p.Muted
						if copied {
							fg = p.Success
						}
						ui.Icon(c, ic).Size(theme.IconXS, theme.IconXS).TextColor(fg)
						ui.Text(c, lbl).FontSize(theme.FontCaption).TextColor(fg).SingleLine()
					})
					if btn.Clicked() {
						audio.Emit(opts.Sound, audio.EventPress)
						if opts.OnCopy != nil {
							opts.OnCopy(opts.Source)
						} else {
							c.Services().WriteClipboard(opts.Source)
						}
						copyFB.Mark(c)
					}
				}
			})
		}

		if strings.TrimSpace(opts.Source) == "" {
			ui.Box(c).FillWidth().Padding(theme.Space4).Children(func() {
				ui.Text(c, "（空文件）").FontSize(theme.FontCaption).TextColor(p.Muted)
			})
			return
		}

		rawLines := strings.Split(strings.TrimRight(opts.Source, "\n"), "\n")
		truncated := 0
		if len(rawLines) > maxLines {
			truncated = len(rawLines) - maxLines
			rawLines = rawLines[:maxLines]
		}
		gutterW := float32(max(2, len(strconv.Itoa(len(rawLines))))*8 + 12)

		sc := ui.ScrollBoth(c.Key("code-scroll")).Scrollbars(false).FillWidth()
		if opts.MaxHeight > 0 {
			sc.MaxHeight(opts.MaxHeight)
		}
		sc.Children(func() {
			ui.Column(c).MinWidthPercent(100).Padding(theme.Space2, 0).Children(func() {
				for i, line := range rawLines {
					ui.Row(c.Key(fmt.Sprintf("ln-%d", i))).MinWidthPercent(100).MinHeight(theme.IdentityBadgeHeight).
						PaddingX(theme.Space2).Gap(theme.Space2).AlignItems(ui.Start).Children(func() {
						ui.Box(c).Width(gutterW).Shrink(0).AlignItems(ui.End).Children(func() {
							ui.Text(c, strconv.Itoa(i+1)).FontSize(theme.FontCaption).Font("monospace").
								TextColor(p.Muted).SingleLine()
						})
						ui.Text(c, line).FontSize(theme.FontCaption).Font("monospace").
							TextColor(lineTint(p, line)).Selectable().SingleLine()
					})
				}
				if truncated > 0 {
					ui.Box(c).FillWidth().Padding(theme.Space2, theme.Space3).Children(func() {
						ui.Text(c, fmt.Sprintf("… 已省略其余 %d 行（点击复制可获取完整原文）", truncated)).
							FontSize(theme.FontCaption).TextColor(p.Muted)
					})
				}
			})
		})
	})
	return root
}

// lineTint provides lightweight, AA-compliant monochrome/syntax line tinting
// without per-token allocation overhead on large files.
func lineTint(p theme.Palette, line string) ui.Color {
	trimmed := strings.TrimSpace(line)
	switch {
	case strings.HasPrefix(trimmed, "//"), strings.HasPrefix(trimmed, "#"), strings.HasPrefix(trimmed, "/*"), strings.HasPrefix(trimmed, "*"):
		return p.CodeComment
	case strings.HasPrefix(trimmed, "func "), strings.HasPrefix(trimmed, "type "), strings.HasPrefix(trimmed, "import "), strings.HasPrefix(trimmed, "package "),
		strings.HasPrefix(trimmed, "export "), strings.HasPrefix(trimmed, "const "), strings.HasPrefix(trimmed, "return "), strings.HasPrefix(trimmed, "if "):
		return p.Text
	default:
		return p.Text
	}
}

// DiffKind classifies a line inside a unified diff.
type DiffKind int

const (
	DiffContext DiffKind = iota
	DiffAdd
	DiffDel
	DiffHunk
)

// DiffLine is a parsed line in a unified diff.
type DiffLine struct {
	OldLine int // 0 if absent
	NewLine int // 0 if absent
	Kind    DiffKind
	Text    string
}

// ParseUnifiedDiff converts unified git diff text into structured DiffLines
// with tracked old/new line numbers.
func ParseUnifiedDiff(raw string) (lines []DiffLine, additions int, deletions int) {
	if strings.TrimSpace(raw) == "" {
		return nil, 0, 0
	}
	oldN, newN := 0, 0
	for _, line := range strings.Split(strings.TrimRight(raw, "\n"), "\n") {
		switch {
		case strings.HasPrefix(line, "diff --git"), strings.HasPrefix(line, "index "),
			strings.HasPrefix(line, "--- "), strings.HasPrefix(line, "+++ "):
			lines = append(lines, DiffLine{Kind: DiffHunk, Text: line})
		case strings.HasPrefix(line, "@@"):
			oldN, newN = parseHunkHeader(line)
			lines = append(lines, DiffLine{Kind: DiffHunk, Text: line})
		case strings.HasPrefix(line, "+"):
			additions++
			lines = append(lines, DiffLine{NewLine: newN, Kind: DiffAdd, Text: strings.TrimPrefix(line, "+")})
			if newN > 0 {
				newN++
			}
		case strings.HasPrefix(line, "-"):
			deletions++
			lines = append(lines, DiffLine{OldLine: oldN, Kind: DiffDel, Text: strings.TrimPrefix(line, "-")})
			if oldN > 0 {
				oldN++
			}
		default:
			txt := line
			if strings.HasPrefix(txt, " ") {
				txt = txt[1:]
			}
			lines = append(lines, DiffLine{OldLine: oldN, NewLine: newN, Kind: DiffContext, Text: txt})
			if oldN > 0 {
				oldN++
			}
			if newN > 0 {
				newN++
			}
		}
	}
	return lines, additions, deletions
}

func parseHunkHeader(line string) (oldStart, newStart int) {
	// Format: @@ -oldStart,count +newStart,count @@
	parts := strings.Fields(line)
	for _, tok := range parts {
		if strings.HasPrefix(tok, "-") && len(tok) > 1 {
			num := strings.SplitN(tok[1:], ",", 2)[0]
			if v, err := strconv.Atoi(num); err == nil {
				oldStart = v
			}
		} else if strings.HasPrefix(tok, "+") && len(tok) > 1 {
			num := strings.SplitN(tok[1:], ",", 2)[0]
			if v, err := strconv.Atoi(num); err == nil {
				newStart = v
			}
		}
	}
	return oldStart, newStart
}

// DiffOptions configures DiffView.
type DiffOptions struct {
	Key       string
	Filename  string
	Unified   string
	Lines     []DiffLine // Optional pre-parsed lines (takes precedence over Unified)
	MaxLines  int
	MaxHeight float32
	ShowCopy  bool
	Sound     *audio.Service
	OnCopy    func(raw string)
}

// DiffView renders a unified diff with dual old/new line-number gutters,
// colored accent bar + tint, AND explicit '+'/'-'/' ' signs (accessible without
// relying on color alone).
func DiffView(c *ui.Context, opts DiffOptions) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	maxLines := opts.MaxLines
	if maxLines <= 0 {
		maxLines = DefaultMaxLines
	}

	lines := opts.Lines
	adds, dels := 0, 0
	if len(lines) == 0 && opts.Unified != "" {
		lines, adds, dels = ParseUnifiedDiff(opts.Unified)
	} else {
		for _, l := range lines {
			if l.Kind == DiffAdd {
				adds++
			} else if l.Kind == DiffDel {
				dels++
			}
		}
	}

	root := ui.Column(ctx).FillWidth().Radius(theme.RadiusCard).
		Background(p.CodeBg).Border(theme.BorderHairline, p.CodeBorder).Clip()
	copyFB := ui.Local(root, "diff-copy-fb", func() motion.CopyFeedback { return motion.CopyFeedback{} })

	root.Children(func() {
		if opts.Filename != "" || adds > 0 || dels > 0 || opts.ShowCopy {
			ui.Row(c.Key("diff-hdr")).FillWidth().Height(theme.ControlHeightMenuItem+theme.Space1).
				PaddingX(theme.Space3).Gap(theme.Space2).AlignItems(ui.Center).
				Background(p.Canvas).BorderWidth(0, 0, theme.BorderHairline, 0).BorderColor(p.CodeBorder).Children(func() {
				if opts.Filename != "" {
					ui.Text(c, opts.Filename).FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).
						TextColor(p.Text).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
				} else {
					ui.Spacer(c)
				}
				if adds > 0 {
					ui.Text(c, fmt.Sprintf("+%d", adds)).FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).
						TextColor(p.DiffAddText).SingleLine().Shrink(0)
				}
				if dels > 0 {
					ui.Text(c, fmt.Sprintf("−%d", dels)).FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).
						TextColor(p.DiffDelText).SingleLine().Shrink(0)
				}
				if opts.ShowCopy && opts.Unified != "" {
					copied := copyFB.ActiveIn(c)
					lbl := "复制"
					ic := icons.Copy
					if copied {
						lbl = "已复制"
						ic = icons.Check
					}
					btn := ui.ButtonBase(c.Key("diff-copy")).Height(theme.ControlHeightSegmented).PaddingX(theme.Space2).
						Gap(theme.Space1).Radius(theme.RadiusChip).AlignItems(ui.Center).
						Label("复制差异").Border(theme.BorderHairline, p.Hairline)
					dbg := p.Card
					if btn.Pressed() {
						dbg = p.Press.Over(p.Card)
					} else if btn.Hovered() {
						dbg = p.Hover.Over(p.Card)
					}
					btn.Background(motion.ColorFade(c, btn, "diff-copy-bg", dbg))
					btn.Children(func() {
						fg := p.Muted
						if copied {
							fg = p.Success
						}
						ui.Icon(c, ic).Size(theme.IconXS, theme.IconXS).TextColor(fg)
						ui.Text(c, lbl).FontSize(theme.FontCaption).TextColor(fg).SingleLine()
					})
					if btn.Clicked() {
						audio.Emit(opts.Sound, audio.EventPress)
						if opts.OnCopy != nil {
							opts.OnCopy(opts.Unified)
						} else {
							c.Services().WriteClipboard(opts.Unified)
						}
						copyFB.Mark(c)
					}
				}
			})
		}

		if len(lines) == 0 {
			ui.Box(c).FillWidth().Padding(theme.Space4).Children(func() {
				ui.Text(c, "（无差异内容）").FontSize(theme.FontCaption).TextColor(p.Muted)
			})
			return
		}

		truncated := 0
		if len(lines) > maxLines {
			truncated = len(lines) - maxLines
			lines = lines[:maxLines]
		}

		sc := ui.ScrollBoth(c.Key("diff-scroll")).Scrollbars(false).FillWidth()
		if opts.MaxHeight > 0 {
			sc.MaxHeight(opts.MaxHeight)
		}
		sc.Children(func() {
			ui.Column(c).MinWidthPercent(100).Padding(theme.Space1, 0).Children(func() {
				for i, ln := range lines {
					rowBg := ui.Transparent
					barCol := ui.Transparent
					sign := " "
					fg := p.Text
					switch ln.Kind {
					case DiffAdd:
						rowBg = p.DiffAddBg
						barCol = p.DiffAddBar
						sign = "+"
						fg = p.DiffAddText
					case DiffDel:
						rowBg = p.DiffDelBg
						barCol = p.DiffDelBar
						sign = "-"
						fg = p.DiffDelText
					case DiffHunk:
						rowBg = p.Canvas
						fg = p.Muted
					}
					ui.Row(c.Key(fmt.Sprintf("dl-%d", i))).MinWidthPercent(100).MinHeight(theme.IdentityBadgeHeight).
						Background(rowBg).AlignItems(ui.Stretch).Children(func() {
						// Left semantic bar (3px) paired with explicit +/- glyph.
						ui.Box(c).Width(3).Shrink(0).Background(barCol)
						ui.Row(c).Grow(1).MinWidth(0).Padding(1, theme.Space2).Gap(theme.Space2).AlignItems(ui.Start).Children(func() {
							if ln.Kind == DiffHunk {
								ui.Text(c, ln.Text).FontSize(theme.FontCaption).Font("monospace").TextColor(fg).SingleLine()
								return
							}
							oldStr, newStr := "", ""
							if ln.OldLine > 0 {
								oldStr = strconv.Itoa(ln.OldLine)
							}
							if ln.NewLine > 0 {
								newStr = strconv.Itoa(ln.NewLine)
							}
							ui.Box(c).Width(26).Shrink(0).AlignItems(ui.End).Children(func() {
								ui.Text(c, oldStr).FontSize(theme.FontCaption).Font("monospace").TextColor(p.Muted).SingleLine()
							})
							ui.Box(c).Width(26).Shrink(0).AlignItems(ui.End).Children(func() {
								ui.Text(c, newStr).FontSize(theme.FontCaption).Font("monospace").TextColor(p.Muted).SingleLine()
							})
							ui.Text(c, sign+ln.Text).FontSize(theme.FontCaption).Font("monospace").TextColor(fg).Selectable().SingleLine()
						})
					})
				}
				if truncated > 0 {
					ui.Box(c).FillWidth().Padding(theme.Space2, theme.Space3).Children(func() {
						ui.Text(c, fmt.Sprintf("… 已省略其余 %d 行差异", truncated)).
							FontSize(theme.FontCaption).TextColor(p.Muted)
					})
				}
			})
		})
	})
	return root
}
