package chat

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"sable/internal/theme"
)

func TestDisplayPreferencesChangeWidthsWithoutLosingContent(t *testing.T) {
	ch := New("provider/model")
	ch.SetMessageStyle("bubble")
	ch.sessionID = "existing"
	ch.input = "draft"
	ch.messages = []*message{
		{id: 1, mine: true, text: strings.Repeat("用户内容 ", 35), done: true},
		{id: 2, text: strings.Repeat("assistant text ", 20), done: true, thinking: "思考文本", thinkingOpen: true, thinkingOpenSet: true},
	}
	tt := ui.NewTester(ch.ViewCompact, 800, 700)
	tt.Frame()
	if _, ok := tt.Find("思考过程"); ok {
		t.Fatal("DS defaults should hide thinking")
	}
	original := ch.messages[1]
	ch.SetDisplayPreferences(DisplayPreferences{BubbleWidth: 100, FlatWidth: 50, ShowThinking: true})
	tt.Frame()
	wide, _ := tt.Find("assistant-body-2")
	uwide, _ := tt.Find("user-body-1")
	if !tt.HasText("思考文本") {
		t.Fatal("thinking preference did not reveal stored text")
	}
	ch.SetDisplayPreferences(DisplayPreferences{BubbleWidth: 50, FlatWidth: 100})
	tt.Frame()
	narrow, _ := tt.Find("assistant-body-2")
	unarrow, _ := tt.Find("user-body-1")
	if narrow.W >= wide.W || unarrow.W >= uwide.W {
		t.Fatalf("widths not applied: assistant %v→%v user %v→%v", wide, narrow, uwide, unarrow)
	}
	if _, ok := tt.Find("思考过程"); ok {
		t.Fatal("hidden thinking still rendered")
	}
	ch.SetMessageStyle("flat")
	tt.Frame()
	flat, _ := tt.Find("assistant-body-2")
	user, _ := tt.Find("user-body-1")
	if flat.W <= narrow.W || user.W != unarrow.W {
		t.Fatalf("flat must use independent width: %v %v %v", flat, user, unarrow)
	}
	if ch.sessionID != "existing" || ch.input != "draft" || ch.messages[1] != original || original.thinking != "思考文本" || !original.thinkingOpen {
		t.Fatal("presentation reset state")
	}
	ch.SetDisplayPreferences(DisplayPreferences{BubbleWidth: -1, FlatWidth: 1000})
	if got := ch.DisplayPreferences(); got.BubbleWidth != theme.BubbleWidthDefault || got.FlatWidth != theme.FlatWidthDefault {
		t.Fatalf("invalid widths=%+v", got)
	}
}

func TestEnterPreferenceKeepsMultilineDraftUntilSendButton(t *testing.T) {
	ch := New("")
	fake := newFakeClient()
	ch.client = fake
	ch.sessionID = "existing"
	ch.SetDisplayPreferences(DisplayPreferences{EnterInsertsNewline: true})
	tt := ui.NewTester(ch.ViewCompact, 420, 580)
	tt.Frame()
	if err := tt.Click("消息输入"); err != nil {
		t.Fatal(err)
	}
	tt.Type("第一行")
	tt.Key(0, ui.KeyEnter)
	tt.Type("第二行")
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Type("第三行")
	if ch.input != "第一行\n第二行\n第三行" {
		t.Fatalf("Enter submitted or lost draft: %q", ch.input)
	}
	select {
	case <-fake.prompted:
		t.Fatal("Enter sent despite preference")
	default:
	}
	if err := tt.Click("发送"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-fake.prompted:
	case <-time.After(time.Second):
		t.Fatal("send button did not submit")
	}
	if fake.lastPrompt() != "第一行\n第二行\n第三行" || ch.input != "" {
		t.Fatalf("sent %q draft %q", fake.lastPrompt(), ch.input)
	}
}

func TestTypographyReflowsExistingMessagesWithoutLosingDraft(t *testing.T) {
	ch := New("provider/model")
	ch.sessionID = "existing"
	ch.input = "保留草稿"
	ch.messages = []*message{{id: 1, mine: true, text: "用户消息内容", done: true}, {id: 2, text: "Assistant paragraph.\n\nSecond paragraph.", done: true}}
	tt := ui.NewTester(ch.ViewCompact, 800, 700)
	tt.Frame()
	before, _ := tt.Find("user-body-1")
	answerBefore, _ := tt.Find("assistant-body-2")
	ch.SetDisplayPreferences(DisplayPreferences{ContentFontSize: 24, CodeFontSize: 18, FontFamily: "serif", CodeFontFamily: "monospace"})
	tt.Frame()
	after, _ := tt.Find("user-body-1")
	answerAfter, _ := tt.Find("assistant-body-2")
	if after.H <= before.H || answerAfter.H <= answerBefore.H {
		t.Fatalf("font did not reflow messages: user %v→%v answer %v→%v", before, after, answerBefore, answerAfter)
	}
	if ch.sessionID != "existing" || ch.input != "保留草稿" || len(ch.messages) != 2 {
		t.Fatal("typography reset conversation")
	}
	if ch.md.Theme.CodeFont != "monospace" || ch.md.Theme.CodeSize*ch.md.Theme.FontSize != 18 {
		t.Fatal("code typography did not reach markdown")
	}
	ch.SetDisplayPreferences(DisplayPreferences{ContentFontSize: -1, CodeFontSize: 999})
	if ch.DisplayPreferences().ContentFontSize != theme.ContentFontDefault || ch.DisplayPreferences().CodeFontSize != theme.CodeFontDefault {
		t.Fatal("invalid font values escaped normalization")
	}
}
