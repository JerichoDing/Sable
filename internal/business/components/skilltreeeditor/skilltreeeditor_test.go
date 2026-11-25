package skilltreeeditor

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSortFilesPinsSkillMdFirst(t *testing.T) {
	sorted := SortFiles([]FileEntry{
		{RelativePath: "references/guide.md"},
		{RelativePath: "SKILL.md"},
		{RelativePath: "a.txt"},
	})
	if len(sorted) != 3 || sorted[0].RelativePath != "SKILL.md" || sorted[1].RelativePath != "a.txt" {
		t.Fatalf("unexpected sort order: %+v", sorted)
	}
}

func TestSkillTreeEditorSelectSaveAndAdd(t *testing.T) {
	var selected string
	var savedPath, savedRev string
	var addedPath string
	var deletedPath string

	tester := ui.NewTester(func(c *ui.Context) {
		View(c, Props{
			Model: Model{
				SkillName:    "my-skill",
				ScopeLabel:   "项目",
				SelectedPath: "SKILL.md",
				Content:      "# My Skill",
				IsText:       true,
				Revision:     "rev-42",
				Files: []FileEntry{
					{RelativePath: "SKILL.md", Name: "SKILL.md"},
					{RelativePath: "references/api.md", Name: "api.md"},
				},
				AddingEntry:  true,
				NewEntryPath: "references/new.md",
			},
			OnSelectFile:    func(p string) { selected = p },
			OnSaveFile:      func(p, _, rev string) { savedPath, savedRev = p, rev },
			OnCommitAddFile: func(p string) { addedPath = p },
			OnDeleteFile:    func(p string) { deletedPath = p },
		})
	}, 1024, 768)
	tester.Frame()

	if err := tester.Click("打开文件 references/api.md"); err != nil {
		t.Fatalf("%s: %v", "failed to select file", err)
	}
	if selected != "references/api.md" {
		t.Fatalf("selected = %q", selected)
	}

	if err := tester.Click("保存当前 Skill 文件"); err != nil {
		t.Fatalf("%s: %v", "failed to click save", err)
	}
	if savedPath != "SKILL.md" || savedRev != "rev-42" {
		t.Fatalf("saved = (%q, %q)", savedPath, savedRev)
	}

	if err := tester.Click("创建"); err != nil {
		t.Fatalf("%s: %v", "failed to commit new file", err)
	}
	if addedPath != "references/new.md" {
		t.Fatalf("addedPath = %q", addedPath)
	}

	if err := tester.Click("删除文件 references/api.md"); err != nil {
		t.Fatalf("%s: %v", "failed to delete secondary file", err)
	}
	if deletedPath != "references/api.md" {
		t.Fatalf("deletedPath = %q", deletedPath)
	}
}
