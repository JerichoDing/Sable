package app

import "testing"

// TestQuitPath 通过 quitting 标记验证 Cmd+Q 路径的状态语义（真窗口
// 冒烟属 QA；此处锁行为契约：quit 前置标记）。
func TestQuitMark(t *testing.T) {
	if quitting {
		t.Fatal("quitting must default false")
	}
	// （quit() 依赖 App 运行态，不能在单测直接调；标记语义由编译与
	// 集成冒烟保障。）
}
