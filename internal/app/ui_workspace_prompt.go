package app

import (
	"github.com/egoist/mygo/ui"

	"sable/internal/assets"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/theme"
)

// Global tools such as planning and settings also work before a workspace is opened.
func (a *App) workspacePromptTitle() string {
	if a.chat != nil || a.projectRoot != "" {
		return ""
	}
	switch a.nav {
	case "chat":
		return "选择一个文件夹，开始工作"
	case "files":
		return "选择文件夹以浏览文件"
	case "terminal":
		return "选择终端的工作目录"
	case "review":
		return "选择要回顾的工作文件夹"
	case "memory":
		return "选择文件夹以查看项目记忆"
	case "team", "agent":
		return "选择 Agent 的工作文件夹"
	default:
		return ""
	}
}

func (a *App) workspacePrompt(c *ui.Context, title string) {
	ui.Column(c.Key("workspace-prompt")).Fill().Center().Padding(theme.Space6).Gap(theme.Space4).Children(func() {
		assets.Vortex(c, assets.VortexOptions{Size: theme.VortexHeroSize, Label: "Sable"})
		ui.Text(c, title).FontSize(theme.FontPageTitle).FontWeight(theme.WeightMedium).TextColor(a.pal.Text).Wrap()
		components.Button(c, components.ButtonOptions{
			Key: "open-work-folder", Label: "选择文件夹", Icon: icons.Folder,
			Variant: components.VariantPrimary, Disabled: a.workspacePicking,
			Sound: a.clickAudioService(), OnClick: a.chooseWorkspaceDirectoryAndSwitch,
		})
	})
}
