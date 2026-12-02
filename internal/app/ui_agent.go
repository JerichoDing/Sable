// Agent 配置页（R-M2.3）：Skills 列表（sidecar 权威扫描：
// ~/.pi/agent/skills 全局 + <projectRoot>/.pi/skills 项目级）+
// MCP 信息区（pi SDK 0.85.1 无内建 MCP，展示说明与 Pilot 侧配置）。
package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"sable/internal/appenv"
	"sable/internal/business"
	"sable/internal/protocol"
	"sable/internal/theme"
)

type skillImportDraft struct {
	source string
	scope  int // 0=global 1=project
	err    string
	busy   bool
}

// agentView 画 Agent 配置页。
func (a *App) agentView(c *ui.Context) {
	a.pal = theme.PaletteFor(c.Theme())
	ui.Scroll(c.Key("agent-page")).Scrollbars(false).Fill().Children(func() {
		ui.Column(c).FillWidth().Padding(topBar(c)+theme.Space5, pagePad, theme.Space5, pagePad).Gap(theme.Space4).Children(func() {
			a.pageHeading(c, "Agent", "Skills · MCP · 自动化 · 环境")
			ui.Row(c).Children(func() {
				ui.Box(c).Grow(1)
				a.namedGhostButton(c, "agent-refresh", "刷新", a.skillDraft.busy || a.mcpBusy || a.cliBusy, func() {
					a.loadSkills()
					a.loadMCP()
					a.loadCLIIntegrations()
				})
			})

			a.pageSection(c, "Skills")
			a.skillsSettings(c)

			// MCP。
			a.pageSection(c, "MCP")
			a.mcpSection(c)

			// CLI 探测与能力卡片。
			a.pageSection(c, "CLI 工具集成")
			a.cliSection(c)

			// 环境。
			a.pageSection(c, "环境")
			a.envSection(c)

			// 自动化。
			a.pageSection(c, "自动化")
			a.automationSection(c)

			// 协作子 Agent（PP-06）。
			a.delegationSection(c)
		})
	})
}

// envRow 是环境状态行。
func (a *App) envRow(c *ui.Context, ok bool, label, detail string) {
	render := func() {
		ui.Row(c).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
			color := a.pal.Success
			mark := iconCheck
			if !ok {
				color = a.pal.Danger
				mark = iconClose
			}
			ui.Icon(c, mark).Size(theme.IconBody, theme.IconBody).Shrink(0).TextColor(color)
			ui.Text(c, label).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(a.pal.Text).SingleLine().Shrink(0)
			ui.Spacer(c)
			ui.Text(c, detail).FontSize(theme.FontCaption).TextColor(a.pal.Muted).SingleLine().Ellipsis("…").Tooltip(detail).MinWidth(0)
		})
	}
	if a.settingsGrouped {
		a.settingsGroupedRow(c, render)
	} else {
		render()
	}
}

// envSection 是环境检测区（R-M2.5）：版本与数据目录存在性（渲染不写入探针文件）。
func (a *App) envSection(c *ui.Context) {
	body := func() {
		a.envRow(c, true, "Go 运行时", runtime.Version())

		if cl := a.piClient(); cl != nil {
			h := cl.HelloInfo()
			a.envRow(c, h.ProtocolVersion == protocol.ProtocolVersion,
				"Pi sidecar",
				fmt.Sprintf("v%s · SDK %s · 协议 v%d", h.SidecarVersion, h.PiSDKVersion, h.ProtocolVersion))
		} else {
			a.envRow(c, false, "Pi sidecar", "未连接")
			if a.chat != nil && a.chat.ConnErr() != "" {
				errNote := func() {
					ui.Row(c).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
						a.settingsNote(c, a.chat.ConnErr(), a.pal.Danger).Label("Agent 连接错误").Grow(1).Basis(0).MinWidth(0)
						if a.settingsAction(c, "重试连接 Agent", "重试连接", settingsNeutral, false).Clicked() {
							a.chat.RetryConnect()
						}
					})
				}
				if a.settingsGrouped {
					a.settingsGroupedRow(c, errNote)
				} else {
					errNote()
				}
			}
		}

		a.envRow(c, len(a.channelModels) > 0, "模型渠道",
			fmt.Sprintf("%d 个可用模型", len(a.channelModels)))
		enabledSkills := 0
		for _, sk := range a.agentSkills {
			if skillEnabled(sk) {
				enabledSkills++
			}
		}
		a.envRow(c, true, "Skills", fmt.Sprintf("%d 个已安装 · %d 个已启用", len(a.agentSkills), enabledSkills))

		info, err := os.Stat(piAgentDir())
		a.envRow(c, err == nil && info.IsDir(), "数据目录存在", piAgentDir())
	}
	if a.settingsGrouped {
		body()
	} else {
		ui.Column(c).Gap(theme.Space2).Children(body)
	}
}

// piAgentDir 是 sidecar 数据根（与 sidecar/src/session.ts 一致）。
func piAgentDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(appenv.DataRoot(home), "agent")
}

// The list has its own error: a background refresh must not erase an editor's
// validation error or apply an older projection over a successful mutation.
func (a *App) loadSkills() {
	client := a.piSkillsClient()
	if client == nil || a.skillDraft.busy {
		return
	}
	root := a.projectRoot
	a.skillLoadEpoch++
	epoch := a.skillLoadEpoch
	a.runCapabilityWork(func() {
		res, err := client.ListSkills(context.Background(), root)
		a.onMain(func() {
			if root != a.projectRoot || epoch != a.skillLoadEpoch {
				return
			}
			if err != nil {
				a.skillListErr = err.Error()
				return
			}
			a.agentSkills, a.skillListErr = slices.Clone(res.Skills), ""
		})
	})
}

func skillEnabled(sk protocol.SkillInfo) bool {
	// 老 sidecar 没有 enabled 字段；活动路径仍视为启用。
	return sk.Enabled || !strings.HasSuffix(sk.Path, "SKILL.md.disabled")
}

func skillIDForUI(sk protocol.SkillInfo) string {
	if sk.ID != "" {
		return sk.ID
	}
	return filepath.Base(filepath.Dir(sk.Path))
}

func (a *App) installSkill() {
	if a.skillDraft.busy || a.mcpBusy {
		return
	}
	if a.skillUI.mode == "import" && (a.skillUI.stale || a.skillUI.root != a.projectRoot) {
		a.skillDraft.err = "项目已切换，请重新打开技能表单"
		a.invalidate()
		return
	}
	req, err := business.SkillImportRequest(a.projectRoot, a.skillDraft.source, a.skillDraft.scope == 1)
	if err != nil {
		a.skillDraft.err = err.Error()
		a.invalidate()
		return
	}
	client := a.piSkillsClient()
	if client == nil {
		a.skillDraft.err = "sidecar 未连接"
		a.invalidate()
		return
	}
	finish := a.startSkillWrite()
	if finish == nil {
		return
	}
	epoch := a.skillUI.epoch
	a.runCapabilityWork(func() {
		_, err := client.InstallSkill(context.Background(), req)
		a.onMain(func() {
			if finish(err) {
				a.finishSkillInstall(epoch, req.ProjectRoot, err)
			}
		})
	})
}

func (a *App) finishSkillInstall(epoch uint64, root string, err error) {
	if a.skillUI.epoch != epoch || a.projectRoot != root {
		return
	}
	a.skillDraft.busy = false
	if err != nil {
		a.skillDraft.err = err.Error()
	} else {
		a.skillDraft.source, a.skillDraft.err = "", ""
		a.closeSkill()
		a.loadSkills()
	}
	a.invalidate()
}

func (a *App) toggleSkill(sk protocol.SkillInfo, enabled bool) {
	client := a.piSkillsClient()
	if a.skillDraft.busy || a.mcpBusy {
		return
	}
	if client == nil {
		a.skillDraft.err = "sidecar 未连接"
		a.invalidate()
		return
	}
	finish := a.startSkillWrite()
	if finish == nil {
		return
	}
	req := protocol.SetSkillEnabledRequest{ProjectRoot: a.projectRoot, ID: skillIDForUI(sk), Scope: sk.Source, Enabled: enabled}
	a.runCapabilityWork(func() {
		_, err := client.SetSkillEnabled(context.Background(), req)
		a.onMain(func() {
			if !finish(err) {
				return
			}
			if err != nil {
				a.skillDraft.err = err.Error()
				return
			}
			a.loadSkills()
		})
	})
}

// piSkillsClient 是 Agent 页依赖的 sidecar 能力（chat.PI 统一面）。
func (a *App) piSkillsClient() piClientRef {
	return a.piClient()
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func orDefault2(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
