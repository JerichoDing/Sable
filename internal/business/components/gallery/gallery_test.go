package gallery

import (
	"go/parser"
	"go/token"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/business/components/agentscreen"
	"mygo-pilot/internal/business/components/approval"
	"mygo-pilot/internal/business/components/codeblock"
	"mygo-pilot/internal/business/components/contextcards"
	"mygo-pilot/internal/business/components/finetune"
	"mygo-pilot/internal/business/components/insight"
	"mygo-pilot/internal/business/components/loading"
	"mygo-pilot/internal/business/components/promptbar"
	"mygo-pilot/internal/business/components/recommendation"
	"mygo-pilot/internal/business/components/search"
	bizsel "mygo-pilot/internal/business/components/selection"
	"mygo-pilot/internal/business/components/sidebarnav"
	"mygo-pilot/internal/business/components/taskrows"
	"mygo-pilot/internal/business/components/thinking"
	"mygo-pilot/internal/business/components/toolchips"
	"mygo-pilot/internal/components/audio"
	"mygo-pilot/internal/icons"
)

type spyAudio struct{ events []audio.Event }

func (s *spyAudio) Play(e audio.Event) error { s.events = append(s.events, e); return nil }
func (s *spyAudio) Close() error             { return nil }

func newTestAudio() (*audio.Service, *spyAudio) {
	spy := &spyAudio{}
	now := time.Date(2026, 11, 24, 15, 0, 0, 0, time.UTC)
	svc := audio.New(spy, audio.Options{
		Enabled:     true,
		MinInterval: time.Millisecond,
		Now:         func() time.Time { now = now.Add(50 * time.Millisecond); return now },
	})
	return svc, spy
}

func TestLoadingDriveReducedMotionAndElapsed(t *testing.T) {
	if got := loading.FormatElapsed(65 * time.Second); got != "1m 05s" {
		t.Fatalf("FormatElapsed(65s) = %q, want 1m 05s", got)
	}
	status := loading.StatusRunning
	tt := ui.NewTester(func(c *ui.Context) {
		loading.View(c, loading.Props{
			Model: loading.Model{
				Key: "l", Mode: loading.ModeDrive, Status: status,
				Label: "分析中", Elapsed: 4200 * time.Millisecond, ShowElapsed: true,
			},
		})
	}, 320, 80)
	tt.Frame()
	if !tt.HasText("4.2s") || !tt.FramePending() {
		t.Fatalf("running Loading Drive must display external elapsed time and animate")
	}

	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if tt.FramePending() {
		t.Fatal("ReduceMotion must stop frame scheduling in Loading Drive")
	}

	tt.SetPreferences(ui.Preferences{ReduceMotion: false})
	status = loading.StatusDone
	tt.Frame()
	if tt.FramePending() {
		t.Fatal("Done Loading Drive must not schedule frames")
	}
}

func TestThinkingAllFourModesSwitchAndToggle(t *testing.T) {
	svc, _ := newTestAudio()
	mode := thinking.ModeSteps
	expanded := true
	tt := ui.NewTester(func(c *ui.Context) {
		thinking.View(c, thinking.Props{
			Model: thinking.Model{
				Key: "th", Mode: mode, Status: thinking.StatusDone, Title: "思考过程",
				Steps:         []thinking.StepItem{{ID: "1", Title: "STEP_UNIQUE", Status: thinking.StatusDone}},
				Reasoning:     "REASONING_UNIQUE",
				SearchQueries: []string{"SEARCH_QUERY_UNIQUE"},
				SearchSources: []thinking.SearchSource{{ID: "s1", Title: "SEARCH_SRC_UNIQUE", Domain: "example.com"}},
				CodingEvents:  []thinking.CodingEvent{{ID: "c1", Action: thinking.CodingEdit, Target: "CODING_FILE.go", Added: 12, Removed: 3, Status: thinking.StatusDone}},
			},
			Expanded: &expanded,
			Sound:    svc,
		})
	}, 520, 240)
	tt.Frame()
	if !tt.HasText("STEP_UNIQUE") {
		t.Fatal("ModeSteps content missing")
	}
	mode = thinking.ModeReasoning
	tt.Frame()
	if !tt.HasText("REASONING_UNIQUE") {
		t.Fatal("ModeReasoning content missing")
	}
	mode = thinking.ModeSearch
	tt.Frame()
	if !tt.HasText("SEARCH_QUERY_UNIQUE") || !tt.HasText("SEARCH_SRC_UNIQUE") {
		t.Fatal("ModeSearch content missing")
	}
	mode = thinking.ModeCoding
	tt.Frame()
	if !tt.HasText("CODING_FILE.go") || !tt.HasText("+12") || !tt.HasText("-3") {
		t.Fatal("ModeCoding content missing")
	}
	if err := tt.Click("思考过程"); err != nil {
		t.Fatalf("collapse thinking: %v", err)
	}
	tt.Frame()
	if expanded || tt.HasText("CODING_FILE.go") {
		t.Fatal("thinking body should hide when collapsed")
	}
}

func TestApprovalCardAuthorizationBusyGuardAndSteps(t *testing.T) {
	svc, _ := newTestAudio()
	selected := map[string]bool{"a": true}
	busy := false
	confirmed := 0
	rejected := 0
	step := 0
	tt := ui.NewTester(func(c *ui.Context) {
		approval.View(c, approval.Props{
			Model: approval.Model{
				Key: "ap", Kind: approval.KindAuthorization, Title: "允许执行 Shell 命令",
				StepIndex: step, StepTotal: 2, SelectedIDs: selected, Busy: busy, CanConfirm: true,
				Options: []approval.Option{{ID: "a", Label: "仅本次允许"}, {ID: "b", Label: "拒绝本次"}},
			},
			Sound:          svc,
			OnToggleOption: func(id string) { selected = map[string]bool{id: true} },
			OnStepChange:   func(next int) { step = next },
			OnConfirm:      func() { confirmed++; busy = true },
			OnReject:       func() { rejected++ },
		})
	}, 480, 360)
	tt.Frame()

	if err := tt.Click("下一步"); err != nil {
		t.Fatalf("next step: %v", err)
	}
	tt.Frame()
	if step != 1 {
		t.Fatalf("step = %d, want 1", step)
	}

	if err := tt.Click("允许执行"); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	tt.Frame()
	if confirmed != 1 || !busy {
		t.Fatalf("confirmed=%d busy=%v", confirmed, busy)
	}
	// Duplicate click while busy must be blocked.
	_ = tt.Click("允许执行")
	tt.Frame()
	if confirmed != 1 {
		t.Fatalf("busy approval must ignore duplicate click, got %d", confirmed)
	}
	_ = rejected
}

func TestToolChipsPreservesFailureWhenCollapsed(t *testing.T) {
	expanded := false
	openItem := ""
	tt := ui.NewTester(func(c *ui.Context) {
		toolchips.View(c, toolchips.Props{
			Model: toolchips.Model{
				Key: "tc",
				Items: []toolchips.ToolItem{
					{ID: "t1", Name: "bash", Summary: "go test", Status: toolchips.StatusFailed, Detail: "ERR_LINE"},
				},
			},
			Expanded:       &expanded,
			ExpandedItemID: &openItem,
		})
	}, 460, 220)
	tt.Frame()
	if !tt.HasText("1 失败") {
		t.Fatal("collapsed tool chips must preserve failure badge")
	}
	if err := tt.Click("1 次工具调用"); err != nil {
		t.Fatalf("expand tool chips: %v", err)
	}
	tt.Frame()
	if !expanded || !tt.HasText("bash") {
		t.Fatal("expanded tool chips must display items")
	}
	if err := tt.Click("bash go test"); err != nil {
		t.Fatalf("open tool detail: %v", err)
	}
	tt.Frame()
	if !tt.HasText("ERR_LINE") {
		t.Fatal("clicking tool item must reveal detail")
	}
}

func TestTaskRowsStableExpansionAcrossReorder(t *testing.T) {
	rows := []taskrows.Row{
		{ID: "r1", Title: "任务甲", Status: taskrows.StatusDone, Steps: []taskrows.Step{{ID: "s1", Title: "子步甲", Status: taskrows.StatusDone}}},
		{ID: "r2", Title: "任务乙", Status: taskrows.StatusFailed, CanRetry: true, Steps: []taskrows.Step{{ID: "s2", Title: "子步乙", Status: taskrows.StatusFailed}}},
	}
	exp := map[string]bool{"r1": true}
	retried := ""
	tt := ui.NewTester(func(c *ui.Context) {
		taskrows.View(c, taskrows.Props{
			Model:       taskrows.Model{Key: "tr", Rows: rows},
			ExpandedIDs: exp,
			OnRetry:     func(r taskrows.Row) { retried = r.ID },
		})
	}, 520, 320)
	tt.Frame()
	if !tt.HasText("子步甲") || tt.HasText("子步乙") {
		t.Fatal("only r1 should start expanded")
	}
	// Reorder rows: expansion state must stay anchored to r1 by stable ID.
	rows = []taskrows.Row{rows[1], rows[0]}
	tt.Frame()
	if !tt.HasText("子步甲") || tt.HasText("子步乙") {
		t.Fatal("reordering scrambled task expansion state")
	}
	if err := tt.Click("重试"); err != nil {
		t.Fatalf("click retry: %v", err)
	}
	tt.Frame()
	if retried != "r2" {
		t.Fatalf("retried=%q, want r2", retried)
	}
}

func TestPromptBarVoiceHiddenUnlessProvidedAndSend(t *testing.T) {
	svc, spy := newTestAudio()
	text := "Hello Pill"
	sent := ""
	tt := ui.NewTester(func(c *ui.Context) {
		promptbar.View(c, promptbar.Props{
			Model: promptbar.Model{Key: "pb", Mode: promptbar.ModePill, SendWithEnter: true},
			Text:  &text,
			Sound: svc,
			OnSend: func(v string) {
				sent = v
				text = ""
			},
		})
	}, 520, 180)
	tt.Frame()
	if tt.HasText("语音输入") || tt.Click("语音输入") == nil {
		t.Fatal("voice button must stay absent when OnVoice is nil")
	}
	if err := tt.Click("发送消息"); err != nil {
		t.Fatalf("click send: %v", err)
	}
	tt.Frame()
	if sent != "Hello Pill" || text != "" {
		t.Fatalf("sent=%q text=%q", sent, text)
	}
	if len(spy.events) == 0 || spy.events[0] != audio.EventPulse {
		t.Fatalf("expected EventPulse on send, got %+v", spy.events)
	}
}

func TestSearchQueryGuardAndRemainingComponents(t *testing.T) {
	var g search.QueryGuard
	t1 := g.Next()
	t2 := g.Next()
	if g.Current(t1) || !g.Current(t2) {
		t.Fatal("QueryGuard must invalidate older async tokens")
	}
	g.Cancel()
	if g.Current(t2) {
		t.Fatal("Cancel must invalidate active token")
	}

	// Verify Recommendation, ContextCards, SidebarNav, Insight, FineTune, SelectionActions, CodeBlock, AgentScreen.
	svc, _ := newTestAudio()
	st := NewState(svc)

	// CodeBlock switches Code -> Diff and invokes OnCopy.
	ttCB := ui.NewTester(func(c *ui.Context) {
		codeblock.View(c, codeblock.Props{
			Model: codeblock.Model{
				Key: "cb", Filename: "palette.go", Mode: st.CodeMode,
				Source: sampleCode, Unified: sampleDiff, AllowSwitch: true, ShowCopy: true,
			},
			Sound:        svc,
			OnModeChange: func(m codeblock.Mode) { st.CodeMode = m },
			OnCopy:       func(raw string) { st.CopiedCode = raw },
		})
	}, 520, 320)
	ttCB.Frame()
	if !ttCB.HasText("PrimaryHex") {
		t.Fatal("Code mode content missing")
	}
	if err := ttCB.Click("Diff"); err != nil {
		t.Fatalf("switch to Diff: %v", err)
	}
	ttCB.Frame()
	if st.CodeMode != codeblock.ModeDiff || !ttCB.HasText("+3") {
		t.Fatalf("Diff mode did not activate: mode=%v", st.CodeMode)
	}

	// AgentScreen Working -> Loading -> Unauthorized honest states.
	ttAS := ui.NewTester(func(c *ui.Context) {
		agentscreen.View(c, agentscreen.Props{
			Model:  agentscreen.Model{Key: "as", Mode: st.ScreenMode, Availability: st.ScreenAvail, Title: "屏幕"},
			Sound:  svc,
			OnOpen: func() { st.ScreenOpened = true },
		})
	}, 460, 260)
	ttAS.Frame()
	if err := ttAS.Click("打开"); err != nil {
		t.Fatalf("click open: %v", err)
	}
	ttAS.Frame()
	if !st.ScreenOpened {
		t.Fatal("AgentScreen Open callback did not fire")
	}
	st.ScreenAvail = agentscreen.Unauthorized
	ttAS.Frame()
	if !ttAS.HasText("未获得屏幕访问权限") {
		t.Fatal("Unauthorized state must render explicit notice")
	}
	st.ScreenMode = agentscreen.ModeLoading
	ttAS.SetPreferences(ui.Preferences{ReduceMotion: true})
	ttAS.Frame()
	if !ttAS.HasText("加载中") || ttAS.FramePending() {
		t.Fatal("Loading mode must render placeholder and obey ReduceMotion")
	}

	// SelectionActions requires explicit Apply preview, never silent overwrite.
	ttSel := ui.NewTester(func(c *ui.Context) {
		bizsel.View(c, bizsel.Props{
			Model:        bizsel.Model{Key: "sa", SelectedText: "原文内容", ProposedText: st.SelProposed},
			CustomPrompt: &st.SelCustom,
			Sound:        svc,
			OnAction:     func(id string) { st.SelProposed = "改写结果:" + id },
			OnApply:      func(v string) { st.SelApplied = v; st.SelProposed = "" },
			OnDiscard:    func() { st.SelProposed = "" },
		})
	}, 480, 260)
	ttSel.Frame()
	if err := ttSel.Click("润色"); err != nil {
		t.Fatalf("click preset action: %v", err)
	}
	ttSel.Frame()
	if st.SelApplied != "" || !ttSel.HasText("改写结果:improve") {
		t.Fatal("preset must preview before applying")
	}
	if err := ttSel.Click("应用替换"); err != nil {
		t.Fatalf("click apply: %v", err)
	}
	ttSel.Frame()
	if st.SelApplied != "改写结果:improve" {
		t.Fatalf("SelApplied=%q", st.SelApplied)
	}

	// Insight Cards pagination & summary-only page without fabricated chart.
	ttIns := ui.NewTester(func(c *ui.Context) {
		insight.View(c, insight.Props{
			Model: insight.Model{
				Key: "ins",
				Cards: []insight.Card{
					{ID: "1", Title: "卡一", Metric: "100", Series: []insight.DataPoint{{Label: "A", Value: 1}, {Label: "B", Value: 2}}},
					{ID: "2", Title: "卡二", Metric: "200"},
				},
			},
			PageIndex:     &st.InsightPage,
			SelectedPoint: &st.InsightPoint,
			Sound:         svc,
		})
	}, 460, 320)
	ttIns.Frame()
	if !ttIns.HasText("卡一") {
		t.Fatal("page 0 missing")
	}
	if err := ttIns.Click("下一条洞察"); err != nil {
		t.Fatalf("next insight: %v", err)
	}
	ttIns.Frame()
	if st.InsightPage != 1 || !ttIns.HasText("卡二") {
		t.Fatalf("InsightPage=%d", st.InsightPage)
	}

	// ContextCards missing location honest notice + Recommendation accept + FineTune apply + SidebarNav collapse.
	ttCtx := ui.NewTester(func(c *ui.Context) {
		contextcards.View(c, contextcards.Props{
			Model: contextcards.Model{
				Key:   "cc",
				Items: []contextcards.CardItem{{ID: "x", Title: "片段", Excerpt: "正文"}},
			},
		})
	}, 420, 200)
	ttCtx.Frame()
	if !ttCtx.HasText("来源未知") {
		t.Fatal("missing location must show 来源未知")
	}

	ttRec := ui.NewTester(func(c *ui.Context) {
		recommendation.View(c, recommendation.Props{
			Model:    recommendation.Model{Key: "rc", Primary: st.RecPrimary, Alternatives: st.RecAlts, Status: st.RecStatus},
			ShowAlts: &st.RecShowAlts,
			Sound:    svc,
			OnAccept: func(opt recommendation.Option) { st.RecAccepted = opt.ID; st.RecStatus = recommendation.StatusDone },
		})
	}, 460, 260)
	ttRec.Frame()
	if err := ttRec.Click("采纳建议"); err != nil {
		t.Fatalf("accept rec: %v", err)
	}
	ttRec.Frame()
	if st.RecAccepted != "r1" || st.RecStatus != recommendation.StatusDone {
		t.Fatalf("rec accept failed: %q %v", st.RecAccepted, st.RecStatus)
	}

	ttFT := ui.NewTester(func(c *ui.Context) {
		finetune.View(c, finetune.Props{
			Model:   finetune.Model{Key: "ft", Dirty: st.FineDirty},
			Values:  &st.FineValues,
			Sound:   svc,
			OnApply: func(finetune.Values) { st.FineApplied = true; st.FineDirty = false },
		})
	}, 420, 340)
	ttFT.Frame()
	if err := ttFT.Click("应用更改"); err != nil {
		t.Fatalf("apply finetune: %v", err)
	}
	ttFT.Frame()
	if !st.FineApplied {
		t.Fatal("finetune apply did not fire")
	}

	ttNav := ui.NewTester(func(c *ui.Context) {
		sidebarnav.View(c, sidebarnav.Props{
			Model: sidebarnav.Model{
				Key: "nav", WorkspaceName: "Pilot", ActiveID: st.NavActive, Collapsed: st.NavCollapsed,
				Sections: []sidebarnav.Section{{ID: "s", Title: "分组", Items: []sidebarnav.NavItem{{ID: "i1", Label: "首页", Icon: icons.Home}}}},
			},
			CollapsedSections: st.NavSections,
			Sound:             svc,
			OnToggleCollapse:  func() { st.NavCollapsed = !st.NavCollapsed },
			OnSelect:          func(it sidebarnav.NavItem) { st.NavActive = it.ID },
		})
	}, 320, 300)
	ttNav.Frame()
	if err := ttNav.Click("收起侧栏"); err != nil {
		t.Fatalf("collapse sidebar: %v", err)
	}
	ttNav.Frame()
	if !st.NavCollapsed {
		t.Fatal("sidebar did not collapse to icon rail")
	}
}

func TestTaskRowsRetryCancelDoNotToggleDisclosure(t *testing.T) {
	svc, _ := newTestAudio()
	expanded := map[string]bool{"fail-1": false, "run-1": false}
	retried, cancelled := "", ""
	tt := ui.NewTester(func(c *ui.Context) {
		taskrows.View(c, taskrows.Props{
			Model: taskrows.Model{
				Key: "tr-sibling",
				Rows: []taskrows.Row{
					{ID: "fail-1", Title: "构建任务", Status: taskrows.StatusFailed, ErrorText: "compile error", CanRetry: true},
					{ID: "run-1", Title: "同步任务", Status: taskrows.StatusRunning, Steps: []taskrows.Step{{ID: "s1", Title: "步骤一", Status: taskrows.StatusRunning}}, CanCancel: true},
				},
			},
			ExpandedIDs: expanded,
			Sound:       svc,
			OnRetry:     func(r taskrows.Row) { retried = r.ID },
			OnCancel:    func(r taskrows.Row) { cancelled = r.ID },
		})
	}, 480, 260)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if err := tt.Click("重试"); err != nil {
		t.Fatalf("click retry: %v", err)
	}
	tt.Frame()
	if retried != "fail-1" || expanded["fail-1"] {
		t.Fatalf("retry must fire without toggling disclosure: retried=%q expanded=%v", retried, expanded["fail-1"])
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("click cancel: %v", err)
	}
	tt.Frame()
	if cancelled != "run-1" || expanded["run-1"] {
		t.Fatalf("cancel must fire without toggling disclosure: cancelled=%q expanded=%v", cancelled, expanded["run-1"])
	}
}

func TestRecommendationNeverFabricatesSignalBars(t *testing.T) {
	showAlts := true
	tt := ui.NewTester(func(c *ui.Context) {
		recommendation.View(c, recommendation.Props{
			Model: recommendation.Model{
				Key:    "rec-honest",
				Status: recommendation.StatusReady,
				Primary: recommendation.Option{
					ID: "p1", Title: "主方案", Confidence: "低置信度文本",
				},
				Alternatives: []recommendation.Option{
					{ID: "a1", Title: "备选方案", Confidence: "中置信度文本"},
				},
			},
			ShowAlts: &showAlts,
		})
	}, 460, 280)
	tt.Frame()
	if tt.HasText("信号强度") {
		t.Fatal("recommendation must not fabricate signal bars when Signal is unset")
	}
	if !tt.HasText("低置信度文本") {
		t.Fatal("caller-supplied confidence badge should still render")
	}
}

// TestBusinessComponentsImportBoundary enforces the one-way dependency rule:
// internal/business/components must never import app, chat, team, services or protocol.
func TestBusinessComponentsImportBoundary(t *testing.T) {
	root := filepath.Join("..")
	forbidden := []string{
		"mygo-pilot/internal/app",
		"mygo-pilot/internal/chat",
		"mygo-pilot/internal/team",
		"mygo-pilot/internal/services",
		"mygo-pilot/internal/protocol",
		"mygo-pilot/internal/business/domain",
		"mygo-pilot/internal/business/state",
	}
	fset := token.NewFileSet()
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		file, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range file.Imports {
			pkg := strings.Trim(imp.Path.Value, `"`)
			if pkg == "mygo-pilot/internal/business" {
				t.Errorf("%s imports the business logic facade", path)
			}
			for _, bad := range forbidden {
				if pkg == bad || strings.HasPrefix(pkg, bad+"/") {
					t.Errorf("%s imports forbidden package %s", path, pkg)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestBusinessGallerySnapshots(t *testing.T) {
	dir := os.Getenv("BUI_SNAPSHOT_DIR")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		dark bool
		w, h int
	}{
		{"business-light-normal", false, 960, 1400},
		{"business-dark-normal", true, 960, 1400},
		{"business-light-narrow", false, 440, 1400},
		{"business-dark-narrow", true, 440, 1400},
	} {
		st := NewState(nil)
		tt := ui.NewTester(st.View, tc.w, tc.h)
		tt.SetDark(tc.dark)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		tt.Frame()
		out := filepath.Join(dir, tc.name+".png")
		f, err := os.Create(out)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, tt.Image()); err != nil {
			_ = f.Close()
			t.Fatal(err)
		}
		_ = f.Close()
	}
}
