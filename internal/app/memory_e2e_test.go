package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"sable/internal/appenv"
	"sable/internal/pi"
	"sable/internal/protocol"
)

func TestMemoryCreateAndArchiveRealSidecar(t *testing.T) {
	if os.Getenv("MYGO_PI_SIDECAR") == "" {
		t.Skip("requires compiled sidecar")
	}
	home, project := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("SABLE_ENV", "test")
	t.Setenv("PILOT_MEMORY_ROOT", filepath.Join(appenv.DataRoot(home), "memory"))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client, err := pi.Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close() })
	a := newDialogTestApp()
	a.projectRoot, a.memoryOverride = project, client
	a.loadMemoryList()
	tt := foundationTester(a, 1000, 850, a.memoryView)
	tt.Frame()
	scheduleClick(t, tt, "新建记忆")
	scheduleClick(t, tt, "记忆文件名")
	tt.Type("decisions")
	scheduleClick(t, tt, "记忆内容")
	tt.Type("Keep the real content")
	scheduleClick(t, tt, "保存新记忆")
	if a.memoryCreation() != nil {
		t.Fatalf("create failed: %+v", a.memoryCreation())
	}
	got, err := client.ReadMemory(ctx, protocol.ReadMemoryRequest{ProjectRoot: project, Name: "decisions.md"})
	if err != nil || got.Content != "Keep the real content" {
		t.Fatal("memory did not persist", got, err)
	}
	scheduleClick(t, tt, "新建记忆")
	scheduleClick(t, tt, "记忆文件名")
	tt.Type("decisions")
	scheduleClick(t, tt, "记忆内容")
	tt.Type("must not overwrite")
	scheduleClick(t, tt, "保存新记忆")
	if a.memoryCreation() == nil || a.memoryCreation().err == "" {
		t.Fatal("duplicate create did not report conflict")
	}
	got, err = client.ReadMemory(ctx, protocol.ReadMemoryRequest{ProjectRoot: project, Name: "decisions.md"})
	if err != nil || got.Content != "Keep the real content" {
		t.Fatal("duplicate overwrote the original", got, err)
	}
	scheduleClick(t, tt, "取消新建记忆")
	scheduleClick(t, tt, "memory-file-decisions.md")
	scheduleClick(t, tt, "编辑记忆")
	scheduleClick(t, tt, "归档")
	scheduleClick(t, tt, "确认归档记忆")
	if a.memArchiveError != "" || a.memSelName != "" {
		t.Fatalf("archive failed: %s", a.memArchiveError)
	}
	if _, err := client.ReadMemory(ctx, protocol.ReadMemoryRequest{ProjectRoot: project, Name: "decisions.md"}); err == nil {
		t.Fatal("archived memory remained active")
	}

	// A completed write remains scoped to its original project after the user
	// switches workspaces while its UI completion is still pending.
	q := &memoryAsyncQueue{}
	a.workspaceIOLaunch = q.launch
	draft := a.newMemoryCreation()
	draft.name, draft.content, draft.scope = "handover", "Original project memory", 1
	a.createMemory(draft)
	finish := q.complete(t)
	other := t.TempDir()
	a.projectRoot = other
	a.ensureMemoryContext()
	otherDraft := a.newMemoryCreation()
	otherDraft.name, otherDraft.content = "other", "Other project draft"
	finish()
	if a.memoryCreation() != otherDraft || otherDraft.name != "other" || a.memCreates[project] != nil {
		t.Fatal("late completion changed the other workspace draft")
	}
	got, err = client.ReadMemory(ctx, protocol.ReadMemoryRequest{ProjectRoot: project, Name: "handover.md"})
	if err != nil || got.Content != "Original project memory" {
		t.Fatalf("late create did not persist in the original project: %+v %v", got, err)
	}
	if _, err = client.ReadMemory(ctx, protocol.ReadMemoryRequest{ProjectRoot: other, Name: "handover.md"}); err == nil {
		t.Fatal("late create wrote into the other project")
	}
}
