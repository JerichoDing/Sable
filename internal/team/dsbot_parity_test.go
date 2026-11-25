package team

import (
	"context"
	"errors"
	"mygo-pilot/internal/testutil"
	"os"
	"path/filepath"
	"testing"
)

func TestDSBotParityPrivateSecretsGroupModeAndTimestamps(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "team.db")
	s, err := openWithCredentials(ctx, dbPath, migrationV2, &testutil.Credentials{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	mainRoot := filepath.Join(dir, "main")
	coderRoot := filepath.Join(dir, "coder")
	privRoot := filepath.Join(dir, "diary")
	for _, r := range []string{mainRoot, coderRoot, privRoot} {
		if err := os.MkdirAll(r, 0700); err != nil {
			t.Fatal(err)
		}
	}

	if err := s.Provision(ctx, "Studio", Bot{Team: "t1", ID: "chief", Name: "Chief", Role: "main", ProjectRoot: mainRoot}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateBot(ctx, "chief", Bot{Team: "t1", ID: "coder", Name: "Coder", Role: "member", RoleTitle: "工程师", ProjectRoot: coderRoot}); err != nil {
		t.Fatal(err)
	}
	// Main Bot cannot be private.
	if err := s.UpdateBot(ctx, "chief", Bot{Team: "t1", ID: "chief", Name: "Chief", Role: "main", Private: true, ProjectRoot: mainRoot, Revision: 1}); !errors.Is(err, ErrPrivateBot) {
		t.Fatalf("expected ErrPrivateBot for private Main, got %v", err)
	}
	// Private Bot cannot overlap another Bot's directory.
	if err := s.CreateBot(ctx, "chief", Bot{Team: "t1", ID: "badpriv", Name: "BadPriv", Role: "member", Private: true, ProjectRoot: coderRoot}); !errors.Is(err, ErrPrivateBot) {
		t.Fatalf("expected ErrPrivateBot for overlapping folder, got %v", err)
	}
	// Private Bot with isolated folder succeeds.
	if err := s.CreateBot(ctx, "chief", Bot{Team: "t1", ID: "diary", Name: "Diary", Role: "member", Private: true, ProjectRoot: privRoot}); err != nil {
		t.Fatal(err)
	}
	// Private Bot cannot join a group chat.
	if err := s.CreateGroup(ctx, "chief", Group{Team: "t1", ID: "g1", Name: "Dev", Admin: "chief", Members: []string{"chief", "diary"}}); !errors.Is(err, ErrPrivateBot) {
		t.Fatalf("expected ErrPrivateBot when adding private Bot to group, got %v", err)
	}

	// Group mode = everyone dispatches unmentioned message to all members in order!
	if err := s.CreateGroup(ctx, "chief", Group{
		Team: "t1", ID: "g1", Name: "Dev", Admin: "chief",
		Members: []string{"chief", "coder"}, Mode: "everyone", Notice: "用中文简明沟通",
	}); err != nil {
		t.Fatal(err)
	}
	post, err := s.PostGroup(ctx, "t1", "chief", "g1", "post1", "请各自汇报进展")
	if err != nil {
		t.Fatal(err)
	}
	if len(post.Deliveries) != 2 || post.Deliveries[0].Bot != "chief" || post.Deliveries[1].Bot != "coder" {
		t.Fatalf("everyone mode deliveries = %+v", post.Deliveries)
	}

	// Secrets store: mode 0600 file, scoped resolution, request lifecycle.
	if err := s.SaveSecret(ctx, "t1", "github-token", "ghp_secret_value_1234", "GitHub PR 访问", false, []string{"coder"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dbPath + ".secrets.json"); !os.IsNotExist(err) {
		t.Fatal("plaintext vault created", err)
	}
	coderCtx, err := s.DirectContext(ctx, "t1", "coder", "coder")
	if err != nil {
		t.Fatal(err)
	}
	boundCoder, _, err := s.bindContext(ctx, "t1", "coder", coderCtx.ID, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(boundCoder.BotSecrets) != 1 || boundCoder.BotSecrets[0].Name != "GITHUB_TOKEN" || boundCoder.BotSecrets[0].Value != "ghp_secret_value_1234" {
		t.Fatalf("coder secrets = %+v", boundCoder.BotSecrets)
	}
	if len(boundCoder.ProtectedPaths) != 1 || boundCoder.ProtectedPaths[0] != filepath.Clean(privRoot) {
		t.Fatalf("coder protected paths = %+v, want [%s]", boundCoder.ProtectedPaths, privRoot)
	}

	chiefCtx, err := s.DirectContext(ctx, "t1", "chief", "chief")
	if err != nil {
		t.Fatal(err)
	}
	boundChief, _, err := s.bindContext(ctx, "t1", "chief", chiefCtx.ID, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(boundChief.BotSecrets) != 0 {
		t.Fatalf("chief should not receive coder-only secret: %+v", boundChief.BotSecrets)
	}

	// Deleting a private Bot retains its path in private_archives until explicitly released.
	diaryBot, err := s.Bot(ctx, "t1", "diary")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteBot(ctx, "t1", "chief", "diary", diaryBot.Revision); err != nil {
		t.Fatal(err)
	}
	archives, err := s.PrivateArchives(ctx, "t1")
	if err != nil || len(archives) != 1 || archives[0].Root != filepath.Clean(privRoot) {
		t.Fatalf("private archives = %+v, err = %v", archives, err)
	}
	if err := s.CreateBot(ctx, "chief", Bot{Team: "t1", ID: "reuse", Name: "Reuse", Role: "member", ProjectRoot: privRoot}); !errors.Is(err, ErrPrivateBot) {
		t.Fatalf("retained private archive should block reuse until released, got %v", err)
	}
	if err := s.ReleasePrivateArchive(ctx, "t1", "diary"); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateBot(ctx, "chief", Bot{Team: "t1", ID: "reuse", Name: "Reuse", Role: "member", ProjectRoot: privRoot}); err != nil {
		t.Fatalf("after release, folder should be reusable: %v", err)
	}

	// Run timestamps populate automatically for UsageOverviewSince.
	r, _, err := s.AcceptRun(ctx, RunRequest{Team: "t1", Actor: "chief", ID: "r1", Context: chiefCtx.ID, Request: "req1", Payload: []byte(`{"text":"hi"}`)})
	if err != nil || r.ID != "r1" {
		t.Fatalf("AcceptRun err=%v", err)
	}
	overview, err := s.UsageOverviewSince(ctx, "t1", "chief", 1)
	if err != nil || overview.Main.Records != 1 || overview.UndatedMain != 0 {
		t.Fatalf("timed usage overview = %+v, err = %v", overview, err)
	}

	// NormalizeSecretName strips $PILOT_SECRET_ / $DSH_SECRET_ prefixes.
	if got := NormalizeSecretName("$PILOT_SECRET_github_token"); got != "GITHUB_TOKEN" {
		t.Fatalf("NormalizeSecretName = %q, want GITHUB_TOKEN", got)
	}

	// ResolveSecretRequest for a second Bot merges BotIDs without revoking the first Bot's access.
	secReq, err := s.CreateSecretRequest(ctx, "t1", "chief", chiefCtx.ID, "$PILOT_SECRET_GITHUB_TOKEN", "Release tag")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ResolveSecretRequest(ctx, "t1", secReq.ID, "ghp_updated_secret_9999", false); err != nil {
		t.Fatal(err)
	}
	boundCoderAfter, _, err := s.bindContext(ctx, "t1", "coder", coderCtx.ID, "", true)
	if err != nil {
		t.Fatal(err)
	}
	boundChiefAfter, _, err := s.bindContext(ctx, "t1", "chief", chiefCtx.ID, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(boundCoderAfter.BotSecrets) != 1 || boundCoderAfter.BotSecrets[0].Value != "ghp_updated_secret_9999" {
		t.Fatalf("coder lost secret binding after chief resolve: %+v", boundCoderAfter.BotSecrets)
	}
	if len(boundChiefAfter.BotSecrets) != 1 || boundChiefAfter.BotSecrets[0].Value != "ghp_updated_secret_9999" {
		t.Fatalf("chief did not receive secret binding: %+v", boundChiefAfter.BotSecrets)
	}

	// PostGroupFromBot excludes the sender Bot from deliveries so it never triggers a self-loop.
	botPost, err := s.PostGroupFromBot(ctx, "t1", "coder", "g1", "botpost1", "代码已完成，请检视")
	if err != nil {
		t.Fatal(err)
	}
	if len(botPost.Deliveries) != 1 || botPost.Deliveries[0].Bot != "chief" {
		t.Fatalf("PostGroupFromBot should deliver only to peer members, got %+v", botPost.Deliveries)
	}
}
