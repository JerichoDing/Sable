package chat

import (
	"context"
	"errors"
	"fmt"
	"github.com/egoist/mygo/ui"
	"sable/internal/theme"
	"testing"
	"time"

	"sable/internal/protocol"
	"sable/internal/team"
)

type scopedHistoryClient struct {
	*scopedManagerClient
	searches   chan protocol.SearchSessionsRequest
	reads      chan protocol.ReadSessionRequest
	binding    team.Context
	searchHook func(context.Context, protocol.SearchSessionsRequest) (protocol.SearchSessionsResponse, error)
	readHook   func(context.Context, protocol.ReadSessionRequest) (protocol.ReadSessionResponse, error)
}

func (c *scopedHistoryClient) SearchSessions(ctx context.Context, r protocol.SearchSessionsRequest) (protocol.SearchSessionsResponse, error) {
	c.searches <- r
	if c.searchHook != nil {
		return c.searchHook(ctx, r)
	}
	return protocol.SearchSessionsResponse{Sessions: []protocol.SessionInfo{{ID: c.binding.SessionID, Cwd: c.binding.ProjectRoot, FirstMessage: "history hit"}}, Total: 1, NextOffset: -1}, nil
}
func (c *scopedHistoryClient) ReadSession(ctx context.Context, r protocol.ReadSessionRequest) (protocol.ReadSessionResponse, error) {
	c.reads <- r
	if c.readHook != nil {
		return c.readHook(ctx, r)
	}
	return protocol.ReadSessionResponse{Events: []protocol.Event{{Type: protocol.EventMessageEnd, SessionID: r.SessionID, Role: "user", Text: "history page", Replay: true}}, Revision: "v1", NextOffset: -1}, nil
}
func (c *scopedHistoryClient) SetSessionArchived(context.Context, protocol.SetSessionArchivedRequest) error {
	return nil
}
func scopedHistoryFixture(t *testing.T) (*managerHarness, *Chat, *scopedHistoryClient) {
	h, service, _, base, b, _ := teamManagerFixture(t)
	c := &scopedHistoryClient{scopedManagerClient: base, binding: b, searches: make(chan protocol.SearchSessionsRequest, 16), reads: make(chan protocol.ReadSessionRequest, 16)}
	host, err := service.Attach(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	h.manager.useClient(c, host)
	ch := New("")
	ch.manager, ch.projectRoot, ch.sessionID = h.manager, b.ProjectRoot, b.SessionID
	ch.team = &teamConversation{binding: b, actor: b.Bot}
	ch.navigationSearchOpen = true
	ch.input = "preserved draft"
	h.manager.views[b.SessionID] = ch
	return h, ch, c
}

func TestScopedHistoryRedactsAttachmentPresentation(t *testing.T) {
	h, _, client := scopedHistoryFixture(t)
	store, host, err := h.manager.teamConnection(client)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveSecret(context.Background(), client.binding.Team, "sample", "fixture-secret", "purpose", true, nil); err != nil {
		t.Fatal(err)
	}
	client.readHook = func(_ context.Context, req protocol.ReadSessionRequest) (protocol.ReadSessionResponse, error) {
		return protocol.ReadSessionResponse{Events: []protocol.Event{{Type: protocol.EventMessageEnd, SessionID: req.SessionID, Role: "user", Text: "fixture-secret", Quote: "fixture-secret", Presentation: &protocol.MessagePresentation{Text: "fixture-secret", Attachments: []protocol.TextAttachment{{Name: "fixture-secret.txt", Content: "fixture-secret"}}, ImageNames: []string{"fixture-secret.png"}}}}, NextOffset: -1}, nil
	}
	result, err := host.ReadHistory(context.Background(), client.binding.Team, client.binding.Bot, client.binding.ID, "", 0, 20)
	if err != nil {
		t.Fatal(err)
	}
	e := result.Events[0]
	if e.Text != "[secret:SAMPLE]" || e.Quote != "[secret:SAMPLE]" || e.Presentation.Text != "[secret:SAMPLE]" || e.Presentation.Attachments[0].Content != "[secret:SAMPLE]" || e.Presentation.Attachments[0].Name != "[secret:SAMPLE].txt" || e.Presentation.ImageNames[0] != "[secret:SAMPLE].png" {
		t.Fatalf("history presentation was not redacted: %+v", e)
	}
}
func TestScopedHistorySearchUsesAuthorizedContext(t *testing.T) {
	h, ch, c := scopedHistoryFixture(t)
	ch.historySearch.allProjects = true
	h.manager.ProjectRoots = func() []string { return []string{"/other"} }
	ch.navigationQuery = "needle"
	ch.searchHistory(false)
	h.until(t, func() bool { return !ch.historySearch.loading })
	select {
	case r := <-c.searches:
		if r.Scope == nil || r.Scope.ContextID != c.binding.ID || r.Scope.BotID != c.binding.Bot || r.Scope.TeamID != c.binding.Team || len(r.ProjectRoots) != 1 || r.ProjectRoots[0] != c.binding.ProjectRoot || r.Query != "needle" {
			t.Fatalf("unscoped or wrong context: %+v", r)
		}
	default:
		t.Fatal("search did not reach authorized runtime")
	}
	if ch.historySearch.err != "" || len(ch.historySearch.rows) != 1 {
		t.Fatalf("missing result: %+v", ch.historySearch)
	}
}

func TestScopedHistoryPreviewUIReadsOnlyContextAndPreservesLive(t *testing.T) {
	for _, keyboard := range []bool{false, true} {
		t.Run(fmt.Sprint(keyboard), func(t *testing.T) {
			h, ch, c := scopedHistoryFixture(t)
			ch.messages = append(ch.messages, &message{text: "live transcript"})
			ch.searchHistory(false)
			h.until(t, func() bool { return !ch.historySearch.loading })
			tt := ui.NewTester(func(ctx *ui.Context) { ch.pal = theme.PaletteFor(ctx.Theme()); ch.NavigationSearch(ctx) }, 800, 800)
			tt.Frame()
			if _, ok := tt.Find("历史项目范围"); ok {
				t.Fatal("team search exposed all-project scope")
			}
			if keyboard {
				tt.Key(0, ui.KeyEnter)
				tt.Frame()
			} else if err := tt.Click("会话 history hit"); err != nil {
				t.Fatal(err)
			}
			if ch.historySearch.preview == nil {
				t.Fatal("selection did not open read-only preview")
			}
			h.until(t, func() bool { return !ch.historySearch.loading })
			tt.Frame()
			select {
			case r := <-c.reads:
				if r.Scope == nil || r.Scope.ContextID != c.binding.ID || r.SessionID != c.binding.SessionID {
					t.Fatalf("unsafe read: %+v", r)
				}
			default:
				t.Fatal("no authorized read")
			}
			if len(ch.historySearch.preview.events) != 1 || ch.historySearch.err != "" {
				t.Fatalf("missing preview: %+v", ch.historySearch)
			}
			if c.creates != 0 || len(h.manager.views) != 1 || ch.input != "preserved draft" || len(ch.messages) != 1 || ch.messages[0].text != "live transcript" || !ch.navigationSearchOpen {
				t.Fatal("read modified live conversation")
			}
			if err := tt.Click("返回上下文历史搜索"); err != nil {
				t.Fatal(err)
			}
			h.until(t, func() bool { return !ch.historySearch.loading })
			if ch.historySearch.preview != nil || len(ch.historySearch.rows) != 1 {
				t.Fatal("back did not restore searchable results")
			}
			tt.Frame()
			if err := tt.Click("会话 history hit"); err != nil {
				t.Fatal(err)
			}
			h.until(t, func() bool { return !ch.historySearch.loading })
			tt.Frame()
			if err := tt.Click("关闭弹窗"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if ch.navigationSearchOpen || ch.historySearch.preview != nil {
				t.Fatal("modal close did not clear the history preview")
			}
		})
	}
}

func TestScopedHistoryReadPageErrorAndRetryUI(t *testing.T) {
	h, ch, c := scopedHistoryFixture(t)
	fail := false
	c.readHook = func(_ context.Context, r protocol.ReadSessionRequest) (protocol.ReadSessionResponse, error) {
		if r.Offset == 1 && fail {
			return protocol.ReadSessionResponse{}, errors.New("page unavailable")
		}
		next := -1
		if r.Offset == 0 {
			next = 1
		}
		return protocol.ReadSessionResponse{Events: []protocol.Event{{Type: protocol.EventMessageEnd, SessionID: r.SessionID, Role: "assistant", Text: fmt.Sprint(r.Offset)}}, Revision: "v1", NextOffset: next}, nil
	}
	ch.searchHistory(false)
	h.until(t, func() bool { return !ch.historySearch.loading })
	ch.openScopedHistory(ch.historySearch.rows[0])
	h.until(t, func() bool { return !ch.historySearch.loading })
	tt := ui.NewTester(func(ctx *ui.Context) { ch.pal = theme.PaletteFor(ctx.Theme()); ch.NavigationSearch(ctx) }, 800, 800)
	fail = true
	tt.Frame()
	if err := tt.Click("加载后续上下文历史消息"); err != nil {
		t.Fatal(err)
	}
	h.until(t, func() bool { return !ch.historySearch.loading })
	p := ch.historySearch.preview
	if ch.historySearch.err == "" || !ch.historySearch.errMore || len(p.events) != 1 || p.next != 1 {
		t.Fatal("failed page lost preview or retry offset")
	}
	fail = false
	tt.Frame()
	if err := tt.Click("重试上下文历史读取"); err != nil {
		t.Fatal(err)
	}
	h.until(t, func() bool { return !ch.historySearch.loading })
	if ch.historySearch.err != "" || len(p.events) != 2 || p.next != -1 {
		t.Fatal("page retry failed")
	}
	<-c.reads
	req := <-c.reads
	retry := <-c.reads
	if req.Offset != 1 || retry.Offset != 1 || retry.Revision != "v1" {
		t.Fatal("wrong page retry")
	}
}

func TestScopedHistoryRejectsForeignResultsAndUnauthorizedActor(t *testing.T) {
	for _, foreign := range []bool{false, true} {
		t.Run(fmt.Sprint(foreign), func(t *testing.T) {
			h, ch, c := scopedHistoryFixture(t)
			if foreign {
				c.searchHook = func(context.Context, protocol.SearchSessionsRequest) (protocol.SearchSessionsResponse, error) {
					return protocol.SearchSessionsResponse{Sessions: []protocol.SessionInfo{{ID: "another-session", Cwd: c.binding.ProjectRoot, FirstMessage: "secret"}}}, nil
				}
			} else {
				ch.team.actor = "missing-bot"
			}
			ch.searchHistory(false)
			h.until(t, func() bool { return !ch.historySearch.loading })
			if ch.historySearch.err == "" || len(ch.historySearch.rows) != 0 {
				t.Fatal("authorization/identity failure exposed results")
			}
			if !foreign {
				select {
				case <-c.searches:
					t.Fatal("unauthorized actor reached runtime")
				default:
				}
			}
		})
	}
}

func TestScopedHistoryCloseCancelsAndRejectsLateResults(t *testing.T) {
	for _, reading := range []bool{false, true} {
		t.Run(fmt.Sprint(reading), func(t *testing.T) {
			h, ch, c := scopedHistoryFixture(t)
			release := make(chan struct{})
			started := make(chan context.Context, 1)
			if reading {
				ch.searchHistory(false)
				h.until(t, func() bool { return !ch.historySearch.loading })
				c.readHook = func(ctx context.Context, r protocol.ReadSessionRequest) (protocol.ReadSessionResponse, error) {
					started <- ctx
					<-release
					return protocol.ReadSessionResponse{Events: []protocol.Event{{Type: protocol.EventMessageEnd, SessionID: r.SessionID, Role: "user", Text: "late"}}, NextOffset: -1}, nil
				}
				ch.openScopedHistory(ch.historySearch.rows[0])
			} else {
				c.searchHook = func(ctx context.Context, r protocol.SearchSessionsRequest) (protocol.SearchSessionsResponse, error) {
					started <- ctx
					<-release
					return protocol.SearchSessionsResponse{Sessions: []protocol.SessionInfo{{ID: c.binding.SessionID, Cwd: c.binding.ProjectRoot}}, NextOffset: -1}, nil
				}
				ch.searchHistory(false)
			}
			ctx := <-started
			ch.closeNavigationSearch()
			select {
			case <-ctx.Done():
			case <-time.After(time.Second):
				t.Fatal("close did not cancel request")
			}
			close(release)
			// Dispatch the deliberately late response, without sleeps or real services.
			select {
			case fn := <-h.ui:
				fn()
			case <-time.After(time.Second):
				t.Fatal("missing late response")
			}
			if ch.historySearch.preview != nil || ch.historySearch.loading || ch.historySearch.err != "" || ch.navigationSearchOpen {
				t.Fatal("late response resurrected closed preview")
			}
			if !reading && len(ch.historySearch.rows) != 0 {
				t.Fatal("late search repopulated rows")
			}
			if ch.input != "preserved draft" || c.creates != 0 {
				t.Fatal("cancel changed live conversation")
			}
		})
	}
}

func TestScopedHistoryGroupUsesMemberContextNotTeamAggregate(t *testing.T) {
	h, ch, c := scopedHistoryFixture(t)
	store, _, err := h.manager.teamConnection(c)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err = store.CreateGroup(ctx, "main", team.Group{Team: "t", ID: "group", Name: "Group", Admin: "main", Members: []string{"main", "worker"}}); err != nil {
		t.Fatal(err)
	}
	b, err := store.GroupContext(ctx, "t", "main", "group", "worker")
	if err != nil {
		t.Fatal(err)
	}
	delete(h.manager.views, ch.sessionID)
	ch.team.binding, ch.team.actor = b, "main"
	ch.sessionID, ch.projectRoot = b.SessionID, b.ProjectRoot
	c.binding = b
	h.manager.views[b.SessionID] = ch
	ch.searchHistory(false)
	h.until(t, func() bool { return !ch.historySearch.loading })
	r := <-c.searches
	if r.Scope == nil || r.Scope.ContextID != b.ID || r.Scope.BotID != "worker" {
		t.Fatalf("group search escaped member context: %+v", r)
	}
	ch.openScopedHistory(ch.historySearch.rows[0])
	h.until(t, func() bool { return !ch.historySearch.loading })
	read := <-c.reads
	if read.Scope == nil || *read.Scope != *r.Scope || read.SessionID != b.SessionID || c.creates != 0 {
		t.Fatalf("group read changed scope: %+v", read)
	}
}

func TestScopedHistoryEmptyErrorRetryAndForeignRead(t *testing.T) {
	h, ch, c := scopedHistoryFixture(t)
	c.searchHook = func(context.Context, protocol.SearchSessionsRequest) (protocol.SearchSessionsResponse, error) {
		return protocol.SearchSessionsResponse{}, errors.New("search unavailable")
	}
	ch.searchHistory(false)
	h.until(t, func() bool { return !ch.historySearch.loading })
	tt := ui.NewTester(func(ctx *ui.Context) { ch.pal = theme.PaletteFor(ctx.Theme()); ch.NavigationSearch(ctx) }, 800, 800)
	tt.Frame()
	c.searchHook = func(context.Context, protocol.SearchSessionsRequest) (protocol.SearchSessionsResponse, error) {
		return protocol.SearchSessionsResponse{NextOffset: -1}, nil
	}
	if err := tt.Click("重试历史搜索"); err != nil {
		t.Fatal(err)
	}
	h.until(t, func() bool { return !ch.historySearch.loading })
	if ch.historySearch.err != "" || len(ch.historySearch.rows) != 0 {
		t.Fatal("empty retry not represented")
	}
	tt.Frame()
	c.searchHook = nil
	ch.searchHistory(false)
	h.until(t, func() bool { return !ch.historySearch.loading })
	c.readHook = func(context.Context, protocol.ReadSessionRequest) (protocol.ReadSessionResponse, error) {
		return protocol.ReadSessionResponse{Events: []protocol.Event{{Type: protocol.EventMessageEnd, Role: "assistant", SessionID: "foreign", Text: "secret"}}, NextOffset: -1}, nil
	}
	ch.openScopedHistory(ch.historySearch.rows[0])
	h.until(t, func() bool { return !ch.historySearch.loading })
	if ch.historySearch.err == "" || len(ch.historySearch.preview.events) != 0 {
		t.Fatal("foreign transcript displayed")
	}
}

func TestScopedHistoryNewQueryRejectsLateSearch(t *testing.T) {
	h, ch, c := scopedHistoryFixture(t)
	release := make(chan struct{})
	started := make(chan struct{}, 1)
	c.searchHook = func(ctx context.Context, r protocol.SearchSessionsRequest) (protocol.SearchSessionsResponse, error) {
		if r.Query == "old" {
			started <- struct{}{}
			<-release
		}
		return protocol.SearchSessionsResponse{Sessions: []protocol.SessionInfo{{ID: c.binding.SessionID, Cwd: c.binding.ProjectRoot, FirstMessage: r.Query}}, NextOffset: -1}, nil
	}
	ch.navigationQuery = "old"
	ch.searchHistory(false)
	<-started
	ch.navigationQuery = "new"
	ch.searchHistory(false)
	h.until(t, func() bool { return !ch.historySearch.loading })
	close(release)
	select {
	case fn := <-h.ui:
		fn()
	case <-time.After(time.Second):
		t.Fatal("missing late response")
	}
	if len(ch.historySearch.rows) != 1 || ch.historySearch.rows[0].firstMessage != "new" {
		t.Fatal("old query replaced new result")
	}
}

func TestScopedHistoryRevisionConflictCanReloadUI(t *testing.T) {
	h, ch, c := scopedHistoryFixture(t)
	c.readHook = func(_ context.Context, r protocol.ReadSessionRequest) (protocol.ReadSessionResponse, error) {
		if r.Revision != "" {
			return protocol.ReadSessionResponse{}, errors.New("历史已更新，请重新加载")
		}
		return protocol.ReadSessionResponse{Events: []protocol.Event{{Type: protocol.EventMessageEnd, Role: "user", SessionID: r.SessionID, Text: "current"}}, Revision: "new", NextOffset: 1}, nil
	}
	ch.searchHistory(false)
	h.until(t, func() bool { return !ch.historySearch.loading })
	ch.openScopedHistory(ch.historySearch.rows[0])
	h.until(t, func() bool { return !ch.historySearch.loading })
	ch.readScopedHistory(true)
	h.until(t, func() bool { return !ch.historySearch.loading })
	if ch.historySearch.err == "" {
		t.Fatal("missing revision conflict")
	}
	tt := ui.NewTester(func(ctx *ui.Context) { ch.pal = theme.PaletteFor(ctx.Theme()); ch.NavigationSearch(ctx) }, 800, 800)
	tt.Frame()
	if err := tt.Click("重新加载上下文历史消息"); err != nil {
		t.Fatal(err)
	}
	h.until(t, func() bool { return !ch.historySearch.loading })
	if ch.historySearch.err != "" || len(ch.historySearch.preview.events) != 1 {
		t.Fatal("reload failed or duplicated transcript")
	}
	<-c.reads
	<-c.reads
	r := <-c.reads
	if r.Offset != 0 || r.Revision != "" {
		t.Fatal("reload did not discard stale revision")
	}
}

func TestInspectTeamReadsAuthorizedHistoryWithoutStartingAgent(t *testing.T) {
	h, original, c := scopedHistoryFixture(t)
	binding, actor := original.team.binding, original.team.actor
	delete(h.manager.views, binding.SessionID)
	ch, err := h.manager.InspectTeam(binding, actor)
	if err != nil {
		t.Fatal(err)
	}
	h.until(t, func() bool { return !ch.history.loading })
	if !ch.history.only || len(ch.messages) != 1 || ch.messages[0].text != "history page" {
		t.Fatal("team inspection did not load read-only history")
	}
	select {
	case req := <-c.reads:
		if req.Scope == nil || req.Scope.TeamID != binding.Team || req.Scope.ContextID != binding.ID || req.SessionID != binding.SessionID {
			t.Fatalf("incorrect scope: %+v", req)
		}
	default:
		t.Fatal("no scoped history request")
	}
	select {
	case <-c.requests:
		t.Fatal("inspection started an Agent")
	default:
	}
}
