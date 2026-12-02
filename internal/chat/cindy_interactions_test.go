package chat

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"sable/internal/protocol"
	"sable/internal/services/settings"
)

func TestComposerInvalidModelAndEmptyQuoteBlockBothInputs(t *testing.T) {
	ch := New("provider/original")
	ch.SetModels([]protocol.ModelInfo{{ID: ch.model, Name: "Old model"}})
	ch.composer.quote = "quoted context"
	tt := ui.NewTester(ch.ViewCompact, 600, 580)
	try := func() {
		t.Helper()
		tt.Frame()
		el, ok := tt.Access("发送")
		if !ok || !el.Disabled {
			t.Fatal("send enabled")
		}
		clickModel(t, tt, "发送")
		clickModel(t, tt, "消息输入")
		tt.Key(0, ui.KeyEnter)
		if len(ch.messages) != 0 || ch.composer.quote != "quoted context" {
			t.Fatal("invalid draft was submitted")
		}
	}
	try()
	ch.input = "preserve draft"
	ch.SetModels([]protocol.ModelInfo{{ID: "other/ready", Name: "Ready"}})
	try()
	if _, ok := tt.Find("模型 Old model"); !ok || ch.input != "preserve draft" {
		t.Fatal("model identity or draft lost")
	}
	clickModel(t, tt, "模型 Old model")
	clickModel(t, tt, "选择模型 other/ready")
	if !ch.canSend() || ch.input != "preserve draft" {
		t.Fatal("valid selection did not unblock send")
	}
}

func TestLateFailureAndStopStayWithOriginatingRun(t *testing.T) {
	h := managerFixture(t)
	a := h.manager.Open(t.TempDir(), "a", nil)
	b := h.manager.Open(t.TempDir(), "b", nil)
	h.manager.UseClient(h.client)
	h.ready(t, a)
	h.ready(t, b)
	a.SendPrompt("first")
	req := h.prompt(t)
	b.input = "B draft"
	h.manager.Show(b)
	emit := func(kind, text, outcome string) {
		h.client.events <- protocol.Event{Type: kind, SessionID: "a", RunID: req.RunID, Text: text, Outcome: outcome}
	}
	emit(protocol.EventMessageDelta, "partial", "")
	h.until(t, func() bool { return a.streamingReply().text == "partial" })
	a.stop()
	a.stop()
	select {
	case <-h.client.aborts:
	case <-time.After(5 * time.Second):
		t.Fatal("missing abort")
	}
	emit(protocol.EventSessionEnd, "", "cancelled")
	h.until(t, func() bool { return !a.runActive })
	emit(protocol.EventMessageDelta, "late", "")
	emit(protocol.EventSessionEnd, "", "failed")
	a.SendPrompt("next")
	req = h.prompt(t)
	h.client.events <- protocol.Event{Type: protocol.EventSessionEnd, SessionID: "a", RunID: req.RunID, Outcome: "failed", Error: "connection timeout"}
	h.until(t, func() bool { return a.latestFailure != nil })
	if b.input != "B draft" || b.latestFailure != nil || len(b.messages) != 0 || len(a.messages) != 4 || strings.Contains(a.messages[1].text, "late") || !strings.Contains(a.messages[1].text, "partial") {
		t.Fatal("stale or foreign event crossed its boundary")
	}
	select {
	case <-h.client.aborts:
		t.Fatal("duplicate abort")
	default:
	}
}

func TestRetryEarlierAutomationRetainsSourceAndDismissal(t *testing.T) {
	h := managerFixture(t)
	ch := h.manager.Open(t.TempDir(), "recent", nil)
	h.manager.UseClient(h.client)
	h.ready(t, ch)
	body := strings.Repeat("自动化任务内容", 55) + "末尾"
	ch.appendUser(body, nil)
	user := ch.lastUser()
	user.automationSource = true
	user.automationName = "每日核对"
	user.entryID = "original"
	ch.messages = append(ch.messages, ch.newReply())
	ch.onSessionEnd(protocol.Event{Outcome: "failed", Error: "connection error"})
	fail := ch.latestFailure
	tt := ui.NewTester(ch.ViewCompact, 880, 690)
	tt.Frame()
	clickModel(t, tt, "展开全文")
	if !tt.HasText(body) || !tt.HasText("由自动化「每日核对」发送") {
		t.Fatal("cannot read full source")
	}
	clickModel(t, tt, "收起全文")
	clickModel(t, tt, "关闭失败提示")
	if ch.latestFailure != nil || ch.messages[1].failure != fail {
		t.Fatal("dismissal removed history")
	}
	ch.appendUser("a later message", nil)
	ch.input = "unrelated draft"
	ch.retryFailed(fail)
	ch.retryFailed(fail)
	req := h.prompt(t)
	if req.RetryEntryID != "original" || req.Text != body || req.Presentation == nil || !req.Presentation.AutomationSource || req.Presentation.AutomationName != "每日核对" {
		t.Fatal("wrong retry source")
	}
	h.client.events <- protocol.Event{Type: protocol.EventMessageEnd, SessionID: "recent", RunID: req.RunID, Role: "user", EntryID: "retry", Text: body}
	h.client.events <- protocol.Event{Type: protocol.EventSessionEnd, SessionID: "recent", RunID: req.RunID, Outcome: "failed", Error: "connection unavailable"}
	h.until(t, func() bool { return !ch.runActive })
	if ch.latestFailure == nil || ch.latestFailure == fail || ch.latestFailure.user != user || user.entryID != "original" || len(ch.messages) != 4 || ch.input != "unrelated draft" {
		t.Fatal("second failure retargeted history or draft")
	}
	select {
	case <-h.client.prompts:
		t.Fatal("duplicate retry")
	default:
	}
}

func TestModelLibraryCategoryAndHiddenAvailability(t *testing.T) {
	ch := New("a/one")
	ch.SetModels([]protocol.ModelInfo{{ID: "a/one", Provider: "A"}, {ID: "b/two", Provider: "B"}})
	p := settings.ModelLibrary{Favorites: []string{"a/one", "b/two"}, Hidden: []string{"a/one"}}
	ch.ReadModelLibrary = func() settings.ModelLibrary { return p }
	ch.SaveModelLibrary = func(next settings.ModelLibrary) { p = next }
	ch.modelSelector.category = "收藏"
	rows, h := ch.libraryModels("")
	if len(rows) != 1 || h != 1 {
		t.Fatal(rows, h)
	}
	ch.modelSelector.category = "服务商 · A"
	rows, h = ch.libraryModels("")
	if len(rows) != 0 || h != 1 || ch.modelProblem() != "" {
		t.Fatal("hidden changed availability or count")
	}
	ch.modelSelector.showHidden = true
	rows, h = ch.libraryModels("one")
	if len(rows) != 1 || h != 1 {
		t.Fatal("cannot select hidden model")
	}
	ch.recordAcceptedModel("a/one")
	ch.recordAcceptedModel("b/two")
	ch.modelSelector.category = "最近使用"
	rows, _ = ch.libraryModels("")
	if len(rows) != 2 || rows[0].ID != "b/two" {
		t.Fatal("recent order")
	}
}

func TestComposerVoiceAndUsageWithoutData(t *testing.T) {
	ch := New("")
	ch.input = "原草稿"
	tt := ui.NewTester(ch.ViewCompact, 600, 580)
	tt.Frame()
	el, ok := tt.Access("语音输入不可用")
	if !ok || !el.Disabled || !strings.Contains(el.Description, "转写服务") {
		t.Fatal("unavailable microphone lacks reason")
	}
	clickModel(t, tt, "添加")
	if !tt.HasText("上下文用量 · 暂无数据") || ch.input != "原草稿" || len(ch.messages) != 0 {
		t.Fatal("unknown usage or draft changed")
	}
}

func TestProviderRefreshCannotRetryKnownInvalidCredentials(t *testing.T) {
	ch := New("vendor/model")
	models := []protocol.ModelInfo{{ID: "vendor/model", Name: "Vendor model"}}
	ch.SetModels(models)
	ch.authFailedModel = ch.model
	ch.SetModels(models)
	ch.ProviderConfigurationChanged("other")
	if ch.modelProblem() == "" {
		t.Fatal("refresh or different provider cleared the authentication failure")
	}
	ch.ProviderConfigurationChanged("vendor")
	if ch.modelProblem() != "" {
		t.Fatal("updated credentials still blocked")
	}
}

func TestTranscriptReadingPositionSurvivesSwitchAndStream(t *testing.T) {
	a, b := New("a"), New("b")
	for i := range 60 {
		a.appendUser(fmt.Sprintf("第 %d 轮\n原始正文", i), nil)
	}
	a.messages = append(a.messages, a.newReply())
	shown := a
	tt := ui.NewTester(func(c *ui.Context) { shown.ViewCompact(c) }, 800, 600)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	tt.Frame()
	r, ok := tt.Find("对话消息")
	if !ok {
		t.Fatal("missing transcript")
	}
	tt.Scroll(r.X+r.W/2, r.Y+r.H/2, 0, -1200)
	tt.Frame()
	away := a.transcriptScroll.Y
	if a.transcriptScroll.MaxY-away <= 120 {
		t.Fatalf("did not scroll up: %+v", a.transcriptScroll)
	}
	if _, ok := tt.Find("回到最新"); !ok {
		t.Fatal("missing return action")
	}
	shown = b
	tt.Frame()
	a.onDelta(protocol.Event{Text: strings.Repeat("新的输出\n", 80)})
	shown = a
	tt.Frame()
	tt.Frame()
	if diff := a.transcriptScroll.Y - away; diff < -1 || diff > 1 {
		t.Fatalf("reading position moved by %.1f", diff)
	}
	clickModel(t, tt, "回到最新")
	tt.Frame()
	if !a.list.AtEnd() {
		t.Fatal("return to latest did not reach end")
	}
}

func TestRetryDelayAndIncompatibleEffort(t *testing.T) {
	ch := New("v/m")
	ch.SetModels([]protocol.ModelInfo{{ID: "v/m"}})
	ch.applyModelBinding(protocol.SessionResponse{SessionID: "s", ResolvedModel: "v/m", ModelControls: &protocol.ModelControls{ThinkingLevels: []string{"low", "high"}}})
	if !strings.Contains(ch.modelProblem(), "档位") {
		t.Fatal("missing default effort did not block send")
	}
	ch.thinkingLevel = "low"
	if ch.modelProblem() != "" {
		t.Fatal("valid effort not accepted")
	}
	now := time.Unix(100, 0)
	ch.clock = func() time.Time { return now }
	ch.appendUser("first", nil)
	ch.messages = append(ch.messages, ch.newReply())
	ch.onSessionEnd(protocol.Event{Outcome: "failed", Error: "rate limit; retry after 5 seconds", RunID: "limited"})
	f := ch.latestFailure
	if f == nil || f.category != "请求限流" || f.retryAt.Sub(now) != 5*time.Second {
		t.Fatal("explicit retry delay lost")
	}
	ch.retryFailed(f)
	if ch.retryUser != nil || len(ch.messages) != 2 {
		t.Fatal("retry sent before server delay elapsed")
	}
	for _, tc := range []struct{ reason, category string }{{"quota exceeded", "额度不足"}, {"context length exceeded", "上下文过长"}, {"service unavailable", "服务异常"}, {"directory unavailable", "目录不可访问"}} {
		cat, _ := classifyReplyError(tc.reason)
		if cat != tc.category {
			t.Fatalf("%s => %s", tc.reason, cat)
		}
	}
}
