package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSettingsLoginStatusIgnoresPreviousOpening(t *testing.T) {
	a := newDialogTestApp()
	a.settingsOpen = true
	var pending []func() func()
	a.workspaceIOLaunch = func(f func() func()) { pending = append(pending, f) }
	a.refreshLoginStatus(func() bool { return false })
	a.refreshLoginStatus(func() bool { return true })
	if a.loginLoaded {
		t.Fatal("switch became interactive before the platform responded")
	}
	pending[1]()()
	pending[0]()()
	if !a.loginLoaded || !a.loginEnabled {
		t.Fatal("late platform response displaced current login status")
	}
}

// Includes layout and painting of the first general-settings frame after opening.
func BenchmarkOpenGeneralSettings(b *testing.B) {
	a := newDialogTestApp()
	tt := ui.NewTester(a.view, 1180, 780)
	for range b.N {
		b.StopTimer()
		a.settingsOpen = false
		tt.Frame()
		b.StartTimer()
		a.openSettingsTo("general")
		tt.Frame()
	}
}
