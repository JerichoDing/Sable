package capabilitycard

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCapabilityCardActionsAndCoreProtection(t *testing.T) {
	var toggledID string
	var toggledVal bool
	var testedID string
	var updatedID string
	var promotedID string

	tester := ui.NewTester(func(c *ui.Context) {
		View(c, Props{
			Model: Model{
				ID:            "github",
				Kind:          KindMCP,
				Name:          "GitHub",
				Description:   "GitHub MCP",
				Status:        StatusOK,
				ToolCount:     12,
				UsageCount:    7,
				HasUpdate:     true,
				Enabled:       false,
				CanToggle:     true,
				CoreProtected: false,
			},
			OnToggle:  func(id string, v bool) { toggledID, toggledVal = id, v },
			OnTest:    func(id string) { testedID = id },
			OnUpdate:  func(id string) { updatedID = id },
			OnPromote: func(id string) { promotedID = id },
		})
	}, 1024, 768)
	tester.Frame()

	if err := tester.Click("启用 GitHub"); err != nil {
		t.Fatalf("%s: %v", "failed to toggle enable switch", err)
	}
	if toggledID != "github" || !toggledVal {
		t.Fatalf("toggle = (%q, %v)", toggledID, toggledVal)
	}

	if err := tester.Click("测试连接 GitHub"); err != nil {
		t.Fatalf("%s: %v", "failed to click test", err)
	}
	if testedID != "github" {
		t.Fatalf("testedID = %q", testedID)
	}

	if err := tester.Click("从源更新 GitHub"); err != nil {
		t.Fatalf("%s: %v", "failed to click update", err)
	}
	if updatedID != "github" {
		t.Fatalf("updatedID = %q", updatedID)
	}

	if err := tester.Click("复制 GitHub 到团队能力库"); err != nil {
		t.Fatalf("%s: %v", "failed to click promote", err)
	}
	if promotedID != "github" {
		t.Fatalf("promotedID = %q", promotedID)
	}
}
