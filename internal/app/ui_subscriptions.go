package app

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"sable/internal/business"
	"sable/internal/protocol"
	"sable/internal/theme"
)

type subscriptionUIState struct {
	submit                business.MutationGuard
	response              protocol.SubscriptionAuthResponse
	busy                  bool
	err, answer, logoutID string
	defaultProvider       string
	epoch                 uint64
	cancel                context.CancelFunc
	openURL               func(string)
	openedURL             string
	autoOpen              bool
}

// State matrix: signed-out/login; pending/progress/prompt/cancel; signed-in/
// model switches/logout confirmation; error/retry. Shared controls own hover,
// press, keyboard focus and disabled appearance; secrets use Password inputs.
func (a *App) subscriptionProviderForm(c *ui.Context, p protocol.SubscriptionInfo) {
	s := &a.subscription
	s.openURL = c.Services().OpenURL
	pending := s.response.Status == "pending" && s.response.ProviderID == p.ID
	status := "使用订阅账号登录"
	if p.LoggedIn {
		status = "已登录 · 使用时自动续期"
	}
	if pending {
		status = "等待浏览器授权"
	}
	a.settingsNote(c, status, a.pal.Muted)
	if p.LoggedIn {
		if a.settingsAction(c, "退出订阅 "+p.ID, "退出登录", settingsNeutral, s.busy || pending || a.channelSaving).Clicked() {
			s.logoutID = p.ID
		}
		if s.logoutID == p.ID {
			a.settingsNote(c, "退出将删除本机登录凭据，后续请求需重新登录。", a.pal.Muted)
			ui.Row(c).Gap(theme.Space2).Children(func() {
				if a.settingsAction(c, "取消退出订阅 "+p.ID, "取消", settingsNeutral, s.busy).Clicked() {
					s.logoutID = ""
				}
				if a.settingsAction(c, "确认退出订阅 "+p.ID, "确认退出", settingsDanger, s.busy).Clicked() {
					a.runSubscription(protocol.SubscriptionAuthRequest{Action: "logout", ProviderID: p.ID})
				}
			})
		}
		open := a.providerExpanded["subscription/"+p.ID]
		if a.settingsAction(c, "管理订阅模型 "+p.ID, "管理模型", settingsQuiet, s.busy || pending).Clicked() {
			open = a.toggleProviderExpanded("subscription/" + p.ID)
		}
		if open {
			for _, m := range p.Models {
				ui.Row(c.Key(m.ID)).FillWidth().Gap(theme.Space3).AlignItems(ui.Center).Children(func() {
					a.modelIdentity(c, m.ID, p.ID, m.Name, m.ID)
					enabled := m.Enabled
					if a.settingsSwitch(c, &enabled, "启用订阅模型 "+p.ID+"/"+m.ID, a.channelSaving || s.busy || pending).Changed() {
						ids := []string{}
						for _, item := range p.Models {
							if (item.ID == m.ID && enabled) || (item.ID != m.ID && item.Enabled) {
								ids = append(ids, item.ID)
							}
						}
						a.changeProvider(protocol.SetModelsConfigRequest{Action: "select-models", ProviderID: p.ID, EnabledModelIDs: &ids})
					}
				})
			}
		}
	} else if !pending {
		if a.settingsAction(c, "登录订阅 "+p.ID, "重新打开登录", settingsNeutral, s.busy).Clicked() {
			a.runSubscription(protocol.SubscriptionAuthRequest{Action: "start", ProviderID: p.ID, LoginMethod: "browser"})
		}
	}
	if s.response.ProviderID == p.ID {
		a.subscriptionProgress(c)
	}
	if !s.busy && p.ID == "openai-codex" && !p.LoggedIn {
		if a.settingsAction(c, "订阅设备码登录", "改用设备码登录", settingsQuiet, false).Clicked() {
			a.runSubscription(protocol.SubscriptionAuthRequest{Action: "start", ProviderID: p.ID, LoginMethod: "device_code"})
		}
	}
	if !s.busy && p.ID == "github-copilot" && !p.LoggedIn {
		if a.settingsAction(c, "订阅企业账号登录", "使用 GitHub Enterprise", settingsQuiet, false).Clicked() {
			a.runSubscription(protocol.SubscriptionAuthRequest{Action: "start", ProviderID: p.ID, LoginMethod: "interactive"})
		}
	}
	if s.err != "" {
		a.settingsNote(c, s.err, a.pal.Danger).Label("订阅操作错误")
	}
}

func subscriptionLoginURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil
}

func (a *App) subscriptionProgress(c *ui.Context) {
	s := &a.subscription
	r := s.response
	if r.Message != "" {
		color := a.pal.Muted
		if r.Status == "error" {
			color = a.pal.Danger
		}
		if r.Status == "success" {
			color = a.pal.Success
		}
		a.settingsNote(c, r.Message, color).Label("订阅登录状态")
	}
	if r.Status != "pending" {
		return
	}
	if r.UserCode != "" {
		ui.Row(c).Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
			a.settingsNote(c, "设备码："+r.UserCode, a.pal.Text).Label("订阅设备码")
			if a.settingsAction(c, "复制订阅设备码", "复制", settingsQuiet, false).Clicked() {
				c.Services().WriteClipboard(r.UserCode)
			}
		})
	}
	if subscriptionLoginURL(r.URL) {
		if a.settingsAction(c, "打开订阅授权页面", "打开浏览器授权", settingsPrimary, s.busy).Clicked() {
			c.Services().OpenURL(r.URL)
		}
	}
	if r.PromptID != "" {
		message := r.PromptMessage
		if r.PromptType == "select" && r.ProviderID == "openai-codex" {
			message = "选择 ChatGPT 登录方式"
		}
		if r.ProviderID == "github-copilot" && r.PromptType == "text" {
			message = "GitHub Enterprise 域名（个人账号留空）"
		}
		if r.PromptType == "manual_code" {
			message = "浏览器未自动返回时，粘贴授权码或回调 URL"
		}
		a.settingsNote(c, message, a.pal.Text)
		if r.PromptType == "select" {
			for _, option := range r.Options {
				title := option.Name
				if r.ProviderID == "openai-codex" {
					if option.ID == "browser" {
						title = "浏览器登录"
					}
					if option.ID == "device_code" {
						title = "设备码登录"
					}
				}
				if a.settingsAction(c, "订阅登录方式 "+option.ID, title, settingsNeutral, s.busy).Clicked() {
					a.answerSubscription(option.ID)
				}
			}
		} else {
			a.settingsField(c, &s.answer, "订阅授权输入", "授权信息", "输入后继续", r.PromptType == "secret" || r.PromptType == "manual_code")
			if a.settingsAction(c, "提交订阅授权", "继续", settingsPrimary, s.busy || (r.PromptType != "text" && strings.TrimSpace(s.answer) == "")).Clicked() {
				a.answerSubscription(s.answer)
			}
		}
	}
	ui.Row(c).Gap(theme.Space2).Children(func() {
		if a.settingsAction(c, "取消订阅登录", "取消登录", settingsNeutral, s.busy).Clicked() {
			a.runSubscription(protocol.SubscriptionAuthRequest{Action: "cancel", ProviderID: r.ProviderID, FlowID: r.FlowID})
		}
		if s.err != "" && a.settingsAction(c, "重试订阅状态", "重试状态", settingsNeutral, s.busy).Clicked() {
			a.runSubscription(protocol.SubscriptionAuthRequest{Action: "status", ProviderID: r.ProviderID, FlowID: r.FlowID})
		}
	})
}
func (a *App) answerSubscription(answer string) {
	r := a.subscription.response
	a.runSubscription(protocol.SubscriptionAuthRequest{Action: "answer", ProviderID: r.ProviderID, FlowID: r.FlowID, PromptID: r.PromptID, Answer: answer})
}

func (a *App) runSubscription(req protocol.SubscriptionAuthRequest) {
	s := &a.subscription
	if s.busy || a.channelSaving {
		return
	}
	if req.Action == "start" {
		s.response = protocol.SubscriptionAuthResponse{ProviderID: req.ProviderID}
		s.answer, s.openedURL, s.autoOpen = "", "", true
	}
	client := a.piClient()
	if client == nil {
		s.err = "sidecar 未连接，请连接后重试。"
		a.invalidate()
		return
	}
	ticket, ok := s.submit.Start(a.projectRoot)
	if !ok {
		return
	}
	if s.cancel != nil {
		s.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.epoch++
	epoch := s.epoch
	s.busy, s.err = true, ""
	a.invalidate()
	go func() {
		defer cancel()
		for {
			callCtx, callCancel := context.WithTimeout(ctx, 20*time.Second)
			res, err := client.SubscriptionAuth(callCtx, req)
			callCancel()
			if ctx.Err() != nil {
				return
			}
			a.onMain(func() {
				if s.epoch != epoch {
					return
				}
				if s.submit.Finish(ticket) {
					s.busy = false
				} // the user may answer/cancel while polling
				if err != nil {
					s.err = err.Error()
					a.invalidate()
					return
				}
				if s.response.PromptID != res.PromptID {
					s.answer = ""
				}
				s.response = res
				a.openSubscriptionAuthorization()
				s.err = ""
				if res.Status != "pending" {
					if res.Status == "success" {
						a.providerConfigurationChanged(res.ProviderID)
						s.defaultProvider = res.ProviderID
					}
					s.answer = ""
					if res.Status == "logged-out" {
						s.logoutID = ""
					}
					if a.channelSaving {
						a.channelRefreshPending = true
					} else {
						a.modelResource.Invalidate()
						a.refreshModels()
					}
				}
				a.invalidate()
			})
			if err != nil || res.Status != "pending" {
				return
			}
			req = protocol.SubscriptionAuthRequest{Action: "status", ProviderID: res.ProviderID, FlowID: res.FlowID}
			timer := time.NewTimer(time.Second)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}()
}

// Stop polling and invalidate queued UI callbacks without reusing a flow epoch.
func (a *App) invalidateSubscription() {
	s := &a.subscription
	if s.cancel != nil {
		s.cancel()
	}
	a.subscription = subscriptionUIState{epoch: s.epoch + 1}
}

// Browser launch is driven by a new SDK auth URL, once per flow, on the UI
// thread. Re-rendering or status polling must never reopen the browser.
func (a *App) openSubscriptionAuthorization() {
	s := &a.subscription
	r := s.response
	if !s.autoOpen || r.Status != "pending" || !subscriptionLoginURL(r.URL) || r.URL == s.openedURL || s.openURL == nil {
		return
	}
	s.openedURL = r.URL
	s.openURL(r.URL)
}
