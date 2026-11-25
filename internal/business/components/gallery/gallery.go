// Package gallery provides an offline interactive showcase of all 16 required
// Beautiful UI business components and their prescribed modes using synthetic
// fixture data (never imported by production pages).
package gallery

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/business/components/agentscreen"
	"mygo-pilot/internal/business/components/approval"
	"mygo-pilot/internal/business/components/codeblock"
	"mygo-pilot/internal/business/components/contextcards"
	"mygo-pilot/internal/business/components/finetune"
	"mygo-pilot/internal/business/components/insight"
	"mygo-pilot/internal/business/components/loading"
	"mygo-pilot/internal/business/components/promptbar"
	"mygo-pilot/internal/business/components/recommendation"
	"mygo-pilot/internal/business/components/search"
	bizsel "mygo-pilot/internal/business/components/selection"
	"mygo-pilot/internal/business/components/sidebarnav"
	"mygo-pilot/internal/business/components/streaming"
	"mygo-pilot/internal/business/components/taskrows"
	"mygo-pilot/internal/business/components/thinking"
	"mygo-pilot/internal/business/components/toolchips"
	"mygo-pilot/internal/business/components/turnrail"
	"mygo-pilot/internal/components"
	"mygo-pilot/internal/icons"
	"mygo-pilot/internal/theme"
)

// State holds deterministic fixture values for all 16 business components.
type State struct {
	Sound *components.AudioService

	// 01 Loading State
	LoadingStatus loading.Status
	LoadingMode   loading.Mode
	Elapsed       time.Duration

	// 02 Thinking (4 modes)
	ThinkingMode     thinking.Mode
	ThinkingExpanded bool

	// 03 Streaming Text
	StreamStatus     streaming.Status
	LastFollowUp     string
	LastCopiedStream string

	// 04 Approval Card
	ApprovalKind     approval.Kind
	ApprovalStep     int
	ApprovalSelected map[string]bool
	ApprovalCustom   string
	ApprovalBusy     bool
	ApprovalOutcome  string

	// 05 Tool Chips
	ToolsExpanded bool
	ExpandedTool  string

	// 06 Task Rows
	Tasks         []taskrows.Row
	TaskExpanded  map[string]bool
	RetriedTaskID string

	// 07 Prompt Bar
	PromptText        string
	PromptAttachments []promptbar.AttachmentChip
	PromptStreaming   bool
	SentPrompts       []string

	// 08 Recommendation Card
	RecPrimary  recommendation.Option
	RecAlts     []recommendation.Option
	RecShowAlts bool
	RecStatus   recommendation.Status
	RecAccepted string

	// 09 Context Cards
	CtxExpanded map[string]bool
	CtxOpenedID string

	// 10 Search
	SearchQuery  string
	SearchIndex  int
	SearchPicked string
	SearchClosed bool

	// 11 Sidebar Nav
	NavActive    string
	NavCollapsed bool
	NavSections  map[string]bool

	// 12 Insight Cards
	InsightPage  int
	InsightPoint int

	// 13 Fine-tune Card
	FineValues  finetune.Values
	FineDirty   bool
	FineApplied bool

	// 14 Selection Actions
	SelCustom   string
	SelProposed string
	SelApplied  string
	SelClosed   bool

	// 15 Code Block (Code / Diff)
	CodeMode   codeblock.Mode
	CopiedCode string

	// 16 Agent Screen (Working / Loading)
	ScreenMode   agentscreen.Mode
	ScreenAvail  agentscreen.Availability
	ScreenOpened bool

	// 17 Turn Rail
	TurnRailState  turnrail.State
	TurnRailActive int

	Scroll ui.ScrollState
}

// NewState initializes deterministic fixture data for previews and tests.
func NewState(sound *components.AudioService) *State {
	return &State{
		Sound:            sound,
		LoadingStatus:    loading.StatusPaused,
		LoadingMode:      loading.ModeDrive,
		Elapsed:          5200 * time.Millisecond,
		ThinkingMode:     thinking.ModeSteps,
		ThinkingExpanded: true,
		StreamStatus:     streaming.StatusDone,
		ApprovalKind:     approval.KindQuestion,
		ApprovalSelected: map[string]bool{"opt-1": true},
		ToolsExpanded:    true,
		Tasks: []taskrows.Row{
			{
				ID: "task-1", Title: "同步设计令牌与双主题对比度", Subtitle: "internal/theme/dsbot.go",
				Status: taskrows.StatusDone, Meta: "1.4s",
				Steps: []taskrows.Step{
					{ID: "s1", Title: "核对主品牌 #e4464e AA 对比度", Status: taskrows.StatusDone, Meta: "5.2:1"},
					{ID: "s2", Title: "核对次品牌 #c74579 AA 对比度", Status: taskrows.StatusDone, Meta: "5.6:1"},
				},
			},
			{
				ID: "task-2", Title: "运行基础组件行为测试", Subtitle: "go test -count=5 ./internal/components/...",
				Status: taskrows.StatusFailed, ErrorText: "检测到 1 个断言失败，请修复后重试", CanRetry: true,
			},
		},
		TaskExpanded: map[string]bool{"task-1": true},
		PromptText:   "请总结今天的设计令牌改动",
		PromptAttachments: []promptbar.AttachmentChip{
			{ID: "a1", Label: "design-tokens.md", Kind: "MD"},
		},
		RecPrimary: recommendation.Option{
			ID: "r1", Title: "采用独立基础与业务组件目录",
			Summary:    "保持 internal/components 与 internal/business/components 单向依赖。",
			Confidence: "高匹配", Badge: "架构", Entity: "Sable Core", ValuePill: "3 层隔离", Signal: 3,
		},
		RecAlts: []recommendation.Option{
			{ID: "r2", Title: "扁平单目录组织", Summary: "减少包层级但难以约束领域边界。", Confidence: "备选", Signal: 2},
		},
		CtxExpanded:    map[string]bool{},
		NavActive:      "chat-1",
		NavSections:    map[string]bool{},
		FineValues:     finetune.Values{Layout: finetune.LayoutRow, Width: 320, Height: 180, Radius: 10, Opacity: 95, Kind: "card"},
		FineDirty:      true,
		CodeMode:       codeblock.ModeCode,
		ScreenMode:     agentscreen.ModeWorking,
		ScreenAvail:    agentscreen.Available,
		TurnRailState:  turnrail.NewState(),
		TurnRailActive: 1,
	}
}

const sampleCode = `package palette

func PrimaryHex() string {
	return "#e4464e"
}
`

const sampleDiff = `@@ -1,4 +1,5 @@
 package palette
-func PrimaryHex() string {
-	return "#007aff"
+func PrimaryHex() string {
+	// Beautiful UI dual brand primary source
+	return "#e4464e"
 }`

// View renders all 16 business components in a single scrollable gallery.
func (s *State) View(c *ui.Context) {
	p := theme.PaletteFor(c.Theme())
	c.Root().Background(p.Bg)
	ui.Scroll(c.Key("biz-gallery-scroll")).TrackScroll(&s.Scroll).Fill().Children(func() {
		ui.Column(c).FillWidth().Padding(theme.Space4).Gap(theme.Space4).Children(func() {
			components.Text(c, "Beautiful UI Business Components (16 Required)", components.RoleTitle, components.TextToneDefault)
			components.Text(c, "离线合成 Fixture 展示 · 所有规定模式受控可切 · 明暗与窄宽适配", components.RoleCaption, components.TextToneMuted)

			// 01 Loading State (Drive)
			components.Card(c, "sec-01-loading", func() {
				components.Text(c, "01 · Loading State (Drive)", components.RoleSecondary, components.TextToneMuted)
				loading.View(c, loading.Props{
					Model: loading.Model{
						Key: "gal-loading", Mode: s.LoadingMode, Status: s.LoadingStatus,
						Label: "正在分析上下文", Elapsed: s.Elapsed, ShowElapsed: true,
					},
					Sound: s.Sound,
				})
			})

			// 02 Thinking (Steps / Reasoning / Search / Coding)
			components.Card(c, "sec-02-thinking", func() {
				components.Text(c, "02 · Thinking (Steps / Reasoning / Search / Coding)", components.RoleSecondary, components.TextToneMuted)
				modeIdx := int(s.ThinkingMode)
				if components.Segmented(c, &modeIdx, components.SegmentedOptions{
					Key: "gal-think-mode", Labels: []string{"Steps", "Reasoning", "Search", "Coding"}, Sound: s.Sound,
				}) {
					s.ThinkingMode = thinking.Mode(modeIdx)
				}
				thinking.View(c, thinking.Props{
					Model: thinking.Model{
						Key: "gal-thinking", Mode: s.ThinkingMode, Status: thinking.StatusDone, Duration: 2400 * time.Millisecond,
						Steps: []thinking.StepItem{
							{ID: "st1", Title: "读取 design-tokens.md 语义规范", Status: thinking.StatusDone},
							{ID: "st2", Title: "核对明暗对比度与焦点指示", Status: thinking.StatusDone},
						},
						Reasoning:     "先验证中性灰阶分层，再为 #e4464e 与 #c74579 建立 AA 达标前景色，避免暗色模式直接反相。",
						SearchQueries: []string{"Beautiful UI oklch tokens", "MyGo ui.SliderBase"},
						SearchSources: []thinking.SearchSource{
							{ID: "ss1", Title: "Beautiful UI Design Language", Domain: "beautifului.dev", URL: "https://www.beautifului.dev"},
						},
						CodingEvents: []thinking.CodingEvent{
							{ID: "ce1", Action: thinking.CodingRead, Target: "internal/theme/tokens.go", Status: thinking.StatusDone},
							{ID: "ce2", Action: thinking.CodingEdit, Target: "internal/theme/dsbot.go", Added: 74, Removed: 41, Status: thinking.StatusDone},
							{ID: "ce3", Action: thinking.CodingCommand, Target: "go test ./internal/theme/...", Status: thinking.StatusDone},
						},
					},
					Expanded: &s.ThinkingExpanded,
					Sound:    s.Sound,
				})
			})

			// 03 Streaming Text
			components.Card(c, "sec-03-streaming", func() {
				components.Text(c, "03 · Streaming Text", components.RoleSecondary, components.TextToneMuted)
				streaming.View(c, streaming.Props{
					Model: streaming.Model{
						Key:      "gal-stream",
						Status:   s.StreamStatus,
						Text:     "已完成主品牌 `#e4464e` 与次品牌 `#c74579` 的双主题令牌适配，所有正文与交互态均通过 WCAG AA 对比度检查。",
						ShowCopy: true,
						Sources: []streaming.Source{
							{ID: "s1", Title: "design-tokens.md", Domain: "docs/design-tokens.md", URL: "file://docs/design-tokens.md"},
						},
						FollowUps: []string{"查看暗色模式对比度报告", "检查组件依赖边界"},
					},
					Sound: s.Sound,
					OnCopy: func(raw string) {
						s.LastCopiedStream = raw
					},
					OnFollowUp: func(q string) {
						s.LastFollowUp = q
					},
				})
			})

			// 04 Approval Card
			components.Card(c, "sec-04-approval", func() {
				components.Text(c, "04 · Approval Card (Authorization / Question)", components.RoleSecondary, components.TextToneMuted)
				approval.View(c, approval.Props{
					Model: approval.Model{
						Key: "gal-approval", Kind: s.ApprovalKind,
						Title:       "确认迁移目标范围",
						Summary:     "请选择希望优先验证的界面模块：",
						Details:     []approval.DetailLine{{Label: "工作目录", Value: "/Users/pilot/mygo-pilot", Mono: true}},
						StepIndex:   s.ApprovalStep,
						StepTotal:   2,
						SelectedIDs: s.ApprovalSelected,
						AllowCustom: true,
						Busy:        s.ApprovalBusy,
						CanConfirm:  len(s.ApprovalSelected) > 0 || strings.TrimSpace(s.ApprovalCustom) != "",
						Options: []approval.Option{
							{ID: "opt-1", Label: "全应用组件与页面迁移", Description: "覆盖聊天、侧栏、设置与工作区"},
							{ID: "opt-2", Label: "仅更新基础令牌", Description: "保留旧布局"},
						},
					},
					CustomText: &s.ApprovalCustom,
					Sound:      s.Sound,
					OnToggleOption: func(id string) {
						s.ApprovalSelected = map[string]bool{id: true}
					},
					OnStepChange: func(next int) { s.ApprovalStep = next },
					OnConfirm:    func() { s.ApprovalOutcome = "confirmed" },
					OnReject:     func() { s.ApprovalOutcome = "rejected" },
					OnSkip:       func() { s.ApprovalOutcome = "skipped" },
				})
			})

			// 05 Tool Chips
			components.Card(c, "sec-05-toolchips", func() {
				components.Text(c, "05 · Tool Chips", components.RoleSecondary, components.TextToneMuted)
				toolchips.View(c, toolchips.Props{
					Model: toolchips.Model{
						Key: "gal-tools", MessageCount: 2,
						Items: []toolchips.ToolItem{
							{ID: "t1", Name: "read", Summary: "internal/theme/tokens.go", Status: toolchips.StatusSuccess, Duration: 18 * time.Millisecond, Detail: "Read 240 lines"},
							{ID: "t2", Name: "bash", Summary: "go test ./internal/theme/...", Status: toolchips.StatusFailed, Duration: 310 * time.Millisecond, Detail: "FAIL: contrast ratio check (sanitized)"},
						},
					},
					Expanded:       &s.ToolsExpanded,
					ExpandedItemID: &s.ExpandedTool,
					Sound:          s.Sound,
				})
			})

			// 06 Task Rows (List)
			components.Card(c, "sec-06-taskrows", func() {
				components.Text(c, "06 · Task Rows (List)", components.RoleSecondary, components.TextToneMuted)
				taskrows.View(c, taskrows.Props{
					Model:       taskrows.Model{Key: "gal-tasks", Title: "执行队列", Rows: s.Tasks},
					ExpandedIDs: s.TaskExpanded,
					Sound:       s.Sound,
					OnRetry:     func(r taskrows.Row) { s.RetriedTaskID = r.ID },
				})
			})

			// 07 Prompt Bar (Pill)
			components.Card(c, "sec-07-promptbar", func() {
				components.Text(c, "07 · Prompt Bar (Pill)", components.RoleSecondary, components.TextToneMuted)
				promptbar.View(c, promptbar.Props{
					Model: promptbar.Model{
						Key: "gal-prompt", Mode: promptbar.ModePill, ModelLabel: "Claude Opus",
						Attachments: s.PromptAttachments, Streaming: s.PromptStreaming,
						SendWithEnter: true, ShowMentionBtn: true, ShowCommandBtn: true,
					},
					Text:  &s.PromptText,
					Sound: s.Sound,
					OnSend: func(txt string) {
						s.SentPrompts = append(s.SentPrompts, txt)
						s.PromptText = ""
					},
					OnRemoveAttachment: func(id string) {
						var next []promptbar.AttachmentChip
						for _, a := range s.PromptAttachments {
							if a.ID != id {
								next = append(next, a)
							}
						}
						s.PromptAttachments = next
					},
					OnAttach:      func() {},
					OnOpenMention: func() {},
					OnOpenCommand: func() {},
					OnOpenModel:   func() {},
				})
			})

			// 08 Recommendation Card
			components.Card(c, "sec-08-rec", func() {
				components.Text(c, "08 · Recommendation Card (Fixture Contract)", components.RoleSecondary, components.TextToneMuted)
				recommendation.View(c, recommendation.Props{
					Model: recommendation.Model{
						Key: "gal-rec", Status: s.RecStatus, Primary: s.RecPrimary, Alternatives: s.RecAlts,
					},
					ShowAlts: &s.RecShowAlts,
					Sound:    s.Sound,
					OnSelectAlt: func(opt recommendation.Option) {
						prev := s.RecPrimary
						s.RecPrimary = opt
						var next []recommendation.Option
						next = append(next, prev)
						for _, a := range s.RecAlts {
							if a.ID != opt.ID {
								next = append(next, a)
							}
						}
						s.RecAlts = next
					},
					OnAccept: func(opt recommendation.Option) {
						s.RecAccepted = opt.ID
						s.RecStatus = recommendation.StatusDone
					},
					OnDismiss: func() { s.RecStatus = recommendation.StatusEmpty },
				})
			})

			// 09 Context Cards
			components.Card(c, "sec-09-context", func() {
				components.Text(c, "09 · Context Cards", components.RoleSecondary, components.TextToneMuted)
				contextcards.View(c, contextcards.Props{
					Model: contextcards.Model{
						Key: "gal-ctx", Header: "检索上下文", TotalCount: 2,
						Items: []contextcards.CardItem{
							{
								ID: "c1", Title: "设计令牌契约", Excerpt: "主品牌 #e4464e 与次品牌 #c74579 均经 PaletteFor 解析。",
								FullText:   "主品牌 #e4464e 与次品牌 #c74579 均经 PaletteFor 解析；禁止在组件或页面里写死十六进制颜色。",
								SourceType: "MD", Location: "docs/design-tokens.md", Meta: "120 字", CanOpen: true,
							},
							{
								ID: "c2", Title: "未标注来源的笔记", Excerpt: "验证缺来源字段时诚实显示来源未知。",
								SourceType: "MEMORY", Location: "",
							},
						},
					},
					ExpandedIDs: s.CtxExpanded,
					Sound:       s.Sound,
					OnOpen:      func(it contextcards.CardItem) { s.CtxOpenedID = it.ID },
				})
			})

			// 10 Search
			components.Card(c, "sec-10-search", func() {
				components.Text(c, "10 · Search", components.RoleSecondary, components.TextToneMuted)
				allItems := []search.Item{
					{ID: "cmd-new", Group: "命令", Title: "新建对话", Subtitle: "打开空白聊天工作区", Shortcut: "⌘N", Icon: icons.Plus},
					{ID: "sess-1", Group: "会话", Title: "Beautiful UI 迁移评审", Subtitle: "刚刚更新", Icon: icons.Sparkles},
				}
				var filtered []search.Item
				q := strings.ToLower(strings.TrimSpace(s.SearchQuery))
				for _, it := range allItems {
					if q == "" || strings.Contains(strings.ToLower(it.Title+it.Subtitle), q) {
						filtered = append(filtered, it)
					}
				}
				search.View(c, search.Props{
					Model:         search.Model{Key: "gal-search", Items: filtered, MaxHeight: 180},
					Query:         &s.SearchQuery,
					SelectedIndex: &s.SearchIndex,
					Sound:         s.Sound,
					OnSelect:      func(it search.Item) { s.SearchPicked = it.ID },
					OnClose:       func() { s.SearchClosed = true },
				})
			})

			// 11 Sidebar Nav
			components.Card(c, "sec-11-sidebar", func() {
				components.Text(c, "11 · Sidebar Nav", components.RoleSecondary, components.TextToneMuted)
				ui.Box(c).FillWidth().Height(260).Radius(theme.RadiusControl).Border(theme.BorderHairline, p.Hairline).Clip().Children(func() {
					sidebarnav.View(c, sidebarnav.Props{
						Model: sidebarnav.Model{
							Key: "gal-nav", WorkspaceName: "Sable", WorkspaceHint: "dev",
							ActiveID: s.NavActive, Collapsed: s.NavCollapsed,
							PrimaryAction: "新建对话", FooterLabel: "设置",
							Sections: []sidebarnav.Section{
								{
									ID: "sec-chat", Title: "会话",
									Items: []sidebarnav.NavItem{
										{ID: "chat-1", Label: "UI 迁移计划", Icon: icons.Sparkles, Running: true},
										{ID: "chat-2", Label: "私密 Bot 会话", Icon: icons.Agent, Private: true},
									},
								},
							},
						},
						CollapsedSections: s.NavSections,
						Sound:             s.Sound,
						OnToggleCollapse:  func() { s.NavCollapsed = !s.NavCollapsed },
						OnSearch:          func() {},
						OnPrimaryAction:   func() {},
						OnSelect:          func(it sidebarnav.NavItem) { s.NavActive = it.ID },
						OnFooterClick:     func() {},
					})
				})
			})

			// 12 Insight Cards
			components.Card(c, "sec-12-insight", func() {
				components.Text(c, "12 · Insight Cards", components.RoleSecondary, components.TextToneMuted)
				insight.View(c, insight.Props{
					Model: insight.Model{
						Key: "gal-insight", Header: "用量洞察",
						Cards: []insight.Card{
							{
								ID: "i1", Title: "近 7 日 Token 消耗", Metric: "1.42M", Delta: "-12%", DeltaPositive: true,
								Summary: "缓存命中率提升带来单轮输入成本下降。",
								Series: []insight.DataPoint{
									{Label: "周一", Value: 180, Unit: "K"},
									{Label: "周二", Value: 240, Unit: "K"},
									{Label: "周三", Value: 210, Unit: "K"},
									{Label: "周四", Value: 195, Unit: "K"},
									{Label: "周五", Value: 165, Unit: "K"},
								},
								FollowUpLabel: "查看分模型明细",
							},
							{
								ID: "i2", Title: "本月汇总开销（仅汇总无序列）", Metric: "$14.80",
								Summary: "当前仅含聚合总额，不虚构趋势曲线。",
							},
						},
					},
					PageIndex:     &s.InsightPage,
					SelectedPoint: &s.InsightPoint,
					Sound:         s.Sound,
					OnFollowUp:    func(insight.Card) {},
				})
			})

			// 13 Fine-tune Card
			components.Card(c, "sec-13-finetune", func() {
				components.Text(c, "13 · Fine-tune Card (Fixture Contract)", components.RoleSecondary, components.TextToneMuted)
				finetune.View(c, finetune.Props{
					Model: finetune.Model{
						Key: "gal-fine", Dirty: s.FineDirty,
						KindOptions: []components.SelectOption{
							{Value: "card", Label: "Card 卡片"},
							{Value: "pill", Label: "Pill 胶囊"},
						},
					},
					Values:   &s.FineValues,
					Sound:    s.Sound,
					OnChange: func(finetune.Values) { s.FineDirty = true },
					OnCancel: func() { s.FineDirty = false },
					OnApply:  func(finetune.Values) { s.FineApplied = true; s.FineDirty = false },
				})
			})

			// 14 Selection Actions
			components.Card(c, "sec-14-selection", func() {
				components.Text(c, "14 · Selection Actions (Fixture Contract)", components.RoleSecondary, components.TextToneMuted)
				bizsel.View(c, bizsel.Props{
					Model: bizsel.Model{
						Key:          "gal-sel",
						SelectedText: "所有颜色必须经过 theme.PaletteFor 解析，不得写死。",
						ProposedText: s.SelProposed,
					},
					CustomPrompt: &s.SelCustom,
					Sound:        s.Sound,
					OnAction: func(id string) {
						s.SelProposed = "【" + id + " 预览】所有颜色均经 theme.PaletteFor 统一解析，禁止硬编码。"
					},
					OnSubmitCustom: func(inst string) {
						s.SelProposed = "【自定义预览】" + inst
					},
					OnApply:   func(prop string) { s.SelApplied = prop; s.SelProposed = "" },
					OnDiscard: func() { s.SelProposed = "" },
					OnClose:   func() { s.SelClosed = true },
				})
			})

			// 15 Code Block (Code / Diff)
			components.Card(c, "sec-15-codeblock", func() {
				components.Text(c, "15 · Code Block (Code / Diff)", components.RoleSecondary, components.TextToneMuted)
				codeblock.View(c, codeblock.Props{
					Model: codeblock.Model{
						Key: "gal-cb", Filename: "palette.go", Language: "go",
						Mode: s.CodeMode, Source: sampleCode, Unified: sampleDiff,
						AllowSwitch: true, ShowCopy: true,
					},
					Sound:        s.Sound,
					OnModeChange: func(m codeblock.Mode) { s.CodeMode = m },
					OnCopy:       func(raw string) { s.CopiedCode = raw },
				})
			})

			// 16 Agent Screen (Working / Loading)
			components.Card(c, "sec-16-screen", func() {
				components.Text(c, "16 · Agent Screen (Working / Loading)", components.RoleSecondary, components.TextToneMuted)
				scIdx := int(s.ScreenMode)
				if components.Segmented(c, &scIdx, components.SegmentedOptions{
					Key: "gal-screen-mode", Labels: []string{"Working", "Loading"}, Sound: s.Sound,
				}) {
					s.ScreenMode = agentscreen.Mode(scIdx)
				}
				agentscreen.View(c, agentscreen.Props{
					Model: agentscreen.Model{
						Key: "gal-screen", Mode: s.ScreenMode, Availability: s.ScreenAvail,
						Title: "托管浏览器预览", StatusText: "https://example.local/preview",
						Height: 160,
					},
					ScreenSlot: func() {
						ui.Column(c).Fill().Padding(theme.Space4).Gap(theme.Space2).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
							components.Badge(c, components.BadgeOptions{Text: "真实快照占位（Fixture）", Variant: components.BadgeSecondary, Pill: true})
							components.Text(c, "实际接入时显示 computer_host 或托管浏览器实时画面", components.RoleCaption, components.TextToneMuted)
						})
					},
					Sound:  s.Sound,
					OnOpen: func() { s.ScreenOpened = true },
				})
			})

			// 17 Turn Rail
			components.Card(c, "sec-17-turnrail", func() {
				components.Text(c, "17 · Turn Rail (Proma-inspired Turn Minimap)", components.RoleSecondary, components.TextToneMuted)
				turnrail.View(c, turnrail.Props{
					Model: turnrail.Model{
						Key: "gal-turnrail",
						Turns: []turnrail.Turn{
							{ID: "t1", TurnNumber: 1, MessageIndex: 0, Prompt: "梳理组件目录边界", Detail: "保持 theme ← components ← business ← app 单向依赖。"},
							{ID: "t2", TurnNumber: 2, MessageIndex: 2, Prompt: "核对双主题对比度", Detail: "全部文本与焦点满足 WCAG AA。"},
							{ID: "t3", TurnNumber: 3, MessageIndex: 4, Prompt: "生成离线验证截图", Busy: true},
						},
						ActiveIndex: s.TurnRailActive,
					},
					State: &s.TurnRailState,
					Sound: s.Sound,
					OnJump: func(t turnrail.Turn) {
						if t.TurnNumber > 0 {
							s.TurnRailActive = t.TurnNumber - 1
						}
					},
				})
			})
		})
	})
}
