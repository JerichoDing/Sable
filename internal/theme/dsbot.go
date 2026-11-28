package theme

import "github.com/egoist/mygo/ui"

// beautifulPalette builds Sable's Beautiful UI neutral hierarchy paired
// with brand primary (#e4464e) and secondary (#c74579) sources.
// Dark mode is tuned independently (never naive inversion). Every readable
// ink/feedback color satisfies WCAG AA (≥4.5:1) across normal, hovered and
// pressed surfaces; non-text controls and focus indicators satisfy ≥3:1.
var lightBase, darkBase = buildBeautifulPalette(false), buildBeautifulPalette(true)

func beautifulPalette(dark bool) Palette {
	if dark {
		return darkBase
	}
	return lightBase
}

func buildBeautifulPalette(dark bool) Palette {
	primarySrc := ui.Hex(BrandPrimaryHex)
	secondarySrc := ui.Hex(BrandSecondaryHex)
	p := Palette{
		AccentSpectrum:       [8]ui.Color{primarySrc, secondarySrc, ui.Hex("#ff9f38"), ui.Hex("#1f9d55"), ui.Hex("#0ea5a4"), ui.Hex("#3b82f6"), ui.Hex("#8b5cf6"), primarySrc},
		Dark:                 dark,
		Bg:                   ui.Hex("#fafafa"),
		Sidebar:              ui.Hex("#f5f6f8"),
		Canvas:               ui.Hex("#f2f3f5"),
		Inset:                ui.Hex("#f7f8fa"),
		Field:                ui.Hex("#f2f3f5"),
		Text:                 ui.Hex("#181a1f"),
		Muted:                ui.Hex("#525660"),
		Faint:                ui.RGBA(60, 64, 74, 0.36),
		ComposerBorderActive: ui.RGBA(24, 26, 31, 0.28),
		Hairline:             ui.RGBA(17, 24, 39, 0.09),
		LineSoft:             ui.RGBA(17, 24, 39, 0.055),
		LineStrong:           ui.RGBA(17, 24, 39, 0.16),
		Hover:                ui.RGBA(0, 0, 0, 0.04),
		Press:                ui.RGBA(0, 0, 0, 0.08),
		HoverStrong:          ui.RGBA(0, 0, 0, 0.11),
		PrimarySource:        primarySrc,
		SecondarySource:      secondarySrc,
		Accent:               ui.Hex("#cf313a"),
		AccentInk:            ui.Hex("#b5222b"),
		AccentTint:           primarySrc.Alpha(0.11),
		AccentBorder:         ui.Hex("#cf313a").Alpha(0.32),
		OnAccent:             ui.Hex("#ffffff"),
		OnAccentIcon:         ui.Hex("#ffffff"),
		Secondary:            ui.Hex("#b83569"),
		SecondaryHover:       ui.Hex("#a42c5c"),
		SecondaryInk:         ui.Hex("#9f2658"),
		SecondaryTint:        secondarySrc.Alpha(0.11),
		SecondaryBorder:      secondarySrc.Alpha(0.32),
		OnSecondary:          ui.Hex("#ffffff"),
		FocusRing:            ui.Hex("#cf313a"),
		PopoverFill:          ui.Hex("#ffffff"),
		PopoverEdge:          ui.RGBA(17, 24, 39, 0.12),
		PopoverShadow:        ui.RGBA(0, 0, 0, 0.16),
		TooltipBg:            ui.Hex("#22242a"),
		TooltipText:          ui.Hex("#f7f8fa"),
		TooltipMuted:         ui.Hex("#b2b6c2"),
		TooltipBorder:        ui.Hex("#383b44"),
		ShimmerBase:          ui.RGBA(17, 24, 39, 0.06),
		ShimmerSheen:         ui.RGBA(17, 24, 39, 0.025),
		SettingsScrim:        ui.RGBA(0, 0, 0, 0.32),
		SettingsShadow:       ui.RGBA(0, 0, 0, 0.20),
		CardShade:            ui.RGBA(0, 0, 0, 0.16),
		Card:                 ui.Hex("#ffffff"),
		UserBubble:           ui.Hex("#181a1f"),
		OnUserBubble:         ui.Hex("#ffffff"),
		AssistantBubble:      ui.Hex("#f4f5f7"),
		Danger:               ui.Hex("#9f2618"),
		DangerTint:           ui.Hex("#dc3528").Alpha(0.11),
		DangerBorder:         ui.Hex("#dc3528").Alpha(0.32),
		Warning:              ui.Hex("#7c4a03"),
		WarningTint:          ui.Hex("#e08b1b").Alpha(0.13),
		WarningBorder:        ui.Hex("#e08b1b").Alpha(0.32),
		Success:              ui.Hex("#186a3b"),
		SuccessTint:          ui.Hex("#1f9d55").Alpha(0.11),
		SuccessBorder:        ui.Hex("#1f9d55").Alpha(0.32),
		CodeBg:               ui.Hex("#f7f8fa"),
		CodeBorder:           ui.RGBA(17, 24, 39, 0.09),
		CodeKeyword:          ui.Hex("#9f2658"),
		CodeString:           ui.Hex("#186a3b"),
		CodeNumber:           ui.Hex("#7c4a03"),
		CodeFunc:             ui.Hex("#2354a8"),
		CodeComment:          ui.Hex("#525660"),
		DiffAddBg:            ui.Hex("#1f9d55").Alpha(0.10),
		DiffAddBar:           ui.Hex("#1f9d55"),
		DiffAddText:          ui.Hex("#145a32"),
		DiffDelBg:            ui.Hex("#dc3528").Alpha(0.10),
		DiffDelBar:           ui.Hex("#c92a2a"),
		DiffDelText:          ui.Hex("#991b1b"),
		ChartLine:            ui.Hex("#cf313a"),
		ChartSecondary:       ui.Hex("#b83569"),
		ChartFill:            primarySrc.Alpha(0.12),
		ChartGrid:            ui.RGBA(17, 24, 39, 0.06),
		SegmentTrack:         ui.RGBA(17, 24, 39, 0.06),
		SegmentThumb:         ui.Hex("#ffffff"),
		SegmentDivider:       ui.RGBA(17, 24, 39, 0.12),
		MenuRim:              ui.RGBA(17, 24, 39, 0.12),
		MenuShadowNear:       ui.RGBA(0, 0, 0, 0.06),
		MenuShadowFar:        ui.RGBA(0, 0, 0, 0.18),
		MenuSheen:            ui.RGBA(255, 255, 255, 0.85),
		ShadowNear:           ui.RGBA(0, 0, 0, 0.16),
		ShadowFar:            ui.RGBA(0, 0, 0, 0.05),
		WhaleBody:            ui.Hex("#cf313a"),
		WhaleBelly:           ui.Hex("#ffffff"),
		WhaleShade:           ui.Hex("#000000"),
		VortexRipple:         ui.Hex("#ffadaa"),
		VortexSheen:          ui.Hex("#ffffff"),
		VortexSheenWarm:      ui.Hex("#ffd5d3"),
		VortexRim:            ui.RGBA(255, 255, 255, 0.22),
	}
	if dark {
		p.Bg = ui.Hex("#16171a")
		p.Sidebar = ui.Hex("#1b1c20")
		p.Canvas = ui.Hex("#1d1e22")
		p.Inset = ui.Hex("#1f2025")
		p.Field = ui.Hex("#2b2d34")
		p.Text = ui.Hex("#f3f4f7")
		p.Muted = ui.Hex("#b3b6c2")
		p.Faint = ui.RGBA(235, 238, 248, 0.32)
		p.ComposerBorderActive = ui.RGBA(243, 244, 247, 0.28)
		p.Hairline = ui.RGBA(255, 255, 255, 0.10)
		p.LineSoft = ui.RGBA(255, 255, 255, 0.06)
		p.LineStrong = ui.RGBA(255, 255, 255, 0.18)
		p.Hover = ui.RGBA(255, 255, 255, 0.035)
		p.Press = ui.RGBA(255, 255, 255, 0.10)
		p.HoverStrong = ui.RGBA(255, 255, 255, 0.14)
		p.Accent = ui.Hex("#cf313a")
		p.AccentInk = ui.Hex("#ff848b")
		p.AccentTint = primarySrc.Alpha(0.16)
		p.AccentBorder = ui.Hex("#cf313a").Alpha(0.35)
		p.Secondary = secondarySrc
		p.SecondaryHover = secondarySrc.Mix(ui.Hex("#000000"), 0.12)
		p.SecondaryInk = ui.Hex("#f082ad")
		p.SecondaryTint = secondarySrc.Alpha(0.16)
		p.SecondaryBorder = secondarySrc.Alpha(0.35)
		p.OnSecondary = ui.Hex("#ffffff")
		p.FocusRing = ui.Hex("#ff848b")
		p.PopoverFill = ui.Hex("#25262c")
		p.PopoverEdge = ui.RGBA(255, 255, 255, 0.14)
		p.PopoverShadow = ui.RGBA(0, 0, 0, 0.38)
		p.TooltipBg = ui.Hex("#121316")
		p.TooltipText = ui.Hex("#f3f4f7")
		p.TooltipMuted = ui.Hex("#b3b6c2")
		p.TooltipBorder = ui.Hex("#2f3138")
		p.ShimmerBase = ui.RGBA(255, 255, 255, 0.07)
		p.ShimmerSheen = ui.RGBA(255, 255, 255, 0.13)
		p.CardShade = ui.RGBA(0, 0, 0, 0.45)
		p.SettingsScrim = ui.RGBA(0, 0, 0, 0.52)
		p.MenuRim = ui.RGBA(255, 255, 255, 0.14)
		p.MenuShadowNear = ui.RGBA(0, 0, 0, 0.28)
		p.MenuShadowFar = ui.RGBA(0, 0, 0, 0.44)
		p.MenuSheen = ui.RGBA(255, 255, 255, 0.12)
		p.Card = ui.Hex("#23242a")
		p.UserBubble = ui.Hex("#f3f4f7")
		p.OnUserBubble = ui.Hex("#16171a")
		p.AssistantBubble = ui.Hex("#24252b")
		p.Danger = ui.Hex("#ff8a80")
		p.DangerTint = ui.Hex("#ff6b60").Alpha(0.15)
		p.DangerBorder = ui.Hex("#ff6b60").Alpha(0.35)
		p.Warning = ui.Hex("#f0bd65")
		p.WarningTint = ui.Hex("#f0bd65").Alpha(0.15)
		p.WarningBorder = ui.Hex("#f0bd65").Alpha(0.35)
		p.Success = ui.Hex("#6ee097")
		p.SuccessTint = ui.Hex("#52d182").Alpha(0.15)
		p.SuccessBorder = ui.Hex("#52d182").Alpha(0.35)
		p.CodeBg = ui.Hex("#1b1c20")
		p.CodeBorder = ui.RGBA(255, 255, 255, 0.10)
		p.CodeKeyword = ui.Hex("#f082ad")
		p.CodeString = ui.Hex("#6ee097")
		p.CodeNumber = ui.Hex("#f0bd65")
		p.CodeFunc = ui.Hex("#82b4ff")
		p.CodeComment = ui.Hex("#a3a8b8")
		p.DiffAddBg = ui.Hex("#52d182").Alpha(0.14)
		p.DiffAddBar = ui.Hex("#52d182")
		p.DiffAddText = ui.Hex("#8ef0b0")
		p.DiffDelBg = ui.Hex("#ff6b60").Alpha(0.14)
		p.DiffDelBar = ui.Hex("#ff6b60")
		p.DiffDelText = ui.Hex("#ffa59e")
		p.ChartLine = ui.Hex("#ff848b")
		p.ChartSecondary = ui.Hex("#f082ad")
		p.ChartFill = primarySrc.Alpha(0.16)
		p.ChartGrid = ui.RGBA(255, 255, 255, 0.06)
		p.SegmentTrack = ui.RGBA(255, 255, 255, 0.08)
		p.SegmentThumb = ui.RGBA(255, 255, 255, 0.22)
		p.SegmentDivider = ui.RGBA(255, 255, 255, 0.14)
	}
	p.Surface = p.AssistantBubble
	applyAccent(&p, p.Accent)
	populateCharacterColors(&p)
	return p
}

// Compatibility aliases kept for internal tests during transition.
func musicPalette(dark bool) Palette { return beautifulPalette(dark) }
func dsBotPalette(dark bool) Palette { return beautifulPalette(dark) }
