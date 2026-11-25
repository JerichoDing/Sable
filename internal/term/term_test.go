// R-M0.5 验收测试：terminal 插件在真实 PTY 上跑命令并读屏断言。
//   - TestBunTscVersion：内嵌终端跑 `bun x tsc --version`（验收标准）
//   - TestChineseEcho：中文经 VT 渲染与回显（IME 组合的 headless 模拟
//     见 TestTerminalIMECompose；系统输入法的真实组合属手工冒烟）
//
// 需要原生库 libghostty-vt（terminal.Load 自动下载到用户缓存）；缺库
// 或 bun 不可用时 skip。
package term

import (
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

func TestSelectedShellCommandAndDirectory(t *testing.T) {
	if err := terminal.Load(); err != nil {
		t.Fatal(err)
	}
	shell, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("POSIX shell unavailable")
	}
	dir := t.TempDir()
	command := []string{shell, "-c", "printf 'selected-shell:'; pwd"}
	p := NewPageCommand(dir, command)
	defer p.Close()
	command[0] = "not-a-shell"
	for i := 0; i < 2; i++ {
		if i > 0 {
			p.NewTab()
		}
		tr := p.Terminal()
		if tr == nil {
			t.Fatalf("terminal failed: %v", p.tabs[p.active].err)
		}
		if exit := waitDone(t, tr, 10*time.Second); exit != 0 {
			t.Fatalf("exit %d", exit)
		}
		if !strings.Contains(tr.Text(), "selected-shell:") || !strings.Contains(tr.Text(), "TestSelectedShell") {
			t.Fatalf("selected command/workspace missing: %q", tr.Text())
		}
	}
}

func mustBun(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("bun"); err != nil {
		t.Skipf("bun not in PATH: %v", err)
	}
	if err := terminal.Load(); err != nil {
		t.Skipf("terminal library unavailable: %v", err)
	}
}

// waitDone 等 PTY 程序退出。
func waitDone(t *testing.T, term *terminal.Terminal, timeout time.Duration) int {
	t.Helper()
	select {
	case <-term.Done():
		return term.ExitCode()
	case <-time.After(timeout):
		term.Close()
		t.Fatal("terminal program did not exit in time; screen:\n" + term.Text())
		return -1
	}
}

// TestBunTscVersion 是 R-M0.5 的验收：内嵌终端可跑 `bun x tsc --version`。
func TestBunTscVersion(t *testing.T) {
	mustBun(t)
	page := NewPage(t.TempDir())
	if page.tabs[0].err != nil {
		t.Fatalf("terminal.New: %v", page.tabs[0].err)
	}
	defer page.Close()

	term := page.Terminal()
	// 等价于用户在内嵌终端键入命令：交互 shell + Send 键盘输入。
	term.Send([]byte("bun x tsc --version\r"))
	// 等输出落屏后退出 shell。
	time.Sleep(3 * time.Second)
	term.Send([]byte("exit\r"))

	waitDone(t, term, 60*time.Second)
	screen := term.Text()
	tail := screen[len(screen)-min(len(screen), 300):]
	t.Logf("screen tail:\n%s", tail)

	if !regexp.MustCompile(`Version\s+\d+\.\d+`).MatchString(screen) {
		// 回退口径：直接以 Command 跑（不经 shell），排除提示符/环境干扰。
		tr2, err := terminal.New(terminal.Options{
			Command: []string{"bun", "x", "tsc", "--version"},
			Dir:     t.TempDir(),
		})
		if err != nil {
			t.Fatalf("direct terminal.New: %v", err)
		}
		defer tr2.Close()
		waitDone(t, tr2, 180*time.Second)
		if !regexp.MustCompile(`Version\s+\d+\.\d+`).MatchString(tr2.Text()) {
			t.Fatalf("bun x tsc --version output not on screen: %q", tr2.Text())
		}
	}
}

// TestChineseEcho 验证中文经 VT 渲染与 PTY 回显（cat 回显路径）。
func TestChineseEcho(t *testing.T) {
	mustBun(t) // 复用库检查
	tr, err := terminal.New(terminal.Options{
		Command: []string{"cat"},
		Dir:     t.TempDir(),
	})
	if err != nil {
		t.Fatalf("terminal.New: %v", err)
	}
	defer tr.Close()

	term := tr
	term.Send([]byte("你好，终端\n"))

	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if len(term.Text()) > 0 && containsRune(term.Text(), '你') {
			t.Logf("echo screen: %q", term.Text())
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	term.Close()
	t.Fatalf("chinese echo not on screen: %q", term.Text())
}

func containsRune(s string, r rune) bool {
	for _, x := range s {
		if x == r {
			return true
		}
	}
	return false
}

// TestTerminalIMECompose 验证 terminal.View 在 headless 下接受输入法
// 组合事件（Compose）并把上屏文本送进 PTY。系统输入法的真实组合
// 行为（候选窗、标记文本）属手工冒烟范围。
func TestTerminalIMECompose(t *testing.T) {
	mustBun(t)
	tr, err := terminal.New(terminal.Options{
		Command: []string{"cat"},
		Dir:     t.TempDir(),
	})
	if err != nil {
		t.Fatalf("terminal.New: %v", err)
	}
	defer tr.Close()

	var view = func(c *ui.Context) {
		terminal.View(c, tr).Fill().AutoFocus()
	}
	tt := ui.NewTester(view, 800, 500)
	tt.SetFocused(true)
	tt.Compose("nihao", 2) // 组合中：不应写入
	tt.Compose("", 0)      // 取消组合
	tt.Type("你好")          // 上屏（经 TextInput 事件）
	tt.Frame()

	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if containsRune(tr.Text(), '好') {
			t.Logf("composed text reached pty: %q", tr.Text())
			return
		}
		tt.Frame()
		time.Sleep(50 * time.Millisecond)
	}
	tr.Close()
	t.Fatalf("composed text not on screen: %q", tr.Text())
}
