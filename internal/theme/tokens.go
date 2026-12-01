// Package theme holds Sable's design tokens. Beautiful UI is the visual
// and component reference (primary #e4464e, secondary #c74579);
// docs/design-tokens.md defines the semantic contract.
// Colors come only from PaletteFor; metrics and motion use the tokens below.
package theme

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// Brand source hex constants preserved unchanged across themes and states.
const (
	BrandPrimaryHex   = "#e4464e"
	BrandSecondaryHex = "#c74579"
)

// Palette separates surfaces, readable text, interaction layers, dual brand
// accents, code/diff, charts and feedback.
// Faint is decorative/disabled only; it must not replace readable Muted text.
type Palette struct {
	AccentSpectrum       [8]ui.Color
	CharacterInks        [len(CharacterColors)]ui.Color
	CharacterGradient    [3]ui.Color
	Dark                 bool
	Bg                   ui.Color // Main page surface (--page)
	Sidebar              ui.Color // Sidebar column surface
	Canvas               ui.Color // Secondary canvas / stage surface (--canvas)
	Inset                ui.Color // Recessed inset panel (--inset)
	Field                ui.Color // Input / active tab fill (--field)
	Text                 ui.Color // Primary ink (--ink)
	Muted                ui.Color // Readable secondary ink (--ink-2, AA ≥4.5:1)
	Faint                ui.Color // Decorative/disabled only (--ink-3, never body)
	ComposerBorderActive ui.Color
	Hairline             ui.Color // Standard 1px border (--line)
	LineSoft             ui.Color // Subtle divider (--line-soft)
	LineStrong           ui.Color // Stronger interactive border (--line-strong)
	Hover                ui.Color // Subtle hover overlay (--hover)
	Press                ui.Color // Pressed / selected overlay (--hover-2)
	HoverStrong          ui.Color // Emphasized interactive overlay
	PrimarySource        ui.Color // Preserved brand primary source (#e4464e)
	SecondarySource      ui.Color // Preserved brand secondary source (#c74579)
	Accent               ui.Color // Accessible primary interactive fill
	AccentHover          ui.Color // Hover fill paired with OnAccent; not a foreground mix.
	AccentInk            ui.Color // Accessible primary foreground ink on neutral surfaces (≥4.5:1)
	AccentTint           ui.Color // Subtle primary tinted surface
	AccentBorder         ui.Color // Semantic border for accent-tinted badges/banners/buttons
	OnAccent             ui.Color // Readable ink on Accent, not necessarily white.
	OnAccentIcon         ui.Color // Crisp white glyphs on solid action buttons when ≥3:1.
	Secondary            ui.Color // Accessible secondary brand fill (never aliased to Danger)
	SecondaryHover       ui.Color // Hover fill paired with OnSecondary
	SecondaryInk         ui.Color // Accessible secondary foreground ink on neutral surfaces (≥4.5:1)
	SecondaryTint        ui.Color // Subtle secondary tinted surface
	SecondaryBorder      ui.Color // Semantic border for secondary-tinted badges/banners
	OnSecondary          ui.Color // Readable ink on Secondary (≥4.5:1)
	FocusRing            ui.Color // Accessible focus outline color (≥3:1)
	PopoverFill          ui.Color // Popover & dropdown surface
	PopoverEdge          ui.Color // Popover hairline border
	PopoverShadow        ui.Color // Popover drop shadow
	TooltipBg            ui.Color // Floating tooltip surface
	TooltipText          ui.Color // Floating tooltip primary ink
	TooltipMuted         ui.Color // Floating tooltip secondary ink
	TooltipBorder        ui.Color // Floating tooltip border
	ShimmerBase          ui.Color // Skeleton base fill
	ShimmerSheen         ui.Color // Skeleton sweeping highlight
	SettingsScrim        ui.Color
	SettingsShadow       ui.Color
	CardShade            ui.Color
	Surface              ui.Color // Compatibility alias for AssistantBubble (neutral surfaces).
	Card                 ui.Color // Opaque card surface; CardShade remains an overlay, not this color.
	UserBubble           ui.Color
	OnUserBubble         ui.Color
	AssistantBubble      ui.Color
	Danger               ui.Color // Errors/destructive feedback, never inferred from Accent or Secondary.
	DangerTint           ui.Color
	DangerBorder         ui.Color
	Warning              ui.Color // Waiting/attention feedback, paired with an icon and text.
	WarningTint          ui.Color
	WarningBorder        ui.Color
	Success              ui.Color
	SuccessTint          ui.Color
	SuccessBorder        ui.Color
	CodeBg               ui.Color // Code & diff container surface
	CodeBorder           ui.Color // Code & diff container border
	CodeKeyword          ui.Color // Syntax keyword ink
	CodeString           ui.Color // Syntax string ink
	CodeNumber           ui.Color // Syntax number ink
	CodeFunc             ui.Color // Syntax function call ink
	CodeComment          ui.Color // Syntax comment ink
	DiffAddBg            ui.Color // Unified diff added row tint
	DiffAddBar           ui.Color // Unified diff added accent bar
	DiffAddText          ui.Color // Unified diff added text ink (paired with '+')
	DiffDelBg            ui.Color // Unified diff removed row tint
	DiffDelBar           ui.Color // Unified diff removed accent bar
	DiffDelText          ui.Color // Unified diff removed text ink (paired with '-')
	ChartLine            ui.Color // Primary chart stroke
	ChartSecondary       ui.Color // Secondary chart stroke
	ChartFill            ui.Color // Chart area fill
	ChartGrid            ui.Color // Chart grid lines
	SegmentTrack         ui.Color
	SegmentThumb         ui.Color
	SegmentDivider       ui.Color
	MenuRim              ui.Color
	MenuShadowNear       ui.Color
	MenuShadowFar        ui.Color
	MenuSheen            ui.Color
	ShadowNear           ui.Color
	ShadowFar            ui.Color
	WhaleBody            ui.Color
	WhaleBelly           ui.Color
	WhaleShade           ui.Color
	VortexRipple         ui.Color
	VortexSheen          ui.Color
	VortexSheenWarm      ui.Color
	VortexRim            ui.Color
}

// PaletteFor adapts untouched MyGo defaults to Beautiful UI colors. An explicit
// preference (including empty = theme default) is used by the app root;
// descendants inherit the resolved accent from its customized native theme.
func PaletteFor(t *ui.Theme, accent ...string) Palette {
	p := beautifulPalette(t.Dark)
	selected := inheritedColorTheme(t)
	if len(accent) > 1 {
		selected = NormalizeColorTheme(accent[1])
	}
	applyColorTheme(&p, selected)
	if len(accent) > 0 {
		if value, ok := NormalizeAccent(accent[0]); ok && value != "" {
			applyAccent(&p, accentColor(value, t.Dark))
		}
	} else if t.Accent.A != 0 && *t != *ui.LightTheme() && *t != *ui.DarkTheme() && (t.Accent != p.Accent || t.AccentText != p.OnAccent) {
		applyAccent(&p, t.Accent)
	}
	// Reference white send glyphs need 3:1 on both resting and hovered fills.
	// Bright custom accents reuse the accessible text ink instead.
	if 1.05/(colorLuminance(p.Accent)+0.05) < 3 || 1.05/(colorLuminance(p.AccentHover)+0.05) < 3 {
		p.OnAccentIcon = p.OnAccent
	}
	return p
}

// 排版字号阶梯：12 / 13 / 14 / 17 / 19 / 22 / 30（11 为预留下限，
// 徽标、极小计数需要时先进本阶梯再用）。审计结论：cloudmusic 里大量
// 半像素字号（12.5/11.5/10.5…）是按需取值而非规范，本项目收敛为整数档。
const (
	FontCaption   float32 = 12 // 说明、时间戳、计数等辅助信息
	FontSecondary float32 = 13 // 次要标签、菜单与胶囊按钮文字
	FontBody      float32 = 14 // 正文、按钮、列表项
	FontTitle     float32 = 17 // 区块标题、空状态标题
	FontSection   float32 = 19 // 页内分区标题（设置页 section）
	FontDisplay   float32 = 22 // 品牌名等超大文字（如聊天标题，每屏一处）
	FontHeading   float32 = 30 // 页面大标题（pageHeading 主题行）
)

// 字重：600 是按钮/标签的统一字重，正文 400。无类型常量，
// ui.FontWeight 接受 int。
const (
	WeightRegular = 400
	WeightMedium  = 500 // DS title capsule.
	WeightLabel   = 600
	WeightBold    = 700
)

// 圆角阶梯（Beautiful UI 对齐）：6 / 8 / 10 / 12 / 14 / 16 / 18 / 22 / 999。
const (
	RadiusSmall      float32 = 6  // 小控件（分段控件轨道、chip）
	RadiusChip       float32 = 6  // 徽标/小胶囊（--radius-chip）
	RadiusInput      float32 = 8  // 输入框与基础控件
	RadiusControl    float32 = 8  // 按钮/列表行/菜单项（--radius-control）
	RadiusCard       float32 = 10 // Beautiful UI 卡片圆角（--radius-card）
	RadiusPopover    float32 = 12 // 浮层与下拉面板
	RadiusWindow     float32 = 14 // 窗口容器/展示舞台（--radius-window）
	RadiusComposer   float32 = 16 // 多行组合卡与中型卡片
	RadiusBubble     float32 = 18 // 消息气泡（用户与助手）
	RadiusPromptPill float32 = 22 // Pill Prompt Bar 胶囊外框
	RadiusPill       float32 = 999
)

// 间距：4 的倍数刻度（DIP）；SpaceHalf 是半档（2），用于标题+副题
// 一类的紧凑行对（出现第二次的一?性值按规则升级为 token）。
const (
	SpaceHalf float32 = 2
	Space1    float32 = 4
	Space2    float32 = 8
	Space3    float32 = 12
	Space4    float32 = 16
	Space5    float32 = 20
	Space6    float32 = 24
)

// 控件高度：与 cloudmusic 的胶囊按钮、图标按钮内边距对齐。
const (
	ControlHeightPill      float32 = 36  // 胶囊按钮（主操作）
	ControlHeightSegmented float32 = 24  // 分段控件轨道
	ControlHeightRow       float32 = 28  // 紧凑列表行
	ControlHeightMenuItem  float32 = 30  // mygo-music menuItem 行高
	ControlHeightSearch    float32 = 32  // mygo-music searchField 高度
	ControlHeightNav       float32 = 34  // mygo-music navItem 行高
	ControlHeightAccount   float32 = 40  // mygo-music accountRow 高度
	PopoverPadding         float32 = 5   // mygo-music AppKit popover 内边距
	PopoverBorderWidth     float32 = 0.5 // mygo-music AppKit popover 0.5-DIP 描边
	IconButtonPad          float32 = 16  // 图标按钮热区在图标四周的外扩
	PillPaddingX           float32 = 18  // 胶囊按钮水平内边距
	PaneListWidth          float32 = 240 // 文件/记忆页列表的最大设计宽度
	IconXS                 float32 = 12  // 行内状态图标
	IconSmall              float32 = 14  // 胶囊内图标
	IconMenu               float32 = 15  // mygo-music 菜单与设置导航图标
	IconBody               float32 = 16  // 工具/设置图标
	IconNav                float32 = 17  // 导航行图标
	AvatarSize             float32 = 30  // Chat assistant 头像容器
	PulseDotSize           float32 = 6   // 流式消息末尾状态点
)

// Identity components: only metrics consumed by ui_bot_identity.go are added.
const (
	BotAvatarSize        float32 = 36
	BotIdentityRowHeight float32 = 64
	IdentityBadgeHeight  float32 = 20
)

// Frame layout budgets. Expanded sidebar: 224 default within a tight 200–288
// drag range so navigation never dominates the chat column. Collapsed rail: one
// 56-DIP icon column (36 control + 2×Space2 + hairline headroom) that mirrors
// the expanded navigation 1:1. Sidebar width is a user preference; automatic
// rail/overlay transitions never overwrite it.
const (
	SidebarWidth                     = 224
	SidebarMinWidth          float32 = 200
	SidebarMaxWidth          float32 = 288
	SidebarRailWidth         float32 = 56
	SidebarPad               float32 = 14
	SidebarNavHeight         float32 = 34
	SidebarNavPadX           float32 = 10
	SidebarSwitcherHeight    float32 = 24
	SidebarSearchFieldHeight float32 = 32
	SidebarSearchFieldRadius float32 = 9
	SidebarSectionRowHeight  float32 = 26
	SidebarAccountHeight     float32 = 40
	SidebarAccountAvatar     float32 = 26
	SidebarBotAvatar         float32 = 22
	SidebarAccountRadius     float32 = 10
	ChatMinWidth             float32 = 420
	WorkspacePanelMinWidth   float32 = 360
	WorkspacePanelWidth      float32 = 520
	WorkspaceSplitPercent    float32 = 50 // equal initial shares for two workspace tabs
	DetailPanelWidth         float32 = 320
	DetailPanelMaxWidth      float32 = 520
	DetailResizeWidth        float32 = 8
	DetailResizeOffset       float32 = -5
	SidebarResizeWidth       float32 = 4
	ChatTitleHeight          float32 = 36
	AssistantMaxWidth        float32 = 720
	UserMessageMaxWidth      float32 = 560
	ChatHeaderHeight         float32 = 52
	ChatHeaderActionWidth    float32 = 2*ControlHeightPill + Space1
	ChatTopicHeaderMinWidth  float32 = 360
	ComposerMenuWidth        float32 = 240 // native mention/file menu, bounded at compact chat widths
	GroupMentionMenuMinWidth float32 = 220
	ComposerThumbnailSize    float32 = 48
	ComposerAttachmentWidth  float32 = 208 // thumbnail, two text lines and remove action
	ComposerAttachmentHeight float32 = ComposerThumbnailSize + 2*Space1 + 2*BorderHairline
	ComposerActionSize       float32 = 28
	ComposerPlusOpenAngle    float32 = 45 // 添加菜单展开时加号旋转角度
	ComposerLineHeight       float32 = 24 // reference editor line box; 2-DIP vertical padding makes 28
	ComposerMinHeight        float32 = 44
	ComposerMaxWidth         float32 = 880
	ComposerDockHeight       float32 = 84 // mygo-music playerBarHeight bottom frost budget
	RadiusComposerCompact    float32 = 22
	SessionRowHeight         float32 = 44
	SessionAvatarSize        float32 = 28
	DetailAvatarSize         float32 = 64
	DetailToolbarHeight      float32 = 52
	DetailToolbarRight       float32 = 16
	DetailModelHeight        float32 = 48
)

// DS single-chat geometry, styles.js at the fixed SHA in the design audit.
// Fractional glass metrics are source values, not rounded spacing steps.
const (
	ChatContentMaxWidth     float32 = AssistantMaxWidth // PRD 中会话正文与输入区共用的紧凑列宽
	ChatHeaderInset         float32 = 10
	ChatTitleAvatarSize     float32 = 24
	ChatGlassBorder         float32 = 0.5
	ChatGlassPadding        float32 = 7.5
	ChatTitlePaddingRight   float32 = 13.5
	ChatBubblePaddingY      float32 = 7
	ChatParagraphGap        float32 = 6
	ChatAssistantLine       float32 = 24
	ChatUserLine            float32 = 22
	ChatTimeHeight          float32 = 28
	ChatFirstTimeInset      float32 = 17
	ChatTimeInset           float32 = 14
	ChatComposerBottom      float32 = 13
	ChatActionSize          float32 = 24
	ChatActionIcon          float32 = 15
	ChatTimestampLineHeight float32 = 16 // DS assistant timestamp below a message
	ChatTimeGap                     = 5 * time.Minute
)

// 动效时长阶梯：fast 120 / base 240 / slow 600。色彩层走固定时长
// 微动效，位移/缩放走 spring；ui.Snappy 用于一般姿态动画，IconSwap
// 用于播放/暂停一类的图符切换。审计结论：420–800ms 的零散时长是一次
// 性取值，不进阶梯。
const (
	MotionFast = 100 * time.Millisecond // Beautiful UI 微交互（hover/chevron）
	// ColorFade 是 fast 档在颜色层上的语义名：悬停、按下等颜色层过渡。
	ColorFade         = 120 * time.Millisecond
	MotionMedium      = 150 * time.Millisecond // Beautiful UI 按钮/胶囊/模式切换
	ScrollEdgeFade    = 180 * time.Millisecond // 顶底滚动边缘淡入
	MotionSmooth      = 200 * time.Millisecond // Beautiful UI 发送按钮与展开平滑过渡
	MotionBase        = 240 * time.Millisecond // base 档：分段滑块等小位移
	MotionSlow        = 600 * time.Millisecond // slow 档：大位移/入场
	MotionPixelDrive  = 650 * time.Millisecond // Loading State Drive 像素波前周期
	MotionPixelOrbit  = 950 * time.Millisecond // Loading State Orbit 环绕周期
	ShimmerSweep      = 1100 * time.Millisecond
	ShimmerPeriod     = 1600 * time.Millisecond
	ShimmerBand       = 260
	DetailStaggerStep = 30 * time.Millisecond
	CopyFeedbackHold  = 1600 * time.Millisecond
)

// SpringIconSwap 是图符切换（如播放/暂停、发送/停止）的弹性参数（mygo-music playPause）。
var SpringIconSwap = ui.SpringOptions{Duration: 340 * time.Millisecond, Bounce: 0.3}

// SpringSegmented 是 AppKit 分段控件胶囊滑移弹性参数（mygo-music segmented）。
var SpringSegmented = ui.SpringOptions{Duration: 280 * time.Millisecond, Bounce: 0.08}

// 按压缩放：图标按钮按下收到 0.88，胶囊按钮 0.96（mygo-music roundButton / pillButton）。
const (
	PressScaleIcon float32 = 0.88
	PressScalePill float32 = 0.96
)

// 悬停圆底：无边界图标按钮悬停时垫的软圆（明暗通用），来自 mygo-music roundButton。
func HoverRing() ui.Color { return ui.RGBA(128, 128, 128, 0.14) }

// 窗口规格：主窗口尺寸与最小尺寸，与 mygo-music 主窗口一致。
const (
	WindowWidth    = 1180
	WindowHeight   = 780
	WindowMinWidth = 880
	// TeamCardMinWidth keeps Bot identities and actions readable in the responsive grid.
	TeamCardMinWidth float32 = 260
	WindowMinHigh            = 580
)

// WindowBackground 是 WindowOptions 使用的背景表达式（与 Beautiful UI Palette.Bg 严格一致）。
const WindowBackground = "light-dark(#fafafa, #16171a)"

// Settings metrics aligned with mygo-music ui_settings.go (200-DIP sidebar,
// 30-DIP search field, 12/16-DIP bordered card rows with 48-DIP min height).
const (
	BorderHairline          float32 = 1
	SettingsWidth           float32 = 960
	SettingsHeight          float32 = 660
	SettingsNavWidth        float32 = 200
	SettingsNavNarrowWidth  float32 = 148 // Compact nav rail below NarrowViewportWidth (keeps ~335 DIP content at 540px)
	NarrowViewportWidth     float32 = 680 // Breakpoint for compact dialog chrome and workbench horizontal padding
	ConnectorTwoColMinWidth float32 = 780 // Minimum viewport width for 2-column connector catalog grid
	SettingsInsetX          float32 = 24
	SettingsInsetY          float32 = 20
	ModalTopInset           float32 = 52
	SettingsNavHeight       float32 = 28
	SettingsSearchHeight    float32 = 28
	SettingsRowMinHeight    float32 = 36
	SettingsRowPadX         float32 = 16
	SettingsRowPadY         float32 = 10
)

// DS themes.js MESSAGE_WIDTH: range 50–100%, step 5; bubble 80%, flat 100%.
const (
	MessageWidthMin             = 50
	MessageWidthMax             = 100
	MessageWidthStep            = 5
	BubbleWidthDefault          = 80
	FlatWidthDefault            = 100
	SettingsSliderWidth float32 = 144
)

// Destructive provider action uses the shared compact dialog budget.
const ProviderConfirmWidth float32 = 520

// Form modal dimensions keep long editors compact while leaving room to scroll.
const (
	FormModalWidth    float32 = 560
	FormModalHeight   float32 = 560
	QuickCaptureWidth float32 = 320
)

// Bot memory dialog keeps the editor usable inside the minimum native window.
const (
	BotMemoryDialogWidth float32 = 560
	BotMemoryListHeight  float32 = 220
)

// Sidebar geometry from DS-Bot styles.js (fixed reference SHA in the audit).
const (
	SidebarEdgeY            float32 = 6
	SidebarListGap          float32 = 3
	SidebarSwitcherInset    float32 = 7
	SidebarSwitcherChevron  float32 = 11
	SidebarSectionHeight    float32 = 26
	SidebarBotsMaxPercent   float32 = 40 // Orca reserves the remaining navigation height for project conversations.
	SidebarSwitcherFont     float32 = 12.5
	SidebarSectionFont      float32 = 11.5
	SidebarRoleFont         float32 = 10.5
	CompactGlyph            float32 = 13
	MenuItemGap             float32 = 9
	MenuItemRadius          float32 = 7
	StackDividerGap         float32 = 1
	SidebarTileWidth        float32 = 95
	SidebarTileBottom       float32 = 15
	SidebarTileAvatar       float32 = 64
	SidebarRailRow          float32 = ControlHeightPill // 轨上所有图标/头像按钮统一 36 方格
	SidebarRailSessionWidth float32 = SidebarRailRow
	SidebarRailAvatar       float32 = SessionAvatarSize // 与展开列表头像同档
	SidebarBrandFont        float32 = 15
	SidebarChipFont         float32 = 11
	SidebarSearchWidth      float32 = 520
	SidebarSearchHeight     float32 = 380
	SidebarSearchEmptyIcon  float32 = 32 // DS 搜索空态图标
)

// Provider select limits its scrollable brand list inside settings dialogs.
const ProviderMenuMaxHeight float32 = 320

// DS styles.js .bt-menu / .bt-plus-menu: compact desktop action menu.
// The wider @ suggestion menu keeps ComposerMenuWidth for file paths.
const (
	ComposerAddMenuWidth float32 = 180
	MenuPadding          float32 = 6
	MenuRowHeight        float32 = 30
	MenuLineHeight       float32 = 18
	MenuBorderWidth      float32 = 0.5
	MenuEnterScale       float32 = 0.96
	MenuExitScale        float32 = 0.97
)

// MenuElevationMetrics is the two-layer glass shadow from the fixed DS reference.
type MenuElevationMetrics struct{ FarY, FarBlur, FarSpread, NearY, NearBlur, NearSpread float32 }

func ComposerMenuElevation(dark bool) MenuElevationMetrics {
	if dark {
		return MenuElevationMetrics{12, 32, -6, 2, 8, -1}
	}
	return MenuElevationMetrics{8, 28, -6, 2, 6, -1}
}

// Compact settings controls, shared by model forms, lists and confirmations.
const (
	SettingsControlHeight float32 = 32
	SettingsActionHeight  float32 = 28
	SettingsLogoSize      float32 = 20
)

// DS-Bot live settings: white grouped lists and compact 10/12 row insets.
const (
	SettingsRule             float32 = 0.5
	SettingsRowPaddingY      float32 = 10
	SettingsDialogRadius     float32 = 16
	SettingsHeaderHeight     float32 = 44
	SettingsNavTopInset      float32 = 46
	SettingsClearSize        float32 = 18
	SettingsHeaderRight      float32 = 56
	SettingsAppearanceHeight float32 = 84
	SettingsSegmentWidth     float32 = 220
	SettingsShadowY          float32 = 24
	SettingsShadowBlur       float32 = 80
)

const SettingsSegmentHeight float32 = 34

// User-selectable typography uses integral DIP steps. Fixed interface typography
// keeps the existing scale; only content/code/terminal sizes use this range.
const (
	ContentFontDefault              = 14
	CodeFontDefault                 = 11
	TerminalFontDefault             = 13
	UserFontMin                     = 10
	UserFontMax                     = 32
	SettingsFontNumberWidth float32 = 72
	SettingsFontInputWidth  float32 = 256
)

func NormalizeUserFont(size, fallback int) int {
	if size < UserFontMin || size > UserFontMax {
		return fallback
	}
	return size
}

const (
	SettingsDefaultModelWidth     float32 = 280
	SettingsDefaultModelMenuWidth float32 = 420
)

// DS connector icon and form alignment: 36-DIP mark + 12-DIP gap.
const (
	ConnectorMarkSize   float32 = 36
	ConnectorGlyphSize  float32 = 24
	ConnectorGridGap    float32 = 28
	ConnectorTileHeight float32 = 44
	ConnectorFormInset  float32 = 48
)

// Capability form textarea: DS-Bot skill instructions use a 96-DIP editor.
const CapabilityEditorHeight float32 = 96

// Keep fixed-header errors readable without displacing narrow form/page actions.
// The full message remains in its own scroll container.
const InlineErrorMaxHeight float32 = 4 * MenuLineHeight

// Name + avatar/check need this width before a member row's Admin wraps below.
const MemberIdentityMinWidth float32 = 160

// DS-Bot capability type/transport select width, measured on the native reference.
const CapabilitySelectWidth float32 = 160

// Managed browser output panels: use existing 320/280-DIP size tiers.
const BrowserPreviewHeight float32 = 320
const BrowserTextMaxHeight float32 = 280

// Computer Use persistent stop surface and native preview; all use the 4-DIP grid.
const (
	ComputerHUDWidth                 = 360
	ComputerHUDHeight                = 144
	ComputerPreviewHeight    float32 = 320
	ComputerTargetListHeight float32 = 240
)

// Vortex brand icon & macOS menu bar tray motion/geometry tokens.
const (
	VortexFrameInterval               = time.Second / 60
	VortexPressDuration               = 520 * time.Millisecond
	VortexRippleDuration              = 780 * time.Millisecond
	VortexSheenDuration               = 850 * time.Millisecond
	VortexIdleSheenInterval           = 4600 * time.Millisecond
	VortexWorkingVelocity     float64 = 0.65
	VortexHoverVelocity       float64 = 1.05
	VortexHeroSize            float32 = 96
	VortexAboutSize           float32 = 56
	VortexAccountSize         float32 = 22
	VortexSquircleRadiusRatio float32 = 115.0 / 512.0
	TrayRotateInterval                = 80 * time.Millisecond
	TrayPulseInterval                 = 18 * time.Millisecond
	DockPulseInterval                 = 28 * time.Millisecond
	TrayRotationSteps                 = 30
)

// Turn Rail (Proma-inspired left-edge conversation turn jump minimap) and
// Memory Health metrics. All geometry sits on the 4-DIP grid or 2-DIP half step.
const (
	TurnRailWidth          float32 = 28  // Interactive rail lane width
	TurnRailMarkWidth      float32 = 20  // Full active/focus mark bar length
	TurnRailMarkIdleWidth  float32 = 12  // Resting mark bar length (0.6x)
	TurnRailMarkHoverWidth float32 = 18  // Hovered/previewed mark bar length (0.9x)
	TurnRailMarkHeight     float32 = 2   // Horizontal hairline tick thickness
	TurnRailRowHeight      float32 = 16  // Hit target height per turn mark
	TurnRailPreviewWidth   float32 = 264 // Floating hover/focus turn preview card width
	TurnRailMinChatWidth   float32 = 560 // Minimum chat column width before hiding rail
	TurnRailBusyPeriod             = 1000 * time.Millisecond
	ScrollToBottomHeight   float32 = 30 // Floating return-to-latest pill height
	MemoryBudgetBarHeight  float32 = 6  // Memory Health budget progress bar thickness
)
