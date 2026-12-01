// sidecar 集成测试：验证 0.1 服务面（握手、会话、事件流）。
// 默认允许跳过未构建的 sidecar。设置 MYGO_PI_EXPECT_SDK_VERSION 时，
// 必须用 MYGO_PI_SIDECAR 指向指定的绝对路径，按真实 hello 精确验版。
package pi

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"sable/internal/appenv"
	"sable/internal/protocol"
)

const expectedSDKVersionEnv = "MYGO_PI_EXPECT_SDK_VERSION"

func sidecarFixtureRoot(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("SABLE_ENV", "test")
	root := appenv.DataRoot(home)
	t.Setenv("PILOT_MCP_SECRET_DIR", filepath.Join(root, "secrets"))
	// Do not inherit persistent stores: startup reconciles delegations and a
	// real SDK session may read memory even when the prompt never calls a tool.
	t.Setenv("PILOT_DELEGATION_ROOT", root)
	t.Setenv("PILOT_MEMORY_ROOT", filepath.Join(root, "memory"))
	t.Setenv("PILOT_PLANNING_ROOT", filepath.Join(root, "planning"))
	return root
}

func optionalSidecarFixture(t *testing.T) {
	t.Helper()
	sidecarFixtureRoot(t)
	if os.Getenv(expectedSDKVersionEnv) == "" {
		if _, err := sidecarBinPath(); err != nil {
			t.Skipf("sidecar binary not built: %v", err)
		}
	}
}

func connectTestSidecar(t *testing.T, ctx context.Context) Client {
	t.Helper()
	want := os.Getenv(expectedSDKVersionEnv)
	bin := os.Getenv("MYGO_PI_SIDECAR")
	if want != "" && !filepath.IsAbs(bin) {
		t.Fatalf("%s requires an absolute MYGO_PI_SIDECAR path, got %q", expectedSDKVersionEnv, bin)
	}
	c, err := Connect(ctx)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if got := c.HelloInfo().PiSDKVersion; want != "" && got != want {
		c.Close()
		t.Fatalf("%s hello.piSdkVersion = %q, want exactly %q", bin, got, want)
	}
	return c
}

func TestConnectHandshake(t *testing.T) {
	optionalSidecarFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	c := connectTestSidecar(t, ctx)
	defer c.Close()

	h, err := c.Hello(ctx)
	if err != nil {
		t.Fatalf("Hello: %v", err)
	}
	if h.SidecarVersion == "" || h.PiSDKVersion == "" {
		t.Fatalf("hello versions empty: %+v", h)
	}
	if h.ProtocolVersion != protocol.ProtocolVersion {
		t.Fatalf("protocol version mismatch: sidecar=%d client=%d", h.ProtocolVersion, protocol.ProtocolVersion)
	}
	t.Logf("handshake ok: sidecar=%s pi-sdk=%s protocol=v%d", h.SidecarVersion, h.PiSDKVersion, h.ProtocolVersion)
}

// TestSessionEventStream 验证 createSession → prompt → 事件流管道。
// 用 echo 会话（PI_SIDECAR_SESSION_MODE=echo）隔离协议管道回归；
// 真实模型链路的多轮工具调用验收由 sidecar/scripts/e2e-poc.ts
// 承担（需要凭据，不适合放进 go test）。
func TestSessionEventStream(t *testing.T) {
	optionalSidecarFixture(t)
	t.Setenv("PI_SIDECAR_SESSION_MODE", "echo")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	c := connectTestSidecar(t, ctx)
	defer c.Close()

	res, err := c.CreateSession(ctx, protocol.SessionRequest{ProjectRoot: t.TempDir()})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if res.SessionID == "" {
		t.Fatal("empty sessionId")
	}

	if err := c.Prompt(ctx, protocol.PromptRequest{SessionID: res.SessionID, Text: "ping"}); err != nil {
		t.Fatalf("Prompt: %v", err)
	}

	// 协议 v1 完整事件序列断言：agent-start → message-start(user) →
	// message-end(user) → message-start(assistant) → tool-start →
	// tool-end → message-delta* → message-end(assistant) → agent-end →
	// session-end。
	var seq []string
	var text strings.Builder
	gotEnd := false
	deadline := time.After(15 * time.Second)
	for !gotEnd {
		select {
		case e, ok := <-c.Events():
			if !ok {
				t.Fatal("event channel closed before session-end")
			}
			if e.SessionID != res.SessionID {
				t.Fatalf("event for wrong session: %+v", e)
			}
			seq = append(seq, e.Type)
			switch e.Type {
			case protocol.EventMessageDelta:
				if e.Text == "" {
					t.Fatal("message-delta with empty text")
				}
				text.WriteString(e.Text)
			case protocol.EventMessageEnd:
				if e.MessageID == "" || (e.Role != "user" && e.Role != "assistant") {
					t.Fatalf("message-end missing id/role: %+v", e)
				}
			case protocol.EventToolStart:
				if e.ToolCallID == "" || e.ToolName == "" {
					t.Fatalf("tool-start missing callId/name: %+v", e)
				}
			case protocol.EventSessionEnd:
				if e.Error != "" {
					t.Fatalf("session error: %s", e.Error)
				}
				gotEnd = true
			}
		case <-deadline:
			t.Fatal("timeout waiting for session-end")
		}
	}
	if !strings.Contains(text.String(), "echo: ping") {
		t.Fatalf("echo reply missing, got: %q", text.String())
	}
	// 序列骨架（去重连续 delta 后的前后缀）。
	compact := seq[:0]
	for _, t := range seq {
		if len(compact) > 0 && compact[len(compact)-1] == t &&
			(t == protocol.EventMessageDelta) {
			continue
		}
		compact = append(compact, t)
	}
	wantPrefix := []string{
		protocol.EventAgentStart,
		protocol.EventMessageStart, protocol.EventMessageEnd,
		protocol.EventMessageStart,
		protocol.EventToolStart, protocol.EventToolEnd,
		protocol.EventMessageDelta,
	}
	if len(compact) < len(wantPrefix)+3 {
		t.Fatalf("event sequence too short: %v", compact)
	}
	for i, w := range wantPrefix {
		if compact[i] != w {
			t.Fatalf("event sequence mismatch at %d: got %v", i, compact)
		}
	}
	tail := compact[len(compact)-3:]
	wantTail := []string{protocol.EventMessageEnd, protocol.EventAgentEnd, protocol.EventSessionEnd}
	for i, w := range wantTail {
		if tail[i] != w {
			t.Fatalf("event tail mismatch at %d: got %v", i, tail)
		}
	}
}

// TestAbortStopsStream 验证 abort（「停止」按钮）：echo 流被中断，
// 终态仍由 session-end 收尾。
func TestAbortStopsStream(t *testing.T) {
	optionalSidecarFixture(t)
	t.Setenv("PI_SIDECAR_SESSION_MODE", "echo")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	c := connectTestSidecar(t, ctx)
	defer c.Close()

	res, err := c.CreateSession(ctx, protocol.SessionRequest{ProjectRoot: t.TempDir()})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if err := c.Prompt(ctx, protocol.PromptRequest{SessionID: res.SessionID, Text: "长一点的回答"}); err != nil {
		t.Fatalf("Prompt: %v", err)
	}
	// 收到首批 delta 后 abort。
	deltas := 0
	for e := range c.Events() {
		if e.Type == protocol.EventMessageDelta {
			deltas++
			if deltas == 3 {
				if err := c.Abort(ctx, protocol.AbortRequest{SessionID: res.SessionID}); err != nil {
					t.Fatalf("Abort: %v", err)
				}
			}
		}
		if e.Type == protocol.EventSessionEnd {
			break
		}
	}
	if deltas == 0 {
		t.Fatal("no deltas received")
	}
	t.Logf("aborted after %d deltas", deltas)
}

// TestListSessions 验证会话列表（R-M1.5 的数据源）。
func TestListSessions(t *testing.T) {
	optionalSidecarFixture(t)
	t.Setenv("PI_SIDECAR_SESSION_MODE", "echo")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	c := connectTestSidecar(t, ctx)
	defer c.Close()

	root := t.TempDir()
	res, err := c.CreateSession(ctx, protocol.SessionRequest{ProjectRoot: root})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if err := c.Prompt(ctx, protocol.PromptRequest{SessionID: res.SessionID, Text: "第一条消息"}); err != nil {
		t.Fatalf("Prompt: %v", err)
	}
	// 等回台落盘。
	deadline := time.After(10 * time.Second)
	for {
		gotEnd := false
		select {
		case e, ok := <-c.Events():
			if !ok {
				t.Fatal("event channel closed")
			}
			gotEnd = e.Type == protocol.EventSessionEnd
		case <-deadline:
			t.Fatal("timeout")
		}
		if gotEnd {
			break
		}
	}

	// 新连接上列会话（echo 模式不落盘 SDK 会话；恢复路径由 pi 模式
	// 承担——本测试在 echo 下验证 RPC 面本身）。
	list, err := c.ListSessions(ctx, protocol.ListSessionsRequest{ProjectRoot: root})
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	// echo 会话不持久化，列表可为空；RPC 正常返回即通过。
	t.Logf("listSessions ok: %d sessions", len(list.Sessions))

	if err := c.CloseSession(ctx, protocol.CloseSessionRequest{SessionID: res.SessionID}); err != nil {
		t.Fatalf("CloseSession: %v", err)
	}
}

// TestListModels 验证渠道页只返回用户配置的真实模型；空配置是合法状态，
// 不应由环境变量自动生成假模型。
func TestListModels(t *testing.T) {
	optionalSidecarFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	c := connectTestSidecar(t, ctx)
	defer c.Close()

	res, err := c.ListModels(ctx)
	if err != nil {
		t.Fatalf("ListModels: %v", err)
	}
	if len(res.Models) != 0 {
		t.Fatalf("empty test home listed %d models, want none", len(res.Models))
	}
}

// TestListSkills verifies all three skill sources through the compiled sidecar.
func TestListSkills(t *testing.T) {
	optionalSidecarFixture(t)
	projectRoot := t.TempDir()
	defaultRoot := t.TempDir()
	t.Setenv("SABLE_DEFAULT_SKILLS_DIR", defaultRoot)
	sources := map[string]string{
		"global":  filepath.Join(appenv.DataRoot(os.Getenv("HOME")), "agent", "skills"),
		"project": filepath.Join(projectRoot, ".pi", "skills"),
		"default": defaultRoot,
	}
	for source, root := range sources {
		dir := filepath.Join(root, source+"-fixture")
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: "+source+"-fixture\ndescription: isolated fixture\n---\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	connectCtx, cancelConnect := context.WithTimeout(context.Background(), 30*time.Second)
	c := connectTestSidecar(t, connectCtx)
	cancelConnect()
	defer c.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	res, err := c.ListSkills(ctx, projectRoot)
	if err != nil {
		t.Fatalf("ListSkills: %v", err)
	}
	seen := make(map[string]bool)
	for _, sk := range res.Skills {
		root, ok := sources[sk.Source]
		if !ok || seen[sk.Source] || sk.Name != sk.Source+"-fixture" || sk.Path != filepath.Join(root, sk.Name, "SKILL.md") || !sk.Enabled {
			t.Fatalf("unexpected skill: %+v", sk)
		}
		seen[sk.Source] = true
	}
	if len(seen) != len(sources) {
		t.Fatalf("missing skill sources: got %v", seen)
	}
}

// TestMemoryRPC 验证隔离的记忆目录和真实 sidecar 的四个读写方法。
func TestMemoryRPC(t *testing.T) {
	optionalSidecarFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c := connectTestSidecar(t, ctx)
	defer c.Close()

	proj := t.TempDir()
	// 写读往返（global）。
	w, err := c.WriteMemory(ctx, protocol.WriteMemoryRequest{Name: "user_profile.md", Content: "- 测试事实\n"})
	if err != nil {
		t.Fatalf("WriteMemory: %v", err)
	}
	// chars 是 UTF-16 码元数（BMP 内与 rune 数一致；docs/memory-format.md §3）。
	if w.Chars != utf8.RuneCountInString("- 测试事实\n") {
		t.Fatalf("chars mismatch: %d", w.Chars)
	}
	rd, err := c.ReadMemory(ctx, protocol.ReadMemoryRequest{Name: "user_profile.md"})
	if err != nil {
		t.Fatalf("ReadMemory: %v", err)
	}
	if rd.Content != "- 测试事实\n" || rd.Rev != w.Rev {
		t.Fatalf("roundtrip mismatch: %+v", rd)
	}
	// rev 冲突 → RPCError code -32001。
	_, err = c.WriteMemory(ctx, protocol.WriteMemoryRequest{Name: "user_profile.md", Content: "x", Rev: "stale"})
	var rpcErr *RPCError
	if !errors.As(err, &rpcErr) || rpcErr.Code != -32001 {
		t.Fatalf("want conflict RPCError(-32001), got %v", err)
	}
	// 项目层写入 + list 合集。
	if _, err := c.WriteMemory(ctx, protocol.WriteMemoryRequest{ProjectRoot: proj, Name: "MEMORY.md", Content: "- [t](t.md) — x\n"}); err != nil {
		t.Fatalf("WriteMemory(project): %v", err)
	}
	lst, err := c.ListMemory(ctx, protocol.ListMemoryRequest{ProjectRoot: proj})
	if err != nil {
		t.Fatalf("ListMemory: %v", err)
	}
	saw := map[string]bool{}
	for _, f := range lst.Files {
		saw[f.Scope+"/"+f.Name] = true
	}
	if !saw["global/user_profile.md"] || !saw["project/MEMORY.md"] {
		t.Fatalf("list missing layers: %v", saw)
	}
	// 归档 + 索引移除 + 未找到码。
	if _, err := c.WriteMemory(ctx, protocol.WriteMemoryRequest{ProjectRoot: proj, Name: "t.md", Content: "T"}); err != nil {
		t.Fatalf("WriteMemory(topic): %v", err)
	}
	if err := c.ArchiveMemory(ctx, protocol.ArchiveMemoryRequest{ProjectRoot: proj, Name: "t.md"}); err != nil {
		t.Fatalf("ArchiveMemory: %v", err)
	}
	_, err = c.ReadMemory(ctx, protocol.ReadMemoryRequest{ProjectRoot: proj, Name: "t.md"})
	if !errors.As(err, &rpcErr) || rpcErr.Code != -32002 {
		t.Fatalf("want not-found RPCError(-32002), got %v", err)
	}
}
