package app

import (
	"slices"

	"github.com/egoist/mygo/ui"
)

type settingResult struct {
	tab   settingsNavItem
	label string
}

func (r settingResult) caption() string {
	if r.label == "" {
		return r.tab.label
	}
	return r.tab.label + " › " + r.label
}

const enterPreference = "回车发送消息"
const volumePreference = "提醒音量"

func (a *App) findSettings(query string) []settingResult {
	if query == "" {
		return nil
	}
	rows := map[string][]string{
		"general":    {"默认模型", enterPreference, volumePreference, "界面点击音效", "任务结束声音", "成功提醒", "失败提醒", "开机自启"},
		"appearance": {"主题", "强调色", "气泡宽度", "消息布局", "显示工具调用", "显示思考过程", "字号大小", "会话角色"},
		"data":       {"会话数据（Sable）", "应用设置"},
		"im":         {"消息渠道", "工作区工具"},
		"advanced":   {"Agent 连接状态"}, "about": {"当前版本", "应用更新"},
	}
	if a.messageStyle != "bubble" {
		rows["appearance"] = append(rows["appearance"], "正文宽度")
	}
	if a.fontOptionsOpen {
		rows["appearance"] = append(rows["appearance"], "正文字体", "代码字体", "终端字体", "代码字号", "终端字号")
	}
	if a.chat != nil && a.chat.SessionID() != "" {
		rows["advanced"] = append(rows["advanced"], "当前会话调用日志")
	}
	if a.memoryPrefs.loaded {
		rows["general"] = append(rows["general"], "随对话更新项目记忆", "自动召回相关记忆", "全局画像容量", "项目索引容量")
	} else {
		rows["general"] = append(rows["general"], "记忆偏好")
	}
	if a.settingsSeenTab != "" {
		for _, label := range a.settingsSeenRows {
			if !slices.Contains(rows[a.settingsSeenTab], label) {
				rows[a.settingsSeenTab] = append(rows[a.settingsSeenTab], label)
			}
		}
	}
	var hits, categories []settingResult
	for _, tab := range settingsNavTabs {
		for _, label := range rows[tab.id] {
			if settingsMatch(query, label) {
				hits = append(hits, settingResult{tab, label})
			}
		}
		if settingsMatch(query, tab.label, tab.keywords, tab.id) {
			categories = append(categories, settingResult{tab, ""})
		}
	}
	return append(hits, categories...)
}
func (a *App) openSettingResult(r settingResult) {
	a.settingsTab, a.settingsQuery, a.settingsJump = r.tab.id, "", r.label
	a.ensureSettingsTabLoaded(r.tab.id)
	a.invalidate()
}
func (a *App) focusSetting(label string, el ui.Element) ui.Element {
	if label == a.settingsJump && label != "" {
		el.Focus().ScrollIntoView()
		a.settingsJump = ""
	}
	return el
}

func (a *App) indexSettingsRow(label string) {
	if a.renderingSettingsDialog && a.settingsSeenTab == a.settingsTab && a.settingsQuery == "" && !a.providerFormOpen && !a.connectorUI.creating {
		a.settingsSeenRows = append(a.settingsSeenRows, label)
	}
}
