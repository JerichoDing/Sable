package chat

import (
	"encoding/json"
	"testing"

	"sable/internal/protocol"
)

func TestImageOnlyPresentationCarriesNames(t *testing.T) {
	files := []attachment{{name: "docs/screen.png", image: &protocol.PromptImage{MimeType: "image/png", Data: "AA=="}}}
	p := messagePresentation("问题", files)
	if p == nil || len(p.ImageNames) != 1 || p.ImageNames[0] != "docs/screen.png" {
		t.Fatalf("image metadata missing: %+v", p)
	}
	data, err := json.Marshal(p)
	if err != nil || string(data) != `{"text":"问题","attachments":[],"imageNames":["docs/screen.png"]}` {
		t.Fatalf("presentation JSON = %s, err = %v", data, err)
	}
}

func TestPresentationRestoresWorkspaceSelectionAndAttachmentBudget(t *testing.T) {
	image, err := imageAttachment("docs/screen.png", composerPNG(t))
	if err != nil {
		t.Fatal(err)
	}
	image.workspacePath = image.name
	workspaceText := textAttachment("docs/note.txt", "内容\n带引号\"")
	workspaceText.workspacePath = workspaceText.name
	ordinary := textAttachment("docs/note.txt", "不同内容")
	files := []attachment{ordinary, image, workspaceText}
	presentation := messagePresentation("问题", files)
	_, images := buildPromptPayload("问题", files)
	restored := presentationFiles(presentation, images)
	if len(restored) != 3 || restored[0].workspacePath != image.name || restored[1].workspacePath != "" || restored[2].workspacePath != workspaceText.name {
		t.Fatalf("workspace identities lost: %+v", restored)
	}
	if restored[1].wireBytes != ordinary.wireBytes || restored[2].wireBytes != workspaceText.wireBytes {
		t.Fatal("restored attachments changed the available wire budget")
	}
	ch := New("")
	ch.sessionID, ch.pending = "session", restored
	ch.openWorkspaceContext()
	if !ch.composer.workspace.selected[image.name] || !ch.composer.workspace.selected[workspaceText.name] || len(ch.composer.workspace.selected) != 2 {
		t.Fatalf("restored selection: %+v", ch.composer.workspace.selected)
	}
	ch.closeWorkspaceContext()
}

func TestPresentedAttachmentsReplayAndRepeatedLiveMessages(t *testing.T) {
	p := &protocol.MessagePresentation{Text: "相同草稿", Attachments: []protocol.TextAttachment{{Name: "说明.md", Content: "内容\n```\n尾部"}}}
	ch := New("")
	ch.onMessageEnd(protocol.Event{Role: "user", EntryID: "first", Text: p.Text, Quote: "引用", Presentation: p})
	ch.onMessageEnd(protocol.Event{Role: "user", EntryID: "second", Text: p.Text, Quote: "引用", Presentation: p})
	if len(ch.messages) != 2 {
		t.Fatalf("distinct messages collapsed: %d", len(ch.messages))
	}
	for _, msg := range ch.messages {
		if msg.text != p.Text || msg.quote != "引用" || len(msg.files) != 1 || msg.files[0].content != p.Attachments[0].Content {
			t.Fatalf("message: %+v", msg)
		}
	}
	ch.onMessageEnd(protocol.Event{Role: "user", EntryID: "third", MessageID: "hist-user-3", Text: p.Text, Quote: "引用", Presentation: p, Replay: true})
	if len(ch.messages) != 3 || ch.lastUser().entryID != "third" {
		t.Fatal("replay lost the distinct message")
	}
}
