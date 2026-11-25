package term

import (
	"errors"
	"github.com/egoist/mygo/ui"
	"testing"
)

func TestTerminalAuditManyTabsKeepActionsReachable(t *testing.T) {
	for _, dark := range []bool{false, true} {
		p := &Page{agent: NewAgentOutputStore()}
		for i := 0; i < 12; i++ {
			p.tabs = append(p.tabs, &Tab{err: errors.New("fixture only")})
		}
		tt := ui.NewTester(p.View, 648, 580)
		tt.SetDark(dark)
		tt.Frame()
		r, ok := tt.Find("term-new")
		if !ok || r.W < 64 || r.H < 28 || r.X+r.W > 648 {
			t.Fatalf("new-tab action squeezed: %+v", r)
		}
		// Decimal numbering must remain valid beyond 9, without creating a PTY.
		if !tt.HasText("Shell 12") {
			t.Fatal("terminal numbering is not decimal")
		}
	}
}

func TestTerminalAuditClosingInactiveTabKeepsSelection(t *testing.T) {
	p := &Page{tabs: []*Tab{{err: errors.New("one")}, {err: errors.New("two")}, {err: errors.New("three")}}, active: 2}
	selected := p.tabs[2]
	tt := ui.NewTester(p.View, 648, 580)
	tt.Frame()
	if err := tt.Click("关闭终端 Shell 1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(p.tabs) != 2 || p.active >= len(p.tabs) || p.tabs[p.active] != selected {
		t.Fatalf("close changed active terminal: active=%d tabs=%d", p.active, len(p.tabs))
	}
}

func TestTerminalAuditLastTabReachableByScroll(t *testing.T) {
	p := &Page{agent: NewAgentOutputStore()}
	for i := 0; i < 12; i++ {
		p.tabs = append(p.tabs, &Tab{err: errors.New("fixture")})
	}
	tt := ui.NewTester(p.View, 648, 580)
	tt.Scroll(250, 70, 2000, 0)
	tt.Frame()
	r, ok := tt.Find("term-tab-11")
	if !ok || r.X < 0 || r.X+r.W > 648 {
		t.Fatalf("last tab cannot be reached by horizontal scroll: %+v", r)
	}
	if err := tt.Click("term-tab-11"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if p.active != 11 {
		t.Fatalf("last tab was not selected: %d", p.active)
	}
}

func TestTerminalAuditSelectionPaintsWithoutAdvancingClock(t *testing.T) {
	for _, dark := range []bool{false, true} {
		p := &Page{tabs: []*Tab{{err: errors.New("fixture")}}, agent: NewAgentOutputStore()}
		tt := ui.NewTester(p.View, 648, 580)
		tt.SetDark(dark)
		tt.Frame()
		before, _ := tt.Find("term-track-1")
		oldPixel := tt.Image().RGBAAt(int(before.X+8), int(before.Y+4))
		if err := tt.Click("term-track-1"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		after, _ := tt.Find("term-track-1")
		newPixel := tt.Image().RGBAAt(int(after.X+8), int(after.Y+4))
		if oldPixel == newPixel {
			t.Fatal("selected background did not paint immediately")
		}
		marker, ok := tt.Find("term-icon-term-track-1")
		if p.Track() != 1 || !ok || marker.W <= 0 || marker.X < after.X || marker.X+marker.W > after.X+after.W {
			t.Fatal("selection lacks a non-colour indicator")
		}
	}
}
