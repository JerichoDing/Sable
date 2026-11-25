package toolchips

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestHumanActionLabelMapping(t *testing.T) {
	cases := map[string]string{
		"read_file":       "读取文件",
		"edit":            "修改文件",
		"bash":            "运行命令",
		"grep":            "搜索内容",
		"browser_click":   "浏览器操作",
		"memory_write":    "读写记忆",
		"EchoHttp":        "MCP 调用",
		"NotesInspect":    "MCP 调用",
		"custom_analyzer": "custom_analyzer",
	}
	for raw, want := range cases {
		if got := HumanActionLabel(raw); got != want {
			t.Errorf("HumanActionLabel(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestToolChipsDisplaysHumanLabelDurationAndSlowHint(t *testing.T) {
	expanded := true
	openID := ""
	tt := ui.NewTester(func(c *ui.Context) {
		View(c, Props{
			Model: Model{
				Key: "tc-test",
				Items: []ToolItem{
					{ID: "1", Name: "read_file", Summary: "main.go", Status: StatusSuccess, Duration: 1500 * time.Millisecond},
					{ID: "2", Name: "bash", Summary: "go test ./...", Status: StatusRunning, SlowHint: "运行耗时较长，可点击停止后重试"},
				},
			},
			Expanded:       &expanded,
			ExpandedItemID: &openID,
		})
	}, 520, 320)
	tt.Frame()

	for _, want := range []string{"读取文件", "read_file", "1.5s", "运行命令", "运行耗时较长，可点击停止后重试"} {
		if !tt.HasText(want) {
			t.Fatalf("expected %q in rendered toolchips", want)
		}
	}
	if _, ok := tt.Find("长耗时提示"); !ok {
		t.Fatal("expected slow hint container to render for slow running tool")
	}
}
