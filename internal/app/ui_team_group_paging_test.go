package app

import (
	"context"
	"fmt"
	"testing"
)

// A1: the group page starts at the newest page and pages back to the first
// post. A post that arrives between pages must not duplicate or drop any
// loaded record, and the composer draft survives the reloads.
func TestGroupPostsPageBackToFirstWithoutGaps(t *testing.T) {
	a := groupConversationTestApp(t)
	a.nav = "team"
	g := a.teamUI.groups[0]
	s, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	post := func(i int) {
		t.Helper()
		if _, err := s.PostGroup(context.Background(), g.Team, a.teamUI.actor, g.ID, fmt.Sprintf("post-%03d", i), fmt.Sprintf("message-%03d", i)); err != nil {
			t.Fatal(err)
		}
	}
	for i := 1; i <= 120; i++ {
		post(i)
	}
	var jobs []func()
	a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
	run := func() {
		t.Helper()
		for len(jobs) > 0 {
			job := jobs[0]
			jobs = jobs[1:]
			job()
		}
	}
	a.openTeamGroup(g)
	run()
	a.groupComposer().text = "unsent draft"
	tt := foundationTester(a, 880, 700, a.teamView)
	tt.Frame()
	u := &a.teamUI
	if len(u.groupPosts) != groupPostPageSize || u.groupPosts[0].Text != "message-071" || !u.groupHasOlder {
		t.Fatalf("first page: got %d posts starting %q older=%v", len(u.groupPosts), u.groupPosts[0].Text, u.groupHasOlder)
	}

	scheduleClick(t, tt, "group-load-older")
	run()
	tt.Frame()
	tt.Frame()
	scroll := a.teamPageScroll("messages")
	if scroll.Y <= 0 {
		t.Fatal("prepending older posts jumped the log back to its top")
	}
	// A new post arrives after paging back; refresh must keep the widened window.
	post(121)
	a.refreshTeam()
	run()
	tt.Frame()
	scroll.Y = 0 // the reader scrolls back up to the load button
	tt.Frame()
	scheduleClick(t, tt, "group-load-older")
	run()
	tt.Frame()

	if u.groupHasOlder || len(u.groupPosts) != 121 {
		t.Fatalf("after paging: %d posts, older=%v", len(u.groupPosts), u.groupHasOlder)
	}
	for i, p := range u.groupPosts {
		if want := fmt.Sprintf("message-%03d", i+1); p.Text != want {
			t.Fatalf("post %d = %q, want %q (duplicate or gap)", i, p.Text, want)
		}
	}
	if err := tt.Click("group-load-older"); err == nil {
		t.Fatal("load-older stays visible after reaching the first post")
	}
	if a.groupComposer().text != "unsent draft" {
		t.Fatal("paging changed the composer draft")
	}
}
