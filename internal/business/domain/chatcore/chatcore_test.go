package chatcore

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"sable/internal/protocol"
)

func TestQuestionDecisionRequiresAnOfferedAnswerPerQuestion(t *testing.T) {
	questions := []protocol.Question{
		{Question: "主题？", Options: []protocol.QuestionOption{{Label: "默认"}, {Label: "自定义"}}},
		{Question: "模块？", MultiSelect: true, Options: []protocol.QuestionOption{{Label: "默认"}, {Label: "记忆"}}},
	}
	var d QuestionDecision
	d.ToggleOption(0, "默认", false)
	d.ToggleOption(0, "自定义", false)
	d.ToggleOption(1, "旧题选项", true)
	if d.Selected(0, "默认") || d.AllAnswered(questions) || d.BuildAnswers(questions) != nil {
		t.Fatal("an old choice counted for a different option or question")
	}
	d.ToggleOption(1, "记忆", true)
	d.ToggleOption(1, "默认", true)
	answers := d.BuildAnswers(questions)
	if !d.AllAnswered(questions) || !maps.Equal(answers, map[string]string{"主题？": "自定义", "模块？": "默认,记忆"}) {
		t.Fatalf("answer keys or option declaration order lost: %v", answers)
	}
	d.ToggleOption(1, "默认", true)
	if !d.AllAnswered(questions) || d.BuildAnswers(questions)["模块？"] != "记忆" || answers["模块？"] != "默认,记忆" {
		t.Fatal("deselecting one multi-option affected another or mutated a submitted snapshot")
	}
	d.ToggleOption(0, "自定义", false)
	if d.AllAnswered(questions) || d.BuildAnswers(questions) != nil {
		t.Fatal("clicking the selected single option again must disable submission")
	}
}

func TestPermissionResolutionIsOptIn(t *testing.T) {
	var unconfirmed PermissionDecision
	deny := unconfirmed.Request("s", "r")
	allow := PermissionAllow.Request("s", "r")
	if deny.Allow || deny.Reason == "" || deny.SessionID != "s" || deny.RequestID != "r" || deny != PermissionDeny.Request("s", "r") {
		t.Fatalf("unconfirmed decision did not deny the original request: %+v", deny)
	}
	if !allow.Allow || allow.Reason != "" || allow.RequestID != deny.RequestID || allow.SessionID != deny.SessionID {
		t.Fatalf("explicit confirmation: %+v", allow)
	}
}

func TestPermissionPreviewDoesNotDiscardUnknownSafetyFields(t *testing.T) {
	if got := FormatPermissionPreview(`{"impact":"读写文件","path":"目录/文件","action":"核对"}`); got != "操作：核对\n路径：目录/文件\n影响：读写文件" {
		t.Fatalf("known preview reordered or altered values: %q", got)
	}
	for _, raw := range []string{`{"path":"a","warning":"不可撤销"}`, `{"impact":["warning"]}`, `{"action":null}`, `{"path":`, "{}"} {
		if got := FormatPermissionPreview(raw); got != raw {
			t.Errorf("unfamiliar preview %q became %q", raw, got)
		}
	}
	prefix := strings.Repeat("界", 4000)
	if got := FormatPermissionPreview(prefix + "😀"); got != prefix+"\n…（截断）" {
		t.Fatal("long raw preview cut a rune or omitted the truncation notice")
	}
}

func TestCanSendRequiresContentAndEveryGate(t *testing.T) {
	ready := SendPreconditions{Draft: "\t　\n"}
	if CanSend(ready) {
		t.Fatal("whitespace alone became a prompt")
	}
	ready.AttachmentCount = 1
	if !CanSend(ready) {
		t.Fatal("an attachment-only draft must send")
	}
	ready.AttachmentCount, ready.Draft = 0, " 正文 "
	ready.HasTeam = true
	if !CanSend(ready) {
		t.Fatal("ready direct team conversations may send text")
	}
	for name, block := range map[string]func(*SendPreconditions){
		"queued":                   func(p *SendPreconditions) { p.Queued = true },
		"unresolved or busy team":  func(p *SendPreconditions) { p.TeamBlocked = true },
		"reader":                   func(p *SendPreconditions) { p.ReadOnly = true },
		"deleting":                 func(p *SendPreconditions) { p.Deleting = true },
		"replay pending or failed": func(p *SendPreconditions) { p.SessionUnready = true },
		"stream":                   func(p *SendPreconditions) { p.Streaming = true },
		"compaction":               func(p *SendPreconditions) { p.Compacting = true },
		"files loading":            func(p *SendPreconditions) { p.LoadingAttachments = true },
	} {
		p := ready
		p.AttachmentCount = 1
		block(&p)
		if CanSend(p) {
			t.Errorf("%s gate let a nonempty draft through", name)
		}
	}
}

func TestModelSwitchSeparatesRecreateFromNextDefault(t *testing.T) {
	for _, tc := range []struct {
		p                   PromptPolicy
		messages            int
		canSwitch, recreate bool
	}{
		{PromptPolicy{}, 0, true, true}, {PromptPolicy{}, 1, true, false},
		{PromptPolicy{Streaming: true}, 0, true, false},
		{PromptPolicy{HasTeam: true}, 0, false, false},
		{PromptPolicy{Compacting: true}, 0, false, false},
	} {
		p := tc.p
		if p.CanSwitchModel() != tc.canSwitch || ShouldRecreateOnModelSwitch(p.HasTeam, p.Streaming, p.Compacting, tc.messages) != tc.recreate {
			t.Errorf("model change with %+v and %d messages", p, tc.messages)
		}
	}
}

func TestParseTypedMentionRuneBoundaries(t *testing.T) {
	for _, tc := range []struct {
		text    string
		caret   int
		trigger rune
		start   int
		query   string
	}{
		{"📁（@团队 好", 5, '@', 2, "团队"}, {"甲　@乙", 99, '@', 2, "乙"},
		{"[@", 2, '@', 1, ""}, {"（～任", 3, '~', 1, "任"},
		{"@成员", -1, 0, 0, ""}, {"user@host", 9, 0, 0, ""},
		{"甲@乙", 3, 0, 0, ""}, {"@bot 完", 6, 0, 0, ""}, {"📁 [@src/go", 99, 0, 0, ""},
	} {
		trigger, start, query, ok := ParseTypedMentionRange(tc.text, tc.caret)
		if trigger != tc.trigger || start != tc.start || query != tc.query || ok != (tc.trigger != 0) {
			t.Errorf("%q at %d: got (%q, %d, %q, %v)", tc.text, tc.caret, trigger, start, query, ok)
		}
	}
}

func TestTypedMentionEdit(t *testing.T) {
	for _, tc := range []struct {
		text    string
		caret   int
		trigger rune
		token   string
		want    MentionEdit
	}{
		{"📁（@团  后缀", 4, '@', "团队😀", MentionEdit{2, 5, "@团队😀 "}},
		{"（～任  尾", 3, '~', "任务", MentionEdit{1, 4, "~任务 "}},
		{"/设\t尾", 2, '/', "设计", MentionEdit{0, 2, "/skill:设计 "}},
		{"/b", 2, '/', "skill:build", MentionEdit{0, 2, "/skill:build "}},
		{"#x", 99, '#', "工具", MentionEdit{0, 2, "#工具 "}},
	} {
		edit, ok := TypedMentionEdit([]rune(tc.text), tc.caret, tc.trigger, tc.token)
		if !ok || edit != tc.want {
			t.Errorf("%q at %d: got (%+v, %v), want %+v", tc.text, tc.caret, edit, ok, tc.want)
		}
	}
	if _, ok := TypedMentionEdit([]rune("#x"), 2, '@', "bot"); ok {
		t.Fatal("stale @ candidate replaced an MCP query")
	}
}

func TestMentionTriggerEditSelection(t *testing.T) {
	for _, tc := range []struct {
		text          string
		anchor, caret int
		want          MentionEdit
	}{
		{"📄删除正文", 3, 1, MentionEdit{1, 3, " @"}},
		{"📄　正文", 2, 2, MentionEdit{2, 2, "@"}},
		{"📄", 99, -1, MentionEdit{0, 1, "@"}},
	} {
		if edit := MentionTriggerEdit([]rune(tc.text), tc.anchor, tc.caret); edit != tc.want {
			t.Errorf("%q selection (%d, %d): got %+v, want %+v", tc.text, tc.anchor, tc.caret, edit, tc.want)
		}
	}
}

func TestMentionSourcesPreserveRanksAndOnlyLimitFiles(t *testing.T) {
	paths := []string{"a/long-note", "b/NOTE.md", "c/note-two", "note/root", "note/root"}
	e := MentionEngine{Members: []string{"小Note", " ", "NOTES"}, Files: paths}
	var tokens []string
	for _, opt := range e.Options("NoTe") {
		tokens = append(tokens, opt.Token)
	}
	if want := []string{"小Note", "NOTES", "note/root", "b/NOTE.md", "c/note-two", "a/long-note"}; !slices.Equal(tokens, want) {
		t.Fatalf("stable source/path/basename/substring ranking: %v", tokens)
	}
	if got := FilterMentionFiles(paths, "\x00NOTE", 2); !slices.Equal(got, []string{"note/root", "b/NOTE.md"}) {
		t.Fatalf("file limit applied before ranking: %v", got)
	}
	e.Members, e.Files = []string{"成员"}, strings.Fields("a b c d e f g h i j k l m")
	all := e.Options("")
	if len(all) != 14 || all[0].Token != "成员" || all[1].Token != "bot" || all[13].Token != "l" {
		t.Fatalf("file limit consumed member/assistant slots: %v", all)
	}
	if aliases := e.Options("SaBlE"); len(aliases) != 1 || aliases[0].Token != "bot" {
		t.Fatalf("assistant alias inserted the wrong token: %v", aliases)
	}
}

func TestToolPreviewAndStoredTimeBoundaries(t *testing.T) {
	if got := ExtractToolPreview(`{"command":"second","path":"dir/记录"`); got != "dir/记录" {
		t.Fatalf("partial input lost preferred path: %q", got)
	}
	if got := ExtractToolPreview(`{"other":true}`); got != `{"other":true}` {
		t.Fatalf("unrecognized tool input lost: %q", got)
	}
	prefix := strings.Repeat("a", 71)
	if got := ExtractToolPreview(`{"url":"` + prefix + `界面"}`); got != prefix+"…" || !utf8.ValidString(got) {
		t.Fatalf("preview cut a multibyte path: %q", got)
	}
	at := time.Date(2026, 11, 10, 9, 0, 0, 0, time.Local)
	const gap = 5 * time.Minute
	if ShouldStartTimeGroup(at, time.Time{}, gap) || !ShouldStartTimeGroup(time.Time{}, at, gap) ||
		ShouldStartTimeGroup(at, at.Add(gap-time.Nanosecond), gap) || !ShouldStartTimeGroup(at, at.Add(gap), gap) {
		t.Fatal("undated, first or exact time-gap boundary changed")
	}
	midnight := time.Date(2026, 11, 11, 0, 0, 0, 0, time.Local)
	otherZone := midnight.In(time.FixedZone("other", -12*3600))
	if !ShouldStartTimeGroup(midnight.Add(-time.Second), otherZone, gap) || ShouldStartTimeGroup(midnight, otherZone, gap) {
		t.Fatal("grouping used the timestamp's zone instead of the local calendar")
	}
	if FormatMessageTime(otherZone, midnight) != "今天 00:00" || FormatMessageTime(at, midnight) != "11-10 09:00" ||
		FormatMessageTime(at.AddDate(-1, 0, 0), midnight) != "2025-11-10 09:00" || FormatMessageTime(time.Time{}, midnight) != "" {
		t.Fatal("stored times became ambiguous or an undated entry acquired a date")
	}
}

func TestActivityProjectionAndStaticStreamBudget(t *testing.T) {
	s := ActivitySnapshot{Streaming: true}
	check := func(want ActivityState, label string) {
		t.Helper()
		if got := s.State(); got != want || ResolveActivityPhase(got) != label {
			t.Fatalf("%+v: %q / %q", s, got, ResolveActivityPhase(got))
		}
	}
	check(ActivityThinking, "正在思考…")
	s.HasText = true
	check(ActivityWorking, "运行中…")
	tool := "GREP_FILE"
	s.RunningTool = &tool
	check(ActivitySearching, "正在查找…")
	tool = "message_bot"
	check(ActivitySending, "正在协作…")
	s.TeamRunState = "needs_attention"
	check(ActivityWaiting, "等待运行…")
	s.Compacting = true
	check(ActivityThinking, "正在思考…")
	s.AwaitingUser = true
	check(ActivityAlert, "等待处理…")

	p := TranscriptProjector{HasThinking: true}
	if p.Indicator() != IndicatorActivity {
		t.Fatal("hidden reasoning left the first-token wait blank")
	}
	p.ShowThinking = true
	if p.Indicator() != IndicatorHidden {
		t.Fatal("visible reasoning ran a competing loader")
	}
	p.ShowThinking, p.HasTools = false, true
	if p.Indicator() != IndicatorHidden {
		t.Fatal("visible tool ran a competing loader")
	}
	p.HasText = true
	if p.Indicator() != IndicatorStaticDot {
		t.Fatal("text stream would keep scheduling activity frames")
	}
	p.Done = true
	if p.Indicator() != IndicatorHidden {
		t.Fatal("completed replies kept a stream indicator")
	}
}
