package pi

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"mygo-pilot/internal/protocol"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNativeCrossLanguageRoundTripAndAbort(t *testing.T) {
	bun, err := exec.LookPath("bun")
	if err != nil {
		t.Skip("Bun is required for the cross-language native fixture")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	file, err := filepath.Abs("../../sidecar/test-fixtures/native-sidecar.ts")
	if err != nil {
		t.Fatal(err)
	}
	var bytes [32]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		t.Fatal(err)
	}
	token := hex.EncodeToString(bytes[:])
	home := t.TempDir()
	cmd := exec.CommandContext(ctx, bun, file)
	cmd.Stderr = os.Stderr
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "MYGO_PI_AUTH_TOKEN=") && !strings.HasPrefix(v, "HOME=") && !strings.HasPrefix(v, "USERPROFILE=") && !strings.HasPrefix(v, "PI_CODING_AGENT_DIR=") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	cmd.Env = append(cmd.Env, "MYGO_PI_AUTH_TOKEN="+token, "HOME="+home, "USERPROFILE="+home, "PI_CODING_AGENT_DIR="+filepath.Join(home, "agent"))
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var c *client
	t.Cleanup(func() {
		if c != nil {
			_ = c.Close()
		} else {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	ready := make(chan readyLine, 1)
	go func() {
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			var r readyLine
			if json.Unmarshal(scanner.Bytes(), &r) == nil && r.Event == "ready" {
				ready <- r
				return
			}
		}
	}()
	var r readyLine
	select {
	case r = <-ready:
	case <-ctx.Done():
		t.Fatal("fixture did not start")
	}
	tr, err := dialTransport(ctx, r.Port, token)
	if err != nil {
		t.Fatal(err)
	}
	c = &client{cmd: cmd, transport: tr}
	c.hello, err = c.Hello(ctx)
	if err != nil {
		t.Fatal(err)
	}
	entered := make(chan protocol.NativeCall, 2)
	cancelled := make(chan struct{})
	project := t.TempDir()
	err = c.SetNativeHandler(ctx, []string{"browser"}, func(ctx context.Context, scope NativeScope, call protocol.NativeCall) (any, error) {
		if scope.ProjectRoot != project || scope.SessionID != "s" {
			return nil, context.Canceled
		}
		entered <- call
		if call.Args.(map[string]any)["text"] == "cancel" {
			<-ctx.Done()
			close(cancelled)
			return nil, ctx.Err()
		}
		return map[string]string{"page": "local fixture"}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.CreateSession(ctx, protocol.SessionRequest{ProjectRoot: project, SessionID: "s"}); err != nil {
		t.Fatal(err)
	}
	if err = c.Prompt(ctx, protocol.PromptRequest{SessionID: "s", RunID: "one", Text: "observe"}); err != nil {
		t.Fatal(err)
	}
	select {
	case call := <-entered:
		if call.RunID != "one" {
			t.Fatal("run identity lost")
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	output := ""
	for {
		select {
		case e := <-c.Events():
			if e.Type == protocol.EventMessageDelta {
				output += e.Text
			}
			if e.Type == protocol.EventSessionEnd {
				if e.Outcome != "succeeded" || !strings.Contains(output, "local fixture") {
					t.Fatalf("result=%s outcome=%s", output, e.Outcome)
				}
				goto cancelledRun
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
cancelledRun:
	if err = c.Prompt(ctx, protocol.PromptRequest{SessionID: "s", RunID: "two", Text: "cancel"}); err != nil {
		t.Fatal(err)
	}
	select {
	case call := <-entered:
		if call.RunID != "two" {
			t.Fatalf("cancel handler run=%q, want two", call.RunID)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err = c.Abort(ctx, protocol.AbortRequest{SessionID: "s", RunID: "two"}); err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case e := <-c.Events():
			if e.Type == protocol.EventSessionEnd && e.RunID == "two" {
				if e.Outcome != "cancelled" {
					t.Fatalf("aborted run terminal: %+v", e)
				}
				select {
				case <-cancelled:
				case <-ctx.Done():
					t.Fatal("native backend did not observe cancellation")
				}
				_ = c.Close()
				if cmd.ProcessState == nil {
					t.Fatal("sidecar was not reaped")
				}
				return
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}
