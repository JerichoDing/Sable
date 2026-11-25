package vaulttree

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestVaultTreeSelectionWriteToggleAndSwitch(t *testing.T) {
	var selectedPath string
	var allowWrites bool
	var switchedTo string
	var createdNote bool

	m := Model{
		ActiveVaultName: "个人知识库",
		Vaults: []VaultOption{
			{ID: "v1", Name: "个人知识库", RootPath: "/tmp/v1", Active: true},
			{ID: "v2", Name: "研发文档", RootPath: "/tmp/v2"},
		},
		Nodes: []Node{
			{Path: "notes", Name: "notes", IsDir: true, Depth: 0},
			{Path: "notes/plan.md", Name: "plan.md", IsDir: false, Depth: 1},
		},
		ExpandedDirs:     map[string]bool{"notes": true},
		AllowAgentWrites: false,
		SwitcherOpen:     true,
		ErrorMessage:     "无法访问目标目录",
	}

	tester := ui.NewTester(func(c *ui.Context) {
		View(c, Props{
			Model:              m,
			OnSelectNode:       func(p string, _ bool) { selectedPath = p },
			OnCreateNote:       func(string) { createdNote = true },
			OnToggleAllowWrite: func(v bool) { allowWrites = v },
			OnSwitchVault:      func(root string) { switchedTo = root },
		})
	}, 1024, 768)
	tester.Frame()

	if err := tester.Click("plan.md"); err != nil {
		t.Fatalf("%s: %v", "failed to click note plan.md", err)
	}
	if selectedPath != "notes/plan.md" {
		t.Fatalf("selectedPath = %q, want notes/plan.md", selectedPath)
	}

	if err := tester.Click("允许 Agent 写入当前文档库"); err != nil {
		t.Fatalf("%s: %v", "failed to toggle allowWrites switch", err)
	}
	if !allowWrites {
		t.Fatal("expected allowWrites=true")
	}

	if err := tester.Click("切换到文档库 研发文档"); err != nil {
		t.Fatalf("%s: %v", "failed to switch vault", err)
	}
	if switchedTo != "/tmp/v2" {
		t.Fatalf("switchedTo = %q, want /tmp/v2", switchedTo)
	}

	if err := tester.Click("新建笔记"); err != nil {
		t.Fatalf("%s: %v", "failed to click new note", err)
	}
	if !createdNote {
		t.Fatal("expected createdNote=true")
	}
}
