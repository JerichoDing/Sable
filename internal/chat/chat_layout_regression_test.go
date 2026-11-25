package chat

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestStreamBenchmarkFixtureUsesAssistant(t *testing.T) {
	ch, tt, m := newStreamBenchmarkFixture()
	if len(ch.messages) != 2 || m != ch.messages[1] || m.mine || m.done {
		t.Fatal("stream benchmark must target the unfinished assistant, not the user bubble")
	}
	userText := ch.messages[0].text
	m.text = "assistant-benchmark-marker"
	tt.Frame()
	if ch.messages[0].text != userText || !ch.streaming() || !tt.HasText(m.text) {
		t.Fatal("benchmark fixture does not exercise the actual streaming assistant view")
	}
}

// A long code line/table must not make the assistant's content column wider
// than the viewport. Markdown retains its own horizontal scrolling behavior.
func TestUIAuditAssistantLongContentWidth(t *testing.T) {
	for _, width := range []int{360, 640, 900} {
		for _, dark := range []bool{false, true} {
			for _, done := range []bool{false, true} {
				t.Run(fmt.Sprintf("w%d/dark%t/done%t", width, dark, done), func(t *testing.T) {
					ch := New("")
					ch.messages = []*message{{id: 1, done: done, text: "```text\n" + strings.Repeat("long_identifier_", 60) + "\n```\n\n| field | value |\n| --- | --- |\n| name | " + strings.Repeat("wide", 40) + " |\n\nassistant-width-marker"}}
					tt := ui.NewTester(ch.ViewCompact, width, 680)
					tt.SetDark(dark)
					tt.Frame()
					auditInside(t, tt, "assistant-width-marker", float32(width), 680)
					action := "停止"
					if done {
						action = "发送"
					}
					auditInside(t, tt, action, float32(width), 680)
				})
			}
		}
	}
}
