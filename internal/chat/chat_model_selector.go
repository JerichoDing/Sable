package chat

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"sable/internal/assets"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/protocol"
	"sable/internal/theme"
)

// 布局约束（不是全局控件规格）：360 宽容纳模型名与完整渠道 ID，
// 列表最多 300 高，为最小 580 高窗口保留搜索栏和底部说明的空间。
const modelSelectorWidth, modelSelectorListHeight float32 = 360, 300

// modelSelectorState 只属于当前 Chat，不与并排会话共享搜索或焦点。
type modelSelectorState struct {
	open      bool
	query     string
	highlight string // 完整 ID，不依赖过滤后的索引
	reveal    bool
	chosen    string // OnTextKey 在帧间写入，视图中执行切换
	refocus   bool   // 键盘取消/选择后还给触发器；外部点击不抢回焦点
	anchor    string // header and details share choices but only one owns the popup
}

// SetModelMenu 兼容只有 ID 的调用者；生产入口使用 SetModels 保留显示名。
func (ch *Chat) SetModelMenu(ids []string) {
	models := make([]protocol.ModelInfo, 0, len(ids))
	for _, id := range ids {
		models = append(models, protocol.ModelInfo{ID: id})
	}
	ch.SetModels(models)
}

// SetModels 在 UI 线程注入真实配置；拷贝、去重，避免渠道刷新与菜单共享切片。
func (ch *Chat) SetModels(models []protocol.ModelInfo) {
	ch.modelsLoaded, ch.modelsError = true, ""
	ch.models = make([]protocol.ModelInfo, 0, len(models))
	seen := make(map[string]bool, len(models))
	valid := ch.model == ""
	for _, m := range models {
		if m.ID == "" || seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		if m.Name == "" {
			m.Name = shortModel(m.ID)
		}
		if m.Provider == "" {
			m.Provider, _, _ = strings.Cut(m.ID, "/")
		}
		ch.models = append(ch.models, m)
		valid = valid || m.ID == ch.model
	}
	// 沿用原规则：配置是唯一来源，已删除的选择回到 SDK 默认。
	if !valid && ch.team == nil {
		ch.model = ""
	}
	if !seen[ch.modelSelector.highlight] {
		ch.modelSelector.highlight = ""
	}
	ch.invalidate()
}

// SetModelsStatus injects fetch status without erasing the last successful list.
func (ch *Chat) SetModelsStatus(loading bool, err string) {
	ch.modelsLoaded, ch.modelsError = !loading, err
	ch.invalidate()
}

func (ch *Chat) modelDisplayName() string {
	for _, m := range ch.models {
		if m.ID == ch.model {
			return m.Name
		}
	}
	if ch.model == "" {
		return "选择模型"
	}
	return shortModel(ch.model)
}

// applyModelBinding installs the capabilities of the resolved Agent. A paid
// tier must be selected again when binding a different session or model.
func (ch *Chat) applyModelBinding(res protocol.SessionResponse) {
	model := orDefault(res.ResolvedModel, ch.model)
	sameBinding := ch.sessionModel == model && ch.sessionID == res.SessionID
	previousEffort := ch.thinkingLevel
	if !sameBinding {
		ch.serviceTier = ""
	}
	ch.sessionModel, ch.textOnlyModel = model, res.TextOnlyModel
	ch.modelControls = protocol.ModelControls{}
	ch.thinkingLevel = ""
	if res.ModelControls != nil {
		ch.modelControls = *res.ModelControls
		ch.thinkingLevel = res.ModelControls.ThinkingLevel
		if sameBinding && ch.team != nil && slices.Contains(ch.modelControls.ThinkingLevels, previousEffort) {
			ch.thinkingLevel = previousEffort
		}
	}
	if !slices.Contains(ch.modelControls.ServiceTiers, ch.serviceTier) {
		ch.serviceTier = ""
		if slices.Contains(ch.modelControls.ServiceTiers, "default") {
			ch.serviceTier = "default"
		}
	}
}

func (ch *Chat) turnModelOptions() (thinking, tier string) {
	if ch.team == nil || ch.team.binding.Kind == "direct" && !ch.isQueuedConversation() {
		if len(ch.modelControls.ThinkingLevels) > 1 && slices.Contains(ch.modelControls.ThinkingLevels, ch.thinkingLevel) {
			thinking = ch.thinkingLevel
		}
		tier = ch.serviceTier
	}
	return
}

func (ch *Chat) modelTurnControls(c *ui.Context) {
	levels, tiers := ch.modelControls.ThinkingLevels, ch.modelControls.ServiceTiers
	if len(levels) < 2 && len(tiers) < 2 {
		return
	}
	components.MenuSection(c, "当前会话 · "+ch.sessionModel)
	disabled := ch.history.only || ch.teamBlocked() || ch.isQueuedConversation() || ch.streaming() || ch.runActive || ch.compacting || ch.connecting || ch.preparing || ch.connErr != ""
	choice := func(title string, values []string, labels map[string]string, selected *string) {
		if len(values) < 2 {
			return
		}
		ui.Text(c, title).FontSize(theme.FontCaption).TextColor(ch.pal.Muted)
		names, aria := make([]string, len(values)), make([]string, len(values))
		for i, value := range values {
			names[i] = orDefault(labels[value], value)
			aria[i] = title + " " + names[i]
		}
		index := slices.Index(values, *selected)
		if components.Segmented(c, &index, components.SegmentedOptions{Key: title, Labels: names, AriaLabels: aria, FillWidth: true, Disabled: disabled}) {
			*selected = values[index]
		}
	}
	effortLabels := map[string]string{"off": "关闭", "minimal": "极低", "low": "低", "medium": "中", "high": "高", "xhigh": "极高", "max": "最高"}
	if ch.modelControls.ThinkingToggle {
		for _, level := range levels {
			if level != "off" {
				effortLabels[level] = "开启"
			}
		}
	}
	choice("思考强度", levels, effortLabels, &ch.thinkingLevel)
	choice("服务速度", tiers, map[string]string{"default": "标准", "priority": "优先（用量较高）", "flex": "弹性（较慢）"}, &ch.serviceTier)
}

// matchingModels 先按渠道首次出现的顺序分组，再按名称/渠道/完整 ID 过滤；
// 返回平铺结果，使键盘顺序与分组后的视觉顺序一致。
func matchingModels(models []protocol.ModelInfo, query string) []protocol.ModelInfo {
	query = strings.ToLower(strings.TrimSpace(query))
	groups := make(map[string][]protocol.ModelInfo)
	var providers []string
	for _, m := range models {
		if query != "" && !strings.Contains(strings.ToLower(m.Name), query) &&
			!strings.Contains(strings.ToLower(m.Provider), query) &&
			!strings.Contains(strings.ToLower(m.ID), query) {
			continue
		}
		if _, ok := groups[m.Provider]; !ok {
			providers = append(providers, m.Provider)
		}
		groups[m.Provider] = append(groups[m.Provider], m)
	}
	var out []protocol.ModelInfo
	for _, provider := range providers {
		out = append(out, groups[provider]...)
	}
	return out
}

// modelChip 是 composer 的模型下拉入口（参考 Pilot ModelSelector）。
// 状态矩阵：default=Muted；hover=Hover/ColorFade；press=PressScalePill；
// focus=保留默认环；expanded=Press+箭头旋转；selected=行勾选；
// loading/error/empty 分开反馈；刷新期间保留已有候选，错误提供重试。
func (ch *Chat) modelChip(c *ui.Context) {
	ch.modelChipView(c, false)
}

func (ch *Chat) headerModelChip(c *ui.Context) {
	ch.modelChipView(c, true)
}

func (ch *Chat) modelChipView(c *ui.Context, iconOnly bool) {
	ch.modelPickerView(c, iconOnly, false)
}

func (ch *Chat) modelPickerView(c *ui.Context, iconOnly, wide bool) {
	s, p := &ch.modelSelector, ch.pal
	owner := "header"
	if wide {
		owner = "detail"
	}
	name := ch.modelDisplayName()
	modelID := ch.model
	if ch.sessionModel != "" {
		modelID = ch.sessionModel
		name = shortModel(modelID)
		for _, m := range ch.models {
			if m.ID == modelID {
				name = m.Name
				break
			}
		}
	}
	botControls := ch.team != nil && ch.team.binding.Kind == "direct" && !ch.isQueuedConversation() && (len(ch.modelControls.ThinkingLevels) > 1 || len(ch.modelControls.ServiceTiers) > 1)
	chip := ui.ButtonBase(c.Key("model-chip")).Padding(theme.Space1, theme.Space2).
		Gap(theme.Space1).Radius(theme.RadiusSmall).AlignItems(ui.Center).MinWidth(0).
		Label("模型 " + name).Disabled(ch.history.only || ch.compacting || ch.team != nil && !botControls).Role(ui.RolePopUpButton).Expanded(s.open && s.anchor == owner)
	if iconOnly {
		chip.Size(theme.ControlHeightPill, theme.ControlHeightPill).Shrink(0).Padding(0).Center().
			Radius(theme.RadiusComposer).Border(theme.BorderHairline, p.Hairline).Tooltip("模型 " + name)
	}
	if wide {
		chip.Label("会话模型 "+name).FillWidth().Height(theme.DetailModelHeight).PaddingX(theme.Space3).
			Radius(theme.RadiusInput).Border(theme.BorderHairline, p.Hairline)
	}
	if chip.Clicked() {
		s.open = !s.open || s.anchor != owner
		s.anchor = owner
		if s.open {
			s.query, s.highlight, s.reveal = "", ch.model, true
		}
	}
	if chip.Shortcut(0, ui.KeyDown) || chip.Shortcut(0, ui.KeyUp) {
		s.open, s.query, s.highlight, s.reveal = true, "", ch.model, true
		s.anchor = owner
	}
	bg := ui.Transparent
	if iconOnly || wide {
		bg = p.Card
	}
	if chip.Hovered() {
		bg = p.Hover
	}
	if s.open && s.anchor == owner {
		chip.Background(p.Press)
	} else {
		if chip.Pressed() {
			bg = p.Press
		}
		chip.Background(components.ColorFade(c, chip, "bg", bg))
	}
	if !c.Preferences().ReduceMotion {
		pose := ui.Pose{}
		if chip.Pressed() {
			pose.Scale = theme.PressScalePill
		}
		chip.AnimatePose(pose, ui.Snappy)
	}
	chip.Children(func() {
		if wide {
			provider, _, _ := strings.Cut(modelID, "/")
			for _, m := range ch.models {
				if m.ID == modelID && m.Provider != "" {
					provider = m.Provider
					break
				}
			}
			subtitle := provider
			if ch.thinkingLevel != "" && provider != "" {
				subtitle += " · " + ch.thinkingLevel
			}
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
				ui.Text(c, name).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(p.Text).SingleLine().Ellipsis("…")
				if subtitle != "" {
					ui.Text(c, subtitle).FontSize(theme.FontCaption).TextColor(p.Muted).SingleLine().Ellipsis("…")
				}
			})
			ui.Icon(c, iconChevronDown).Size(theme.Space3, theme.Space3).Shrink(0).TextColor(p.Muted)
			return
		}
		assets.Model(c, modelID, "", theme.IconBody)
		if iconOnly {
			return
		}
		// 触发器最多 200 宽文字：长 ID 不挤走输入栏发送按钮。
		ui.Text(c, name).FontSize(theme.FontCaption).FontWeight(theme.WeightRegular).
			TextColor(p.Muted).SingleLine().Ellipsis("…").MaxWidth(200).MinWidth(0)
		arrow := ui.Icon(c, iconChevronDown).Size(theme.Space3, theme.Space3).TextColor(p.Muted).Shrink(0)
		angle := float32(0)
		if s.open {
			angle = 180
		}
		arrow.Rotate(components.Rotation(c, arrow, "model-chevron", angle))
	})
	if s.anchor != owner {
		return
	}
	if ch.team != nil && !botControls {
		s.open = false
		return
	}
	ui.PopoverBase(c.Key("model-dropdown"), chip, &s.open, func(panel ui.Element) {
		w, _ := c.Size()
		components.StylePopoverPanel(c, panel, -theme.Space1).Width(min(modelSelectorWidth, w-2*theme.Space1)).Margin(theme.Space1, theme.Space1, 0, 0).
			Padding(theme.Space2).Gap(theme.Space2).Label("模型列表")
		if botControls {
			ch.modelTurnControls(c)
			if panel.OverlayShortcut(0, ui.KeyEscape) {
				s.open, s.refocus = false, true
			}
			return
		}
		search := ui.TextInputBase(c.Key("model-search"), &s.query).FillWidth().
			Padding(theme.Space2).Radius(theme.RadiusInput).Background(p.Surface).
			FontSize(theme.FontBody).TextColor(p.Text).Label("搜索模型").
			Placeholder("搜索模型或渠道…").AutoFocus()
		components.ProtectIMEEscape(search)
		search.OnTextKey(ch.modelSearchKey)
		if search.Changed() {
			s.highlight, s.reveal = "", true
		}
		models := matchingModels(ch.models, s.query)
		ch.modelTurnControls(c)
		listHeight := modelSelectorListHeight
		if len(ch.modelControls.ThinkingLevels) > 1 {
			listHeight -= theme.ControlHeightRow + theme.Space4
		}
		if len(ch.modelControls.ServiceTiers) > 1 {
			listHeight -= theme.ControlHeightRow + theme.Space4
		}
		ui.Scroll(c.Key("model-options")).FillWidth().MaxHeight(listHeight).Children(func() {
			if !ch.modelsLoaded || ch.modelsError != "" {
				text := "模型列表尚未就绪，正在等待连接或加载。"
				col := p.Muted
				if ch.modelsError != "" {
					text = "模型加载失败：" + ch.modelsError
					col = p.Danger
				}
				ui.Text(c, text).FontSize(theme.FontSecondary).TextColor(col).Padding(theme.Space3).Wrap()
			} else if len(models) == 0 {
				text := "未找到匹配模型"
				if len(ch.models) == 0 {
					text = "暂无可用模型，请在渠道页配置或刷新。"
				}
				ui.Text(c, text).FontSize(theme.FontSecondary).TextColor(p.Muted).Padding(theme.Space3).Wrap()
			}
			provider := ""
			for i, m := range models {
				if i == 0 || m.Provider != provider {
					provider = m.Provider
					ui.Text(c, provider).FontSize(theme.FontCaption).FontWeight(theme.WeightLabel).
						TextColor(p.Muted).Padding(theme.Space1, theme.Space2).Background(p.Surface).
						FillWidth().SingleLine().Ellipsis("…")
				}
				ch.modelOption(c, search, m)
			}
		})
		ui.Text(c, "切换模型：空会话立即生效，已有消息时用于新会话。").
			FontSize(theme.FontCaption).TextColor(p.Muted)
		if ch.OnRetryModels != nil && ch.modelsError != "" {
			if textAction(c.Key("retry-models"), p, "重试加载模型", "重试加载模型", false, false, false, true).Clicked() {
				ch.OnRetryModels()
			}
		}
		if ch.OnOpenChannels != nil {
			b := ui.ButtonBase(c.Key("model-channels")).FillWidth().Height(theme.ControlHeightRow).
				Radius(theme.RadiusSmall).AlignItems(ui.Center).PaddingX(theme.Space2).Label("管理模型渠道")
			cbg := ui.Transparent
			if b.Pressed() {
				cbg = p.Press
			} else if b.Hovered() {
				cbg = p.Hover
			}
			b.Background(components.ColorFade(c, b, "channels-bg", cbg))
			b.Children(func() {
				ui.Text(c, "管理模型渠道").FontSize(theme.FontSecondary).TextColor(p.AccentInk)
			})
			if b.Clicked() {
				s.open = false
				ch.OnOpenChannels()
			}
		}
		if panel.OverlayShortcut(0, ui.KeyEscape) {
			s.open, s.refocus = false, true
		}
	})
	if s.chosen != "" {
		id := s.chosen
		s.chosen, s.open, s.refocus = "", false, true
		ch.switchModel(id)
	}
	if s.refocus {
		chip.Focus()
		s.refocus = false
	}
}

func (ch *Chat) modelOption(c *ui.Context, search ui.Element, m protocol.ModelInfo) {
	s, p := &ch.modelSelector, ch.pal
	selected, highlighted := m.ID == ch.model, m.ID == s.highlight
	row := ui.ButtonBase(c.Key("model-option-" + m.ID)).FillWidth().Padding(theme.Space2).
		Gap(theme.Space2).Radius(theme.RadiusSmall).AlignItems(ui.Center).
		Label("选择模型 " + m.ID).Checked(selected).KeepFocus()
	bg := ui.Transparent
	if row.Hovered() {
		bg = p.Hover
	}
	if selected || highlighted {
		row.Background(p.Press)
	} else {
		if row.Pressed() {
			bg = p.Press
		}
		row.Background(components.ColorFade(c, row, "bg", bg))
	}
	if highlighted {
		search.ActiveDescendant(row)
	}
	if s.reveal && (highlighted || s.highlight == "") {
		row.ScrollIntoView()
		s.reveal = false
	}
	if !c.Preferences().ReduceMotion {
		pose := ui.Pose{}
		if row.Pressed() {
			pose.Scale = theme.PressScalePill
		}
		row.AnimatePose(pose, ui.Snappy)
	}
	row.Children(func() {
		assets.Model(c, m.ID, m.Provider, theme.AvatarSize)
		ui.Column(c).Grow(1).MinWidth(0).Gap(theme.SpaceHalf).Children(func() {
			ui.Text(c, m.Name).FontSize(theme.FontSecondary).TextColor(p.Text).SingleLine().Ellipsis("…").Tooltip(m.Name)
			ui.Text(c, m.ID).FontSize(theme.FontCaption).TextColor(p.Muted).SingleLine().Ellipsis("…").Tooltip(m.ID)
		})
		ui.Box(c).Size(theme.IconBody, theme.IconBody).Shrink(0).Center().Children(func() {
			if selected {
				ui.Icon(c, icons.Check).Size(theme.IconBody, theme.IconBody).TextColor(p.AccentInk)
			}
		})
	})
	if row.Clicked() {
		s.chosen = m.ID
	}
}

// OnTextKey 在帧间调用，只写状态，不保留或调用上一帧的 Element。
func (ch *Chat) modelSearchKey(k ui.TextKey) bool {
	if k.Mods != 0 || (k.Key != ui.KeyUp && k.Key != ui.KeyDown && k.Key != ui.KeyEnter) {
		return false
	}
	s := &ch.modelSelector
	models := matchingModels(ch.models, k.Text())
	if len(models) == 0 {
		return true // 无匹配时 Enter 不能泄漏给消息输入。
	}
	index := -1
	for i, m := range models {
		if m.ID == s.highlight {
			index = i
			break
		}
	}
	switch k.Key {
	case ui.KeyDown:
		index = (index + 1) % len(models)
	case ui.KeyUp:
		if index <= 0 {
			index = len(models) - 1
		} else {
			index--
		}
	case ui.KeyEnter:
		s.chosen = models[max(index, 0)].ID
		return true
	}
	s.highlight, s.reveal = models[index].ID, true
	return true
}
