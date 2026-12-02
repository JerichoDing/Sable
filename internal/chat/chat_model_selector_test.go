package chat

import (
	"fmt"
	"sable/internal/orchestration/queue"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"sable/internal/protocol"
	"sable/internal/theme"
)

func selectorFixture() *Chat {
	ch := New("alpha/shared")
	ch.SetModels([]protocol.ModelInfo{
		{ID: "alpha/shared", Name: "Shared model", Provider: "Alpha channel"},
		{ID: "beta/shared", Name: "Shared model", Provider: "Beta channel"},
		{ID: "alpha/second", Name: "Second model", Provider: "Alpha channel"},
	})
	return ch
}

func clickModel(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if err := tt.Click(name); err != nil {
		t.Fatal(err)
	}
}

func TestModelSelectorOpensSearchableDropdown(t *testing.T) {
	ch := New("openai/gpt-test")
	ch.SetModelMenu([]string{"openai/gpt-test", "anthropic/claude-test"})
	tt := ui.NewTester(ch.View, 880, 580)
	if err := tt.Click("模型 gpt-test"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find("搜索模型"); !ok {
		t.Fatal("model trigger must open an in-window searchable dropdown")
	}
	tt.Type("CLAUDE")
	tt.Key(0, ui.KeyEnter)
	if ch.model != "anthropic/claude-test" {
		t.Fatalf("selected model = %q", ch.model)
	}
	if _, ok := tt.Find("搜索模型"); ok {
		t.Fatal("dropdown must close after choosing a model")
	}
}

func TestComposerModelSelectorFitsWithAttachments(t *testing.T) {
	for _, withAttachment := range []bool{false, true} {
		ch := New("provider/a-very-long-model-name")
		ch.SetModels([]protocol.ModelInfo{{ID: "provider/a-very-long-model-name", Name: "A very long model name that should not hide other controls", Provider: "Provider"}})
		ch.input = "保留草稿"
		if withAttachment {
			ch.pending = []attachment{{name: "note.txt", content: "note"}}
		}
		tt := ui.NewTester(ch.ViewCompact, 320, 580)
		tt.Frame()
		for _, label := range []string{"模型 A very long model name that should not hide other controls", "模式 自动", "发送"} {
			r, ok := tt.Find(label)
			if !ok || r.W <= 0 || r.X < 0 || r.X+r.W > 321 {
				t.Fatalf("attachment=%v: %q out of bounds: %+v", withAttachment, label, r)
			}
		}
		clickModel(t, tt, "模型 A very long model name that should not hide other controls")
		tt.Key(0, ui.KeyEscape)
		if !tt.Focused("模型 A very long model name that should not hide other controls") || ch.input != "保留草稿" {
			t.Fatalf("attachment=%v: model menu lost focus or draft", withAttachment)
		}
	}
}

func TestModelSelectorComposingEscapeDoesNotDismissPopover(t *testing.T) {
	ch := selectorFixture()
	ch.input = "保留草稿"
	tt := ui.NewTester(ch.ViewCompact, 420, 580)
	clickModel(t, tt, "模型 Shared model")
	tt.Type("Shared")
	tt.Compose("pinyin", 6)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !ch.modelSelector.open || !tt.Focused("搜索模型") {
		t.Fatal("composing Escape escaped the model editor")
	}
	tt.Compose("", 0)
	tt.Key(0, ui.KeyEscape)
	if ch.modelSelector.open || !tt.Focused("模型 Shared model") || ch.modelSelector.query != "Shared" || ch.input != "保留草稿" {
		t.Fatal("plain Escape must return to the original trigger without modifying either draft")
	}
}

func TestModelSelectorSelectsByFullIDWithoutReplacingSession(t *testing.T) {
	ch := selectorFixture()
	fake := newFakeClient()
	ch.client = fake
	ch.sessionID = "existing"
	ch.input = "未发送的草稿"
	ch.pending = []attachment{{name: "notes.txt", content: "attachment"}}
	tt := ui.NewTester(ch.View, 880, 580)
	clickModel(t, tt, "模型 Shared model")
	clickModel(t, tt, "选择模型 beta/shared")
	if ch.model != "beta/shared" || ch.modelSelector.open {
		t.Fatalf("selection = %q, open = %v", ch.model, ch.modelSelector.open)
	}
	if ch.input != "未发送的草稿" || len(ch.pending) != 1 {
		t.Fatal("model selection lost draft or attachments")
	}
	fake.mu.Lock()
	requests := append([]protocol.SetSessionModelRequest(nil), fake.modelReqs...)
	fake.mu.Unlock()
	if len(requests) != 1 || requests[0].SessionID != "existing" || requests[0].Model != "beta/shared" || len(fake.createdReqs) != 0 {
		t.Fatalf("current session did not receive selected model: %+v", requests)
	}
	// 同名另渠道仍独立；再次选择当前项不重复建会话。
	clickModel(t, tt, "模型 Shared model")
	clickModel(t, tt, "选择模型 beta/shared")
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.modelReqs) != 1 {
		t.Fatal("selecting the current model repeated the change")
	}
}

func TestModelSelectorSearchAndKeyboard(t *testing.T) {
	for _, query := range []string{" sEcOnD ", "ALPHA/SECOND", "beta CHANNEL"} {
		t.Run(query, func(t *testing.T) {
			ch := selectorFixture()
			ch.input = "不要发送"
			tt := ui.NewTester(ch.View, 880, 580)
			clickModel(t, tt, "模型 Shared model")
			if !tt.Focused("搜索模型") {
				t.Fatal("search must receive focus on open")
			}
			tt.Type(query)
			want := "alpha/second"
			if query == "beta CHANNEL" {
				want = "beta/shared"
			}
			if _, ok := tt.Find("选择模型 " + want); !ok {
				t.Fatal("matching model not visible")
			}
			if _, ok := tt.Find("选择模型 alpha/shared"); ok {
				t.Fatal("nonmatching option still rendered")
			}
			tt.Key(0, ui.KeyEnter)
			if ch.model != want || ch.input != "不要发送" || len(ch.messages) != 0 {
				t.Fatalf("Enter did not select without sending: model=%q draft=%q", ch.model, ch.input)
			}
		})
	}
	ch := selectorFixture()
	tt := ui.NewTester(ch.View, 880, 580)
	clickModel(t, tt, "模型 Shared model")
	// 视觉顺序为 Alpha 两项 → Beta 一项，不是接口交错返回的顺序。
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if ch.model != "alpha/second" {
		t.Fatalf("keyboard order differs from grouped visual order: %q", ch.model)
	}
	clickModel(t, tt, "模型 Second model")
	tt.Type("Shared")
	tt.Key(0, ui.KeyUp) // 未高亮时从末项开始。
	tt.Key(0, ui.KeyEnter)
	if ch.model != "beta/shared" {
		t.Fatalf("Up did not wrap to the last match: %q", ch.model)
	}
}

func TestModelSelectorDismissAndReopen(t *testing.T) {
	ch := selectorFixture()
	tt := ui.NewTester(ch.View, 880, 580)
	clickModel(t, tt, "模型 Shared model")
	tt.Type("nothing-matches")
	tt.Key(0, ui.KeyEnter)
	if ch.model != "alpha/shared" || !ch.modelSelector.open {
		t.Fatal("no-match Enter changed selection or closed the dropdown")
	}
	tt.Key(0, ui.KeyEscape)
	if ch.modelSelector.open || !tt.Focused("模型 Shared model") {
		t.Fatal("Escape must dismiss and restore trigger focus")
	}
	tt.Key(0, ui.KeyDown)
	if !ch.modelSelector.open || ch.modelSelector.query != "" {
		t.Fatal("keyboard reopening must clear search")
	}
	input, _ := tt.Find("消息输入")
	// 下拉靠左，上方覆盖输入框中部；点输入框右缘才是真正的面板外点击。
	tt.ClickAt(input.X+input.W-theme.Space2, input.Y+input.H/2)
	if ch.modelSelector.open || !tt.Focused("消息输入") {
		t.Fatal("outside click must close popup and focus composer")
	}
	clickModel(t, tt, "模型 Shared model")
	clickModel(t, tt, "模型 Shared model")
	if ch.modelSelector.open {
		t.Fatal("clicking trigger twice must close the dropdown")
	}
}

func TestModelSelectorEmptyAndRefresh(t *testing.T) {
	ch := New("")
	opened := 0
	ch.OnOpenChannels = func() { opened++ }
	tt := ui.NewTester(ch.View, 880, 580)
	clickModel(t, tt, "模型 选择模型")
	tt.Key(0, ui.KeyEnter)
	if ch.model != "" {
		t.Fatal("empty menu invented a model")
	}
	clickModel(t, tt, "管理模型渠道")
	if opened != 1 || ch.modelSelector.open {
		t.Fatal("empty-state channel action did not dismiss and navigate")
	}
	clickModel(t, tt, "模型 选择模型")
	ch.SetModels([]protocol.ModelInfo{{ID: "alpha/new", Name: "New model"}})
	tt.Frame()
	clickModel(t, tt, "选择模型 alpha/new")
	if ch.model != "alpha/new" {
		t.Fatal("newly loaded model is not selectable")
	}
	clickModel(t, tt, "模型 New model")
	ch.SetModels(nil)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	if ch.model != "alpha/new" || ch.modelSelector.highlight != "" || ch.modelProblem() == "" {
		t.Fatal("removed selection must remain visible and block sending")
	}
}

func TestModelSelectorIgnoresChoiceRemovedBeforeCommit(t *testing.T) {
	ch := selectorFixture()
	fake := newFakeClient()
	ch.client, ch.sessionID, ch.input = fake, "existing", "保留草稿"
	tt := ui.NewTester(ch.ViewCompact, 420, 580)
	clickModel(t, tt, "模型 Shared model")
	ch.modelSelector.chosen = "beta/shared"
	ch.SetModels([]protocol.ModelInfo{{ID: "alpha/shared", Name: "Shared model", Provider: "Alpha channel"}})
	tt.Frame()
	if !ch.modelSelector.open || ch.modelSelector.chosen != "" || ch.model != "alpha/shared" || ch.input != "保留草稿" {
		t.Fatal("removed model was selected or the search was dismissed")
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.modelReqs) != 0 {
		t.Fatal("removed model was sent to the session")
	}
}

func TestModelSelectorIgnoresChoiceAfterDismissal(t *testing.T) {
	ch := selectorFixture()
	fake := newFakeClient()
	ch.client, ch.sessionID = fake, "existing"
	tt := ui.NewTester(ch.ViewCompact, 420, 580)
	clickModel(t, tt, "模型 Shared model")
	ch.modelSelector.chosen = "beta/shared"
	ch.modelSelector.open = false
	tt.Frame()
	if ch.model != "alpha/shared" || ch.modelSelector.chosen != "" {
		t.Fatal("dismissed model menu committed a pending choice")
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.modelReqs) != 0 {
		t.Fatal("dismissed model menu sent a request")
	}
}

func TestModelSelectorIgnoresChoiceOutsideCurrentSearch(t *testing.T) {
	ch := selectorFixture()
	fake := newFakeClient()
	ch.client, ch.sessionID = fake, "existing"
	tt := ui.NewTester(ch.ViewCompact, 420, 580)
	clickModel(t, tt, "模型 Shared model")
	ch.modelSelector.chosen = "beta/shared"
	ch.modelSelector.query = "second"
	tt.Frame()
	if ch.model != "alpha/shared" || !ch.modelSelector.open || ch.modelSelector.chosen != "" {
		t.Fatal("outdated search result was committed")
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.modelReqs) != 0 {
		t.Fatal("outdated search result sent a model change")
	}
}

func TestModelSelectorReopenDiscardsPendingChoice(t *testing.T) {
	ch := selectorFixture()
	fake := newFakeClient()
	ch.client, ch.sessionID = fake, "existing"
	ch.modelSelector.chosen = "beta/shared"
	tt := ui.NewTester(ch.ViewCompact, 420, 580)
	clickModel(t, tt, "模型 Shared model")
	if !ch.modelSelector.open || ch.modelSelector.chosen != "" || ch.model != "alpha/shared" {
		t.Fatal("reopening the model selector committed an earlier pending choice")
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.modelReqs) != 0 {
		t.Fatal("reopening the selector sent a model change")
	}
}

func TestModelSelectorExistingConversationIsPreserved(t *testing.T) {
	for _, streaming := range []bool{false, true} {
		t.Run(fmt.Sprint(streaming), func(t *testing.T) {
			ch := selectorFixture()
			fake := newFakeClient()
			ch.client, ch.sessionID = fake, "existing-session"
			ch.messages = []*message{{id: 1, text: "已有回答", done: !streaming, model: "alpha/shared"}}
			tt := ui.NewTester(ch.View, 880, 580)
			clickModel(t, tt, "模型 Shared model")
			if streaming {
				clickModel(t, tt, "选择模型 beta/shared")
				if ch.nextModel != "beta/shared" || len(fake.modelReqs) != 0 || ch.messages[0].model != "alpha/shared" {
					t.Fatal("running model changed before completion")
				}
				return
			}
			clickModel(t, tt, "选择模型 beta/shared")
			if ch.model != "beta/shared" || ch.sessionID != "existing-session" ||
				ch.sessionModel != "beta/shared" || len(ch.messages) != 1 || ch.messages[0].model != "alpha/shared" || len(fake.createdReqs) != 0 {
				t.Fatal("model change lost the existing conversation")
			}
		})
	}
}

func TestModelSelectorLongListAndWindowBounds(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprint(dark), func(t *testing.T) {
			ch := New("")
			var models []protocol.ModelInfo
			for i := 0; i < 30; i++ {
				models = append(models, protocol.ModelInfo{
					ID:   fmt.Sprintf("provider/model-%02d", i),
					Name: strings.Repeat("Long model name ", 8),
				})
			}
			ch.SetModels(models)
			tt := ui.NewTester(ch.View, theme.WindowMinWidth, theme.WindowMinHigh)
			tt.SetDark(dark)
			clickModel(t, tt, "模型 选择模型")
			panel, ok := tt.Find("模型列表")
			if !ok || panel.X < 0 || panel.Y < 0 || panel.X+panel.W > theme.WindowMinWidth || panel.Y+panel.H > theme.WindowMinHigh {
				t.Fatalf("popup outside minimum window: %+v", panel)
			}
			tt.Key(0, ui.KeyUp) // 从搜索框定位最后一个选项，并滚入视口。
			row, ok := tt.Find("选择模型 provider/model-29")
			if !ok || row.Y < panel.Y || row.Y+row.H > panel.Y+panel.H {
				t.Fatalf("last keyboard option not scrolled into view: %+v in %+v", row, panel)
			}
			tt.Key(0, ui.KeyEnter)
			if ch.model != "provider/model-29" {
				t.Fatal("last option could not be selected")
			}
			// 长模型名不能把发送按钮挤出输入栏。
			send, ok := tt.Find("发送")
			if !ok || send.X+send.W > theme.WindowMinWidth {
				t.Fatalf("long model name pushed send button out of window: %+v", send)
			}
			_ = tt.Image() // 深浅色实际渲染，覆盖字体与浮层绘制路径。
		})
	}
}

func TestSetModelsOwnsAndNormalizesOptions(t *testing.T) {
	ch := New("alpha/shared")
	models := []protocol.ModelInfo{{ID: "alpha/shared"}, {ID: "alpha/shared", Name: "duplicate"}, {}}
	ch.SetModels(models)
	models[0].Name = "mutated"
	if len(ch.models) != 1 || ch.models[0].Name != "shared" || ch.models[0].Provider != "alpha" || ch.model != "alpha/shared" {
		t.Fatalf("normalized model options = %+v", ch.models)
	}
	ch = selectorFixture()
	got := matchingModels(ch.models, "")
	var ids []string
	for _, m := range got {
		ids = append(ids, m.ID)
	}
	if !slices.Equal(ids, []string{"alpha/shared", "alpha/second", "beta/shared"}) {
		t.Fatalf("grouped order = %v", ids)
	}
}

func TestModelSelectorTurnChoicesUseResolvedSession(t *testing.T) {
	ch := selectorFixture()
	ch.sessionID = "live"
	ch.applyModelBinding(protocol.SessionResponse{SessionID: "live", ResolvedModel: "beta/shared", ModelControls: &protocol.ModelControls{
		ThinkingLevel: "low", ThinkingLevels: []string{"low", "high"}, ServiceTiers: []string{"default", "priority"},
	}})
	ch.input = "保留草稿"
	tt := ui.NewTester(ch.ViewCompact, 420, 580)
	clickModel(t, tt, "模型 Shared model")
	if _, ok := tt.Find("思考强度 最高"); ok {
		t.Fatal("unsupported effort visible")
	}
	clickModel(t, tt, "思考强度 高")
	clickModel(t, tt, "服务速度 优先（用量较高）")
	if thinking, tier := ch.turnModelOptions(); thinking != "high" || tier != "priority" || ch.input != "保留草稿" {
		t.Fatalf("turn choices = %q %q, draft %q", thinking, tier, ch.input)
	}
	ch.runActive = true
	tt.Frame()
	clickModel(t, tt, "思考强度 低")
	clickModel(t, tt, "服务速度 标准")
	if thinking, tier := ch.turnModelOptions(); thinking != "high" || tier != "priority" {
		t.Fatal("active turn allowed settings to change")
	}
	ch.runActive = false
	tt.Key(0, ui.KeyEscape)
	client := &imagePromptClient{newFakeClient(), make(chan protocol.PromptRequest, 1)}
	ch.client = client
	checkRequest := func() {
		t.Helper()
		select {
		case req := <-client.requests:
			if req.ThinkingLevel != "high" || req.ServiceTier != "priority" || req.SessionID != "live" {
				t.Fatalf("incorrect dispatch: %+v", req)
			}
		case <-time.After(time.Second):
			t.Fatal("missing turn request")
		}
	}
	ch.send()
	checkRequest()
	ch.applyEnd("live", "")
	if _, err := ch.startQueuedRun(queue.QueuedMessage{Text: "queued"}); err != nil {
		t.Fatal(err)
	}
	checkRequest()
	ch.applyEnd("live", "")
	ch.runActive = false
	ch.applyModelBinding(protocol.SessionResponse{SessionID: "another", ResolvedModel: "alpha/shared", ModelControls: &protocol.ModelControls{ThinkingLevel: "off", ThinkingLevels: []string{"off"}}})
	clickModel(t, tt, "模型 Shared model")
	if _, ok := tt.Find("服务速度 标准"); ok {
		t.Fatal("new model inherited speed")
	}
	if _, ok := tt.Find("思考强度 关闭"); ok {
		t.Fatal("single fixed setting is selectable")
	}
	if thinking, tier := ch.turnModelOptions(); thinking != "" || tier != "" {
		t.Fatalf("stale turn settings %q %q", thinking, tier)
	}
}

func TestModelSelectorNarrowWindowInsets(t *testing.T) {
	ch := selectorFixture()
	tt := ui.NewTester(ch.ViewCompact, 360, 580)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true, TextScale: 1})
	clickModel(t, tt, "模型 Shared model")
	panel, ok := tt.Find("模型列表")
	if !ok || panel.X != theme.Space1 || panel.X+panel.W != 360-theme.Space1 {
		t.Fatalf("uneven model panel insets: %+v", panel)
	}
}
