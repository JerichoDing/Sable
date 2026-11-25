// 设置·数据 tab 的附加目录管理（PP-04 Task 5）：列出授权目录、
// TextInput 添加（绝对路径 + 存在性校验 + ~ 展开去重）、逐行移除；
// 保存进 settings.AttachedDirs，新会话生效。
//
// 状态矩阵：添加 default/hover/press/focus/disabled（空或非法路径）；
// 移除 default/hover/press/focus；目录行仅展示，不伪装成可点击按钮。
package app

import (
	"fmt"
	"os"
	"strings"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/components"
	"mygo-pilot/internal/services/settings"
	"mygo-pilot/internal/theme"
)

// attachedDirDraft 是添加输入框的草稿（设置弹窗生命周期内保留）。
var attachedDirDraft string

// isDir 报告路径存在且为目录。
func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

// attachedDirsRows 画附加目录分区（数据 tab）。
func (a *App) attachedDirsRows(c *ui.Context) {
	dirs := a.attachedDirs()
	ui.Column(c).Gap(theme.Space2).Children(func() {
		ui.Text(c, "Agent 会话可访问的附加目录（新会话生效）。").
			FontSize(theme.FontCaption).TextColor(a.pal.Muted)
		for i, d := range dirs {
			idx, dir := i, d
			row := ui.Row(c.Key("attached-dir-row-"+dir)).FillWidth().
				Padding(theme.Space2, theme.Space3).Radius(theme.RadiusInput).
				AlignItems(ui.Center).Gap(theme.Space2).Label("attached-dir-path-" + dir)
			row.Children(func() {
				ui.Text(c, dir).FontSize(theme.FontBody).TextColor(a.pal.Text).
					SingleLine().Ellipsis("…").Tooltip(dir).Basis(0).Grow(1).MinWidth(0)
				rm := ui.ButtonBase(c.Key("attached-dir-remove-" + itoa(idx))).
					Height(theme.ControlHeightPill).PaddingX(theme.Space3).
					Radius(theme.RadiusInput).AlignItems(ui.Center).Shrink(0).Label("移除授权目录 " + dir)
				listRowFeedback(c, rm, a.pal, false)
				rm.Children(func() {
					ui.Text(c, "移除").FontSize(theme.FontCaption).TextColor(a.pal.Muted)
				})
				if rm.Clicked() {
					a.removeAttachedDir(idx)
				}
			})
		}
		// 添加行：输入 + 按钮。
		ui.Row(c).Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
			a.settingsInput(c, &attachedDirDraft, "attached-dir-input", "绝对路径，如 ~/Documents/项目资料", false).Label("授权目录路径").Basis(0).Grow(1)
			path := strings.TrimSpace(attachedDirDraft)
			valid := path != "" && isDir(expandHome(path))
			add := ui.ButtonBase(c.Key("attached-dir-add")).Height(theme.ControlHeightPill).
				PaddingX(theme.Space4).Radius(theme.RadiusInput).
				AlignItems(ui.Center).Shrink(0).Label("添加授权目录").Disabled(!valid)
			bg := a.pal.Surface
			color := a.pal.Muted
			if valid {
				bg, color = a.pal.Accent, a.pal.OnAccent
			}
			if valid && add.Hovered() {
				bg = a.pal.AccentHover
			}
			add.Background(components.ColorFade(c, add, "add-bg", bg))
			if !valid {
				add.Opacity(0.5)
			}
			if !c.Preferences().ReduceMotion {
				pose := ui.Pose{}
				if valid && add.Pressed() {
					pose.Scale = theme.PressScalePill
				}
				add.AnimatePose(pose, ui.Snappy)
			}
			add.Children(func() {
				ui.Text(c, "添加").FontSize(theme.FontSecondary).FontWeight(theme.WeightLabel).
					TextColor(color).SingleLine()
			})
			if valid && add.Clicked() {
				if a.addAttachedDir(path) {
					attachedDirDraft = ""
				}
			}
		})
		a.settingsFeedbackNote(c, "attached")
		if len(dirs) == 0 {
			ui.Text(c, "（暂无附加目录——仅项目根可访问）").
				FontSize(theme.FontCaption).TextColor(a.pal.Muted)
		}
	})
}

// attachedDirs 读当前设置（nil 安全）。
func (a *App) attachedDirs() []string {
	if a.settingsStore == nil {
		return nil
	}
	s, err := a.settingsStore.Load()
	if err != nil {
		return nil
	}
	return s.AttachedDirs
}

// expandHome 展开 ~ 前缀（输入容错）。
func expandHome(p string) string {
	if len(p) >= 2 && p[:2] == "~/" {
		home, _ := os.UserHomeDir()
		return home + p[1:]
	}
	return p
}

// addAttachedDir 校验并保存一个附加目录。
func (a *App) addAttachedDir(raw string) bool {
	if a.settingsStore == nil {
		a.setSettingsFeedback("attached", "设置存储尚未就绪", true)
		return false
	}
	home, _ := os.UserHomeDir()
	dirs, err := settings.NormalizeAttachedDirs([]string{raw}, home)
	if err != nil || len(dirs) == 0 {
		a.setSettingsFeedback("attached", "请输入有效的绝对目录路径", true)
		return false
	}
	if !isDir(dirs[0]) {
		a.setSettingsFeedback("attached", "目录不存在或不是文件夹", true)
		return false
	}
	s, err := a.settingsStore.Load()
	if err == nil {
		s.AttachedDirs, err = settings.NormalizeAttachedDirs(append(s.AttachedDirs, dirs[0]), home)
		if err == nil {
			err = a.settingsStore.Save(s)
		}
	}
	if err != nil {
		a.setSettingsFeedback("attached", "添加目录失败："+err.Error(), true)
		return false
	}
	a.setSettingsFeedback("attached", "已保存；新会话生效", false)
	return true
}

// removeAttachedDir 移除第 i 个附加目录。
func (a *App) removeAttachedDir(i int) {
	if a.settingsStore == nil {
		return
	}
	s, err := a.settingsStore.Load()
	if err != nil {
		a.setSettingsFeedback("attached", "读取设置失败："+err.Error(), true)
		return
	}
	if i < 0 || i >= len(s.AttachedDirs) {
		return
	}
	s.AttachedDirs = append(s.AttachedDirs[:i], s.AttachedDirs[i+1:]...)
	if err := a.settingsStore.Save(s); err != nil {
		a.setSettingsFeedback("attached", fmt.Sprintf("移除目录失败：%v", err), true)
		return
	}
	a.setSettingsFeedback("attached", "已移除；新会话生效", false)
}
