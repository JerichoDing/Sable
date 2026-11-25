package planningnav

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPlanningNavInteractions(t *testing.T) {
	var selectedFilter SmartFilter
	var selectedGroup string
	var selectedTag string
	var deletedGroup string
	var createdGroup string

	m := Model{
		ActiveFilter: FilterAll,
		Counts:       Counts{All: 5, Today: 2, Week: 3, Completed: 1},
		Groups: []GroupItem{
			{ID: "g1", Name: "工作", ColorIdx: 0, Count: 3},
		},
		Tags: []TagItem{
			{ID: "t1", Name: "紧急", Count: 2},
		},
		AddingGroup:  true,
		NewGroupName: "生活",
	}

	tester := ui.NewTester(func(c *ui.Context) {
		View(c, Props{
			Model:           m,
			OnSelectFilter:  func(f SmartFilter) { selectedFilter = f },
			OnSelectGroup:   func(id string) { selectedGroup = id },
			OnSelectTag:     func(id string) { selectedTag = id },
			OnCommitGroup:   func(name string) { createdGroup = name },
			OnDeleteGroup:   func(id string) { deletedGroup = id },
		})
	}, 1024, 768)
	tester.Frame()

	if err := tester.Click("今天"); err != nil {
		t.Fatalf("%s: %v", "failed to click 今天", err)
	}
	if selectedFilter != FilterToday {
		t.Fatalf("selectedFilter = %q, want %q", selectedFilter, FilterToday)
	}

	if err := tester.Click("工作"); err != nil {
		t.Fatalf("%s: %v", "failed to click group 工作", err)
	}
	if selectedGroup != "g1" {
		t.Fatalf("selectedGroup = %q, want g1", selectedGroup)
	}

	if err := tester.Click("标签 紧急"); err != nil {
		t.Fatalf("%s: %v", "failed to click tag 紧急", err)
	}
	if selectedTag != "t1" {
		t.Fatalf("selectedTag = %q, want t1", selectedTag)
	}

	if err := tester.Click("创建"); err != nil {
		t.Fatalf("%s: %v", "failed to click 创建", err)
	}
	if createdGroup != "生活" {
		t.Fatalf("createdGroup = %q, want 生活", createdGroup)
	}

	if err := tester.Click("删除分组 工作"); err != nil {
		t.Fatalf("%s: %v", "failed to click delete group", err)
	}
	if deletedGroup != "g1" {
		t.Fatalf("deletedGroup = %q, want g1", deletedGroup)
	}
}
