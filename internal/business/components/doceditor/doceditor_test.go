package doceditor

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestPreprocessWikiLinksSkipsFrontmatterAndCodeFences(t *testing.T) {
	raw := strings.Join([]string{
		"---",
		"related: [[IgnoredInFrontmatter]]",
		"---",
		"See [[Architecture#Design|Arch Spec]] and ![[diagram.png]].",
		"```md",
		"[[IgnoredInCodeBlock]]",
		"```",
	}, "\n")

	got := PreprocessWikiLinks(raw)
	if !strings.Contains(got, "related: [[IgnoredInFrontmatter]]") {
		t.Fatalf("frontmatter link was unexpectedly transformed: %s", got)
	}
	if !strings.Contains(got, "[[IgnoredInCodeBlock]]") {
		t.Fatalf("code fence link was unexpectedly transformed: %s", got)
	}
	if !strings.Contains(got, "[Arch Spec](sable-vault://wikilink?heading=Design&target=Architecture)") {
		t.Fatalf("wikilink not transformed properly: %s", got)
	}
	if !strings.Contains(got, "![diagram.png](diagram.png)") {
		t.Fatalf("embed image not transformed properly: %s", got)
	}

	target, heading, ok := ParseWikiLinkURL("sable-vault://wikilink?heading=Design&target=Architecture")
	if !ok || target != "Architecture" || heading != "Design" {
		t.Fatalf("ParseWikiLinkURL = (%q, %q, %v)", target, heading, ok)
	}
}

func TestWikiLinksPreserveTOMLAndUnclosedDelimiters(t *testing.T) {
	metadata := "\ufeff+++\r\nrelated = '[[Keep]]'\r\n+++\r\n"
	link := "[Note](sable-vault://wikilink?target=Note)"
	if got := PreprocessWikiLinks(metadata + "[[Note]]"); got != metadata+link {
		t.Fatalf("TOML preview = %q", got)
	}
	if got := PreprocessWikiLinks("---\n[[Note]]"); got != "---\n"+link {
		t.Fatalf("unclosed delimiter hid a body link: %q", got)
	}
}

func TestDocEditorMetadataExpansionBelongsToTheOpenNote(t *testing.T) {
	note := Model{RelativePath: "first.md", Content: "+++\ntitle = '[[Keep]]'\n+++\nBody"}
	tt := ui.NewTester(func(c *ui.Context) { View(c, Props{Model: note}) }, 800, 600)
	tt.SetLocale("en")
	tt.Frame()
	hasMetadata := func() bool { return strings.Contains(strings.Join(tt.Texts(), "\n"), "[[Keep]]") }
	header, ok := tt.Find("Front matter")
	if !ok || hasMetadata() {
		t.Fatalf("expected collapsed metadata, got %q", tt.Texts())
	}
	tt.ClickAt(header.X+header.W/2, header.Y+header.H/2)
	tt.Advance(time.Second)
	if !hasMetadata() {
		t.Fatalf("expanded metadata lost its literal link: %q", tt.Texts())
	}
	note.RelativePath = "second.md"
	tt.Frame()
	if hasMetadata() {
		t.Fatal("the second note inherited the first note's expanded metadata")
	}
}

func TestDocEditorConflictAndQuoteActions(t *testing.T) {
	var mode Mode
	var quoted string
	var reloaded bool
	var saved bool

	tester := ui.NewTester(func(c *ui.Context) {
		View(c, Props{
			Model: Model{
				Title:        "Design.md",
				RelativePath: "Design.md",
				Content:      "# Design\n\n[[Plan#M1]]",
				Mode:         mode,
				SaveState:    SaveDirty,
				Conflict:     true,
				Selection:    "关键设计结论",
			},
			OnModeChange:     func(m Mode) { mode = m },
			OnQuoteToChat:    func(q string) { quoted = q },
			OnReloadExternal: func() { reloaded = true },
			OnSaveNow:        func() { saved = true },
		})
	}, 1024, 768)
	tester.Frame()

	if err := tester.Click("引用选中内容到对话"); err != nil {
		t.Fatalf("%s: %v", "failed to click quote to chat", err)
	}
	if quoted != "关键设计结论" {
		t.Fatalf("quoted = %q", quoted)
	}

	if err := tester.Click("丢弃并重载"); err != nil {
		t.Fatalf("%s: %v", "failed to click reload external", err)
	}
	if !reloaded {
		t.Fatal("expected reloaded=true")
	}

	if err := tester.Click("编辑"); err != nil {
		t.Fatalf("%s: %v", "failed to switch to edit mode", err)
	}
	if mode != ModeEdit {
		t.Fatalf("mode = %v, want ModeEdit", mode)
	}

	if err := tester.Click("立即保存文档"); err != nil {
		t.Fatalf("%s: %v", "failed to click save", err)
	}
	if !saved {
		t.Fatal("expected saved=true")
	}
}
