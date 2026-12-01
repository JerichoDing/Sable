package team

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sable/internal/pi"
	"sable/internal/protocol"
)

func TestProjectBotRealSDKUsesSeparateProjectContexts(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PI_SIDECAR_SESSION_MODE", "")
	s, _ := fixture(t)
	requests := make(chan string, 2)
	localModel(t, s, func(w http.ResponseWriter, r *http.Request) {
		var body any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		data, _ := json.Marshal(body)
		requests <- string(data)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"id\":\"project\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"project reply\"},\"finish_reason\":null}]}\n\ndata: {\"id\":\"project\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client, err := pi.Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	host := NewHost(s, client)
	defer host.Disconnect()
	roots := []string{t.TempDir(), t.TempDir()}
	for i, root := range roots {
		if err := os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte(fmt.Sprintf("PROJECT_CONTEXT_%d", i)), 0600); err != nil {
			t.Fatal(err)
		}
		if err := s.SetProjectBots(ctx, "t", "main", root, nil, []string{"worker"}); err != nil {
			t.Fatal(err)
		}
		binding, err := s.CreateProjectContext(ctx, "t", "main", root, "worker")
		if err != nil {
			t.Fatal(err)
		}
		if err := host.SetArchived(ctx, "t", "main", binding.ID, true); err != nil {
			t.Fatal(err)
		}
		if archived, err := host.GetArchived(ctx, "t", "main", binding.ID); err != nil || !archived {
			t.Fatalf("archive empty context: %v %v", archived, err)
		}
		if err := host.SetArchived(ctx, "t", "main", binding.ID, false); err != nil {
			t.Fatal(err)
		}
		if archived, err := host.GetArchived(ctx, "t", "main", binding.ID); err != nil || archived {
			t.Fatalf("restore empty context: %v %v", archived, err)
		}
		var userEntry, assistantEntry string
		run := fmt.Sprintf("project-run-%d", i)
		question := fmt.Sprintf("question-%d", i)
		presentation := &protocol.MessagePresentation{Text: question, Attachments: []protocol.TextAttachment{{Name: "note.txt", Content: "project attachment"}}}
		expanded := question + "\n\n**附件：note.txt**\n\n```txt\nproject attachment\n```"
		if _, err := host.Submit(ctx, "t", "worker", binding.ID, run, run, Prompt{Text: expanded, Presentation: presentation}); err != nil {
			t.Fatal(err)
		}
		for {
			select {
			case event := <-client.Events():
				if err := host.HandleEvent(event); err != nil {
					t.Fatal(err)
				}
				if event.Type == protocol.EventMessageEnd && event.Role == "user" && event.RunID == run {
					userEntry = event.EntryID
				}
				if event.Type == protocol.EventMessageEnd && event.Role == "assistant" && event.RunID == run {
					assistantEntry = event.EntryID
				}
				if event.Type == protocol.EventSessionEnd && event.RunID == run {
					if event.Outcome != "succeeded" {
						t.Fatal(event)
					}
					goto finished
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
	finished:
		preview, err := host.ProjectSessionPreview(ctx, "t", "main", binding.ID)
		if err != nil || !strings.Contains(preview, "project reply") {
			t.Fatalf("project preview did not show the latest response: %q %v", preview, err)
		}
		historyWithFile, err := host.ReadHistory(ctx, "t", "main", binding.ID, "", 0, 50)
		if err != nil {
			t.Fatal(err)
		}
		foundFile := false
		for _, event := range historyWithFile.Events {
			if event.EntryID == userEntry && event.Presentation != nil && event.Presentation.Text == question && len(event.Presentation.Attachments) == 1 && event.Presentation.Attachments[0].Content == "project attachment" {
				foundFile = true
			}
		}
		if !foundFile {
			t.Fatal("scoped history lost text attachment")
		}
		if _, err := host.ReadHistory(ctx, "t", "unknown-actor", binding.ID, "", 0, 50); err == nil {
			t.Fatal("unauthorized actor read scoped attachment")
		}
		if i == 0 {
			if userEntry == "" {
				t.Fatal("scoped message has no entry identity")
			}
			if err := host.EditMessage(ctx, "t", "unknown-actor", binding.ID, userEntry, question, "edited"); err == nil {
				t.Fatal("unauthorized actor edited message")
			}
			if err := host.EditMessage(ctx, "t", "main", binding.ID, userEntry, question, "edited"); err != nil {
				t.Fatal(err)
			}
			edited, err := host.ReadHistory(ctx, "t", "main", binding.ID, "", 0, 50)
			if err != nil {
				t.Fatal(err)
			}
			foundEdit := false
			for _, event := range edited.Events {
				if event.EntryID == userEntry && event.Text == "edited" && event.Presentation != nil && event.Presentation.Text == "edited" && len(event.Presentation.Attachments) == 1 {
					foundEdit = true
				}
			}
			if !foundEdit {
				t.Fatal("scoped edit did not preserve attachment")
			}
			if err := host.DeleteMessage(ctx, "t", "unknown-actor", binding.ID, userEntry); err == nil {
				t.Fatal("unauthorized actor deleted message")
			}
			if err := host.DeleteMessage(ctx, "t", "main", binding.ID, userEntry); err != nil {
				t.Fatal(err)
			}
			history, err := host.ReadHistory(ctx, "t", "main", binding.ID, "", 0, 50)
			if err != nil {
				t.Fatal(err)
			}
			for _, event := range history.Events {
				if event.EntryID == userEntry {
					t.Fatal("deleted scoped message remained in history")
				}
			}
			if assistantEntry == "" {
				t.Fatal("scoped assistant message missing identity")
			}
			if err := client.CloseSession(ctx, protocol.CloseSessionRequest{SessionID: binding.SessionID}); err != nil {
				t.Fatal(err)
			}
			badScope := &protocol.SessionScope{TeamID: binding.Team, BotID: binding.Bot, ContextID: "other-context"}
			if err := client.DeleteSessionMessage(ctx, protocol.DeleteSessionMessageRequest{ProjectRoot: root, SessionID: binding.SessionID, Scope: badScope, EntryID: assistantEntry}); err == nil {
				t.Fatal("offline deletion crossed context scope")
			}
			if err := host.DeleteMessage(ctx, "t", "main", binding.ID, assistantEntry); err != nil {
				t.Fatal(err)
			}
			history, err = host.ReadHistory(ctx, "t", "main", binding.ID, "", 0, 50)
			if err != nil {
				t.Fatal(err)
			}
			for _, event := range history.Events {
				if event.EntryID == assistantEntry {
					t.Fatal("offline scoped deletion not persisted")
				}
			}
		}
		select {
		case request := <-requests:
			if !strings.Contains(request, fmt.Sprintf("PROJECT_CONTEXT_%d", i)) || strings.Contains(request, fmt.Sprintf("PROJECT_CONTEXT_%d", 1-i)) || strings.Contains(request, fmt.Sprintf("question-%d", 1-i)) {
				t.Fatalf("project context crossed boundaries: %s", request)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}
