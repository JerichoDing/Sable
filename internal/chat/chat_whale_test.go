package chat

import (
	"bytes"
	"image"
	"image/png"
	"mygo-pilot/internal/team"
	"mygo-pilot/internal/theme"
	"mygo-pilot/internal/whale"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestWhaleFollowsAgentActivity(t *testing.T) {
	ch := New("")
	if ch.whaleState() != whale.Idle {
		t.Fatal("empty session should be idle")
	}
	m := &message{id: 1}
	ch.messages = []*message{m}
	if ch.whaleState() != whale.Thinking {
		t.Fatal("first-token wait should think")
	}
	m.text = "answer"
	if ch.whaleState() != whale.Working {
		t.Fatal("text stream should work")
	}
	m.tools = []*toolCall{{name: "read_file", state: toolRunning}}
	if ch.whaleState() != whale.Searching {
		t.Fatal("reading should search")
	}
	m.tools = append(m.tools, &toolCall{name: "write_file", state: toolRunning})
	if ch.whaleState() != whale.Working {
		t.Fatal("latest running write should work")
	}
	m.tools[1].state = toolDone
	if ch.whaleState() != whale.Searching {
		t.Fatal("finished tool must not hide another active tool")
	}
	m.tools[0].name = "message_bot"
	if ch.whaleState() != whale.Sending {
		t.Fatal("message tool should send")
	}
	ch.question = &pendingQuestion{}
	if ch.whaleState() != whale.Alert {
		t.Fatal("user question must override running activity")
	}
	ch.question = nil
	m.done = true
	if ch.whaleState() != whale.Idle {
		t.Fatal("completed run should return idle")
	}
	ch.compacting = true
	if ch.whaleState() != whale.Thinking {
		t.Fatal("compaction should think")
	}
}

func TestChatTitleAvatarPetRespectsMotionSetting(t *testing.T) {
	frames := make([][]byte, 2)
	for i, motion := range []whale.Motion{whale.Normal, whale.Quiet} {
		ch := New("")
		ch.SetCharacterMotion(motion)
		tt := ui.NewTester(func(c *ui.Context) { ch.pal = theme.PaletteFor(c.Theme()); ch.titleCapsule(c) }, 320, 100)
		tt.Frame()
		r, ok := tt.Find("会话角色")
		if !ok {
			t.Fatal("title missing")
		}
		x := r.X + r.W/2
		y := r.Y + r.H/2
		tt.Move(x, y)
		tt.Advance(theme.MotionSlow)
		tt.Frame()
		crop := image.Rect(int(x-theme.ChatTitleAvatarSize/2), int(y-theme.ChatTitleAvatarSize/2), int(x+theme.ChatTitleAvatarSize/2), int(y+theme.ChatTitleAvatarSize/2))
		var b bytes.Buffer
		if err := png.Encode(&b, tt.Image().SubImage(crop)); err != nil {
			t.Fatal(err)
		}
		frames[i] = b.Bytes()
		if err := tt.Click("会话详情"); err != nil {
			t.Fatal(err)
		}
		if !ch.PanelOpen() {
			t.Fatal("avatar feedback intercepted title action")
		}
	}
	if bytes.Equal(frames[0], frames[1]) {
		t.Fatal("title avatar did not respond to hover in normal mode")
	}
}

func TestWhaleReflectsTeamRunAndNewSubmission(t *testing.T) {
	ch := New("")
	ch.team = &teamConversation{run: team.Run{ID: "old"}}
	for _, tc := range []struct {
		state string
		want  whale.State
	}{
		{"accepted", whale.Waiting},
		{"running", whale.Working},
		{"cancelling", whale.Working},
		{"interrupted", whale.Waiting},
		{"needs_attention", whale.Waiting},
		{"failed", whale.Alert},
		{"succeeded", whale.Idle},
	} {
		ch.team.run.State = tc.state
		if got := ch.whaleState(); got != tc.want {
			t.Fatalf("run %q: avatar=%q, want %q", tc.state, got, tc.want)
		}
	}
	ch.manager = &Manager{}
	ch.team.run.State, ch.runActive, ch.runID = "failed", true, "new"
	if got := ch.whaleState(); got != whale.Thinking {
		t.Fatalf("previous failure masked a new run: %q", got)
	}
	ch.team.run.State, ch.runID = "interrupted", "old"
	ch.question = &pendingQuestion{}
	if got := ch.whaleState(); got != whale.Alert {
		t.Fatalf("question did not override run status: %q", got)
	}
	ch.question = nil
	if ch.AwaitingRunReconciliation() {
		t.Fatal("an active submission was treated as an unresolved run")
	}
	ch.runActive = false
	if !ch.AwaitingRunReconciliation() {
		t.Fatal("interrupted run was not available for reconciliation")
	}
	ch.team.run.State = "succeeded"
	if ch.AwaitingRunReconciliation() {
		t.Fatal("completed run remained unresolved")
	}
}

func TestEmptyReplyIndicatorFollowsConversationStatus(t *testing.T) {
	ch := New("")
	m := &message{id: 1}
	ch.messages = []*message{m}
	ch.team = &teamConversation{run: team.Run{ID: "run", State: "accepted"}}
	tt := ui.NewTester(func(c *ui.Context) {
		ch.pal = theme.PaletteFor(c.Theme())
		ch.streamIndicator(c, m)
	}, 320, 80)
	tt.Frame()
	if !tt.HasText("等待运行…") {
		t.Fatal("accepted run did not show its waiting state")
	}
	ch.question = &pendingQuestion{}
	tt.Frame()
	if !tt.HasText("等待处理…") || tt.HasText("等待运行…") {
		t.Fatal("user question did not take precedence in the reply indicator")
	}
	ch.question = nil
	ch.team.run.State = "running"
	tt.Frame()
	if !tt.HasText("正在思考…") || tt.HasText("等待处理…") {
		t.Fatal("resolved question left the wrong reply indicator")
	}
}
