package app

import (
	"context"
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"

	"sable/internal/business"
	"sable/internal/pi"
	"sable/internal/protocol"
	"sable/internal/theme"
)

// Render-only fixtures enter the same loaded state as a successful RPC.
// Async behavior tests below run the real page commands against a queued peer.
func seedWorkspaceResult[T any](t *testing.T, r interface {
	StartLoad(string) (business.AsyncTicket, bool)
	FinishSuccess(business.AsyncTicket, T) bool
}, scope string, data T) {
	t.Helper()
	ticket, ok := r.StartLoad(scope)
	if !ok || !r.FinishSuccess(ticket, data) {
		t.Fatal("could not load workspace fixture")
	}
}

// TestMemoryNavEntry 记忆导航项存在且可切换页面。
func TestMemoryNavEntry(t *testing.T) {
	a := newDialogTestApp()
	tt := ui.NewTester(a.view, theme.WindowWidth, theme.WindowHeight)
	tt.Frame()
	if err := tt.Click("工作区工具"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	if err := tt.Click("记忆"); err != nil {
		t.Fatalf("点击「记忆」导航失败：%v", err)
	}
	tt.Frame()
	if a.nav != "memory" {
		t.Fatalf("nav = %q, want memory", a.nav)
	}
	if !tt.HasText("跨会话的长期事实") {
		t.Fatal("记忆页标题缺失")
	}
}

// TestMemoryListSelectAndConflict 列表渲染、选中、冲突横幅与放弃交互。
func TestMemoryListSelectAndConflict(t *testing.T) {
	a := newDialogTestApp()
	seedWorkspaceResult(t, &a.memFiles, a.projectRoot, []protocol.MemoryFile{
		{Scope: "global", Name: "user_profile.md", Chars: 5200, Rev: "r1"}, // 超预算
		{Scope: "project", Name: "MEMORY.md", Chars: 120, Rev: "r2"},
	})
	if !business.IsBudgetOver(a.memFiles.Current().Data[0]) || business.IsBudgetOver(a.memFiles.Current().Data[1]) {
		t.Fatal("预算判定错误")
	}
	a.nav = "memory"
	tt := ui.NewTester(a.view, theme.WindowWidth, theme.WindowHeight)
	tt.Frame()

	if !tt.HasText("5200 字符") {
		t.Fatal("文件行字符数缺失")
	}
	// 选中：行 Label = memory-file-<name>（client 为 nil，早退不炸）。
	if err := tt.Click("memory-file-user_profile.md"); err != nil {
		t.Fatalf("点击文件行失败：%v", err)
	}
	tt.Frame()
	if a.memSelScope != "global" || a.memSelName != "user_profile.md" {
		t.Fatalf("selection = %s/%s", a.memSelScope, a.memSelName)
	}

	// 冲突横幅 + 放弃修改。
	a.memConflict = true
	tt.Frame()
	if _, ok := tt.Find("memory-conflict-banner"); !ok {
		t.Fatal("冲突横幅缺失")
	}
	if !tt.HasText("覆盖保存") {
		t.Fatal("冲突态保存按钮未变「覆盖保存」")
	}
	if err := tt.Click("放弃我的修改"); err != nil {
		t.Fatalf("点击放弃失败：%v", err)
	}
	tt.Frame()
	// With no client the replacement read failed: do not dismiss the conflict
	// or pretend the draft was refreshed. Surface retry guidance instead.
	if !a.memConflict {
		t.Fatal("失败的重新读取不应解除冲突")
	}
	if _, ok := tt.Find("memory-read-error"); !ok {
		t.Fatal("重读失败缺少错误提示")
	}

	// 未选中时无归档按钮；空态文案。
	a.memFiles.Invalidate()
	a.clearMemorySelection()
	tt.Frame()
	if !tt.HasText("尚未加载记忆文件") {
		t.Fatal("尚未查询不能误显示为空列表")
	}
}

// TestMemoryHistoryPreview 历史版本列表渲染、预览态只读与恢复入口。
func TestMemoryHistoryPreview(t *testing.T) {
	a := newDialogTestApp()
	seedWorkspaceResult(t, &a.memFiles, a.projectRoot, []protocol.MemoryFile{{Scope: "global", Name: "user_profile.md", Chars: 10, Rev: "r1"}})
	a.memSelScope, a.memSelName = "global", "user_profile.md"
	seedWorkspaceResult(t, &a.memVersions, a.projectRoot, []string{"20261109-120000.md", "20261109-110000.md"})
	a.nav = "memory"
	tt := ui.NewTester(a.view, theme.WindowWidth, theme.WindowHeight)
	tt.Frame()

	if !tt.HasText("历史版本") {
		t.Fatal("历史版本分区缺失")
	}
	// 预览态：直接置状态（快照内容经 RPC 加载，client 为 nil 时点击无副作用）。
	a.memViewVersion = "20261109-120000.md"
	seedWorkspaceResult(t, &a.memViewContent, a.memViewVersion, "- 旧内容")
	tt.Frame()
	if !tt.HasText("历史快照 20261109-120000.md") {
		t.Fatal("预览头缺失")
	}
	if !tt.HasText("- 旧内容") {
		t.Fatal("快照内容缺失")
	}
	if _, ok := tt.Find("恢复此版本"); !ok {
		t.Fatal("恢复按钮缺失")
	}
	// 关闭预览回到编辑器。
	if err := tt.Click("关闭预览"); err != nil {
		t.Fatalf("关闭预览失败：%v", err)
	}
	tt.Frame()
	if a.memViewVersion != "" {
		t.Fatal("预览未关闭")
	}
	if _, ok := tt.Find("memory-editor"); !ok {
		t.Fatal("编辑器未恢复")
	}
}

// The RPC fake and queued launcher keep transport completion separate from
// main-thread delivery. All permutations below are deterministic, with no sleeps.
type memoryAsyncFake struct {
	list     protocol.ListMemoryResponse
	read     protocol.ReadMemoryResponse
	write    protocol.WriteMemoryResponse
	err      error
	lists    []protocol.ListMemoryRequest
	reads    []protocol.ReadMemoryRequest
	writes   []protocol.WriteMemoryRequest
	archives []protocol.ArchiveMemoryRequest
}

func (f *memoryAsyncFake) ListMemory(_ context.Context, r protocol.ListMemoryRequest) (protocol.ListMemoryResponse, error) {
	f.lists = append(f.lists, r)
	return f.list, f.err
}
func (f *memoryAsyncFake) ReadMemory(_ context.Context, r protocol.ReadMemoryRequest) (protocol.ReadMemoryResponse, error) {
	f.reads = append(f.reads, r)
	return f.read, f.err
}
func (f *memoryAsyncFake) WriteMemory(_ context.Context, r protocol.WriteMemoryRequest) (protocol.WriteMemoryResponse, error) {
	f.writes = append(f.writes, r)
	return f.write, f.err
}
func (f *memoryAsyncFake) ArchiveMemory(_ context.Context, r protocol.ArchiveMemoryRequest) error {
	f.archives = append(f.archives, r)
	return f.err
}

type memoryAsyncQueue struct{ jobs []func() func() }

func (q *memoryAsyncQueue) launch(work func() func()) { q.jobs = append(q.jobs, work) }
func (q *memoryAsyncQueue) deliverBatch(t *testing.T) {
	t.Helper()
	for range len(q.jobs) {
		q.complete(t)()
	}
}

func (q *memoryAsyncQueue) complete(t *testing.T) func() {
	t.Helper()
	if len(q.jobs) == 0 {
		t.Fatal("no queued workspace RPC")
	}
	work := q.jobs[0]
	q.jobs = q.jobs[1:]
	return work()
}
func newMemoryAsyncTest(t *testing.T) (*App, *memoryAsyncFake, *memoryAsyncQueue, *ui.Tester) {
	t.Helper()
	f, q := &memoryAsyncFake{}, &memoryAsyncQueue{}
	a := &App{projectRoot: "/project-a"}
	a.memoryOverride = f
	a.workspaceIOLaunch = q.launch
	tt := foundationTester(a, 648, 580, a.memoryView)
	tt.Frame()
	return a, f, q, tt
}
func memoryTestRead(t *testing.T, a *App, f *memoryAsyncFake, q *memoryAsyncQueue, name, content, rev string) {
	t.Helper()
	f.err = nil
	f.read = protocol.ReadMemoryResponse{Content: content, Rev: rev, Versions: []string{"v1", "v2"}}
	a.openMemFile("project", name)
	q.complete(t)()
}
func requireMemoryStatus(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	tt.Frame()
	if _, ok := tt.Find(label); !ok {
		t.Fatalf("missing memory state %q; texts=%v", label, tt.Texts())
	}
}

func TestProjectMemoryEventRefreshesSelectedFileAndProtectsDraft(t *testing.T) {
	a, f, q, _ := newMemoryAsyncTest(t)
	const name = "project-notes.md"
	memoryTestRead(t, a, f, q, name, "old", "rev1")
	e := protocol.Event{ResourceScope: "project", ProjectRoot: a.projectRoot, ResourceName: name}
	foreign := e
	foreign.ProjectRoot = "/other"
	a.projectMemoryChanged(foreign)
	foreign = e
	foreign.MemoryContext = &protocol.MemoryContext{}
	a.projectMemoryChanged(foreign)
	if len(q.jobs) != 0 {
		t.Fatal("foreign event touched current editor")
	}
	f.read = protocol.ReadMemoryResponse{Content: "updated", Rev: "rev2"}
	a.projectMemoryChanged(e)
	q.complete(t)()
	if a.memDraft.Value != "updated" || a.memRev != "rev2" {
		t.Fatal("clean editor missed project update")
	}
	a.memDraft.Value = "my draft"
	a.projectMemoryChanged(e)
	if len(q.jobs) != 0 || a.memWarn == "" || a.memDraft.Value != "my draft" || a.memRev != "rev2" {
		t.Fatal("external update displaced pending edit")
	}
}

func TestMemoryAsyncListFailureIsNotEmptyAndRetainsCache(t *testing.T) {
	a, f, q, tt := newMemoryAsyncTest(t)
	if tt.HasText("无记忆文件") {
		t.Error("unqueried list reported empty")
	}
	f.err = errors.New("list unavailable")
	a.loadMemoryList()
	requireMemoryStatus(t, tt, "memory-list-loading")
	q.complete(t)()
	requireMemoryStatus(t, tt, "memory-list-error")
	if tt.HasText("无记忆文件") {
		t.Fatal("failed list reported empty")
	}
	f.err = nil
	f.list = protocol.ListMemoryResponse{Files: []protocol.MemoryFile{{Scope: "project", Name: "kept.md"}}}
	a.loadMemoryList()
	q.complete(t)()
	f.err = errors.New("refresh failed")
	a.loadMemoryList()
	q.complete(t)()
	requireMemoryStatus(t, tt, "memory-list-error")
	if len(a.memFiles.Current().Data) != 1 || a.memFiles.Current().Data[0].Name != "kept.md" {
		t.Fatal("failed refresh erased last successful list")
	}
	f.err = nil
	f.list = protocol.ListMemoryResponse{}
	a.loadMemoryList()
	q.complete(t)()
	tt.Frame()
	if !tt.HasText("无记忆文件") {
		t.Fatal("successful empty response not represented")
	}
}

func TestMemoryAsyncReadErrorCannotEraseNewDraft(t *testing.T) {
	a, f, q, tt := newMemoryAsyncTest(t)
	f.err = errors.New("old request failed")
	a.openMemFile("project", "old.md")
	old := q.complete(t)
	memoryTestRead(t, a, f, q, "new.md", "loaded new", "new-rev")
	a.memDraft.Value = "new unsaved edit"
	old()
	tt.Frame()
	if a.memDraft.Value != "new unsaved edit" || a.memRev != "new-rev" {
		t.Fatalf("stale failure polluted new file: %q/%q", a.memDraft.Value, a.memRev)
	}
	if _, ok := tt.Find("memory-read-error"); ok {
		t.Fatal("stale error leaked into current file")
	}
}

func TestMemoryAsyncReadRetryFailureKeepsDraft(t *testing.T) {
	a, f, q, tt := newMemoryAsyncTest(t)
	memoryTestRead(t, a, f, q, "note.md", "server", "rev1")
	a.memDraft.Value = "unsaved draft"
	f.err = errors.New("read unavailable")
	a.openMemFile("project", "note.md")
	requireMemoryStatus(t, tt, "memory-read-loading")
	q.complete(t)()
	requireMemoryStatus(t, tt, "memory-read-error")
	if a.memDraft.Value != "unsaved draft" || a.memRev != "rev1" {
		t.Fatalf("failed reload discarded draft or rev: %q/%q", a.memDraft.Value, a.memRev)
	}
	f.err = nil
	f.read = protocol.ReadMemoryResponse{Content: "retry succeeds", Rev: "rev2"}
	if err := tt.Click("memory-read-retry"); err != nil {
		t.Fatal(err)
	}
	q.complete(t)()
	tt.Frame()
	if a.memDraft.Value != "retry succeeds" || a.memRev != "rev2" {
		t.Fatal("retry did not apply successful read")
	}
}

func TestMemoryAsyncReadIdentityAndABA(t *testing.T) {
	for _, scenario := range []string{"project", "scope", "aba"} {
		t.Run(scenario, func(t *testing.T) {
			a, f, q, tt := newMemoryAsyncTest(t)
			f.read = protocol.ReadMemoryResponse{Content: "old", Rev: "old"}
			a.openMemFile("project", "same.md")
			old := q.complete(t)
			scope := "project"
			switch scenario {
			case "project":
				a.projectRoot = "/project-b"
			case "scope":
				scope = "global"
			case "aba":
				a.openMemFile("project", "other.md")
				q.complete(t)()
			}
			f.read = protocol.ReadMemoryResponse{Content: "current", Rev: "current"}
			a.openMemFile(scope, "same.md")
			fresh := q.complete(t)
			old()
			requireMemoryStatus(t, tt, "memory-read-loading")
			fresh()
			tt.Frame()
			if a.memDraft.Value != "current" || a.memRev != "current" {
				t.Fatal("identity/ABA protection rejected current result")
			}
		})
	}
}

func TestMemoryAsyncVersionsRejectOldChoiceAndClosedPreview(t *testing.T) {
	a, f, q, tt := newMemoryAsyncTest(t)
	memoryTestRead(t, a, f, q, "note.md", "draft", "rev")
	f.read = protocol.ReadMemoryResponse{Content: "old snapshot"}
	a.openMemVersion("v1")
	old := q.complete(t)
	f.read = protocol.ReadMemoryResponse{Content: "new snapshot"}
	a.openMemVersion("v2")
	q.complete(t)()
	old()
	if a.memViewVersion != "v2" || a.memViewContent.Current().Data != "new snapshot" {
		t.Fatal("old snapshot replaced latest version")
	}
	f.read = protocol.ReadMemoryResponse{Content: "late snapshot"}
	a.openMemVersion("v1")
	late := q.complete(t)
	requireMemoryStatus(t, tt, "memory-version-loading")
	if err := tt.Click("关闭预览"); err != nil {
		t.Fatal(err)
	}
	late()
	tt.Frame()
	if a.memViewVersion != "" {
		t.Fatal("closed preview resurrected by late response")
	}
}

func TestMemoryAsyncVersionFailurePreservesDraftAndDisablesRestore(t *testing.T) {
	a, f, q, tt := newMemoryAsyncTest(t)
	memoryTestRead(t, a, f, q, "note.md", "server", "rev")
	a.memDraft.Value = "keep draft"
	f.err = errors.New("snapshot unavailable")
	a.openMemVersion("v1")
	q.complete(t)()
	requireMemoryStatus(t, tt, "memory-version-error")
	if err := tt.Click("恢复此版本"); err != nil {
		t.Fatal(err)
	}
	if tt.Focused("恢复此版本") || len(q.jobs) > 0 || a.memDraft.Value != "keep draft" {
		t.Fatalf("failed snapshot remained restorable or replaced draft: focused=%v queued=%d draft=%q", tt.Focused("恢复此版本"), len(q.jobs), a.memDraft.Value)
	}
	f.err = nil
	f.read = protocol.ReadMemoryResponse{Content: "restored snapshot"}
	if err := tt.Click("memory-version-retry"); err != nil {
		t.Fatal(err)
	}
	q.complete(t)()
	tt.Frame()
	if a.memViewContent.Current().Data != "restored snapshot" {
		t.Fatal("snapshot retry failed")
	}
}

func TestMemoryAsyncMutationFailuresPreserveDraft(t *testing.T) {
	for _, operation := range []string{"write", "archive"} {
		t.Run(operation, func(t *testing.T) {
			a, f, q, tt := newMemoryAsyncTest(t)
			memoryTestRead(t, a, f, q, "note.md", "server", "rev")
			a.memDraft.Value = "keep draft"
			f.err = errors.New(operation + " unavailable")
			if operation == "write" {
				a.saveMemory(false)
			} else {
				a.archiveMemory()
			}
			requireMemoryStatus(t, tt, "memory-"+operation+"-loading")
			q.complete(t)()
			requireMemoryStatus(t, tt, "memory-"+operation+"-error")
			if a.memDraft.Value != "keep draft" || a.memRev != "rev" || a.memSelName != "note.md" {
				t.Fatal("failed mutation discarded current selection/draft")
			}
		})
	}
}

func TestMemoryAsyncRPCConflictKeepsDraftAndOffersOverwrite(t *testing.T) {
	a, f, q, tt := newMemoryAsyncTest(t)
	memoryTestRead(t, a, f, q, "note.md", "server", "rev")
	a.memDraft.Value = "conflicting draft"
	f.err = &pi.RPCError{Code: -32001, Message: "changed elsewhere"}
	a.saveMemory(false)
	q.complete(t)()
	requireMemoryStatus(t, tt, "memory-conflict-banner")
	if a.memDraft.Value != "conflicting draft" || !tt.HasText("覆盖保存") {
		t.Fatal("RPC conflict did not preserve draft and offer overwrite")
	}
}

func TestMemoryAsyncOldMutationDoesNotTouchNewSelection(t *testing.T) {
	for _, operation := range []string{"write", "archive"} {
		t.Run(operation, func(t *testing.T) {
			a, f, q, _ := newMemoryAsyncTest(t)
			memoryTestRead(t, a, f, q, "same.md", "old draft", "old rev")
			f.write = protocol.WriteMemoryResponse{Rev: "old save", Warn: "old warning"}
			if operation == "write" {
				a.saveMemory(false)
			} else {
				a.archiveMemory()
			}
			old := q.complete(t)
			a.projectRoot = "/project-b"
			memoryTestRead(t, a, f, q, "same.md", "new draft", "new rev")
			old()
			if a.memSelName != "same.md" || a.memDraft.Value != "new draft" || a.memRev != "new rev" || a.memWarn != "" {
				t.Fatal("old mutation polluted new project/file")
			}
		})
	}
}

func TestMemoryAsyncListRejectsOldProject(t *testing.T) {
	a, f, q, _ := newMemoryAsyncTest(t)
	f.list = protocol.ListMemoryResponse{Files: []protocol.MemoryFile{{Name: "old.md"}}}
	a.loadMemoryList()
	old := q.complete(t)
	a.projectRoot = "/project-b"
	f.list = protocol.ListMemoryResponse{Files: []protocol.MemoryFile{{Name: "new.md"}}}
	a.loadMemoryList()
	fresh := q.complete(t)
	old()
	if !a.memFiles.Current().Busy {
		t.Fatal("old list cleared current loading state")
	}
	fresh()
	if len(a.memFiles.Current().Data) != 1 || a.memFiles.Current().Data[0].Name != "new.md" {
		t.Fatal("old project list applied")
	}
}

func TestMemoryAsyncDisconnectedErrorsAreVisible(t *testing.T) {
	a, f, q, tt := newMemoryAsyncTest(t)
	memoryTestRead(t, a, f, q, "note.md", "keep offline draft", "known rev")
	a.memoryOverride = nil
	a.loadMemoryList()
	requireMemoryStatus(t, tt, "memory-list-error")
	a.saveMemory(false)
	requireMemoryStatus(t, tt, "memory-write-error")
	a.archiveMemory()
	requireMemoryStatus(t, tt, "memory-archive-error")
	a.openMemFile("project", "note.md")
	requireMemoryStatus(t, tt, "memory-read-error")
	a.openMemVersion("v1")
	requireMemoryStatus(t, tt, "memory-version-error")
	if a.memDraft.Value != "keep offline draft" || a.memRev != "known rev" || len(q.jobs) != 0 {
		t.Fatal("disconnection discarded draft or queued impossible work")
	}
}

func TestMemoryAsyncSnapshotIdentityAndSameVersionReopen(t *testing.T) {
	for _, scenario := range []string{"file", "project", "same-version"} {
		t.Run(scenario, func(t *testing.T) {
			a, f, q, tt := newMemoryAsyncTest(t)
			memoryTestRead(t, a, f, q, "note.md", "original draft", "rev")
			f.read = protocol.ReadMemoryResponse{Content: "old snapshot"}
			a.openMemVersion("v1")
			old := q.complete(t)
			switch scenario {
			case "file":
				memoryTestRead(t, a, f, q, "other.md", "current draft", "rev2")
			case "project":
				a.projectRoot = "/project-b"
				memoryTestRead(t, a, f, q, "note.md", "current draft", "rev2")
			case "same-version":
				a.closeMemoryPreview()
			}
			f.read = protocol.ReadMemoryResponse{Content: "current snapshot"}
			a.openMemVersion("v1")
			fresh := q.complete(t)
			old()
			requireMemoryStatus(t, tt, "memory-version-loading")
			fresh()
			if a.memViewVersion != "v1" || a.memViewContent.Current().Data != "current snapshot" {
				t.Fatal("old snapshot polluted reopened/current selection")
			}
		})
	}
}

func TestMemoryAsyncOldWriteErrorCannotClearNewSaving(t *testing.T) {
	a, f, q, tt := newMemoryAsyncTest(t)
	memoryTestRead(t, a, f, q, "old.md", "old", "old-rev")
	f.err = &pi.RPCError{Code: -32001, Message: "old conflict"}
	a.saveMemory(false)
	old := q.complete(t)
	memoryTestRead(t, a, f, q, "new.md", "current", "current-rev")
	f.err = errors.New("current write failed")
	a.saveMemory(false)
	fresh := q.complete(t)
	old()
	requireMemoryStatus(t, tt, "memory-write-loading")
	if !a.memDraft.Busy() || a.memConflict {
		t.Fatal("old conflict cleared new saving state or leaked conflict")
	}
	fresh()
	requireMemoryStatus(t, tt, "memory-write-error")
	if a.memDraft.Value != "current" || a.memRev != "current-rev" {
		t.Fatal("current failure discarded draft")
	}
}

func TestMemoryAsyncSaveKeepsNewEditsAndInvalidatesOlderList(t *testing.T) {
	a, f, q, _ := newMemoryAsyncTest(t)
	memoryTestRead(t, a, f, q, "note.md", "server", "rev1")
	f.list = protocol.ListMemoryResponse{Files: []protocol.MemoryFile{{Name: "obsolete.md"}}}
	a.loadMemoryList()
	oldList := q.complete(t)
	a.memDraft.Value = "sent draft"
	f.write = protocol.WriteMemoryResponse{Rev: "rev2"}
	a.saveMemory(false)
	saved := q.complete(t)
	a.memDraft.Value = "typed after send"
	saved()
	oldList()
	if !a.memFiles.Current().Busy {
		t.Fatal("old list cleared post-save refresh loading")
	}
	if a.memDraft.Value != "typed after send" || a.memRev != "rev2" {
		t.Fatal("successful save overwrote in-flight edits")
	}
	if len(f.writes) != 1 || f.writes[0].Content != "sent draft" || f.writes[0].Rev != "rev1" || f.writes[0].ProjectRoot != "/project-a" {
		t.Fatalf("write request did not capture identity/draft: %+v", f.writes)
	}
	f.list = protocol.ListMemoryResponse{Files: []protocol.MemoryFile{{Name: "note.md", Rev: "rev2"}}}
	q.complete(t)()
	if len(a.memFiles.Current().Data) != 1 || a.memFiles.Current().Data[0].Name != "note.md" {
		t.Fatal("post-save refresh lost to older list")
	}
}

func TestMemoryAsyncArchiveSuccessOnlyClearsItsSelection(t *testing.T) {
	a, f, q, _ := newMemoryAsyncTest(t)
	memoryTestRead(t, a, f, q, "archived.md", "archive draft", "rev")
	a.archiveMemory()
	q.complete(t)()
	if a.memSelName != "" || a.memDraft.Value != "" || a.memRev != "" || a.memViewVersion != "" {
		t.Fatal("successful archive did not clear current file")
	}
	if len(f.archives) != 1 || f.archives[0].ProjectRoot != "/project-a" || f.archives[0].Name != "archived.md" {
		t.Fatalf("wrong archive request: %+v", f.archives)
	}
	q.complete(t)()
}

// This peer checks the actual request revision, rather than failing every
// write unconditionally. The second writer changes the file after our read.
type revisionCheckingMemory struct{ memoryAsyncFake }

func (f *revisionCheckingMemory) WriteMemory(_ context.Context, req protocol.WriteMemoryRequest) (protocol.WriteMemoryResponse, error) {
	f.writes = append(f.writes, req)
	if req.Rev != "" && req.Rev != f.read.Rev {
		return protocol.WriteMemoryResponse{}, &pi.RPCError{Code: -32001, Message: "revision mismatch"}
	}
	f.read.Content, f.read.Rev = req.Content, "saved-rev"
	return protocol.WriteMemoryResponse{Rev: f.read.Rev}, nil
}

func TestMemoryConflictingSaveRequiresExplicitOverwrite(t *testing.T) {
	a, _, q, tt := newMemoryAsyncTest(t)
	peer := &revisionCheckingMemory{}
	a.memoryOverride = peer
	memoryTestRead(t, a, &peer.memoryAsyncFake, q, "note.md", "original", "base-rev")
	peer.read.Content, peer.read.Rev = "other writer", "new-rev"
	a.memDraft.Value = "local edit"
	tt.Frame()
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	// These actions must not bypass the in-flight save by reselecting its row.
	a.openMemFile("project", "note.md")
	a.saveMemory(true)
	a.archiveMemory()
	if len(q.jobs) != 1 {
		t.Fatalf("duplicate write or archive scheduled: %d", len(q.jobs))
	}
	q.complete(t)()
	requireMemoryStatus(t, tt, "memory-conflict-banner")
	if peer.read.Content != "other writer" || peer.writes[0].Rev != "base-rev" || !a.memDraft.Dirty() || a.memDraft.Value != "local edit" || a.memRev != "base-rev" {
		t.Fatal("optimistic conflict clobbered the external revision or local draft")
	}
	if err := tt.Click("覆盖保存"); err != nil {
		t.Fatal(err)
	}
	q.complete(t)()
	if len(peer.writes) != 2 || peer.writes[1].Rev != "" || peer.writes[1].ProjectRoot != a.projectRoot || peer.read.Content != "local edit" || a.memConflict || a.memRev != "saved-rev" || a.memDraft.Dirty() {
		t.Fatalf("confirmed overwrite did not settle its own revision: %+v", peer.writes)
	}
	q.deliverBatch(t)
}

func TestMemoryLateResponseSettlesOnlyItsApp(t *testing.T) {
	a, f, first, _ := newMemoryAsyncTest(t)
	b, g, second, _ := newMemoryAsyncTest(t)
	f.read = protocol.ReadMemoryResponse{Content: "first", Rev: "one"}
	a.openMemFile("project", "shared.md")
	firstRead := first.complete(t)
	memoryTestRead(t, b, g, second, "shared.md", "second", "two")
	b.memDraft.Value = "second unsaved"
	firstRead()
	if a.memDraft.Value != "first" || a.memRev != "one" || b.memDraft.Value != "second unsaved" || b.memRev != "two" {
		t.Fatal("same project/file in another App stole or discarded a completion")
	}
}
