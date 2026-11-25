package team

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"mygo-pilot/internal/pi"
	"mygo-pilot/internal/protocol"
)

type lostAckRuntime struct{ pi.Client }

func (r lostAckRuntime) Prompt(ctx context.Context, p protocol.PromptRequest) error {
	if err := r.Client.Prompt(ctx, p); err != nil {
		return err
	}
	if p.RunID == "old" {
		return errors.New("fixture: lost acceptance acknowledgement")
	}
	return nil
}
func (r lostAckRuntime) QuiesceRun(ctx context.Context, p protocol.QuiesceRunRequest) (protocol.QuiesceRunResponse, error) {
	return r.Client.(interface {
		QuiesceRun(context.Context, protocol.QuiesceRunRequest) (protocol.QuiesceRunResponse, error)
	}).QuiesceRun(ctx, p)
}

func TestHostRealSDKQuiescesUnknownWithoutStoppingAnotherBot(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PI_SIDECAR_SESSION_MODE", "")
	s, _ := fixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	entered := make(chan string, 4)
	release := make(chan struct{})
	defer close(release)
	localModel(t, s, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "hold-worker") || strings.Contains(string(body), "hold-main") {
			entered <- string(body)
			select {
			case <-r.Context().Done():
			case <-ctx.Done():
			case <-release:
			}
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"id\":\"fixture\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"resumed locally\"},\"finish_reason\":null}]}\n\ndata: {\"id\":\"fixture\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	})
	main, err := s.Bot(ctx, "t", "main")
	if err != nil {
		t.Fatal(err)
	}
	main.Model = "team-fixture/local"
	if err = s.UpdateBot(ctx, "main", main); err != nil {
		t.Fatal(err)
	}
	mainContext, err := s.DirectContext(ctx, "t", "main", "main")
	if err != nil {
		t.Fatal(err)
	}
	client, err := pi.Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	runtime := lostAckRuntime{client}
	h := NewHost(s, runtime)
	defer h.Disconnect()
	events := make(chan protocol.Event, 32)
	eventErrors := make(chan error, 1)
	go func() {
		for e := range client.Events() {
			if err := h.HandleEvent(e); err != nil {
				select {
				case eventErrors <- err:
				default:
				}
			}
			if e.Type == protocol.EventSessionEnd {
				events <- e
			}
		}
	}()
	if r, err := h.Submit(ctx, "t", "worker", "c", "old", "old-request", Prompt{Text: "hold-worker"}); err == nil || r.State != "interrupted" {
		t.Fatal(r, err)
	}
	if _, err := h.Submit(ctx, "t", "main", mainContext.ID, "parallel", "parallel-request", Prompt{Text: "hold-main"}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		select {
		case <-entered:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	resolved, err := h.ResolveUnknown(ctx, "t", "main", "old", "resolution", "本机已核对，保留未知结果")
	if err != nil || resolved.State != "abandoned" {
		t.Fatal(resolved, err)
	}
	mainRun, err := s.Run(ctx, "t", "parallel")
	if err != nil || mainRun.State != "running" {
		t.Fatal("unrelated Bot was stopped", mainRun, err)
	}
	// Closing one SDK instance must not invalidate the other one's control path.
	if err := h.Cancel(ctx, "t", "main", "parallel"); err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case e := <-events:
			if e.RunID == "parallel" {
				if e.Outcome != "cancelled" {
					t.Fatal(e)
				}
				goto stopped
			}
		case err := <-eventErrors:
			t.Fatal(err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
stopped:
	binding, err := s.ContextBinding(ctx, "t", "worker", "c")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.OpenContext(ctx, "t", "worker", "c", true); err != nil {
		t.Fatal(err)
	}
	if err := client.Prompt(ctx, protocol.PromptRequest{SessionID: binding.SessionID, RunID: "old", Text: "late old task"}); err == nil {
		t.Fatal("late old Run dispatched after resolution")
	}
	// No replacement request was sent by manual resolution itself.
	select {
	case <-entered:
		t.Fatal("resolution repeated model work")
	default:
	}
}
