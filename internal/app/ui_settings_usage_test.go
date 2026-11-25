package app

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/team"
	"mygo-pilot/internal/theme"
)

func TestSettingsUsageRefreshBusyAndEmpty(t *testing.T) {
	a := teamTestApp(t)
	a.newTeamBot(true)
	a.teamUI.teamName = "Usage Team"
	a.saveTeamBot()
	p := a.usageSettingsState()
	var jobs []func()
	p.work = func(fn func()) { jobs = append(jobs, fn) }
	tt := ui.NewTester(func(c *ui.Context) {
		a.pal = theme.PaletteFor(c.Theme())
		ui.Column(c).Fill().Children(func() { a.settingsUsageContent(c) })
	}, 320, 1400)
	tt.Frame()
	if len(jobs) != 1 || !p.busy {
		t.Fatal("initial load missing")
	}
	a.refreshSettingsUsage(p)
	if len(jobs) != 1 {
		t.Fatal("duplicate busy load")
	}
	jobs[0]()
	tt.Frame()
	_, empty := tt.Find("用量空状态")
	if p.busy || p.err != "" || !p.loaded || !empty {
		t.Fatalf("empty load: %+v; team error %s", p, a.teamUI.err)
	}
	if err := tt.Click("刷新用量"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(jobs) != 2 || !p.busy {
		t.Fatal("refresh did not run")
	}
	jobs[1]()
	tt.Frame()
	if p.busy || p.err != "" {
		t.Fatal(p.err)
	}
}

func TestSettingsUsageStaleTeamAndError(t *testing.T) {
	a := teamTestApp(t)
	p := a.usageSettingsState()
	var job func()
	p.work = func(fn func()) { job = fn }
	a.refreshSettingsUsage(p)
	a.teamUI.teamID = "different"
	next := a.usageSettingsState()
	job()
	if next == p || next.loaded {
		t.Fatal("old team result published")
	}
	next.work = func(fn func()) { fn() }
	a.teamRuntime.Close()
	a.refreshSettingsUsage(next)
	if next.busy || next.err == "" || next.loaded {
		t.Fatal("failure hidden")
	}
}

func TestSettingsUsageTeamSelectionAndRetry(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := teamTestApp(t)
		store, err := a.teamRuntime.Repository(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"a", "b"} {
			if err = store.Provision(context.Background(), id, team.Bot{Team: id, ID: "main", Name: "Main", Role: "main", ProjectRoot: a.projectRoot}); err != nil {
				t.Fatal(err)
			}
		}
		a.teamUI.teamID = "a"
		p := a.usageSettingsState()
		p.work = func(fn func()) { fn() }
		tt := ui.NewTester(func(c *ui.Context) {
			a.pal = theme.PaletteFor(c.Theme())
			ui.Column(c).Fill().Children(func() { a.settingsUsageContent(c) })
		}, 320, 1400)
		tt.SetDark(dark)
		tt.Frame()
		if p.teamID != "a" || !p.loaded {
			t.Fatal("wrong initial team")
		}
		if err = tt.Click("选择用量团队"); err != nil {
			t.Fatal(err)
		}
		tt.Key(0, ui.KeyDown)
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if p.teamID != "b" || p.teamName != "b" || p.actor != "main" {
			t.Fatalf("selection failed: %+v", p)
		}
		p.teamID = "deleted"
		a.refreshSettingsUsage(p)
		tt.Frame()
		if _, ok := tt.Find("用量读取错误"); !ok || p.loaded {
			t.Fatal("error retains totals")
		}
		// Retry re-reads the store rather than retaining an earlier error snapshot.
		p.teamID = "a"
		if err = tt.Click("刷新用量"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !p.loaded || p.err != "" || p.teamID != "a" {
			t.Fatal("retry failed")
		}
		for _, label := range []string{"用量所选团队", "选择用量团队", "刷新用量"} {
			r, ok := tt.Find(label)
			if !ok || r.X < 0 || r.X+r.W > 320 || r.W <= 0 {
				t.Fatalf("narrow control %s: %+v", label, r)
			}
		}
	}
}

func TestSettingsUsageUnknownNeverAppearsAsFree(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := &App{}
		p := a.usageSettingsState()
		p.started, p.loaded = true, true
		p.teamID = "t"
		p.teamName = "Team"
		p.overview = team.UsageOverview{Main: team.UsageTotals{Records: 1, Unknown: 1}, Bots: []team.UsageOverviewRow{{ID: "bot", Name: "Bot with a deliberately long display name", Main: team.UsageTotals{Unknown: 1}}}, Models: []team.UsageOverviewRow{{Main: team.UsageTotals{Unknown: 1}}}}
		tt := ui.NewTester(func(c *ui.Context) {
			a.pal = theme.PaletteFor(c.Theme())
			ui.Column(c).Fill().Children(func() { a.settingsUsageContent(c) })
		}, 320, 1800)
		tt.SetDark(dark)
		tt.Frame()
		if !tt.HasText("用量未知") || tt.HasText("主 Run：已记录 0 tokens") {
			t.Fatal("unknown is shown as free")
		}
		if !tt.HasText("Bot with a deliberately long display name") {
			t.Fatal("Bot group missing")
		}
		if err := tt.Click("按模型"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !tt.HasText("模型未知") || tt.HasText("Bot with a deliberately long display name") {
			t.Fatal("model grouping did not replace Bot grouping")
		}
		if err := tt.Click("统计口径"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !p.showMethod || !tt.HasText("不包含普通会话及未入库请求") {
			t.Fatal("method details unavailable")
		}
	}
}

func TestSettingsUsageRangeABARejectsEarlierTickets(t *testing.T) {
	a := teamTestApp(t)
	p := a.usageSettingsState()
	var jobs []func()
	p.work = func(fn func()) { jobs = append(jobs, fn) }
	for _, idx := range []int{1, 2, 1} {
		p.rangeIdx = idx
		a.refreshSettingsUsage(p)
	}
	if len(jobs) != 3 || !p.busy {
		t.Fatal("a changed query must be able to start while an old query is in flight")
	}
	jobs[0]() // the range matches again; only its ticket distinguishes this result
	if !p.busy || p.loaded || p.err != "" {
		t.Fatalf("old success replaced the pending A query: %+v", p)
	}
	jobs[2]()
	if p.busy || !p.loaded || p.err != "" {
		t.Fatalf("current A did not finish: %+v", p)
	}
	if err := a.teamRuntime.Close(); err != nil {
		t.Fatal(err)
	}
	jobs[1]() // delayed failure for B must not replace A's successful snapshot
	if !p.loaded || p.err != "" {
		t.Fatalf("stale error replaced A: %+v", p)
	}
	a.refreshSettingsUsage(p)
	if len(jobs) != 4 || !p.busy || p.loaded {
		t.Fatal("refresh exposed stale totals or failed to start")
	}
	jobs[3]()
	if p.busy || p.loaded || p.err == "" {
		t.Fatal("current failure retained visible totals or suppressed the error")
	}
}

func TestSettingsUsageLateReplyAfterHiddenTeamSwitchCanRetry(t *testing.T) {
	a := teamTestApp(t)
	old := a.usageSettingsState()
	var stale func()
	old.work = func(fn func()) { stale = fn }
	a.refreshSettingsUsage(old)
	// The usage page is not rendered while the result is delivered in team B.
	a.teamUI.teamID = "another-team"
	stale()
	a.teamUI.teamID = old.sourceTeam
	p := a.usageSettingsState()
	if p == old || p.busy || p.loaded || p.started {
		t.Fatal("returning to team A resurrected a busy/loaded stale page")
	}
	a.refreshSettingsUsage(p)
	if p.busy || !p.loaded || p.err != "" {
		t.Fatalf("fresh load did not complete: %+v", p)
	}
}
