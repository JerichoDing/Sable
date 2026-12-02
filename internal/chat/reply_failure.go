package chat

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
	"sable/internal/components"
	"sable/internal/protocol"
	"sable/internal/theme"
)

type retryConfiguration struct {
	model, thinking, tier string
	plan, fullAccess      bool
}

func (ch *Chat) retryConfig() retryConfiguration {
	thinking, tier := ch.turnModelOptions()
	return retryConfiguration{ch.currentModelID(), thinking, tier, ch.planMode, ch.fullAccess}
}
func (c retryConfiguration) String() string {
	mode := "自动"
	if c.plan {
		mode = "计划模式"
	} else if c.fullAccess {
		mode = "完全访问"
	}
	return strings.Join([]string{c.model, orDefault(c.thinking, "默认档位"), orDefault(c.tier, "默认服务等级"), mode}, " · ")
}

type promptContext struct {
	project, planning string
	extraDirs         []string
	vault             *protocol.VaultUserContext
}
type replyFailure struct {
	retryAt                              time.Time
	config                               retryConfiguration
	user                                 *message
	reason, category, model, run         string
	expanded, historyExpanded, recovered bool
}

// Provider bodies can contain credentials in arbitrary formats. Only emit
// locally generated categories and identifiers in user-visible diagnostics.
func classifyReplyError(raw string) (string, string) {
	s := strings.ToLower(raw)
	switch {
	case strings.Contains(s, "quota") || strings.Contains(s, "billing") || strings.Contains(s, "402"):
		return "额度不足", "请检查服务商额度，或选择其他模型。"
	case strings.Contains(s, "context length") || strings.Contains(s, "context window") || strings.Contains(s, "too many tokens"):
		return "上下文过长", "请减少附件、缩短消息，或选择上下文更长的模型。"
	case strings.Contains(s, "directory unavailable") || strings.Contains(s, "enoent"):
		return "目录不可访问", "请检查原项目目录及读取权限后重试。"
	case strings.Contains(s, "service unavailable") || strings.Contains(s, "server error"):
		return "服务异常", "模型服务暂时不可用，请稍后重试或选择模型。"
	case strings.Contains(s, "401") || strings.Contains(s, "unauthorized") || strings.Contains(s, "api key") || strings.Contains(s, "authentication"):
		return "鉴权失败", "请在模型设置中检查凭据，保存后重试。"
	case strings.Contains(s, "403") || strings.Contains(s, "forbidden"):
		return "访问被拒绝", "请检查账户对该模型的访问权限。"
	case strings.Contains(s, "429") || strings.Contains(s, "rate limit"):
		return "请求限流", "请稍后重试，或选择其他可用模型。"
	case strings.Contains(s, "connection") || strings.Contains(s, "timeout") || strings.Contains(s, "连接"):
		return "连接中断", "请检查网络及服务商地址，然后重试。"
	case strings.Contains(s, "model") || strings.Contains(s, "模型"):
		return "模型请求失败", "请重新选择模型或检查服务商配置。"
	default:
		return "请求失败", "请重试或检查模型配置。"
	}
}
func (ch *Chat) failureFor(e protocol.Event, m *message) *replyFailure {
	category, reason := classifyReplyError(e.Error)
	user := ch.lastUser()
	if ch.activeAttemptUser != nil && !e.Replay {
		user = ch.activeAttemptUser
	}
	if e.ReplyToEntryID != "" {
		user = nil
		for _, msg := range ch.messages {
			if msg.mine && msg.entryID == e.ReplyToEntryID {
				user = msg
				break
			}
		}
	}
	id := e.RunID
	if e.Replay && e.ReplyAttempt != nil {
		id = e.ReplyAttempt.ID
	}
	var retryAt time.Time
	var delay int
	if category == "请求限流" {
		if _, err := fmt.Sscanf(e.Error, "rate limit; retry after %d seconds", &delay); err == nil && delay > 0 && delay <= 999999 {
			base := ch.now()
			if e.Replay && !m.at.IsZero() {
				base = m.at
			}
			retryAt = base.Add(time.Duration(delay) * time.Second)
		}
	}
	return &replyFailure{retryAt: retryAt, config: m.turn, user: user, model: m.model, run: id, category: category, reason: reason}
}
func (ch *Chat) replyFailureCard(c *ui.Context, f *replyFailure, current bool) {
	ui.Column(c).FillWidth().MaxWidth(theme.ChatContentMaxWidth).Padding(theme.Space2).Gap(theme.Space1).
		Background(ch.pal.Card).Border(theme.BorderHairline, ch.pal.LineSoft).Radius(theme.RadiusCard).Children(func() {
		ui.Text(c, "回复未完成 · "+f.category).FontWeight(theme.WeightMedium).TextColor(ch.pal.Danger)
		if f.recovered && !current {
			ui.Text(c, "已通过后续尝试完成").TextColor(ch.pal.Muted).FontSize(theme.FontCaption)
		}
		ui.Text(c, f.reason).FontSize(theme.FontCaption).TextColor(ch.pal.Text).Wrap()
		waiting := f.retryAt.After(ch.now())
		if waiting {
			ui.Text(c, fmt.Sprintf("%d 秒后可以重试", int(f.retryAt.Sub(ch.now()).Seconds())+1)).FontSize(theme.FontCaption).TextColor(ch.pal.Muted)
			c.After(time.Second)
		}
		expanded := &f.historyExpanded
		if current {
			expanded = &f.expanded
		}
		ui.Row(c).FillWidth().Wrap().Gap(theme.Space1).Children(func() {
			if ch.team == nil && !ch.history.only && f.user != nil {
				if ch.compactAction(c, "retry", "重试本轮", "重试", waiting || ch.streaming() || ch.modelChanging || ch.modelProblem() != "").Clicked() {
					ch.requestRetry(f)
				}
			}
			if ch.OnOpenChannels != nil && ch.compactAction(c, "configure", "配置模型", "配置模型", false).Clicked() {
				ch.OnOpenChannels()
			}
			if ch.compactAction(c, "details", "错误详情", "错误详情", false).Expanded(*expanded).Clicked() {
				*expanded = !*expanded
			}
			if current && ch.compactAction(c, "dismiss", "关闭失败提示", "关闭", false).Clicked() {
				ch.latestFailure = nil
			}
		})
		if *expanded {
			diagnostic := fmt.Sprintf("%s · %s\n模型 %s", f.category, f.reason, f.model)
			if f.run != "" {
				diagnostic += "\n运行 " + f.run
			}
			ui.Text(c, diagnostic).FontSize(theme.FontCaption).TextColor(ch.pal.Text).Wrap()
			if ch.compactAction(c, "copy", "复制诊断信息", "复制诊断信息", false).Clicked() {
				c.Services().WriteClipboard(diagnostic)
				if c.Services().ReadClipboard() != diagnostic {
					ch.composer.notice = "复制诊断信息失败，请重试"
				}
			}
		}
	})
}
func (ch *Chat) markAttemptRecovered(user *message, id string) {
	for _, msg := range ch.messages {
		if f := msg.failure; f != nil && f.user != nil && (f.user == user || id != "" && f.user.entryID == id) {
			f.recovered = true
		}
	}
}

func (ch *Chat) requestRetry(f *replyFailure) {
	if ch.currentModelID() != f.model || f.config.model != "" && ch.retryConfig() != f.config {
		ch.confirmRetry = f
		return
	}
	ch.retryFailed(f)
}
func (ch *Chat) retryFailed(f *replyFailure) {
	m := f.user
	if m == nil || f.retryAt.After(ch.now()) || ch.team != nil || ch.history.only || ch.streaming() || ch.deleting || ch.preparing || ch.modelChanging || ch.modelProblem() != "" {
		return
	}
	if m.originalContext != nil && m.originalContext.project != "" {
		info, err := os.Stat(m.originalContext.project)
		if err != nil || !info.IsDir() || m.originalContext.project != ch.projectRoot {
			ch.composer.notice = "原消息项目目录不可用，请恢复目录后重试"
			return
		}
	}
	if m.originalContext != nil {
		for _, dir := range m.originalContext.extraDirs {
			info, err := os.Stat(dir)
			if err != nil || !info.IsDir() {
				ch.composer.notice = "原消息附加目录不可用，请恢复目录后重试：" + dir
				return
			}
		}
	}
	if ch.textOnlyModel {
		for _, a := range m.files {
			if a.image != nil {
				ch.composer.notice = "当前模型不支持原消息的图片，请选择支持图片的模型"
				return
			}
		}
	}
	ch.retryUser = m
	ch.submitPrompt(m.text, m.files, richtext.NewText(m.text), m.quote)
}
func (ch *Chat) retryConfirmation(c *ui.Context) {
	f := ch.confirmRetry
	if f == nil {
		return
	}
	open := true
	components.ConfirmDialog(c, &open, components.ConfirmDialogOptions{Key: "retry-model", Title: "按当前配置重试？", Summary: "使用 " + ch.retryConfig().String() + " 重试原消息。", ConfirmLabel: "按当前配置重试", CancelLabel: "取消", OnConfirm: func() { ch.confirmRetry = nil; ch.retryFailed(f) }})
	if !open {
		ch.confirmRetry = nil
	}
}
