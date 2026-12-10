package app

import (
	"context"
	"crypto/rand"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
	"sable/internal/chat"
	"sable/internal/icons"
	"sable/internal/team"
	"sable/internal/theme"
)

type secretAnswerDraft struct {
	value    string
	allowAll bool
	err      string
}

type secretFormState struct {
	open        bool
	editingName string
	name        string
	value       string
	description string
	allowAll    bool
	botIDs      []string
	deleteName  string
	err         string
}

// bootstrapChiefTeam creates a ready-to-use DS-Bot team with a Main Bot named Chief
// in 1 click when no team has been provisioned yet.
func (a *App) bootstrapChiefTeam() {
	u := &a.teamUI
	if u.busy || !u.loaded || u.err != "" || len(u.teams) != 0 || a.teamRuntime == nil {
		return
	}
	root := a.projectRoot
	if strings.TrimSpace(root) == "" {
		a.chooseWorkspaceDirectoryAndSwitch()
		return
	}
	absRoot, err := filepath.Abs(root)
	if err == nil {
		root = absRoot
	}
	origin := a.teamNavigationOrigin()
	teamID := rand.Text()
	chief := team.Bot{
		Team:         teamID,
		ID:           "chief-" + strings.ToLower(rand.Text()[:8]),
		Name:         "Chief",
		Role:         "main",
		RoleTitle:    "团队总控",
		Instructions: "你是团队总控 Chief，负责拆解需求、创建或调度专职 Bot、组织群聊协作并汇总可核验的交付结果。",
		Model:        a.model,
		ProjectRoot:  root,
	}
	a.teamJob(teamID, func(ctx context.Context, s *team.Store) error {
		return s.Provision(ctx, "默认团队", chief)
	}, func() {
		if origin.currentAfterTeamRead(a, teamID) {
			a.openTeamBotFromDirectory(chief)
		}
	})
}

func (a *App) toggleBotPin(b team.Bot) {
	u := &a.teamUI
	if u.busy {
		return
	}
	a.teamJob(b.Team, func(ctx context.Context, s *team.Store) error {
		return s.SetBotFlags(ctx, b.Team, b.ID, !b.Pinned, b.Hidden, b.SectionID)
	}, nil)
}

func (a *App) toggleBotHidden(b team.Bot) {
	u := &a.teamUI
	if u.busy {
		return
	}
	a.teamJob(b.Team, func(ctx context.Context, s *team.Store) error {
		return s.SetBotFlags(ctx, b.Team, b.ID, b.Pinned, !b.Hidden, b.SectionID)
	}, nil)
}

func (a *App) toggleGroupPin(g team.Group) {
	u := &a.teamUI
	if u.busy {
		return
	}
	a.teamJob(g.Team, func(ctx context.Context, s *team.Store) error {
		return s.SetGroupFlags(ctx, g.Team, g.ID, !g.Pinned, g.Hidden, g.SectionID)
	}, nil)
}

func (a *App) toggleGroupHidden(g team.Group) {
	u := &a.teamUI
	if u.busy {
		return
	}
	a.teamJob(g.Team, func(ctx context.Context, s *team.Store) error {
		return s.SetGroupFlags(ctx, g.Team, g.ID, g.Pinned, !g.Hidden, g.SectionID)
	}, nil)
}

func (a *App) archivedTeamItems() []chat.ArchivedTeamItem {
	var out []chat.ArchivedTeamItem
	for _, b := range a.teamUI.bots {
		if !b.Hidden {
			continue
		}
		bot := b
		sub := "Bot"
		if bot.RoleTitle != "" {
			sub += " · " + bot.RoleTitle
		}
		out = append(out, chat.ArchivedTeamItem{
			ID:       "bot-" + bot.ID,
			Title:    bot.Name,
			Subtitle: sub,
			Open:     func() { a.openTeamBotFromDirectory(bot) },
			Restore:  func() { a.toggleBotHidden(bot) },
		})
	}
	for _, g := range a.teamUI.groups {
		if !g.Hidden {
			continue
		}
		grp := g
		out = append(out, chat.ArchivedTeamItem{
			ID:       "group-" + grp.ID,
			Title:    grp.Name,
			Subtitle: fmt.Sprintf("群聊 · %d 位成员", len(grp.Members)),
			Open:     func() { a.openTeamGroup(grp) },
			Restore:  func() { a.toggleGroupHidden(grp) },
		})
	}
	return out
}

func (a *App) secretDraftFor(id string) *secretAnswerDraft {
	if a.secretAnswers == nil {
		a.secretAnswers = make(map[string]*secretAnswerDraft)
	}
	d := a.secretAnswers[id]
	if d == nil {
		d = &secretAnswerDraft{}
		a.secretAnswers[id] = d
	}
	return d
}

// chatSecretPrompts renders inline mygo-music Secret Request cards right above
// the composer when a Bot has requested a secret via request_secret.
func (a *App) chatSecretPrompts(c *ui.Context, ch *chat.Chat) {
	if ch == nil || !ch.IsTeam() || ch.TeamGroupID() != "" {
		return
	}
	teamID, botID := ch.TeamIdentity()
	if teamID == "" || botID == "" || teamID != a.teamUI.teamID {
		return
	}
	var pending []team.SecretRequest
	for _, r := range a.teamUI.secretRequests {
		if r.Team == teamID && r.BotID == botID && r.State == "pending" {
			pending = append(pending, r)
		}
	}
	if len(pending) == 0 {
		return
	}
	existingSecrets := make(map[string]team.SecretMeta, len(a.teamUI.secrets))
	for _, s := range a.teamUI.secrets {
		existingSecrets[s.Name] = s
	}
	p := a.pal
	req := pending[0]
	for _, r := range pending {
		if r.ID == a.activeSecretRequest {
			req = r
			break
		}
	}
	if len(pending) > 1 {
		names := make([]string, len(pending))
		selected := ""
		for i, r := range pending {
			names[i] = fmt.Sprintf("%d · %s", i+1, r.Name)
			if r.ID == req.ID {
				selected = names[i]
			}
		}
		ui.Textf(c, "待处理密钥请求 · %d", len(pending)).FontSize(theme.FontSecondary)
		if ui.Select(c.Key("pending-secret"), &selected, names).Label("选择待处理密钥请求").Changed() {
			for i, name := range names {
				if name == selected {
					req = pending[i]
					break
				}
			}
		}
	}
	a.activeSecretRequest = req.ID
	existing, known := existingSecrets[req.Name]
	hasStored := known && !existing.NeedsEntry
	d := a.secretDraftFor(req.ID)
	ui.Column(c.Key("secret-req-"+req.ID)).FillWidth().MaxWidth(theme.ComposerMaxWidth).
		Padding(theme.Space3).Gap(theme.Space2).Radius(theme.RadiusCard).
		Background(p.Card).Border(theme.BorderHairline, p.AccentBorder).
		Shadow(0, 4, 14, -4, p.ShadowFar).Label("密钥请求卡片 " + req.Name).Children(func() {
		ui.Row(c).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.Key).Size(theme.IconBody, theme.IconBody).TextColor(p.AccentInk).Shrink(0)
			ui.Text(c, fmt.Sprintf("请求密钥 · $PILOT_SECRET_%s", req.Name)).
				FontSize(theme.FontSecondary).FontWeight(theme.WeightLabel).TextColor(p.Text).Grow(1).MinWidth(0).Wrap()

		})
		if req.Purpose != "" {
			ui.Text(c, req.Purpose).FontSize(theme.FontCaption).TextColor(p.Muted).Wrap()
		}
		placeholder := "输入密钥值（保存后自动注入环境变量并脱敏）"
		if hasStored {
			placeholder = "密钥库已存有同名密钥：留空可直接授权，或输入新值覆盖"
		}
		input := a.settingsInput(c, &d.value, "secret-value-"+req.ID, placeholder, a.teamUI.busy)
		input.Password()
		protectIMEEscape(input)
		if a.teamUI.err != "" {
			a.settingsNote(c, a.teamUI.err, p.Danger).Wrap()
		}
		if d.err != "" {
			ui.Text(c, d.err).FontSize(theme.FontCaption).TextColor(p.Danger).Wrap()
		}
		if existing.ScopeAll {
			a.settingsNote(c, "现有权限覆盖全部团队 Bot", p.Muted)
		} else if len(existing.BotIDs) > 0 {
			a.settingsNote(c, fmt.Sprintf("保留已有 %d 位 Bot 的使用权限", len(existing.BotIDs)), p.Muted)
		}
		if hasStored && strings.TrimSpace(d.value) != "" {
			ui.Text(c, "将替换团队密钥 "+req.Name+" 的现有值，后续使用该密钥的 Bot 将使用新值。").Wrap().TextColor(p.Warning)
		}
		ui.Row(c).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Wrap().Children(func() {
			scopeIdx := 0
			if d.allowAll || existing.ScopeAll {
				scopeIdx = 1
			}
			if !existing.ScopeAll && segmented(c.Key("secret-scope-"+req.ID), &scopeIdx, "授权当前 Bot", "全部团队 Bot") {
				d.allowAll = scopeIdx == 1
			}
			ui.Box(c).Grow(1)
			if a.settingsAction(c, "secret-reject-"+req.ID, "拒绝", settingsNeutral, a.teamUI.busy).Clicked() {
				a.resolveSecretPrompt(req, "", false, false, false)
			}
			approveLabel := "保存并授权"
			if hasStored && strings.TrimSpace(d.value) == "" {
				approveLabel = "授权使用现有密钥"
			} else if hasStored {
				approveLabel = "替换密钥并授权"
			}
			if a.settingsAction(c, "secret-approve-"+req.ID, approveLabel, settingsPrimary, a.teamUI.busy || (!hasStored && strings.TrimSpace(d.value) == "")).Clicked() {
				a.resolveSecretPrompt(req, d.value, d.allowAll, true, hasStored)
			}
		})
	})
}

func (a *App) resolveSecretPrompt(req team.SecretRequest, value string, allowAll, approve, hasStored bool) {
	d := a.secretDraftFor(req.ID)
	d.err = ""
	if approve && !hasStored && strings.TrimSpace(value) == "" {
		d.err = "请输入非空密钥值"
		return
	}
	a.teamJob(req.Team, func(ctx context.Context, s *team.Store) error {
		if !approve {
			return s.CancelSecretRequest(ctx, req.Team, req.ID)
		}
		return s.ResolveSecretRequest(ctx, req.Team, req.ID, value, allowAll)
	}, func() {
		delete(a.secretAnswers, req.ID)
		if approve {
			botID := req.BotID
			if allowAll || hasStored && strings.TrimSpace(value) != "" {
				botID = ""
			}
			a.refreshBotSessionsAfterSecretChange(req.Team, botID)
		}
	})
}

func (a *App) refreshBotSessionsAfterSecretChange(teamID, botID string) {
	if a.sessionManager == nil || teamID == "" {
		return
	}
	for _, ch := range a.sessionManager.All() {
		if ch == nil || !ch.IsTeam() {
			continue
		}
		tID, bID := ch.TeamIdentity()
		if tID == teamID && (botID == "" || bID == botID) {
			ch.RefreshTeamEnvironment()
		}
	}
}
