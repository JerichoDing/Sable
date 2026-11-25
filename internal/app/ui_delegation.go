// 委派看板（PP-06 Task 6）：Agent 页内子 Agent 委派列表（状态/结果/
// 停止/全文）。数据源 chat.Delegations() 缓存（delegation-update 事件
// 流维护）；全文缓存与展开态只属于当前 App 的会话身份。
//
// 状态矩阵（delegationStatusColor）：
//
//	pending → Muted（排队中）
//	running → Accent（进行中）
//	completed → Success（绿）
//	failed/stopped/interrupted → Danger（红）
package app

import (
	"context"
	"errors"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/business"
	"mygo-pilot/internal/chat"
	"mygo-pilot/internal/components"
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/theme"
)

// An ID alone is not an identity: a new project/session (or reconnected
// transport) can reuse it. A board instance also distinguishes A → B → A.
type delegationOwner struct {
	chat                                     *chat.Chat
	workspace, project, session, teamContext string
	revision                                 uint64
}

type delegationBoard struct {
	owner   delegationOwner
	client  chat.Client
	results business.DelegationResults
}

func (a *App) delegationBinding() (delegationOwner, chat.Client) {
	o := delegationOwner{chat: a.chat, workspace: a.projectRoot}
	var client chat.Client
	if ch := o.chat; ch != nil {
		o.project, o.session, o.revision, client = ch.SessionBinding()
		o.teamContext = ch.TeamContextID()
	}
	return o, client
}

func (a *App) discardStaleDelegation() {
	if b := a.delegation; b != nil {
		if owner, _ := a.delegationBinding(); owner != b.owner {
			a.delegation = nil
		}
	}
}

func (a *App) currentDelegationBoard() *delegationBoard {
	owner, client := a.delegationBinding()
	if a.delegation == nil || a.delegation.owner != owner {
		a.delegation = &delegationBoard{owner: owner, client: client}
	}
	return a.delegation
}

// delegationSection 是 Agent 页委派看板区。
func (a *App) delegationSection(c *ui.Context) {
	a.pageSection(c, "协作子 Agent")
	var ds []protocol.DelegationInfo
	if a.chat != nil {
		ds = a.chat.Delegations()
	}
	if len(ds) == 0 {
		ui.Text(c, "（无委派——父会话 Agent 经 delegate_* 工具派发）").
			FontSize(theme.FontCaption).TextColor(a.pal.Muted)
		return
	}
	board := a.currentDelegationBoard()
	for i := range ds {
		a.delegationRow(c, board, ds[i])
	}
}

// delegationRow 单条委派卡（Beautiful UI Card + Badge）。
func (a *App) delegationRow(c *ui.Context, board *delegationBoard, d protocol.DelegationInfo) {
	meta := business.DelegationMeta(d.Status)
	dot, badge := a.delegationStyle(meta.Tone)
	components.Box(c.Key("delegation-item-"+d.ID), components.SurfaceOptions{
		Tone:    components.SurfaceToneCard,
		Padding: theme.Space3,
		Gap:     theme.Space1,
	}, func() {
		// 标题行：色点 + 标题 + 角色 + 状态 + 停止按钮。
		ui.Row(c).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(theme.Space2, theme.Space2).Shrink(0).Radius(theme.RadiusPill).
				Background(dot)
			title := d.Title
			if title == "" {
				title = truncate(d.Task, 30)
			}
			ui.Text(c, title).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(a.pal.Text).SingleLine().Ellipsis("…").Tooltip(title).Grow(1).MinWidth(0)
			if d.Role != "" {
				components.Badge(c, components.BadgeOptions{Text: d.Role, Variant: components.BadgeNeutral})
			}
			components.Badge(c, components.BadgeOptions{Text: meta.Text, Variant: badge, Pill: true})
			if meta.CanStop {
				a.namedGhostButton(c, "delegation-stop-"+d.ID, "停止", board.owner.chat == nil, func() {
					// StopDelegationByID snapshots its client and dispatches its own worker.
					if a.currentDelegationBoard() == board {
						board.owner.chat.StopDelegationByID(d.ID)
					}
				})
			}
		})
		// 摘要行。
		if d.ResultPreview != "" || d.Error != "" {
			text := d.ResultPreview
			col := a.pal.Muted
			if d.Error != "" {
				text = "错误：" + d.Error
				col = a.pal.Danger
			}
			ui.Text(c, truncate(text, 120)).FontSize(theme.FontCaption).
				TextColor(col).SingleLine().Ellipsis("…").Tooltip(text)
		}
		// 全文展开（completed）。
		if meta.CanExpand && d.ResultPreview != "" {
			label := "全文"
			if board.results.IsExpanded(d.ID) {
				label = "收起全文"
			}
			a.namedGhostButton(c, "delegation-full-"+d.ID, label, false, func() {
				if a.currentDelegationBoard() == board && board.results.Toggle(d.ID) {
					a.loadDelegationFull(d.ID)
				}
			})
			if board.results.IsExpanded(d.ID) {
				a.delegationFullText(c, d.ID)
			}
		}
	})
}

// delegationFullText 全文区（异步拉取后渲染）。
func (a *App) delegationFullText(c *ui.Context, id string) {
	txt := a.delegationFullTextFor(id)
	components.Inset(c, "delegation-result-"+id, func() {
		ui.Scroll(c).MaxHeight(240).Children(func() {
			ui.Text(c, txt).FontSize(theme.FontCaption).TextColor(a.pal.Text).Selectable()
		})
	})
}

// Map semantic tones to both visual encodings in one place.
func (a *App) delegationStyle(tone business.DelegationTone) (ui.Color, components.BadgeVariant) {
	switch tone {
	case business.DelegationSuccess:
		return a.pal.Success, components.BadgeSuccess
	case business.DelegationAccent:
		return a.pal.Accent, components.BadgeAccent
	case business.DelegationDanger:
		return a.pal.Danger, components.BadgeDanger
	default:
		return a.pal.Muted, components.BadgeNeutral
	}
}

func (a *App) delegationStatusColor(status string) ui.Color {
	color, _ := a.delegationStyle(business.DelegationMeta(status).Tone)
	return color
}

func (a *App) loadDelegationFull(id string) {
	if job := a.delegationFullJob(id); job != nil {
		go job()
	}
}

// Capture the owner before dispatch. The worker must not look up a.chat after
// the user switches conversations. Only the UI thread can publish a result.
func (a *App) delegationFullJob(id string) func() {
	b := a.currentDelegationBoard()
	ticket, ok := b.results.Start(id)
	if !ok {
		return nil
	}
	if b.owner.chat == nil {
		b.results.Finish(ticket, "", errors.New("sidecar 未连接"))
		return nil
	}
	client := b.client
	return func() {
		// Bind the RPC to its original transport as well as binding the reply
		// to its board. Preserve Chat.GetDelegationFull's empty/nil result when
		// the chat exists but does not yet have a client.
		var result protocol.GetDelegationResultsResponse
		var err error
		if client != nil {
			result, err = client.GetDelegationResults(context.Background(), protocol.GetDelegationResultsRequest{ID: id, Full: true})
		}
		a.onMain(func() {
			a.discardStaleDelegation()
			// Ticket identity rejects a replaced board even when the ID is
			// reused; the worker need not retain that board's cached full texts.
			if current := a.delegation; current != nil {
				current.results.Finish(ticket, result.FullText, err)
			}
		})
	}
}

// Empty success is distinct from loading. Closing/reopening retries errors.
func (a *App) delegationFullTextFor(id string) string {
	return a.currentDelegationBoard().results.Text(id)
}
