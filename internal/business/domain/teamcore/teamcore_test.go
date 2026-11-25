package teamcore

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"mygo-pilot/internal/team"
)

func TestTranslateTeamErrorUsesSentinelIdentity(t *testing.T) {
	for _, tc := range []struct {
		err  error
		hint string
	}{
		{team.ErrBotConfig, "工作目录须为绝对路径"}, {team.ErrPrivateBot, "独立工作目录"},
		{team.ErrBotName, "同名"}, {team.ErrForbidden, "没有权限"}, {team.ErrConflict, "草稿已保留"},
		{team.ErrLastMain, "保留至少一个 Main"}, {team.ErrBotBusy, "处理该任务"},
		{team.ErrBotHistory, "专属会话"}, {team.ErrBotAutomationHistory, "授权记录"},
		{team.ErrCapabilityConfig, "检查能力定义"}, {team.ErrCapabilityApproval, "批准"},
		{team.ErrCapabilityInUse, "解除对应引用"}, {team.ErrBotCapabilityHistory, "分配历史"},
		{team.ErrGroupConfig, "Admin"}, {team.ErrGroupBusy, "处理任务"},
		{team.ErrGroupMember, "群配置中移除"}, {team.ErrGroupPost, "完整群成员名称"},
		{team.ErrGoalConfig, "验收条件"}, {team.ErrGoalState, "刷新目标"}, {team.ErrGoalWork, "先处理任务"},
		{team.ErrGoalPaused, "恢复目标"}, {team.ErrHandoff, "取消交接"}, {team.ErrHandoffCycle, "自动返回"},
		{team.ErrAutomation, "授权目录"}, {team.ErrAutomationPaused, "恢复任务"},
		{team.ErrDeliveryStale, "核对"}, {team.ErrContextBusy, "处理当前记录"},
		{team.ErrRestorePending, "恢复操作"}, {team.ErrInUse, "关闭该实例"}, {team.ErrVersion, "兼容"},
		{team.ErrSecretConfig, "大写字母"}, {team.ErrWakeBudget, "自动唤醒上限"},
	} {
		if got := TranslateTeamError(fmt.Errorf("store: %w", tc.err)); !strings.Contains(got, tc.hint) {
			t.Errorf("%v: got %q, missing %q", tc.err, got, tc.hint)
		}
	}
	if got := TranslateTeamError(nil); got != "" {
		t.Fatal(got)
	}
	lookalike := fmt.Errorf("other store: %w", errors.New(team.ErrConflict.Error()))
	if got := TranslateTeamError(lookalike); got != lookalike.Error() {
		t.Fatalf("translated a different error by text: %s", got)
	}
	wake := fmt.Errorf("%w：当前已分配 16 次", team.ErrWakeBudget)
	if got := TranslateTeamError(wake); got != wake.Error() {
		t.Fatalf("lost allocated wake count: %s", got)
	}
}

func TestUsageWindowsAndEvidence(t *testing.T) {
	// Fixed instant with milliseconds, not a rounded boundary or the test clock.
	now := time.Date(2026, 3, 9, 13, 19, 24, 789000000, time.FixedZone("offset", -7*60*60))
	for idx, days := range map[int]int{-1: 0, 0: 0, 1: 1, 2: 7, 3: 30, 4: 0} {
		var since int64
		if days != 0 {
			since = now.UnixMilli() - int64(days)*86_400_000
		}
		if got := UsageSinceMillis(idx, now); got != since {
			t.Errorf("window %d: since %d, want %d", idx, got, since)
		}
		if (UndatedUsageNotice(idx, 2) != "") != (days != 0) || UndatedUsageNotice(idx, 0) != "" {
			t.Errorf("window %d misrepresents excluded undated records", idx)
		}
	}
	unknown := team.UsageTotals{Records: 2, Unknown: 2}
	mixed := team.UsageTotals{Records: 3, Known: 1, Unknown: 2, Tokens: 42, Input: 13, Output: 8, CacheRead: 9, CacheWrite: 7}
	if f := FormatUsageTotals(unknown); f.Metric != "用量未知" || f.Breakdown != "" {
		t.Fatalf("unknown evidence shown as a count: %+v", f)
	}
	if f := FormatUsageTotals(mixed); f.Metric != "42 tokens" || f.Summary() != "3 条记录 · 已记录 1 项证据 · 未知 2 项" || f.Breakdown != "已记录分项：输入 13 · 输出 8\n缓存读取 9 · 缓存写入 7" {
		t.Fatalf("mixed evidence lost its known or unknown part: %+v", f)
	}
	if f := FormatUsageTotals(team.UsageTotals{}); f.Metric != "0 tokens" || f.Breakdown != "" {
		t.Fatalf("no records conflated with unknown evidence: %+v", f)
	}
	r := FormatUsageRow(team.UsageOverviewRow{Main: unknown, Side: mixed})
	if r.Name != "模型未知" || r.Main != "主 Run：用量未知 · 未知 2 项" || r.Side != "侧边问答：已记录 42 tokens · 未知 2 项" {
		t.Fatalf("bad source rows: %+v", r)
	}
}

func TestFrameBudgetUsesSuppliedMetrics(t *testing.T) {
	// Synthetic metrics: the domain must not silently fall back to theme sizes.
	m := FrameMetrics{SidebarWidth: 20, SidebarMinWidth: 15, SidebarMaxWidth: 30, SidebarRailWidth: 6, SidebarResizeWidth: 2,
		ChatMinWidth: 40, WorkspacePanelMinWidth: 12, BorderHairline: 1}
	if m.SidebarPreference(0) != 20 || m.SidebarPreference(1) != 15 || m.SidebarPreference(100) != 30 {
		t.Fatal("sidebar preference no longer respects supplied default/min/max")
	}
	for _, tc := range []struct {
		name                      string
		width, panel              float32
		rail, priority, workspace bool
		want                      FrameBudget
	}{
		{"exact fit including grip", 72, 10, false, false, false, FrameBudget{20, 10, 25, 50, false, true}},
		{"yield sidebar", 71.5, 10, false, false, false, FrameBudget{6, 10, 24.5, 65.5, true, true}},
		{"rail exact fit without grip", 56, 10, false, false, false, FrameBudget{6, 10, 12, 50, true, true}},
		{"rail no longer fits panel", 55.5, 10, false, false, false, FrameBudget{6, 10, 12, 49.5, true, false}},
		{"explicit expansion overlays panel", 71.5, 10, false, true, false, FrameBudget{20, 10, 24.5, 49.5, false, false}},
		{"expansion budget still reserves grip", 56, 10, false, true, false, FrameBudget{6, 10, 12, 50, true, false}},
		{"user rail without panel", 100, 0, true, false, false, FrameBudget{6, 0, 53, 94, true, false}},
		{"workspace clamps to available room", 79, 100, false, false, true, FrameBudget{6, 32, 32, 73, true, true}},
		{"tiny workspace overlays at its minimum", 32, 100, false, false, true, FrameBudget{6, 12, 12, 26, true, false}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := ResolveFrameBudget(FrameBudgetInput{Metrics: m, Width: tc.width, PanelWidth: tc.panel, Rail: tc.rail, SidebarPriority: tc.priority, WorkspacePanel: tc.workspace})
			if got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestTrayPriorityAndTransientClear(t *testing.T) {
	fold := func(sessions ...TraySession) (activity TrayActivity) {
		for _, s := range sessions {
			activity = activity.WithSession(s)
		}
		return activity
	}
	active := TraySession{Active: true}
	completed := TraySession{Unread: true, LastOutcome: "succeeded"}
	failed := TraySession{Unread: true, LastOutcome: "failed"}
	for _, tc := range []struct {
		name string
		in   TrayAggregateInput
		want TrayAggregate
	}{
		{"no connection source", TrayAggregateInput{}, TrayAggregate{Tooltip: "Sable"}},
		{"offline", TrayAggregateInput{HasSessionSource: true}, TrayAggregate{BadgeKind: TrayBadgeOffline, Tooltip: "Sable · Agent 未连接"}},
		{"connecting", TrayAggregateInput{HasSessionSource: true, Connection: SidecarConnecting}, TrayAggregate{BadgeKind: TrayBadgeOffline, Tooltip: "Sable · 连接中…"}},
		{"read outcome and answered secret", TrayAggregateInput{Activity: fold(TraySession{LastOutcome: "failed"}), SecretRequests: []team.SecretRequest{{State: "answered"}}, Connection: SidecarOnline}, TrayAggregate{Tooltip: "Sable"}},
		{"idle completion outranks offline and stays unread", TrayAggregateInput{HasSessionSource: true, CompletedUnread: true}, TrayAggregate{BadgeKind: TrayBadgeCompleted, Tooltip: "Sable · 任务已完成"}},
		{"working supersedes transient completion and offline", TrayAggregateInput{Activity: fold(active), HasSessionSource: true, CompletedUnread: true}, TrayAggregate{true, true, TrayBadgeNone, "Sable · Agent 运行中"}},
		{"another unread session still completed", TrayAggregateInput{Activity: fold(active, completed), CompletedUnread: true}, TrayAggregate{true, true, TrayBadgeCompleted, "Sable · 任务已完成"}},
		{"working never clears failure", TrayAggregateInput{Activity: fold(active, completed), FailedUnread: true}, TrayAggregate{true, false, TrayBadgeError, "Sable · 运行异常"}},
		{"session failure outranks completion", TrayAggregateInput{Activity: fold(completed, failed), CompletedUnread: true}, TrayAggregate{BadgeKind: TrayBadgeError, Tooltip: "Sable · 运行异常"}},
		{"failed connection outranks completion", TrayAggregateInput{Activity: fold(completed), Connection: SidecarFailed}, TrayAggregate{BadgeKind: TrayBadgeError, Tooltip: "Sable · 运行异常"}},
		{"secret action outranks error even while working", TrayAggregateInput{Activity: fold(active, failed), Connection: SidecarFailed, CompletedUnread: true, SecretRequests: []team.SecretRequest{{State: "closed"}, {State: "pending"}}}, TrayAggregate{true, true, TrayBadgeAction, "Sable · 需要用户操作"}},
		{"approval or question", TrayAggregateInput{Activity: fold(TraySession{AwaitingUser: true}), FailedUnread: true}, TrayAggregate{BadgeKind: TrayBadgeAction, Tooltip: "Sable · 需要用户操作"}},
		{"run reconciliation", TrayAggregateInput{Activity: fold(TraySession{AwaitingReconciliation: true}), CompletedUnread: true}, TrayAggregate{BadgeKind: TrayBadgeAction, Tooltip: "Sable · 需要用户操作"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := AggregateTrayStatus(tc.in); got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

// The shell folds sessions as it reads them. Do not regress to buffering a
// slice of all projected sessions on every frame before deciding the badge.
func TestTraySessionFoldDoesNotAllocate(t *testing.T) {
	sessions := make([]TraySession, 256)
	sessions[0] = TraySession{Active: true}
	sessions[len(sessions)-1] = TraySession{Unread: true, LastOutcome: "succeeded"}
	var out TrayAggregate
	allocs := testing.AllocsPerRun(100, func() {
		in := TrayAggregateInput{CompletedUnread: true}
		for _, s := range sessions {
			in.Activity = in.Activity.WithSession(s)
		}
		out = AggregateTrayStatus(in)
	})
	if allocs != 0 || !out.Working || !out.ClearCompletedUnread || out.BadgeKind != TrayBadgeCompleted {
		t.Fatalf("folding %d sessions: %.1f allocations, %+v", len(sessions), allocs, out)
	}
}

func TestDelegationMetaGatesActions(t *testing.T) {
	for status, want := range map[string]DelegationStatus{
		"pending": {"排队中", DelegationNeutral, true, false}, "running": {"运行中", DelegationAccent, true, false},
		"completed": {"已完成", DelegationSuccess, false, true}, "failed": {"失败", DelegationDanger, false, false},
		"stopped": {"已停止", DelegationDanger, false, false}, "interrupted": {"已中断", DelegationDanger, false, false},
		"future-state": {"future-state", DelegationNeutral, false, false},
	} {
		if got := DelegationMeta(status); got != want {
			t.Errorf("%s: got %+v, want %+v", status, got, want)
		}
	}
}
