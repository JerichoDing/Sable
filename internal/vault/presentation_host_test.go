package vault

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"sable/internal/pi"
	"sable/internal/protocol"
)

func TestPresentationCoordinator_AckTimeoutCancelUnavailable(t *testing.T) {
	// Default timeout must be 8s.
	defaultCoord := NewPresentationCoordinator(0)
	if defaultCoord.Timeout() != 8*time.Second {
		t.Fatalf("default timeout = %s, want 8s", defaultCoord.Timeout())
	}

	// No subscriber -> immediate PresentationUnavailable.
	ack, err := defaultCoord.Present(context.Background(), PresentationRequest{
		RelativePath: "notes/a.md",
	})
	if err != nil {
		t.Fatalf("Present without subscriber err = %v, want nil", err)
	}
	if ack.Status != PresentationUnavailable {
		t.Fatalf("Present without subscriber status = %q, want unavailable", ack.Status)
	}

	// Opened / Queued / Blocked ACKs.
	for _, status := range []PresentationStatus{PresentationOpened, PresentationQueued, PresentationBlocked} {
		t.Run(string(status), func(t *testing.T) {
			coord := NewPresentationCoordinator(2 * time.Second)
			events, unsub := coord.Subscribe()
			defer unsub()

			go func() {
				ev := <-events
				if ev.Type != PresentationEventOpen {
					return
				}
				coord.Complete(ev.Request.RequestID, PresentationAck{
					Status: status,
					Reason: "ui-" + string(status),
				})
			}()

			got, err := coord.Present(context.Background(), PresentationRequest{
				RelativePath: "notes/spec.md",
				Heading:      "API",
			})
			if err != nil {
				t.Fatalf("Present(%s) err: %v", status, err)
			}
			if got.Status != status || got.RelativePath != "notes/spec.md" || got.Heading != "API" {
				t.Fatalf("Present(%s) got %+v", status, got)
			}
		})
	}

	// Timeout returns ErrPresentationTimeout and broadcasts cancelled event.
	t.Run("timeout", func(t *testing.T) {
		coord := NewPresentationCoordinator(60 * time.Millisecond)
		events, unsub := coord.Subscribe()
		defer unsub()

		got, err := coord.Present(context.Background(), PresentationRequest{
			RelativePath: "notes/slow.md",
		})
		if !errors.Is(err, ErrPresentationTimeout) {
			t.Fatalf("timeout err = %v, want ErrPresentationTimeout", err)
		}
		if got.Status != PresentationUnavailable {
			t.Fatalf("timeout status = %q, want unavailable", got.Status)
		}

		// Expect open followed by cancelled event.
		ev1 := <-events
		ev2 := <-events
		if ev1.Type != PresentationEventOpen || ev2.Type != PresentationEventCancelled {
			t.Fatalf("expected [open, cancelled], got [%s, %s]", ev1.Type, ev2.Type)
		}
		if coord.PendingCount() != 0 {
			t.Fatalf("PendingCount after timeout = %d, want 0", coord.PendingCount())
		}
	})

	// Context cancellation returns context.Canceled and broadcasts cancelled event.
	t.Run("ctx_cancel", func(t *testing.T) {
		coord := NewPresentationCoordinator(5 * time.Second)
		events, unsub := coord.Subscribe()
		defer unsub()

		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			ev := <-events
			if ev.Type == PresentationEventOpen {
				cancel()
			}
		}()

		got, err := coord.Present(ctx, PresentationRequest{
			RelativePath: "notes/cancel.md",
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("ctx cancel err = %v, want context.Canceled", err)
		}
		if got.Status != PresentationCancelled {
			t.Fatalf("ctx cancel status = %q, want cancelled", got.Status)
		}

		select {
		case ev := <-events:
			if ev.Type != PresentationEventCancelled {
				t.Fatalf("expected cancelled event, got %s", ev.Type)
			}
		case <-time.After(1 * time.Second):
			t.Fatalf("timed out waiting for cancelled broadcast")
		}
	})

	// CancelAll unblocks pending requests as unavailable.
	t.Run("cancel_all", func(t *testing.T) {
		coord := NewPresentationCoordinator(5 * time.Second)
		events, unsub := coord.Subscribe()
		defer unsub()

		done := make(chan PresentationAck, 1)
		go func() {
			ack, _ := coord.Present(context.Background(), PresentationRequest{
				RelativePath: "notes/switch.md",
			})
			done <- ack
		}()

		ev := <-events
		if ev.Type != PresentationEventOpen {
			t.Fatalf("expected open event, got %s", ev.Type)
		}
		coord.CancelAll("vault switched")

		ack := <-done
		if ack.Status != PresentationUnavailable {
			t.Fatalf("CancelAll status = %q, want unavailable", ack.Status)
		}
	})
}

func TestNativeHost_VaultOpenSecurityAndHandshake(t *testing.T) {
	dataDir := t.TempDir()
	vaultDir := t.TempDir()

	if err := os.MkdirAll(filepath.Join(vaultDir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vaultDir, "docs", "guide.md"), []byte("# Guide\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	svc, err := NewService(ServiceOptions{
		DataDir:             dataDir,
		DisableAutoWatch:    true,
		PresentationTimeout: 2 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer func() { _ = svc.Close() }()

	host := NewNativeHost(svc)
	handler := host.Handler()

	// Unconfigured vault returns ErrVaultNotConfigured.
	callOpen := func(args OpenArgs) protocol.NativeCall {
		raw, _ := json.Marshal(args)
		return protocol.NativeCall{
			SessionID:  "sess-1",
			RunID:      "run-1",
			Capability: CapabilityVault,
			Action:     ActionOpen,
			Args:       json.RawMessage(raw),
		}
	}

	_, err = handler(context.Background(), pi.NativeScope{
		SessionID:   "sess-1",
		TriggeredBy: "user",
	}, callOpen(OpenArgs{RelativePath: "docs/guide.md"}))
	if !errors.Is(err, ErrVaultNotConfigured) {
		t.Fatalf("unconfigured vault err = %v, want ErrVaultNotConfigured", err)
	}

	// Configure active vault.
	_, _, err = svc.Configure(VaultConfig{RootPath: vaultDir, DisplayName: "Vault"})
	if err != nil {
		t.Fatalf("Configure: %v", err)
	}

	// Automation and delegation triggers MUST be rejected with ErrPermissionDenied.
	for _, trigger := range []string{"automation", "delegation", "AUTOMATION", "Delegation"} {
		_, err := handler(context.Background(), pi.NativeScope{
			SessionID:   "sess-bg",
			TriggeredBy: trigger,
		}, callOpen(OpenArgs{RelativePath: "docs/guide.md"}))
		if !errors.Is(err, ErrPermissionDenied) {
			t.Errorf("TriggeredBy=%q err = %v, want ErrPermissionDenied", trigger, err)
		}
	}

	// Invalid path, non-.md file, missing file, block heading rejected.
	if _, err := handler(context.Background(), pi.NativeScope{SessionID: "s", TriggeredBy: "user"}, callOpen(OpenArgs{RelativePath: "../escape.md"})); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("traversal err = %v, want ErrInvalidPath", err)
	}
	if _, err := handler(context.Background(), pi.NativeScope{SessionID: "s", TriggeredBy: "user"}, callOpen(OpenArgs{RelativePath: "docs/image.png"})); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("non-md err = %v, want ErrInvalidPath", err)
	}
	if _, err := handler(context.Background(), pi.NativeScope{SessionID: "s", TriggeredBy: "user"}, callOpen(OpenArgs{RelativePath: "docs/missing.md"})); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing err = %v, want ErrNotFound", err)
	}
	if _, err := handler(context.Background(), pi.NativeScope{SessionID: "s", TriggeredBy: "user"}, callOpen(OpenArgs{RelativePath: "docs/guide.md", Heading: "^block"})); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("block heading err = %v, want ErrInvalidPath", err)
	}

	// Interactive user open succeeds for file + heading and for folder.
	events, unsub := svc.Presentation().Subscribe()
	defer unsub()

	go func() {
		for ev := range events {
			if ev.Type == PresentationEventOpen {
				svc.Presentation().Complete(ev.Request.RequestID, PresentationAck{
					Status: PresentationOpened,
				})
			}
		}
	}()

	res, err := handler(context.Background(), pi.NativeScope{
		SessionID:   "sess-user",
		TriggeredBy: "user",
	}, callOpen(OpenArgs{RelativePath: "docs/guide.md", Heading: "Overview"}))
	if err != nil {
		t.Fatalf("user file open err: %v", err)
	}
	ack, ok := res.(PresentationAck)
	if !ok || ack.Status != PresentationOpened || ack.Kind != "file" || ack.RelativePath != "docs/guide.md" || ack.Heading != "Overview" {
		t.Fatalf("unexpected file open ack: %#v", res)
	}

	resFolder, err := handler(context.Background(), pi.NativeScope{
		SessionID:   "sess-user",
		TriggeredBy: "user",
	}, callOpen(OpenArgs{Kind: "folder", RelativePath: "docs"}))
	if err != nil {
		t.Fatalf("user folder open err: %v", err)
	}
	ackFolder, ok := resFolder.(PresentationAck)
	if !ok || ackFolder.Status != PresentationOpened || ackFolder.Kind != "folder" || ackFolder.RelativePath != "docs" {
		t.Fatalf("unexpected folder open ack: %#v", resFolder)
	}
}

func TestService_ScopedIdentityAndSelectCandidate(t *testing.T) {
	dataDir := t.TempDir()
	vaultDir := t.TempDir()
	obsidianJSON := filepath.Join(t.TempDir(), "obsidian.json")
	raw, _ := json.Marshal(map[string]any{
		"vaults": map[string]any{
			"v1": map[string]any{"path": vaultDir, "ts": 1000, "open": true},
		},
	})
	if err := os.WriteFile(obsidianJSON, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	svc, err := NewService(ServiceOptions{
		DataDir:          dataDir,
		DisableAutoWatch: true,
		Discovery: DiscoveryOptions{
			DataDir:          dataDir,
			ObsidianJSONPath: obsidianJSON,
		},
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer func() { _ = svc.Close() }()

	// SelectCandidate succeeds for authorized candidate and fails for arbitrary path.
	if _, _, err := svc.SelectCandidate(t.TempDir()); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("SelectCandidate unauthorized err = %v, want ErrPermissionDenied", err)
	}
	_, id1, err := svc.SelectCandidate(vaultDir)
	if err != nil {
		t.Fatalf("SelectCandidate authorized: %v", err)
	}

	scoped := svc.WithIdentity(id1)
	if _, err := scoped.WriteDocument(WriteDocumentRequest{
		RelativePath:    "welcome.md",
		Content:         "# Welcome\n",
		CreateIfMissing: true,
	}); err != nil {
		t.Fatalf("scoped WriteDocument: %v", err)
	}

	// Switch to managed vault -> scoped handle for id1 must fail with ErrStaleIdentity.
	_, _, err = svc.SelectCandidate(ManagedVaultPath(dataDir))
	if err != nil {
		t.Fatalf("SelectCandidate managed: %v", err)
	}
	if _, err := scoped.ReadDocument("welcome.md"); !errors.Is(err, ErrStaleIdentity) {
		t.Fatalf("stale scoped ReadDocument err = %v, want ErrStaleIdentity", err)
	}

	st := svc.Status()
	if !st.Configured || !st.Available || st.Config == nil || st.Identity == nil {
		t.Fatalf("unexpected status: %+v", st)
	}
}
