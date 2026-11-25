package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/team"
	"mygo-pilot/internal/theme"
)

func TestDenseUsageTableAndNarrowWindowScrollability(t *testing.T) {
	a := newDialogTestApp()
	a.teamUI.teamID = "team-dense"
	p := a.usageSettingsState()
	p.started = true
	p.loaded = true
	p.teamID = "team-dense"
	p.teamName = "多成员密集用量压测团队"
	p.actor = "bot-main"
	p.overview = team.UsageOverview{
		Main: team.UsageTotals{
			Records: 480, Known: 462, Unknown: 18,
			Input: 1842000, Output: 612000, CacheRead: 920000, CacheWrite: 140000, Tokens: 3514000,
		},
		Side: team.UsageTotals{
			Records: 124, Known: 120, Unknown: 4,
			Input: 210000, Output: 84000, Tokens: 294000,
		},
	}
	for i := 1; i <= 32; i++ {
		p.overview.Bots = append(p.overview.Bots, team.UsageOverviewRow{
			ID:   fmt.Sprintf("bot-worker-%02d-long-identifier", i),
			Name: fmt.Sprintf("高负载研发助手 #%02d（代码审查与自动化回归）", i),
			Main: team.UsageTotals{Records: 15, Known: 14, Unknown: 1, Input: int64(i * 12000), Output: int64(i * 4200), Tokens: int64(i * 16200)},
			Side: team.UsageTotals{Records: 4, Known: 4, Input: int64(i * 1800), Output: int64(i * 600), Tokens: int64(i * 2400)},
		})
	}
	for i := 1; i <= 24; i++ {
		p.overview.Models = append(p.overview.Models, team.UsageOverviewRow{
			ID:   fmt.Sprintf("provider-%02d/claude-sonnet-4-5-20261125-extended-%02d", i, i),
			Name: fmt.Sprintf("provider-%02d/claude-sonnet-4-5-20261125-extended-%02d", i, i),
			Main: team.UsageTotals{Records: 20, Known: 19, Unknown: 1, Tokens: int64(i * 34000)},
		})
	}

	for _, tc := range []struct {
		name string
		dark bool
		w, h int
	}{
		{"stress-usage-dark-normal", true, 1080, 760},
		{"stress-usage-light-narrow", false, 540, 760},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tt := ui.NewTester(func(c *ui.Context) {
				a.pal = theme.PaletteFor(c.Theme())
				ui.Scroll(c.Key("dense-usage-scroll")).Fill().Padding(theme.Space4).Children(func() {
					ui.Column(c).FillWidth().Gap(theme.Space3).Children(func() { a.settingsUsageContent(c) })
				})
			}, tc.w, tc.h)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.SetDark(tc.dark)
			tt.Frame()

			if !tt.HasText("用量概览") {
				t.Fatal("Insight summary header missing on dense usage page")
			}
			// Must never fabricate trend charts from totals-only overview.
			if _, ok := tt.Find("趋势图"); ok {
				t.Fatal("usage overview fabricated a trend chart without time-series points")
			}
			if err := tt.Click("按模型"); err != nil {
				t.Fatalf("switch to model grouping: %v", err)
			}
			tt.Frame()
			if p.grouping != 1 || !tt.HasText("模型用量") {
				t.Fatalf("grouping switch failed: grouping=%d", p.grouping)
			}
			if dir := os.Getenv("SABLE_STRESS_VERIFY_DIR"); dir != "" {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				writeBotIdentityPNG(t, filepath.Join(dir, tc.name+".png"), tt.Image())
			}
		})
	}
}

func TestDenseGroupMessagesGoalReceiptsAndMentionScroll(t *testing.T) {
	a := newDialogTestApp()
	a.nav = "team"
	u := &a.teamUI
	u.loaded = true
	u.teamID = "team-1"
	u.actor = "bot-1"
	u.groupOpen = "grp-1"

	var members []string
	for i := 1; i <= 24; i++ {
		id := fmt.Sprintf("bot-%d", i)
		role := "member"
		if i == 1 {
			role = "main"
		}
		u.bots = append(u.bots, team.Bot{
			Team: "team-1", ID: id, Name: fmt.Sprintf("协作专家-%02d", i), Role: role, ProjectRoot: a.projectRoot,
		})
		members = append(members, id)
	}
	u.groups = []team.Group{{
		Team: "team-1", ID: "grp-1", Name: "全链路发布与样式压测协同群（长名称验证窄窗省略与提示）",
		Mode: "admin", Notice: "所有发布前必须完成双主题对比度、窄窗布局、IME 与全量集成测试。",
		Members: members,
	}}
	for i := 1; i <= 40; i++ {
		u.groupPosts = append(u.groupPosts, team.GroupPost{
			ID:         fmt.Sprintf("post-%02d", i),
			AuthorName: fmt.Sprintf("协作专家-%02d", (i%12)+1),
			Text:       fmt.Sprintf("第 %02d 条协作进展：%s", i, strings.Repeat("已完成组件状态矩阵核验并记录回执。", 3)),
			Deliveries: []team.GroupDelivery{
				{ID: fmt.Sprintf("del-%02d-a", i), Team: "team-1", Bot: "bot-2", Name: "协作专家-02", State: "accepted", Outcome: "succeeded", Run: fmt.Sprintf("run-%02d-a", i), Messages: []team.MessageRef{{}, {}}},
				{ID: fmt.Sprintf("del-%02d-b", i), Team: "team-1", Bot: "bot-3", Name: "协作专家-03", State: "accepted", Outcome: "failed", Run: fmt.Sprintf("run-%02d-b", i), Reason: "工具执行返回非零退出码，待复核"},
			},
		})
	}
	u.goal = team.Goal{
		ID: "goal-1", State: "active",
		Plan: team.GoalPlan{
			Title:       "Beautiful UI 全量收敛与实机压测",
			Objective:   "收敛老设置控件并验证高密度数据列表与长会话渲染稳定性。",
			Acceptance:  "全部基础/业务组件与集成测试通过，无溢出与焦点丢失。",
			Constraints: []string{"保留既有用户未提交改动", "不编造不存在的生产指标"},
			Current:     2,
		},
	}
	u.goalDeliveries = map[string]team.GroupDelivery{}
	for s := 1; s <= 6; s++ {
		st := "pending"
		if s <= 2 {
			st = "passed"
		}
		did := fmt.Sprintf("gdel-%d", s)
		u.goalDeliveries[did] = team.GroupDelivery{
			ID: did, Team: "team-1", Bot: fmt.Sprintf("bot-%d", s+1), Name: fmt.Sprintf("协作专家-%02d", s+1),
			State: "accepted", Outcome: "succeeded", Run: fmt.Sprintf("grun-%d", s),
		}
		u.goal.Plan.Stages = append(u.goal.Plan.Stages, team.GoalStage{
			ID: fmt.Sprintf("stage-%d", s), Title: fmt.Sprintf("阶段 %d：压测与验收", s), State: st, Attempt: 1,
			Acceptance: "离线快照 + 行为测试 5 次连跑零失败",
			Evidence:   "go test ./internal/app -count=5 全部通过",
			Tasks: []team.GoalTask{
				{Bot: fmt.Sprintf("bot-%d", s+1), Task: fmt.Sprintf("核验第 %d 批次 dense 视图与窄窗换行", s), Delivery: did},
			},
		})
	}

	tt := ui.NewTester(func(c *ui.Context) {
		a.pal = theme.PaletteFor(c.Theme())
		a.teamGroupConversation(c)
	}, 620, 720)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.SetDark(true)
	tt.Frame()

	// Trigger @ mention popover with 25 candidates (@all + 24 bots) and verify height is clamped.
	if err := tt.Click("群消息输入"); err != nil {
		t.Fatalf("focus group composer: %v", err)
	}
	tt.Type("@")
	tt.Frame()
	pop, ok := tt.Find("群成员点名候选")
	if !ok {
		t.Fatal("group mention popover did not open")
	}
	if pop.H > theme.ProviderMenuMaxHeight+40 {
		t.Fatalf("group mention popover exceeded bounded scroll height: %+v", pop)
	}
	if dir := os.Getenv("SABLE_STRESS_VERIFY_DIR"); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		writeBotIdentityPNG(t, filepath.Join(dir, "stress-group-messages-dark-narrow.png"), tt.Image())
	}

	// Switch to Goal tab and verify all stages + non-stretched layout render cleanly.
	if err := tt.Click("group-goal"); err != nil {
		t.Fatalf("open group goal tab: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Beautiful UI 全量收敛与实机压测") {
		t.Fatal("dense goal panel did not render")
	}
	if r, ok := tt.Find("group-goal-history"); !ok || r.W > 240 {
		t.Fatalf("history button missing or stretched across column: %+v ok=%v", r, ok)
	}
	if dir := os.Getenv("SABLE_STRESS_VERIFY_DIR"); dir != "" {
		writeBotIdentityPNG(t, filepath.Join(dir, "stress-group-goal-dark-narrow.png"), tt.Image())
	}
}
