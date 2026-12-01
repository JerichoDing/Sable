package app

import (
	"context"
	"fmt"
	"time"

	"sable/internal/appenv"
	"sable/internal/chat"
	"sable/internal/messagelink"
	"sable/internal/protocol"
	"sable/internal/team"
)

type pendingMessageLink struct {
	location   messagelink.Location
	origin     teamNavigationOrigin
	generation uint64
}

type messageLinkDispatch struct {
	generation      uint64
	pending         *pendingMessageLink
	post            func(func())
	registrationErr error
}

func (p *pendingMessageLink) current(a *App) bool {
	current := a.teamNavigationOrigin()
	if p.origin.nav == "team" {
		return current == p.origin
	}
	return current.nav == p.origin.nav && current.chat == p.origin.chat && current.secondary == p.origin.secondary && current.split == p.origin.split
}

func (a *App) visibleMessageLinkTarget(loc messagelink.Location) *chat.Chat {
	// Team contexts always go through the Host's current authorization check.
	if loc.TeamID != "" {
		return nil
	}
	candidates := []*chat.Chat{a.chat}
	if a.split {
		candidates = append(candidates, a.chats[1])
	}
	for _, candidate := range candidates {
		if candidate != nil && !candidate.IsTeam() && candidate.ProjectRoot() == loc.ProjectRoot && candidate.SessionID() == loc.SessionID {
			return candidate
		}
	}
	return nil
}

func (a *App) receiveMessageLink(raw string) {
	a.messageLink.generation++
	a.messageLink.pending = nil
	loc, err := messagelink.Parse(appenv.Current(), raw)
	if err != nil {
		if a.chat != nil {
			a.chat.SetStatusError(err)
		}
		return
	}
	a.messageLink.pending = &pendingMessageLink{location: loc, origin: a.teamNavigationOrigin(), generation: a.messageLink.generation}
	a.dispatchMessageLink()
}

// Resolve against local persisted state before navigating. The link contains no
// actor: team authorization always uses the locally configured Main identity.
func (a *App) dispatchMessageLink() {
	pending := a.messageLink.pending
	if pending == nil || a.sessionManager == nil || a.sessionManager.Client() == nil {
		return
	}
	a.messageLink.pending = nil
	if !pending.current(a) {
		return
	}
	if target := a.visibleMessageLinkTarget(pending.location); target != nil {
		a.showExistingOrManagedSession(target)
		if err := target.LocateMessage(pending.location.EntryID); err != nil {
			target.SetStatusError(err)
		}
		return
	}
	manager, client, runtime := a.sessionManager, a.sessionManager.Client(), a.teamRuntime
	loc, post := pending.location, a.messageLink.post
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var binding team.Context
		var actor string
		var err error
		if loc.TeamID == "" {
			reader, ok := client.(interface {
				ReadSession(context.Context, protocol.ReadSessionRequest) (protocol.ReadSessionResponse, error)
			})
			if !ok {
				err = fmt.Errorf("历史服务未连接")
			} else {
				_, err = reader.ReadSession(ctx, protocol.ReadSessionRequest{ProjectRoot: loc.ProjectRoot, SessionID: loc.SessionID, Limit: 1})
			}
		} else if runtime == nil {
			err = fmt.Errorf("团队服务未连接")
		} else {
			var store *team.Store
			var host *team.Host
			store, host, err = runtime.ForRuntime(client)
			if err == nil {
				var bots []team.Bot
				bots, err = store.Bots(ctx, loc.TeamID)
				if err == nil {
					for _, bot := range bots {
						if bot.Role == "main" {
							actor = bot.ID
							break
						}
					}
					if actor == "" {
						err = fmt.Errorf("未找到团队管理身份")
					}
				}
			}
			if err == nil {
				binding, err = store.ContextBinding(ctx, loc.TeamID, actor, loc.ContextID)
			}
			if err == nil && (binding.ProjectRoot != loc.ProjectRoot || binding.SessionID != loc.SessionID) {
				err = fmt.Errorf("链接与团队会话不匹配")
			}
			if err == nil {
				_, err = host.ReadHistory(ctx, loc.TeamID, actor, loc.ContextID, "", 0, 1)
			}
		}
		apply := func() {
			if a.messageLink.generation != pending.generation || a.sessionManager != manager || !pending.current(a) {
				return
			}
			if manager.Client() != client {
				a.messageLink.pending = pending
				a.dispatchMessageLink()
				return
			}
			if err != nil {
				if a.chat != nil {
					a.chat.SetStatusError(fmt.Errorf("无法打开消息链接：%w", err))
				}
				a.invalidate()
				return
			}
			var target *chat.Chat
			var targetErr error
			if loc.TeamID != "" {
				target, targetErr = manager.InspectTeam(binding, actor)
			} else {
				target = manager.Inspect(loc.ProjectRoot, loc.SessionID)
			}
			if targetErr != nil {
				if a.chat != nil {
					a.chat.SetStatusError(targetErr)
				}
				a.invalidate()
				return
			}
			a.showExistingOrManagedSession(target)
			if a.chat != target && (!a.split || a.chats[1] != target) {
				return
			}
			if targetErr = target.LocateMessage(loc.EntryID); targetErr != nil {
				target.SetStatusError(targetErr)
			}
			a.invalidate()
		}
		if post != nil {
			post(apply)
		} else {
			a.onMain(apply)
		}
	}()
}
