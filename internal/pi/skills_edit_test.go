package pi

import (
	"context"
	"mygo-pilot/internal/protocol"
	"os"
	"strings"
	"testing"
	"time"
)

// Run the actual Go→compiled-sidecar path in temporary directories, without a
// model request or modifying the user's installed skills.
func TestSkillDocumentRoundTrip(t *testing.T) {
	if _, err := sidecarBinPath(); err != nil {
		t.Skipf("sidecar not built: %v", err)
	}
	t.Setenv("HOME", t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client, err := Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	req := protocol.SaveSkillRequest{ProjectRoot: t.TempDir(), Scope: "project", Name: "round-trip", Description: "回归说明", Content: "# Instructions\nKeep this content.\n"}
	doc, err := client.SaveSkill(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	key := protocol.SkillDocumentRequest{ProjectRoot: req.ProjectRoot, Scope: req.Scope, ID: doc.Skill.ID}
	loaded, err := client.ReadSkill(ctx, key)
	if err != nil || loaded.Content != req.Content || loaded.Revision == "" {
		t.Fatalf("readback: %+v %v", loaded, err)
	}
	if _, err = client.SetSkillEnabled(ctx, protocol.SetSkillEnabledRequest{ProjectRoot: req.ProjectRoot, ID: key.ID, Scope: key.Scope, Enabled: false}); err != nil {
		t.Fatal(err)
	}
	loaded, err = client.ReadSkill(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	req.ID, req.Revision, req.Content = key.ID, loaded.Revision, "changed\n"
	saved, err := client.SaveSkill(ctx, req)
	if err != nil || saved.Skill.Enabled || !strings.HasSuffix(saved.Skill.Path, ".disabled") {
		t.Fatalf("disabled edit: %+v %v", saved, err)
	}
	if err = os.WriteFile(saved.Skill.Path, []byte("outside edit"), 0600); err != nil {
		t.Fatal(err)
	}
	req.Revision = saved.Revision
	if _, err = client.SaveSkill(ctx, req); err == nil {
		t.Fatal("external edit was overwritten")
	}
	raw, err := os.ReadFile(saved.Skill.Path)
	if err != nil || string(raw) != "outside edit" {
		t.Fatal("conflict changed the file")
	}
}
