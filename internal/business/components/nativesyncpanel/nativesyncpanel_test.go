package nativesyncpanel

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNativeSyncPanelInteractions(t *testing.T) {
	var requestedAuth string
	var managedOn bool
	var connID string
	var connOn bool
	var synced bool
	var resolvedID, resolvedChoice string

	m := Model{
		CalendarAuth:       AuthNotDetermined,
		RemindersAuth:      AuthAuthorized,
		ManagedSyncEnabled: false,
		Connections: []ConnectionItem{
			{ID: "c1", Name: "工作日历", Kind: "calendar", Enabled: false, LastSynced: "刚刚"},
		},
		Conflicts: []ConflictItem{
			{ID: "cf1", Title: "发布复盘", LocalSummary: "15:00", RemoteSummary: "16:00"},
		},
	}

	tester := ui.NewTester(func(c *ui.Context) {
		View(c, Props{
			Model:              m,
			OnRequestAuth:      func(k string) { requestedAuth = k },
			OnToggleManaged:    func(v bool) { managedOn = v },
			OnToggleConnection: func(id string, v bool) { connID, connOn = id, v },
			OnSyncNow:          func() { synced = true },
			OnResolveConflict:  func(id, ch string) { resolvedID, resolvedChoice = id, ch },
		})
	}, 1024, 768)
	tester.Frame()

	if err := tester.Click("请求日历权限"); err != nil {
		t.Fatalf("%s: %v", "failed to click request calendar auth", err)
	}
	if requestedAuth != "calendar" {
		t.Fatalf("requestedAuth = %q, want calendar", requestedAuth)
	}

	if err := tester.Click("开启托管双向同步"); err != nil {
		t.Fatalf("%s: %v", "failed to toggle managed sync", err)
	}
	if !managedOn {
		t.Fatal("expected managedOn=true")
	}

	if err := tester.Click("同步 工作日历"); err != nil {
		t.Fatalf("%s: %v", "failed to toggle external connection", err)
	}
	if connID != "c1" || !connOn {
		t.Fatalf("conn = (%q, %v), want (c1, true)", connID, connOn)
	}

	if err := tester.Click("立即执行 EventKit 同步"); err != nil {
		t.Fatalf("%s: %v", "failed to click sync now", err)
	}
	if !synced {
		t.Fatal("expected synced=true")
	}

	if err := tester.Click("保留本地版本 发布复盘"); err != nil {
		t.Fatalf("%s: %v", "failed to resolve conflict with local", err)
	}
	if resolvedID != "cf1" || resolvedChoice != "local" {
		t.Fatalf("resolved = (%q, %q), want (cf1, local)", resolvedID, resolvedChoice)
	}
}
