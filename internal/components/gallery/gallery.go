// Package gallery provides an offline interactive showcase of all Beautiful UI
// foundation components for Light/Dark and Normal/Narrow verification.
package gallery

import (
	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/components/audio"
	"mygo-pilot/internal/components/button"
	"mygo-pilot/internal/components/code"
	"mygo-pilot/internal/components/feedback"
	"mygo-pilot/internal/components/form"
	"mygo-pilot/internal/components/input"
	"mygo-pilot/internal/components/list"
	"mygo-pilot/internal/components/overlay"
	"mygo-pilot/internal/components/selection"
	"mygo-pilot/internal/components/surface"
	"mygo-pilot/internal/components/typography"
	"mygo-pilot/internal/icons"
	"mygo-pilot/internal/theme"
)

// State holds controlled fixture values for the foundation gallery.
type State struct {
	Sound        *audio.Service
	Clicks       int
	Busy         bool
	Text         string
	Notes        string
	InlineInput  string
	InlineSaved  string
	NumValue     float64
	SliderValue  float64
	SelectVal    string
	ActiveTab    string
	SegmentIdx   int
	Switched     bool
	Checked      bool
	RadioVal     string
	RadioRowVal  string
	RadioTileVal string
	Expanded     bool
	DialogOpen   bool
	ModalOpen    bool
	ConfirmOpen  bool
	Confirmed    bool
	PopoverOpen  bool
	FilterChoice string
	FormDirty    bool
	FormSaved    int
	CopiedRaw    string
	LoaderOn     bool
	Scroll       ui.ScrollState
}

// NewState initializes deterministic fixture state for previews and tests.
func NewState(sound *audio.Service) *State {
	return &State{
		Sound:        sound,
		Text:         "Beautiful UI 原生组件",
		Notes:        "支持多行编辑、IME 组合保护与主题切换。",
		InlineInput:  "https://www.beautifului.dev",
		NumValue:     12,
		SliderValue:  64,
		SelectVal:    "pill",
		ActiveTab:    "overview",
		SegmentIdx:   0,
		Switched:     true,
		Checked:      true,
		RadioVal:     "core",
		RadioRowVal:  "three",
		RadioTileVal: "grid",
		FilterChoice: "strong",
		FormDirty:    true,
		Expanded:     true,
		LoaderOn:     true,
	}
}

const sampleCode = `package demo

func greet(name string) string {
	// Return a readable greeting
	return "Hello, " + name
}
`

const sampleDiff = `@@ -1,4 +1,5 @@
 package demo
-func greet(name string) string {
-	return "Hi, " + name
+func greet(name string) string {
+	if name == "" { return "Hello" }
+	return "Hello, " + name
 }`

// View renders every foundation component across semantic surfaces.
func (s *State) View(c *ui.Context) {
	p := theme.PaletteFor(c.Theme())
	c.Root().Background(p.Bg)
	ui.Scroll(c.Key("foundation-gallery-scroll")).TrackScroll(&s.Scroll).Fill().Children(func() {
		ui.Column(c).FillWidth().Padding(theme.Space4).Gap(theme.Space4).Children(func() {
			typography.Text(c, "Beautiful UI Foundation Components", typography.RoleTitle, typography.ToneDefault)
			typography.Text(c, "主品牌 #e4464e · 次品牌 #c74579 · 明暗双主题与状态矩阵", typography.RoleCaption, typography.ToneMuted)

			// 1. Buttons, StatusTag, Kbd, AvatarStack & Badges
			surface.Card(c, "card-buttons", func() {
				typography.SectionHeader(c, "01", "Button / StatusTag / Kbd / AvatarStack / Badge / Chip", "--shadow-btn 立体按钮、呼吸状态标签、物理按键帽与叠层源头像")
				ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
					button.Button(c, button.Options{Key: "btn-primary", Label: "主操作", Variant: button.VariantPrimary, Sound: s.Sound, OnClick: func() { s.Clicks++ }})
					button.Button(c, button.Options{Key: "btn-secondary", Label: "次品牌", Variant: button.VariantSecondary, Sound: s.Sound, OnClick: func() { s.Clicks++ }})
					button.Button(c, button.Options{Key: "btn-neutral", Label: "常规", Variant: button.VariantNeutral, Sound: s.Sound, OnClick: func() { s.Clicks++ }})
					button.Button(c, button.Options{Key: "btn-soft", Label: "柔和按钮", Variant: button.VariantSoft, Sound: s.Sound, OnClick: func() { s.Clicks++ }})
					button.Button(c, button.Options{Key: "btn-ghost", Label: "幽灵", Variant: button.VariantGhost, Sound: s.Sound, OnClick: func() { s.Clicks++ }})
					button.Button(c, button.Options{Key: "btn-danger", Label: "危险", Variant: button.VariantDanger, Sound: s.Sound, OnClick: func() { s.Clicks++ }})
					button.Button(c, button.Options{Key: "btn-disabled", Label: "禁用按钮", Variant: button.VariantPrimary, Disabled: true, Sound: s.Sound, OnClick: func() { s.Clicks += 100 }})
					button.Button(c, button.Options{Key: "btn-busy", Label: "提交中", Variant: button.VariantPrimary, Busy: s.Busy, Sound: s.Sound, OnClick: func() { s.Clicks++ }})
					button.IconButton(c, button.IconButtonOptions{Key: "btn-icon", Icon: icons.Sparkles, Label: "图标操作", Bordered: true, Sound: s.Sound, OnClick: func() { s.Clicks++ }})
				})
				ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
					typography.StatusTag(c, typography.StatusTagOptions{Key: "st-ready", Label: "Ready", Variant: typography.BadgeSuccess, Pulse: s.LoaderOn})
					typography.StatusTag(c, typography.StatusTagOptions{Key: "st-stream", Label: "Streaming", Variant: typography.BadgeAccent, Pulse: s.LoaderOn})
					typography.StatusTag(c, typography.StatusTagOptions{Key: "st-warn", Label: "Action Required", Variant: typography.BadgeWarning})
					typography.Kbd(c, "⌘K", "ESC", "↵")
					typography.AvatarStack(c, typography.AvatarStackOptions{
						Key: "av-sources",
						Items: []typography.AvatarItem{
							{Label: "G", Variant: typography.BadgeAccent},
							{Label: "S", Variant: typography.BadgeSecondary},
							{Label: "P", Variant: typography.BadgeSuccess},
						},
						Summary: "6 sources",
						Sound:   s.Sound,
						OnClick: func() { s.Clicks++ },
					})
				})
				surface.DashedDivider(c, false)
				ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
					typography.Badge(c, typography.BadgeOptions{Text: "Neutral", Variant: typography.BadgeNeutral})
					typography.Badge(c, typography.BadgeOptions{Text: "Primary", Variant: typography.BadgeAccent, Pill: true})
					typography.Badge(c, typography.BadgeOptions{Text: "Secondary", Variant: typography.BadgeSecondary, Pill: true})
					typography.Badge(c, typography.BadgeOptions{Text: "Success", Variant: typography.BadgeSuccess, Icon: icons.Check})
					typography.Badge(c, typography.BadgeOptions{Text: "Warning", Variant: typography.BadgeWarning})
					typography.Badge(c, typography.BadgeOptions{Text: "Danger", Variant: typography.BadgeDanger})
					typography.EntityChip(c, typography.EntityChipOptions{Key: "ent-1", Name: "Sable Agent", Monogram: "S", Variant: typography.BadgeAccent})
					typography.ValuePill(c, "7 days", typography.BadgeSuccess)
					typography.ValuePill(c, "+23%", typography.BadgeAccent)
					feedback.SignalMeter(c, feedback.SignalMeterOptions{Key: "sig-3", Level: 3, Max: 3, Label: "高置信信号"})
					typography.Chip(c, typography.ChipOptions{Key: "chip-filter", Label: "筛选标签", Count: "3", Selected: true, Removable: true, Sound: s.Sound, OnClick: func() { s.Clicks++ }, OnRemove: func() { s.Clicks++ }})
				})
			})

			// 2. Stage, CardHeader & CardFooter
			surface.Stage(c, "stage-showcase", func() {
				surface.Box(c, surface.Options{
					Key:       "card-structured",
					Tone:      surface.ToneCard,
					Elevation: surface.ElevationCard,
					Radius:    theme.RadiusCard,
					Clip:      true,
				}, func() {
					surface.CardHeader(c, surface.CardHeaderOptions{
						Key:      "card-structured-hdr",
						Title:    "Stage & Structured Card",
						Subtitle: "14px 演示舞台包裹 12px 浮起卡片",
						Trailing: func() {
							typography.Badge(c, typography.BadgeOptions{Text: "v2.0", Variant: typography.BadgeNeutral})
						},
					})
					ui.Column(c).FillWidth().Padding(theme.Space3).Children(func() {
						typography.Text(c, "支持 CardHeader 顶栏、DashedDivider 虚线分隔与 CardFooter 底栏。", typography.RoleSecondary, typography.ToneMuted)
					})
					surface.CardFooter(c, "card-structured-ftr", func() {
						typography.Text(c, "Inset Footer Bar", typography.RoleCaption, typography.ToneMuted)
						ui.Spacer(c)
						typography.Kbd(c, "⌘↵")
					})
				})
			})

			// 2. Inputs, NumericInput, Slider, Select
			surface.Card(c, "card-inputs", func() {
				typography.Text(c, "TextField / TextArea / NumericInput / Slider / Select", typography.RoleSecondary, typography.ToneMuted)
				input.TextField(c, &s.Text, input.FieldOptions{Key: "tf-name", Label: "名称输入", Placeholder: "输入内容…"})
				input.TextArea(c, &s.Notes, input.FieldOptions{Key: "ta-notes", Label: "备注输入", Height: 68})
				ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
					input.NumericInput(c, &s.NumValue, input.NumericOptions{Key: "num-radius", Label: "R", Aria: "圆角数值", Unit: "px", Min: 0, Max: 32, Step: 2, Sound: s.Sound})
					input.Slider(c, &s.SliderValue, input.SliderOptions{Key: "sld-opacity", Label: "不透明度", Min: 0, Max: 100, Step: 5})
					input.Select(c, &s.SelectVal, input.SelectOptions{
						Key: "sel-shape", Label: "形态选择", Sound: s.Sound,
						Options: []input.SelectOption{
							{Value: "pill", Label: "Pill 胶囊"},
							{Value: "rounded", Label: "Rounded 圆角"},
						},
					})
				})
			})

			// 3. Selection Controls & 3 Radio Styles (Card / Row / Tiles)
			surface.Card(c, "card-selection", func() {
				typography.SectionHeader(c, "03", "Tabs / Segmented / Switch / Checkbox / Radio (Card · Row · Tiles)", "严格区分单选与多选，提供卡片单选、滑行行单选与磁贴单选")
				selection.Tabs(c, selection.TabsOptions{
					Key: "gal-tabs", ActiveID: s.ActiveTab, Sound: s.Sound,
					Items: []selection.TabItem{
						{ID: "overview", Label: "概览", Count: "4"},
						{ID: "tokens", Label: "令牌"},
						{ID: "disabled", Label: "禁用", Disabled: true},
					},
					OnChange: func(id string) { s.ActiveTab = id },
				})
				selection.Segmented(c, &s.SegmentIdx, selection.SegmentedOptions{Key: "gal-seg", Labels: []string{"浅色", "深色", "跟随系统"}, Sound: s.Sound})
				ui.Row(c).FillWidth().Wrap().Gap(theme.Space3).AlignItems(ui.Center).Children(func() {
					selection.Switch(c, &s.Switched, selection.SwitchOptions{Key: "gal-sw", Label: "点击音效", Sound: s.Sound})
					selection.Checkbox(c, &s.Checked, selection.CheckboxOptions{Key: "gal-chk", Label: "多选复选框", Sound: s.Sound})
				})
				selection.RadioGroup(c, &s.RadioVal, selection.RadioGroupOptions{
					Key: "gal-radio", Style: selection.RadioStyleCard, Sound: s.Sound,
					Options: []selection.RadioOption{
						{Value: "core", Label: "核心方案", Description: "单选互斥，卡片立体高亮", Badge: "推荐", Icon: icons.Sparkles},
						{Value: "full", Label: "完整方案", Description: "保留全部扩展能力", Badge: "Pro", Icon: icons.Sliders},
					},
				})
				selection.RadioGroup(c, &s.RadioRowVal, selection.RadioGroupOptions{
					Key: "gal-radio-row", Style: selection.RadioStyleRow, Sound: s.Sound,
					Options: []selection.RadioOption{
						{Value: "three", Label: "Three (core line)", Badge: "1"},
						{Value: "five", Label: "Five (full case)", Badge: "2"},
					},
				})
				selection.RadioTiles(c, &s.RadioTileVal, selection.RadioTilesOptions{
					Key: "gal-radio-tiles", Sound: s.Sound,
					Options: []selection.RadioOption{
						{Value: "row", Label: "横向排布"},
						{Value: "col", Label: "纵向排布"},
						{Value: "grid", Label: "网格排布"},
					},
				})
			})

			// 4. Structured Form Card, Field, Row, Grid2 & InputWithAction
			form.Card(c, form.CardOptions{
				Key:          "gal-form-card",
				Title:        "04 · Form Card / Field / Row / Grid2 / InputWithAction",
				Subtitle:     "结构化表单容器与内联组合输入",
				Dirty:        s.FormDirty,
				StatusEdited: s.FormDirty,
				SubmitLabel:  "保存表单",
				CancelLabel:  "取消修改",
				ResetLabel:   "恢复默认",
				Sound:        s.Sound,
				OnSubmit:     func() { s.FormSaved++; s.FormDirty = false },
				OnCancel:     func() { s.FormDirty = false },
				OnReset:      func() { s.NumValue = 12; s.FormDirty = false },
			}, func() {
				form.Grid2(c, "gal-form-grid",
					func() {
						form.Field(c, form.FieldOptions{
							Key:      "ff-name",
							Label:    "工作区名称",
							Required: true,
							Hint:     "必填",
						}, func() {
							input.TextField(c, &s.Text, input.FieldOptions{
								Key:      "ff-name-in",
								Label:    "表单工作区名称",
								OnChange: func(string) { s.FormDirty = true },
							})
						})
					},
					func() {
						form.Field(c, form.FieldOptions{
							Key:   "ff-radius",
							Label: "圆角步进",
							Hint:  "0..32px",
						}, func() {
							input.NumericInput(c, &s.NumValue, input.NumericOptions{
								Key: "ff-rad-num", Label: "R", Aria: "表单圆角", Unit: "px",
								Min: 0, Max: 32, Step: 2, Sound: s.Sound,
								OnChange: func(float64) { s.FormDirty = true },
							})
						})
					},
				)
				form.Row(c, form.RowOptions{
					Key:         "fr-sound",
					Label:       "启用交互音效",
					Description: "点击按钮与切换单选时播放细腻合成脉冲",
					Badge:       "Audio",
					Divider:     true,
				}, func() {
					selection.Switch(c, &s.Switched, selection.SwitchOptions{
						Key:      "fr-sound-sw",
						Label:    "表单音效开关",
						Sound:    s.Sound,
						OnChange: func(bool) { s.FormDirty = true },
					})
				})
				form.Field(c, form.FieldOptions{
					Key:         "ff-inline",
					Label:       "快速接入订阅 / 端点",
					Description: "参考 Beautiful UI EmailCapture 内凹组合输入栏",
				}, func() {
					form.InputWithAction(c, &s.InlineInput, form.InputActionOptions{
						Key:         "ff-ia",
						Label:       "端点地址",
						Placeholder: "https://...",
						ActionLabel: "立即连接",
						Icon:        icons.Globe,
						Sound:       s.Sound,
						OnSubmit:    func(val string) { s.InlineSaved = val },
					})
				})
			})

			// 5. ListRow, Disclosure, Feedback, Popover & Modal Overlays
			surface.Card(c, "card-list-feedback", func() {
				typography.SectionHeader(c, "05", "ListRow / Disclosure / Popover / Modal / ConfirmDialog / Feedback", "锚定过滤菜单、结构化弹窗与加载反馈")
				list.ListRow(c, list.RowOptions{Key: "lr-1", Title: "当前选中工作区", Subtitle: "/Users/pilot/mygo-pilot", Icon: icons.Folder, Selected: true, Sound: s.Sound})
				list.Disclosure(c, &s.Expanded, list.DisclosureOptions{Key: "disc-1", Title: "可折叠详情区", Meta: "2 项", Sound: s.Sound}, func() {
					typography.Text(c, "展开后的嵌套内容行", typography.RoleCaption, typography.ToneMuted)
				})
				ui.Row(c).FillWidth().Wrap().Gap(theme.Space3).AlignItems(ui.Center).Children(func() {
					feedback.PixelLoader(c, feedback.PixelLoaderOptions{Key: "px-drive", Variant: feedback.PixelDrive, Active: s.LoaderOn, Label: "Drive 加载器"})
					feedback.PixelLoader(c, feedback.PixelLoaderOptions{Key: "px-dots", Variant: feedback.PixelDots, Active: s.LoaderOn, Label: "Dots 加载器"})
					feedback.PixelLoader(c, feedback.PixelLoaderOptions{Key: "px-orbit", Variant: feedback.PixelOrbit, Active: s.LoaderOn, Label: "Orbit 加载器"})
					feedback.Spinner(c, theme.IconBody, s.LoaderOn, p.AccentInk)
					feedback.StatusPulseDot(c, feedback.StatusPulseOptions{Key: "pulse-dot", Color: p.Success, Live: s.LoaderOn, Halo: true, Label: "状态脉冲点"})
					feedback.EqualizerBars(c, s.LoaderOn, p.Accent)
					feedback.StreamCaret(c, s.LoaderOn, p.Accent)
					overlay.DropdownButton(c, &s.PopoverOpen, overlay.DropdownButtonOptions{
						Key:       "dd-filter",
						Label:     "状态过滤",
						Icon:      icons.Sliders,
						ActiveDot: s.FilterChoice != "all",
						Badge:     s.FilterChoice,
						Sound:     s.Sound,
					}, func(panel ui.Element) {
						overlay.MenuSection(c, "SIGNAL STRENGTH")
						overlay.MenuChoiceItem(c, "fc-strong", "Very strong", s.FilterChoice == "strong", false, p.Success, s.Sound, func() {
							s.FilterChoice = "strong"
							s.PopoverOpen = false
						})
						overlay.MenuChoiceItem(c, "fc-weak", "Needs review", s.FilterChoice == "weak", false, p.Warning, s.Sound, func() {
							s.FilterChoice = "weak"
							s.PopoverOpen = false
						})
						overlay.MenuDivider(c)
						overlay.MenuItem(c, overlay.MenuItemOptions{
							Key:      "fc-reset",
							Label:    "重置过滤",
							Shortcut: "ESC",
							Sound:    s.Sound,
							OnClick: func() {
								s.FilterChoice = "all"
								s.PopoverOpen = false
							},
						})
					})
					button.Button(c, button.Options{Key: "open-dlg", Label: "打开弹窗", Size: button.SizeCompact, Sound: s.Sound, OnClick: func() { s.DialogOpen = true }})
					button.Button(c, button.Options{Key: "open-modal", Label: "结构化 Modal", Variant: button.VariantSoft, Size: button.SizeCompact, Sound: s.Sound, OnClick: func() { s.ModalOpen = true }})
					button.Button(c, button.Options{Key: "open-confirm", Label: "确认弹窗", Variant: button.VariantSoft, Size: button.SizeCompact, Sound: s.Sound, OnClick: func() { s.ConfirmOpen = true }})
				})
				feedback.Progress(c, feedback.ProgressOptions{Key: "prog-1", Label: "同步进度", Value: 0.66, Determinate: true})
				feedback.Skeleton(c, 180, 12, theme.RadiusChip)
			})

			// 5. CodeView & DiffView
			surface.Card(c, "card-code", func() {
				typography.Text(c, "CodeView / DiffView", typography.RoleSecondary, typography.ToneMuted)
				code.CodeView(c, code.CodeOptions{Key: "cv-1", Filename: "greet.go", Source: sampleCode, ShowCopy: true, Sound: s.Sound, OnCopy: func(raw string) { s.CopiedRaw = raw }})
				code.DiffView(c, code.DiffOptions{Key: "dv-1", Filename: "greet.go", Unified: sampleDiff, ShowCopy: true, Sound: s.Sound})
			})
		})
	})

	overlay.Dialog(c, &s.DialogOpen, overlay.DialogOptions{Key: "gal-dialog", Label: "示例弹窗", Width: 360}, func() {
		typography.Text(c, "基础弹窗容器", typography.RoleTitle, typography.ToneDefault)
		typography.Text(c, "支持 Escape 与遮罩关闭。", typography.RoleSecondary, typography.ToneMuted)
		button.Button(c, button.Options{Key: "close-dlg", Label: "关闭", Variant: button.VariantPrimary, Sound: s.Sound, OnClick: func() { s.DialogOpen = false }})
	})

	overlay.Modal(c, &s.ModalOpen, overlay.ModalOptions{
		Key:       "gal-modal",
		Title:     "组件检视器 Modal",
		Subtitle:  "components/overlay/Modal.go",
		MonoSub:   true,
		Badge:     "Beautiful UI",
		BadgeTone: typography.BadgeAccent,
		Width:     440,
		Sound:     s.Sound,
		Footer: func() {
			typography.Text(c, "按 ESC 可随时关闭", typography.RoleCaption, typography.ToneMuted)
			ui.Spacer(c)
			button.Button(c, button.Options{Key: "modal-ok", Label: "完成", Variant: button.VariantPrimary, Size: button.SizeCompact, Sound: s.Sound, OnClick: func() { s.ModalOpen = false }})
		},
	}, func() {
		typography.Text(c, "复刻 Beautiful UI 原生圆角窗口（14px RadiusWindow）、.primitive-card-bar 顶栏与 .primitive-card-footer 内凹底栏。", typography.RoleSecondary, typography.ToneMuted)
	})

	overlay.ConfirmDialog(c, &s.ConfirmOpen, overlay.ConfirmDialogOptions{
		Key:          "gal-confirm",
		Title:        "确认重置配置",
		Badge:        "二次确认",
		Summary:      "重置后将恢复默认令牌参数，未保存的草稿将被清理：",
		Detail:       "target: ~/.sable/settings.json",
		Danger:       true,
		ConfirmLabel: "确认重置",
		Sound:        s.Sound,
		OnConfirm: func() {
			s.Confirmed = true
			s.ConfirmOpen = false
		},
	})
}
