package theme

import "github.com/egoist/mygo/ui"

// Built-in surface palettes from the installed DS-Bot client themes.js. The
// default keeps this application's own identity. No CSS or DSH dependency.
type ColorTheme struct {
	ID, Name    string
	light, dark [8]string
}

var ColorThemes = []ColorTheme{
	{ID: "deepseek", Name: "默认"},
	{"mono", "Mono", [8]string{"#ffffff", "#f9f9f9", "#f0f0f0", "#ffffff", "#0d0d0d", "#0d0d0d", "#ffffff", "#0d0d0d"}, [8]string{"#0f0f0f", "#171717", "#242424", "#1c1c1c", "#f4f4f4", "#f4f4f4", "#0f0f0f", "#f4f4f4"}},
	{"paper", "Paper", [8]string{"#faf9f5", "#f3f0e8", "#ebe7dc", "#ffffff", "#1f1e1b", "#2b2a26", "#faf9f5", "#d97757"}, [8]string{"#1f1e1b", "#262521", "#34322d", "#2a2925", "#f3f0e8", "#f3f0e8", "#1f1e1b", "#e08a6d"}},
	{"moonlight", "Moonlight", [8]string{"#f7f9fc", "#eef2f8", "#e5ebf5", "#ffffff", "#121826", "#1e3a8a", "#ffffff", "#1e86ff"}, [8]string{"#0b1020", "#10172a", "#1a2340", "#141c33", "#e8edf7", "#3b6fd8", "#ffffff", "#4f9dff"}},
	// Atmosphere palettes distilled from Proma (.theme-forest / .theme-ocean)
	// and EverMe (--paper-warm / --amber-deep), tuned for WCAG AA ≥4.5:1.
	{"forest", "森境", [8]string{"#f4f7f2", "#e9efe5", "#e2eae0", "#fafcf8", "#1e2d23", "#23382b", "#f6faf4", "#2f6b47"}, [8]string{"#141a16", "#1b231e", "#232d27", "#1d2620", "#e6efe8", "#dceae0", "#141a16", "#58b07b"}},
	{"ocean", "深海", [8]string{"#f4f8fc", "#e7f0f8", "#dfebf5", "#fafdff", "#162433", "#1b3147", "#f7fbff", "#23689b"}, [8]string{"#121820", "#18212b", "#202c39", "#1b2530", "#e6eff7", "#dbe8f5", "#121820", "#5899d6"}},
	{"warmpaper", "暖纸", [8]string{"#faf8f0", "#f2f0e6", "#eae6d9", "#fffefc", "#1c1914", "#2a2620", "#fffefc", "#9c6615"}, [8]string{"#191713", "#211e19", "#2b2721", "#24201b", "#f3efe6", "#ebe4d5", "#191713", "#e5b24c"}},
}

func NormalizeColorTheme(id string) string {
	for _, choice := range ColorThemes {
		if choice.ID == id {
			return id
		}
	}
	return "deepseek"
}
func inheritedColorTheme(t *ui.Theme) string {
	for _, choice := range ColorThemes[1:] {
		colors := choice.light
		if t.Dark {
			colors = choice.dark
		}
		if t.Background == ui.Hex(colors[0]) && t.Text == ui.Hex(colors[4]) {
			return choice.ID
		}
	}
	return "deepseek"
}
func applyColorTheme(p *Palette, id string) {
	for _, choice := range ColorThemes[1:] {
		if choice.ID == id {
			colors := choice.light
			if p.Dark {
				colors = choice.dark
			}
			p.Bg, p.Sidebar, p.AssistantBubble, p.Card = ui.Hex(colors[0]), ui.Hex(colors[1]), ui.Hex(colors[2]), ui.Hex(colors[3])
			p.Surface = p.AssistantBubble
			p.Canvas, p.Inset, p.Field = p.Sidebar, p.Sidebar, p.AssistantBubble
			p.CodeBg = p.Inset
			p.PopoverFill = p.Card
			p.Text, p.UserBubble, p.OnUserBubble = ui.Hex(colors[4]), ui.Hex(colors[5]), ui.Hex(colors[6])
			p.Muted = readableAccentInk(p.Text.Alpha(.68).Over(p.Bg), p)
			p.Faint = p.Text.Alpha(.36)
			p.Hairline = p.Text.Alpha(.08)
			p.LineSoft = p.Text.Alpha(.055)
			p.LineStrong = p.Text.Alpha(.16)
			p.PopoverEdge = p.Text.Alpha(.12)
			p.MenuRim = p.Text.Alpha(.12)
			p.ChartGrid = p.LineSoft
			p.CodeBorder = p.Hairline
			p.ComposerBorderActive = p.Text.Alpha(.3)
			applyAccent(p, ui.Hex(colors[7]))
			return
		}
	}
}
