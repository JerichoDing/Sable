package app

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"sable/internal/appenv"
	"sable/internal/chat"
	"sable/internal/pi"
	"sable/internal/protocol"
	"sable/internal/services/settings"
	"sable/internal/theme"
)

func TestProjectDirectoryRulesAndRecovery(t *testing.T) {
	root := t.TempDir()
	a := newDialogTestApp()
	a.settingsStore = settings.NewStore(filepath.Join(root, "settings.json"))
	f := &projectCreateForm{base: root}
	for _, name := range []string{" ", "a/b", strings.Repeat("界", 81), ".", "..", "a\nb"} {
		f.name = name
		a.checkProjectForm(f)
		if f.problem == "" {
			t.Fatalf("accepted %q", name)
		}
	}
	f.name = "项目"
	a.checkProjectForm(f)
	if f.problem != "" || f.primary() != filepath.Join(root, "项目") {
		t.Fatal(f.problem)
	}
	if err := os.Mkdir(f.primary(), 0700); err != nil {
		t.Fatal(err)
	}
	a.checkProjectForm(f)
	if !strings.Contains(f.problem, "目录已存在") {
		t.Fatal(f.problem)
	}
	extra := t.TempDir()
	f.dirs = []string{root, filepath.Join(root, "项目"), extra}
	a.checkProjectForm(f)
	if !strings.Contains(f.problem, "重叠") {
		t.Fatal(f.problem)
	}
	f.dirs = []string{filepath.Join(root, "missing"), extra}
	a.checkProjectForm(f)
	if !strings.Contains(f.problem, "不可访问") {
		t.Fatal(f.problem)
	}
	f.dirs = []string{extra}
	a.projectRoots = []string{extra}
	a.checkProjectForm(f)
	if f.bound != extra {
		t.Fatal("missing existing project action")
	}
}

// Inject one deterministic SDK binding failure, forwarding every other call to the real sidecar.
type cindyBindingFixture struct {
	pi.Client
	blockedRoot string
}

func (c *cindyBindingFixture) CreateSession(ctx context.Context, req protocol.SessionRequest) (protocol.SessionResponse, error) {
	if sameWorkingDirectory(req.ProjectRoot, c.blockedRoot) {
		return protocol.SessionResponse{}, errors.New("项目目录暂时不可访问")
	}
	return c.Client.CreateSession(ctx, req)
}

func TestCindyProjectRunRecoveryRealSDK(t *testing.T) {
	if os.Getenv("MYGO_PI_SIDECAR") == "" {
		t.Skip("requires compiled sidecar")
	}
	if path, err := terminal.LibraryPath(); err == nil {
		t.Setenv("MYGO_GHOSTTY_VT", path)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("SABLE_ENV", "test")
	t.Setenv("PI_SIDECAR_SESSION_MODE", "")
	ctx, cancel := context.WithTimeout(t.Context(), 35*time.Second)
	defer cancel()
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	requests := make(chan string, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model    string
			Messages []struct {
				Role    string
				Content json.RawMessage
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "bad request", 400)
			return
		}
		original := 0
		for _, m := range body.Messages {
			if m.Role == "user" && strings.Contains(string(m.Content), "核对本次目录") {
				original++
			}
		}
		if original == 1 && body.Model == "first" {
			select {
			case started <- struct{}{}:
			default:
			}
			select {
			case <-release:
			case <-r.Context().Done():
				return
			case <-ctx.Done():
				return
			}
			http.Error(w, "401 invalid API key fixture-never-display", 401)
			return
		}
		if original > 0 {
			requests <- fmt.Sprintf("%s/%d", body.Model, original)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"id\":\"test\",\"object\":\"chat.completion.chunk\",\"usage\":{\"prompt_tokens\":10000,\"completion_tokens\":5000,\"total_tokens\":15000},\"choices\":[{\"index\":0,\"delta\":{\"content\":\"目录已核对\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	agent := filepath.Join(appenv.DataRoot(home), "agent")
	if err := os.MkdirAll(agent, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agent, "models.json"), []byte(`{"providers":{"fixture":{"models":[{"id":"first","name":"First"},{"id":"second","name":"Second","cost":{"input":2,"output":4,"cacheRead":0,"cacheWrite":0}}]}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	client, err := pi.Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	models, err := client.SetModelsConfig(ctx, protocol.SetModelsConfigRequest{ProviderID: "fixture", ModelID: "first", BaseURL: srv.URL + "/v1", API: "openai-completions", APIKey: "loopback"})
	if err != nil {
		t.Fatal(err)
	}
	a := newDialogTestApp()
	a.model = "fixture/first"
	initialRoot := t.TempDir()
	a.chat = nil
	a.settingsStore = settings.NewStore(filepath.Join(home, "prefs.json"))
	a.syncModelConfig(models)
	jobs := make(chan func(), 512)
	a.sessionManager = chat.NewManager(nil, func() *chat.Chat { c := a.newChat(); c.OnSessionStarted = nil; return c }, func(fn func()) {
		select {
		case jobs <- fn:
		case <-ctx.Done():
		}
	})
	a.projectChats = map[string]*chat.Chat{}
	a.sessionManager.OnSelect = a.showManagedSession
	blockedRoot, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.sessionManager.UseClient(&cindyBindingFixture{Client: client, blockedRoot: blockedRoot})
	if a.sessionManager.Client() != nil {
		a.sidecarState = statusOnline
	}
	defer a.sessionManager.Close()
	a.workspacePicker = func(mygo.OpenDialogOptions) ([]string, error) { return []string{initialRoot}, nil }
	tt := ui.NewTester(a.view, 1180, 780)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	frame := func() { tt.Frame(); tt.Frame() }
	wait := func(label string, done func() bool) {
		t.Helper()
		for {
			frame()
			if done() {
				return
			}
			select {
			case fn := <-jobs:
				fn()
			case <-time.After(20 * time.Millisecond):
			case <-ctx.Done():
				t.Fatalf("time out at %s (action=%s)", label, a.actionError)
			}
		}
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		frame()
	}
	exists := func(label string) bool { _, ok := tt.Find(label); return ok }
	ready := func() bool { el, ok := tt.Access("模型 First"); return ok && !el.Disabled }
	snapshot := func(name string) {
		if out := os.Getenv("SABLE_WORKFLOW_SCREENSHOTS"); out != "" {
			if err := os.MkdirAll(out, 0755); err != nil {
				t.Fatal(err)
			}
			writeBotIdentityPNG(t, filepath.Join(out, name+".png"), tt.Image())
		}
	}
	frame()
	if !exists("选择文件夹") || exists("消息输入") || len(a.sessionManager.All()) != 0 {
		t.Fatal("unbound workspace did not start at the folder picker")
	}
	snapshot("unbound-workspace")
	click("选择文件夹")
	wait("folder binding", func() bool { return a.chat != nil && a.chat.ProjectRoot() == initialRoot && ready() })
	click("新建会话")
	wait("initial session", ready)
	tt.Move(800, 160)
	frame()
	freshRow := foundationRect(t, tt, "会话 新会话")
	tt.Move(freshRow.X+theme.Space3, freshRow.Y+freshRow.H/2)
	frame()
	if !exists("归档会话 新会话") {
		t.Fatal("hover did not reveal the new conversation's archive action")
	}
	snapshot("welcome-sidebar-hover")
	tt.Move(800, 160)
	frame()
	if exists("归档会话 新会话") {
		t.Fatal("archive action stayed visible after leaving the conversation")
	}
	snapshot("welcome-sidebar-idle")
	sid := a.chat.SessionID()
	click("消息输入")
	tt.Type("核对本次目录")
	frame()
	click("对话或选择项目")
	click("新建项目")
	click("项目名称")
	tt.Type("多目录工作")
	frame()
	dirs := []string{t.TempDir(), t.TempDir()}
	if out, err := exec.Command("git", "-C", dirs[0], "init", "-b", "main").CombinedOutput(); err != nil {
		t.Fatalf("initialize project repository: %s: %v", out, err)
	}
	a.workspacePicker = func(mygo.OpenDialogOptions) ([]string, error) {
		dir := dirs[0]
		dirs = dirs[1:]
		return []string{dir}, nil
	}
	click("选择已有文件夹")
	click("添加目录")
	snapshot("light-project-form")
	root := a.projectCreate.primary()
	click("创建项目")
	wait("rebind project", func() bool { return a.chat.ProjectRoot() == root && ready() })
	field, _ := tt.Access("消息输入")
	if a.chat.SessionID() != sid || len(a.projects[root].AdditionalDirs) != 1 || field.Value != "核对本次目录" {
		t.Fatalf("binding: session=%v dirs=%v draft=%q", a.chat.SessionID() == sid, a.projects[root].AdditionalDirs, field.Value)
	}
	snapshot("light-project")
	click("发送")
	wait("first model request", func() bool {
		select {
		case <-started:
			return true
		default:
			return false
		}
	})
	click("模型 First")
	click("选择模型 fixture/second")
	click("消息输入")
	tt.Type("正在编辑的新草稿")
	frame()
	close(release)
	wait("auth failure and model handoff", func() bool {
		el, ok := tt.Access("模型 Second")
		return exists("关闭失败提示") && ok && !el.Disabled
	})
	tt.SetDark(true)
	frame()
	snapshot("dark-recovery")
	click("错误详情")
	click("复制诊断信息")
	if detail := tt.Clipboard(); strings.Contains(detail, "fixture-never-display") || !strings.Contains(detail, "鉴权失败") {
		t.Fatalf("unsafe or missing diagnostic: %q", detail)
	}
	if tt.HasText("fixture-never-display") {
		t.Fatal("provider credential reached view")
	}
	tt.SetSize(375, 580)
	frame()
	snapshot("narrow-recovery")
	if b, ok := tt.Find("消息输入"); !ok || b.X < 0 || b.X+b.W > 375 || b.Y+b.H > 580 {
		t.Fatalf("narrow composer %+v", b)
	}
	tt.SetSize(1180, 780)
	frame()
	click("重试本轮")
	click("取消")
	if exists("停止") {
		t.Fatal("cancelled retry started a run")
	}
	click("重试本轮")
	click("按当前配置重试")
	wait("retry completion", func() bool { return tt.HasText("目录已核对") && !exists("停止") })
	field, _ = tt.Access("消息输入")
	if field.Value != "正在编辑的新草稿" || !tt.HasText("回复未完成 · 鉴权失败") {
		t.Fatal("retry lost failure or draft")
	}
	select {
	case got := <-requests:
		if got != "second/1" {
			t.Fatal(got)
		}
	default:
		t.Fatal("retry missing from model")
	}
	hist, err := client.ReadSession(ctx, protocol.ReadSessionRequest{ProjectRoot: root, SessionID: sid, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	var user []string
	failed := 0
	for _, e := range hist.Events {
		if strings.Contains(e.Error, "fixture-never-display") {
			t.Fatal("provider body in replay")
		}
		if e.Outcome == "failed" && e.ReplyToEntryID != "" {
			if e.ReplyAttempt == nil || e.ReplyAttempt.ID == "" || e.ReplyModel != "fixture/first" {
				t.Fatal("missing archived attempt identity")
			}
			failed++
		}
		if e.Role == "user" && e.Type == protocol.EventMessageEnd {
			user = append(user, e.Text)
		}
	}
	if failed != 1 {
		t.Fatalf("original failure missing from replay: %d", failed)
	}
	if !slices.Equal(user, []string{"核对本次目录"}) {
		t.Fatalf("replay duplicated user message: %v", user)
	}
	// Start another ordinary conversation through the same shell with a successful first turn.
	click("新建会话")
	wait("new independent default", ready)
	if a.chat.SessionID() == sid {
		t.Fatal("new conversation retained previous ID")
	}
	click("对话或选择项目")
	click("选择项目 多目录工作")
	wait("existing project", func() bool { return a.chat.ActiveSessionGroup() == root && ready() })
	click("模型 First")
	click("选择模型 fixture/second")
	wait("choose available model", func() bool { el, ok := tt.Access("模型 Second"); return ok && !el.Disabled })
	tt.SetDark(false)
	wait("project branch", func() bool { return exists("当前分支 main") })
	snapshot("light-new-composer")
	click("消息输入")
	tt.Type("核对本次目录")
	frame()
	click("发送")
	wait("first turn completed", func() bool { return tt.HasText("目录已核对") && !exists("停止") })
	if exists("关闭失败提示") {
		t.Fatal("new session inherited previous failure")
	}
	tt.SetDark(false)
	frame()
	if !tt.HasText("会话估算费用 $0.04") {
		t.Fatalf("composer did not show SDK session price: %v", tt.Texts())
	}
	snapshot("light-completed")
	click("新建会话")
	wait("third draft", ready)
	before := a.chat.SessionID()
	click("消息输入")
	tt.Type("绑定失败仍要保留")
	frame()
	click("对话或选择项目")
	click("新建项目")
	click("项目名称")
	tt.Type("失败项目")
	frame()
	a.workspacePicker = func(mygo.OpenDialogOptions) ([]string, error) { return []string{blockedRoot}, nil }
	click("选择已有文件夹")
	form := a.projectCreate
	click("创建项目")
	a.saveProjectForm(form)
	wait("failed binding rollback", func() bool {
		return a.projectCreate == form && !form.busy && strings.Contains(form.notice, "绑定项目失败")
	})
	stored, err := a.settingsStore.Load()
	if err != nil || slices.Contains(stored.ProjectRoots, blockedRoot) || slices.Contains(a.projectRoots, blockedRoot) || a.chat.SessionID() != before || form.name != "失败项目" {
		t.Fatal("failed binding published a project or discarded the owner")
	}
	click("取消")
	click("放弃")
	field, _ = tt.Access("消息输入")
	if field.Value != "绑定失败仍要保留" {
		t.Fatal("failed project creation lost original composer")
	}

}

func TestProjectFormIsolationAndDirectoryPromotion(t *testing.T) {
	a := newDialogTestApp()
	a.beginProjectCreate(nil)
	tt := foundationTester(a, 600, 580, a.projectCreationDialog)
	f := a.projectCreate
	click := func(s string) { t.Helper(); connectorClick(t, tt, s) }
	click("项目名称")
	tt.Type("原有名称")
	click("仓库导入")
	click("填写仓库地址")
	tt.Type("https://example.test/team/repo")
	click("填写导入项目名称")
	tt.Type("仓库名称")
	click("本地文件夹")
	if f.name != "原有名称" || f.repo.name != "仓库名称" || f.repo.remote != "https://example.test/team/repo" {
		t.Fatalf("source tabs overwrote fields: local %q repo %q address %q", f.name, f.repo.name, f.repo.remote)
	}
	first, second := t.TempDir(), t.TempDir()
	var paths []string
	a.workspacePicker = func(mygo.OpenDialogOptions) ([]string, error) { return paths, nil }
	paths = []string{first}
	click("选择已有文件夹")
	click("添加目录")
	if len(f.dirs) != 1 || f.notice != "该目录已添加" {
		t.Fatal("did not deduplicate directory")
	}
	paths = nil
	click("更改")
	if !sameWorkingDirectory(f.primary(), first) || f.name != "原有名称" {
		t.Fatal("cancel changed directory or name")
	}
	paths = []string{second}
	click("添加目录")
	click("移除")
	if !sameWorkingDirectory(f.primary(), second) || len(f.dirs) != 1 {
		t.Fatal("primary was not promoted")
	}
	click("移除")
	if len(f.dirs) != 0 || filepath.Base(f.primary()) != f.name {
		t.Fatal("did not return to automatic path")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	click("继续编辑")
	if a.projectCreate != f || f.name != "原有名称" {
		t.Fatal("dismissed confirmation discarded fields")
	}
	click("取消")
	click("放弃")
	if a.projectCreate != nil {
		t.Fatal("discard did not close form")
	}
}

func TestProjectPickerUnavailableAndEmpty(t *testing.T) {
	a := newDialogTestApp()
	root := t.TempDir()
	path := filepath.Join(root, "settings.json")
	a.settingsStore = settings.NewStore(path)
	ch := chat.New("")
	a.attachDraftProjectSelector(ch)
	tt := foundationTester(a, 600, 500, ch.DraftProjectSelector)
	connectorClick(t, tt, "对话或选择项目")
	if !tt.HasText("暂无项目") {
		t.Fatal("missing empty state")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	connectorClick(t, tt, "对话或选择项目")
	if tt.HasText("暂无项目") {
		t.Fatal("load failure presented as empty")
	}
	if _, ok := tt.Find("重试加载项目"); !ok {
		t.Fatal("no recovery action")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	connectorClick(t, tt, "重试加载项目")
	if !tt.HasText("暂无项目") {
		t.Fatal("recovered load still showing failure")
	}
	f := &projectCreateForm{name: "项目", base: root}
	a.projectCreate = f
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	a.saveProjectForm(f)
	if a.projectCreate != f || f.notice == "" || len(a.projectRoots) != 0 {
		t.Fatal("failed project write lost fields or published a project")
	}
	if _, err := os.Stat(f.primary()); !os.IsNotExist(err) {
		t.Fatal("automatic directory left after failed save")
	}
}

func TestRepositoryImportUsesGitAndCleansCancellation(t *testing.T) {
	ctx := t.Context()
	upstream := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = upstream
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %s: %v", args[0], out, err)
		}
	}
	run("init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(upstream, "README.md"), []byte("from git"), 0600); err != nil {
		t.Fatal(err)
	}
	run("add", "README.md")
	run("-c", "user.name=Sable Test", "-c", "user.email=test@invalid", "-c", "commit.gpgsign=false", "commit", "-qm", "initial")
	run("update-server-info")
	srv := httptest.NewTLSServer(http.StripPrefix("/project.git", http.FileServer(http.Dir(filepath.Join(upstream, ".git")))))
	defer srv.Close()
	cert := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_SSL_CAINFO", cert)
	form := repositoryForm{name: "project", remote: srv.URL + "/project.git", parent: t.TempDir(), branch: "main"}
	target, err := cloneProject(ctx, form)
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(target, "README.md"))
	if err != nil || string(content) != "from git" {
		t.Fatalf("checkout %q %v", content, err)
	}
	if _, err = cloneProject(ctx, form); err == nil {
		t.Fatal("overwrote existing directory")
	}
	aborted, cancel := context.WithCancel(ctx)
	cancel()
	form.name = "cancelled"
	if _, err = cloneProject(aborted, form); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
	files, err := os.ReadDir(form.parent)
	if err != nil || len(files) != 1 || files[0].Name() != "project" {
		t.Fatalf("staging or partial checkout left: %v %v", files, err)
	}
}

func TestCindyResponsiveSettingsAndProjectActions(t *testing.T) {
	for _, size := range []struct {
		w, h int
		dark bool
	}{{1180, 900, true}, {850, 580, false}, {600, 480, true}, {375, 360, false}} {
		t.Run(fmt.Sprintf("%dx%d", size.w, size.h), func(t *testing.T) {
			a := modelTestApp(t)
			a.nav = "chat"
			a.settingsOpen, a.settingsTab = true, "models"
			tt := ui.NewTester(a.view, size.w, size.h)
			tt.SetDark(size.dark)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.Frame()
			inside := func(label string) ui.Rect {
				t.Helper()
				r := foundationRect(t, tt, label)
				if r.W <= 0 || r.H <= 0 || r.X < -1 || r.Y < -1 || r.X+r.W > float32(size.w)+1 || r.Y+r.H > float32(size.h)+1 {
					t.Fatalf("%s outside %dx%d: %+v", label, size.w, size.h, r)
				}
				return r
			}
			snapshot := func(name string) {
				t.Helper()
				if dir := os.Getenv("SABLE_WORKFLOW_SCREENSHOTS"); dir != "" {
					if err := os.MkdirAll(dir, 0755); err != nil {
						t.Fatal(err)
					}
					writeBotIdentityPNG(t, filepath.Join(dir, name+".png"), tt.Image())
				}
			}
			p := inside("设置面板")
			wantW, wantH := settingsDimensions(float32(size.w), float32(size.h))
			if p.W != wantW || p.H != wantH {
				t.Fatalf("settings bounds %+v, want %v × %v", p, wantW, wantH)
			}
			if size.w <= 600 {
				inside("设置分类")
				if p.X != 12 {
					t.Fatalf("settings inset %v", p.X)
				}
			}
			if size.w == 375 {
				snapshot("narrow-settings")
			}
			scheduleClick(t, tt, "添加服务商")
			d := inside("模型服务商配置")
			if size.w > 600 && d.W != 480 || d.X+d.W != p.X+p.W {
				t.Fatalf("drawer %+v settings %+v", d, p)
			}
			inside("关闭模型服务商配置")
			inside("取消服务商编辑")
			inside("创建服务商与模型")
			if size.w == 1180 {
				snapshot("dark-model-drawer")
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if a.providerFormOpen || !a.settingsOpen {
				t.Fatal("Escape closed a different dialog")
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			a.beginProjectCreate(nil)
			a.projectCreate.name = "多目录项目"
			a.projectCreate.dirs = []string{t.TempDir(), t.TempDir(), t.TempDir()}
			a.checkProjectForm(a.projectCreate)
			tt.Frame()
			inside("新建项目表单")
			inside("创建项目")
			inside("取消")
			scheduleClick(t, tt, "取消")
			scheduleClick(t, tt, "继续编辑")
			if a.projectCreate == nil || len(a.projectCreate.dirs) != 3 {
				t.Fatal("discard cancel lost the editor")
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			scheduleClick(t, tt, "放弃")
			if a.projectCreate != nil {
				t.Fatal("discard left project form open")
			}
		})
	}
}

func TestPlanningDraftProtectionAndShortcut(t *testing.T) {
	a, q := newPlanningSQLiteApp(t)
	a.nav = "planning"
	tt := ui.NewTester(a.view, 1000, 780)
	tt.Frame()
	a.openPlanningEditor(&planningEditor{entity: "todo"})
	tt.Frame()
	scheduleClick(t, tt, "planning-edit-title")
	tt.Type("独立草稿")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !a.planDiscard {
		t.Fatal("edited form closed without confirmation")
	}
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Key(ui.Cmd, ui.KeyB)
	tt.Frame()
	if a.nav != "planning" || a.frame.rail {
		t.Fatal("workspace shortcut escaped confirmation")
	}
	scheduleClick(t, tt, "继续编辑")
	if !tt.Focused("planning-edit-title") || a.planEdit.title != "独立草稿" {
		t.Fatal("draft or focus lost")
	}
	scheduleClick(t, tt, "planning-edit-notes")
	tt.Type("备注")
	tt.Key(ui.Cmd, ui.KeyEnter)
	tt.Frame()
	q.deliverBatch(t)
	if a.planEdit != nil || a.planErr != "" {
		t.Fatalf("save failed: %s", a.planErr)
	}
}

func TestCindyFiltersKeepKeyboardFocusAndTargetSize(t *testing.T) {
	for _, tc := range []struct {
		width        int
		coarse, dark bool
		height       float32
	}{{1000, false, false, 36}, {375, true, true, 44}} {
		chosen := 0
		tt := ui.NewTester(func(c *ui.Context) { segmented(c, &chosen, "全部", "进行中", "完成") }, tc.width, 180)
		tt.SetDark(tc.dark)
		prefs := ui.Preferences{ReduceMotion: true}
		if tc.coarse {
			prefs.Pointer = ui.PointerCoarse
		}
		tt.SetPreferences(prefs)
		tt.Frame()
		tt.Key(0, ui.KeyTab)
		tt.Key(0, ui.KeyRight)
		tt.Frame()
		if chosen != 1 || !tt.Focused("进行中") {
			t.Fatal("keyboard focus lost on filter change")
		}
		r := foundationRect(t, tt, "进行中")
		if r.H < tc.height {
			t.Fatalf("segment inner height %v, track %v", r.H, tc.height)
		}
	}
}
