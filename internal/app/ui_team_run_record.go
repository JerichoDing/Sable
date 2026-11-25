package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"sable/internal/protocol"
	"sable/internal/team"
	"sable/internal/theme"
)

const teamRecordPageSize = 20

func recordedTeamRun(state string) bool {
	return state == "succeeded" || state == "failed" || state == "cancelled" || state == "abandoned"
}

func teamRunActionLabel(state, live string) string {
	if recordedTeamRun(state) {
		return "查看运行记录"
	}
	return live
}

type teamRunPage struct {
	binding                       team.Context
	run                           team.Run
	actor, returnFocus, backLabel string
	result                        protocol.ReadRunResultResponse
	cursor                        team.RunResultCursor
	previous                      []team.RunResultCursor
	// retry is the request that last failed. It is kept apart from the
	// visible page so 重新读取 continues where the reader was going, not
	// back to the last page that succeeded.
	retry           *teamRunRequest
	loading, loaded bool
	err             string
}

// Detail reads own their busy state. Leaving a page remains possible, and a
// late completion updates only that page object, never the active route.
func (a *App) teamDetailRead(read func(context.Context) func()) {
	job := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		publish := read(ctx)
		a.onMain(func() { publish(); a.invalidate() })
	}
	if a.teamUI.work != nil {
		a.teamUI.work(job)
	} else {
		go job()
	}
}

func (a *App) openTeamRunRecord(b team.Context, r team.Run, focus string) {
	a.pushTeamRoute()
	p := &teamRunPage{binding: b, run: r, actor: a.teamUI.actor, returnFocus: focus, backLabel: a.teamRecordParentLabel()}
	a.teamUI.runPage = p
	if !a.teamDetailVisible() {
		a.nav = "team"
	}
	a.loadTeamRunRecord(p, team.RunResultCursor{}, nil)
}

type teamRunRequest struct {
	cursor   team.RunResultCursor
	previous []team.RunResultCursor
}

func (a *App) loadTeamRunRecord(p *teamRunPage, cursor team.RunResultCursor, previous []team.RunResultCursor) {
	if p.loading {
		return
	}
	p.loading, p.loaded, p.err = true, false, ""
	p.result = protocol.ReadRunResultResponse{}
	previous = append([]team.RunResultCursor(nil), previous...)
	scroll := a.teamPageScroll("run-record-" + p.run.ID)
	a.teamDetailRead(func(ctx context.Context) func() {
		var result protocol.ReadRunResultResponse
		_, host, err := a.teamRuntime.Snapshot()
		if p.run.State == "abandoned" {
			err = fmt.Errorf("本次运行已人工结束，结果未经确认，无法读取确定的回复。")
		}
		if err == nil && host == nil {
			err = fmt.Errorf("团队运行服务未连接，请连接后重新读取。")
		}
		if err == nil {
			result, err = host.ReadRunResultPage(ctx, p.binding.Team, p.actor, p.run.ID, cursor, teamRecordPageSize, true)
		}
		_, current, currentErr := a.teamRuntime.Snapshot()
		if err == nil && (currentErr != nil || current != host) {
			err = fmt.Errorf("连接已变化，请重新读取运行记录。")
		}
		return func() {
			p.loading = false
			if err != nil {
				p.retry = &teamRunRequest{cursor, previous}
				p.err = teamMessage(err)
				if errors.Is(err, team.ErrConflict) {
					p.err = "运行记录未通过一致性核验，请重新读取。"
				}
				return
			}
			p.result, p.cursor, p.previous, p.loaded, p.retry = result, cursor, previous, true, nil
			scroll.Y = 0
		}
	})
}

// State matrix: native default/hover/press/focus; loading disables repeated
// reads and pagination, but Back stays reachable. Errors clear stale replies;
// empty is explicit. This page cannot send, stop, resume or replace a live Run.
func (a *App) teamRunView(c *ui.Context, p *teamRunPage) {
	back := func() { a.popTeamRoute(); a.teamUI.recordFocus = p.returnFocus }
	a.teamSubpage(c, "run-record-"+p.run.ID, "历史运行记录", func() {
		a.teamSubpageHeader(c, team.Bot{Team: p.binding.Team, ID: p.binding.Bot, Name: p.binding.Name}, "运行记录", func() {
			if a.settingsAction(c, "run-record-back", p.backLabel, settingsNeutral, false).Clicked() {
				back()
			}
			if a.settingsAction(c, "run-record-refresh", "重新读取", settingsNeutral, p.loading).Clicked() {
				if r := p.retry; r != nil {
					a.loadTeamRunRecord(p, r.cursor, r.previous)
				} else {
					a.loadTeamRunRecord(p, p.cursor, p.previous)
				}
			}
			button := a.settingsAction(c, "run-record-current", "打开当前会话", settingsNeutral, a.teamUI.busy || a.sessionManager == nil)
			a.teamRecordRefocus("run-record-current", button)
			if button.Clicked() {
				a.openGroupDelivery(team.GroupDelivery{Team: p.binding.Team, Context: p.binding.ID}, "run-record-current")
			}
		})
		ui.Row(c).FillWidth().Gap(theme.Space2).Wrap().Children(func() {
			if a.settingsAction(c, "run-record-previous", "上一页", settingsNeutral, p.loading || len(p.previous) == 0).Clicked() {
				n := len(p.previous) - 1
				a.loadTeamRunRecord(p, p.previous[n], p.previous[:n])
			}
			if a.settingsAction(c, "run-record-next", "下一页", settingsNeutral, p.loading || !p.loaded || p.result.NextOffset < 0).Clicked() {
				next := team.RunResultCursor{Offset: p.result.NextOffset, Text: p.result.NextTextOffset}
				a.loadTeamRunRecord(p, next, append(append([]team.RunResultCursor(nil), p.previous...), p.cursor))
			}
		})
	}, func() {
		a.settingsNote(c, "本次运行 · "+teamRunLabel(p.run.State), a.pal.Text)
		ui.Text(c, p.run.ID).FontSize(theme.FontCaption).TextColor(a.pal.Muted).Wrap().Selectable()
		if a.teamUI.err != "" {
			a.settingsNote(c, a.teamUI.err, a.pal.Danger)
		}
		switch {
		case p.loading:
			a.settingsNote(c, "正在读取本次运行的回复…", a.pal.Muted)
		case p.err != "":
			a.settingsNote(c, p.err, a.pal.Danger).Label("运行记录读取错误")
		case p.loaded && len(p.result.Messages) == 0:
			a.settingsNote(c, "本次运行没有已保存的回复。", a.pal.Muted)
		case p.loaded:
			a.settingsNote(c, teamRunPageSummary(p.cursor.Offset, p.result), a.pal.Muted)
			for _, message := range p.result.Messages {
				ui.Column(c.Key(message.EntryID)).FillWidth().Padding(theme.Space3).Radius(theme.RadiusCard).Background(a.pal.Card).Border(theme.BorderHairline, a.pal.Hairline).Children(func() {
					if strings.TrimSpace(message.Text) == "" {
						a.settingsNote(c, "这条回复没有文本内容。", a.pal.Muted)
					} else {
						ui.Text(c, message.Text).FontSize(theme.FontBody).TextColor(a.pal.Text).Wrap().Selectable()
					}
					if message.Partial {
						a.settingsNote(c, "这条回复较长，剩余内容见下一页。", a.pal.Muted)
					}
				})
			}
		}
	}, back)
}

// teamRunPageSummary names the visible range; a long reply split across
// pages says which part of it is shown.
func teamRunPageSummary(offset int, r protocol.ReadRunResultResponse) string {
	n := len(r.Messages)
	text := fmt.Sprintf("第 %d–%d 条，共 %d 条回复", offset+1, offset+n, r.Total)
	if n == 1 {
		text = fmt.Sprintf("第 %d 条，共 %d 条回复", offset+1, r.Total)
	}
	if r.Messages[0].TextOffset > 0 {
		text += fmt.Sprintf("（第 %d 条接上页）", offset+1)
	}
	return text
}
