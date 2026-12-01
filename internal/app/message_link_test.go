package app

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"sable/internal/appenv"
	"sable/internal/chat"
	"sable/internal/messagelink"
	"sable/internal/protocol"
	"sable/internal/team"
	"sable/internal/testutil"
)

type messageLinkFixtureClient struct {
	*sidebarFixtureClient
	reads   chan protocol.ReadSessionRequest
	creates int
}

func (c *messageLinkFixtureClient) Close() error { return nil }
func (c *messageLinkFixtureClient) CreateSession(_ context.Context, r protocol.SessionRequest) (protocol.SessionResponse, error) {
	c.creates++
	return protocol.SessionResponse{SessionID: r.SessionID}, nil
}
func (c *messageLinkFixtureClient) ReadSession(_ context.Context, r protocol.ReadSessionRequest) (protocol.ReadSessionResponse, error) {
	c.reads <- r
	return protocol.ReadSessionResponse{Events: []protocol.Event{{Type: protocol.EventMessageEnd, SessionID: r.SessionID, EntryID: "entry", Role: "user", Text: "target message", Replay: true}}, NextOffset: -1, Revision: "one", Total: 1}, nil
}
func (c *messageLinkFixtureClient) SearchSessions(context.Context, protocol.SearchSessionsRequest) (protocol.SearchSessionsResponse, error) {
	return protocol.SearchSessionsResponse{}, nil
}
func (c *messageLinkFixtureClient) SetSessionArchived(context.Context, protocol.SetSessionArchivedRequest) error {
	return nil
}

func messageLinkTestApp(t *testing.T) (*App, *messageLinkFixtureClient, chan func()) {
	t.Helper()
	a := newDialogTestApp()
	a.projectRoot = t.TempDir()
	a.projectRoots = []string{a.projectRoot}
	a.chats[0] = a.chat
	a.projectChats = map[string]*chat.Chat{}
	jobs := make(chan func(), 64)
	a.messageLink.post = func(fn func()) { jobs <- fn }
	a.sessionManager = chat.NewManager(nil, a.newChat, func(fn func()) { jobs <- fn })
	a.sessionManager.OnSelect = a.showManagedSession
	c := &messageLinkFixtureClient{sidebarFixtureClient: &sidebarFixtureClient{}, reads: make(chan protocol.ReadSessionRequest, 16)}
	a.sessionManager.UseClient(c)
	t.Cleanup(a.sessionManager.Close)
	return a, c, jobs
}

func runMessageLinkJobs(t *testing.T, jobs <-chan func(), done func() bool) {
	t.Helper()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	for !done() {
		select {
		case fn := <-jobs:
			fn()
		case <-deadline.C:
			t.Fatal("message link did not resolve")
		}
	}
}

func TestMessageLinkOpensPersonalHistoryWithoutStartingAgent(t *testing.T) {
	a, client, jobs := messageLinkTestApp(t)
	loc := messagelink.Location{ProjectRoot: a.projectRoot, SessionID: "session", EntryID: "entry"}
	raw, err := messagelink.Encode(appenv.Test, loc)
	if err != nil {
		t.Fatal(err)
	}
	a.receiveMessageLink(raw)
	tt := ui.NewTester(a.view, 1000, 800)
	runMessageLinkJobs(t, jobs, func() bool { tt.Frame(); _, ok := tt.Find("链接消息"); return ok })
	if a.chat.SessionID() != "session" || client.creates != 0 {
		t.Fatal("link opened wrong session or started an Agent")
	}
	for i := 0; i < 2; i++ {
		select {
		case req := <-client.reads:
			if req.Scope != nil || req.ProjectRoot != loc.ProjectRoot || req.SessionID != loc.SessionID {
				t.Fatalf("wrong personal scope: %+v", req)
			}
		default:
			t.Fatal("missing read-only request")
		}
	}
	a.receiveMessageLink(raw)
	tt.Frame()
	if _, ok := tt.Find("链接消息"); !ok {
		t.Fatal("visible target did not remain selected")
	}
	select {
	case req := <-client.reads:
		t.Fatalf("visible target unexpectedly reread history: %+v", req)
	default:
	}
}

func TestMessageLinkDoesNotOverrideLaterNavigation(t *testing.T) {
	a, _, jobs := messageLinkTestApp(t)
	raw, _ := messagelink.Encode(appenv.Test, messagelink.Location{ProjectRoot: a.projectRoot, SessionID: "session", EntryID: "entry"})
	original := a.chat
	a.receiveMessageLink(raw)
	a.nav = "settings"
	select {
	case fn := <-jobs:
		fn()
	case <-time.After(5 * time.Second):
		t.Fatal("link lookup did not finish")
	}
	if a.nav != "settings" || a.chat != original {
		t.Fatal("late link lookup overrode navigation")
	}
}

func TestMessageLinkResolvesTeamContextWithLocalAuthority(t *testing.T) {
	a, client, jobs := messageLinkTestApp(t)
	service := team.NewServiceWithCredentials(t.TempDir()+"/team.db", &testutil.Credentials{})
	a.teamRuntime = service
	t.Cleanup(func() { _ = service.Close() })
	ctx := context.Background()
	if _, err := service.Attach(ctx, client); err != nil {
		t.Fatal(err)
	}
	store, _, err := service.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Bootstrap(ctx, "team", "Team", "main", a.projectRoot); err != nil {
		t.Fatal(err)
	}
	binding, err := store.DirectContext(ctx, "team", "main", "main")
	if err != nil {
		t.Fatal(err)
	}
	a.sessionManager.TeamConnection = func(c chat.Client) (*team.Store, *team.Host, error) { return service.ForRuntime(c) }
	raw, _ := messagelink.Encode(appenv.Test, messagelink.Location{ProjectRoot: binding.ProjectRoot, SessionID: binding.SessionID, EntryID: "entry", TeamID: binding.Team, ContextID: binding.ID})
	a.receiveMessageLink(raw)
	tt := ui.NewTester(a.view, 1000, 800)
	runMessageLinkJobs(t, jobs, func() bool { tt.Frame(); _, ok := tt.Find("链接消息"); return ok })
	if !a.chat.IsTeam() || client.creates != 0 {
		t.Fatal("team link started an Agent or selected personal chat")
	}
	for i := 0; i < 2; i++ {
		select {
		case req := <-client.reads:
			if req.Scope == nil || req.Scope.TeamID != binding.Team || req.Scope.ContextID != binding.ID || req.SessionID != binding.SessionID {
				t.Fatalf("wrong team scope: %+v", req)
			}
		default:
			t.Fatal("missing scoped history request")
		}
	}
	a.receiveMessageLink(raw)
	select {
	case req := <-client.reads:
		if req.Scope == nil || req.Scope.ContextID != binding.ID {
			t.Fatal("visible team link bypassed current authorization")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("visible team link did not reauthorize")
	}
	select {
	case fn := <-jobs:
		fn()
	case <-time.After(5 * time.Second):
		t.Fatal("team link did not finish")
	}
}

func TestMessageLinkWaitsForConnectionAndRejectsSupersededInput(t *testing.T) {
	a, _, jobs := messageLinkTestApp(t)
	manager := a.sessionManager
	a.sessionManager = nil
	loc := messagelink.Location{ProjectRoot: a.projectRoot, SessionID: "session", EntryID: "entry"}
	raw, _ := messagelink.Encode(appenv.Test, loc)
	a.receiveMessageLink(raw)
	if a.messageLink.pending == nil {
		t.Fatal("link was not retained while connection unavailable")
	}
	a.receiveMessageLink("sable-test://message?broken")
	if a.messageLink.pending != nil {
		t.Fatal("invalid newer link left an older link pending")
	}
	a.receiveMessageLink(raw)
	a.sessionManager = manager
	a.dispatchMessageLink()
	tt := ui.NewTester(a.view, 1000, 800)
	runMessageLinkJobs(t, jobs, func() bool { tt.Frame(); _, ok := tt.Find("链接消息"); return ok })
	if a.chat.SessionID() != loc.SessionID {
		t.Fatal("pending link did not navigate after connection")
	}
}

func TestTeamMessageLinkRejectsForgedSessionBinding(t *testing.T) {
	a, client, jobs := messageLinkTestApp(t)
	service := team.NewServiceWithCredentials(t.TempDir()+"/team.db", &testutil.Credentials{})
	a.teamRuntime = service
	t.Cleanup(func() { _ = service.Close() })
	ctx := context.Background()
	if _, err := service.Attach(ctx, client); err != nil {
		t.Fatal(err)
	}
	store, _, err := service.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Bootstrap(ctx, "team", "Team", "main", a.projectRoot); err != nil {
		t.Fatal(err)
	}
	binding, err := store.DirectContext(ctx, "team", "main", "main")
	if err != nil {
		t.Fatal(err)
	}
	original := a.chat
	raw, _ := messagelink.Encode(appenv.Test, messagelink.Location{ProjectRoot: binding.ProjectRoot, SessionID: "forged", EntryID: "entry", TeamID: binding.Team, ContextID: binding.ID})
	a.receiveMessageLink(raw)
	select {
	case fn := <-jobs:
		fn()
	case <-time.After(5 * time.Second):
		t.Fatal("link lookup did not finish")
	}
	if a.chat != original || a.chat.IsTeam() {
		t.Fatal("forged team binding changed navigation")
	}
	select {
	case req := <-client.reads:
		t.Fatalf("forged team binding reached history: %+v", req)
	default:
	}
}

func TestMessageLinkRetriesAfterConnectionReplacement(t *testing.T) {
	a, _, jobs := messageLinkTestApp(t)
	loc := messagelink.Location{ProjectRoot: a.projectRoot, SessionID: "session", EntryID: "entry"}
	raw, _ := messagelink.Encode(appenv.Test, loc)
	a.receiveMessageLink(raw)
	var first func()
	select {
	case first = <-jobs:
	case <-time.After(5 * time.Second):
		t.Fatal("first lookup did not finish")
	}
	replacement := &messageLinkFixtureClient{sidebarFixtureClient: &sidebarFixtureClient{}, reads: make(chan protocol.ReadSessionRequest, 16)}
	a.sessionManager.UseClient(replacement)
	first()
	tt := ui.NewTester(a.view, 1000, 800)
	runMessageLinkJobs(t, jobs, func() bool { tt.Frame(); _, ok := tt.Find("链接消息"); return ok })
	if a.chat.SessionID() != loc.SessionID || replacement.creates != 0 {
		t.Fatal("reconnection lost the link or started an Agent")
	}
}
