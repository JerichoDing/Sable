package app

import (
	"fmt"
	"os"

	"github.com/egoist/mygo/ui"

	"sable/internal/services/connectors"
	"sable/internal/theme"
)

type connectorImportState struct {
	active, scanned, loading bool
	epoch                    uint64
	result                   connectors.ScanResult
	picked                   map[string]bool
}

func (a *App) scanConnectorImports() {
	state := &a.connectorImport
	if state.loading {
		return
	}
	state.loading = true
	state.epoch++
	epoch := state.epoch
	home, err := os.UserHomeDir()
	if err != nil {
		a.finishConnectorImportScan(epoch, connectors.ScanResult{Warnings: []string{"无法定位用户配置目录"}})
		return
	}
	sources := connectors.LocalSources(home, a.projectRoot)
	a.runCapabilityWork(func() {
		result := connectors.Scan(sources)
		a.onMain(func() { a.finishConnectorImportScan(epoch, result) })
	})
}
func (a *App) finishConnectorImportScan(epoch uint64, result connectors.ScanResult) {
	state := &a.connectorImport
	if state.epoch != epoch {
		return
	}
	state.loading = false
	state.scanned = true
	state.result = result
	if state.picked == nil {
		state.picked = map[string]bool{}
	}
	valid := map[string]bool{}
	for _, item := range result.Items {
		if item.Problem == "" && state.picked[item.ID] {
			valid[item.ID] = true
		}
	}
	state.picked = valid
	a.invalidate()
}

// Import row states: unselected/selected native switch, unreadable definition
// disabled with reason, scanning and writing disabled, empty/error and retry.
// No server is launched until the user selects entries and clicks Import.
func (a *App) connectorImportForm(c *ui.Context) {
	state := &a.connectorImport
	if state.loading {
		ui.Text(c, "正在扫描…").FontSize(theme.FontSecondary).TextColor(a.pal.Muted)
	} else {
		for _, warning := range state.result.Warnings {
			a.settingsNote(c, warning, a.pal.Danger)
		}
		if len(state.result.Items) == 0 {
			ui.Text(c, "未在 Claude Desktop、Cursor 或 VS Code 的配置中找到 MCP 服务器。").FontSize(theme.FontSecondary).TextColor(a.pal.Muted).Wrap()
		}
		for _, item := range state.result.Items {
			ui.Row(c.Key("import-" + item.ID)).FillWidth().Gap(theme.Space3).AlignItems(ui.Center).Children(func() {
				ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(theme.Space1).Children(func() {
					ui.Text(c, item.Name).FontSize(theme.FontBody).TextColor(a.pal.Text).SingleLine().Ellipsis("…").Tooltip(item.Name)
					hint := item.Source + " · " + item.Summary
					color := a.pal.Muted
					if item.Problem != "" {
						hint = item.Source + " · " + item.Problem
						color = a.pal.Danger
					}
					ui.Text(c, hint).FontSize(theme.FontCaption).TextColor(color).Wrap()
				})
				selected := state.picked[item.ID]
				a.settingsSwitch(c, &selected, "导入连接器："+item.ID, a.mcpBusy || item.Problem != "")
				if selected != state.picked[item.ID] {
					state.picked[item.ID] = selected
				}
			})
		}
	}
	count := 0
	for _, item := range state.result.Items {
		if state.picked[item.ID] && item.Problem == "" {
			count++
		}
	}
	ui.Row(c).FillWidth().Wrap().Gap(theme.Space2).Justify(ui.End).Children(func() {
		rescan := a.settingsAction(c, "mcp-import-rescan", "重新扫描", settingsQuiet, state.loading || a.mcpBusy)
		if a.connectorUI.formFocus && !state.loading && !a.mcpBusy {
			rescan.Focus()
			a.connectorUI.formFocus = false
		}
		if rescan.Clicked() {
			a.scanConnectorImports()
		}
		ui.Box(c).Grow(1)
		if a.settingsAction(c, "mcp-import-cancel", "取消", settingsNeutral, a.mcpBusy).Clicked() {
			a.closeMCPForm()
		}
		if a.settingsAction(c, "mcp-import-confirm", fmt.Sprintf("导入 %d 个", count), settingsNeutral, a.mcpBusy || state.loading || count == 0).Clicked() {
			a.importSelectedConnectors()
		}
	})
}
func (a *App) importSelectedConnectors() {
	if a.mcpBusy || a.connectorImport.loading {
		return
	}
	next, err := connectors.Merge(a.mcpConfig, a.connectorImport.result.Items, a.connectorImport.picked)
	if err != nil {
		a.mcpErr = err.Error()
		return
	}
	if len(next) == len(a.mcpConfig) {
		a.mcpErr = "所选连接器已经存在"
		return
	}
	a.pushMCPConfig(next, func() {
		a.connectorImport = connectorImportState{epoch: a.connectorImport.epoch + 1}
		a.connectorUI.creating = false
		a.connectorUI.editing = ""
		a.connectorUI.refocus = "mcp-custom-add"
	})
}
