// Package pi 是主进程对 Pi sidecar 的客户端。R-M0 起实现：启动
// sidecar 子进程（bun 编译产物）、WebSocket 连接、JSON-RPC 与
// 事件订阅。接口在本文件定义；实现见 client.go 的 client 结构、
// process.go（子进程）与 transport.go（WebSocket JSON-RPC）。
package pi

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"sync"
	"time"

	"sable/internal/protocol"
)

// Client 是对 Pi sidecar 的连接（协议 v2，带启动鉴权与原生反向 RPC）。实现可从任意 goroutine
// 调用，事件回调在独立 goroutine 上送达，UI 侧自行 Invalidate。
type Client interface {
	SideQuestion(context.Context, protocol.SideQuestionRequest) (protocol.SideQuestionResponse, error)
	CancelSideQuestion(context.Context, protocol.CancelSideQuestionRequest) error
	AcknowledgeSideQuestion(context.Context, protocol.AcknowledgeSideQuestionRequest) error
	MutatePlanning(ctx context.Context, req protocol.PlanningMutation) error
	SetNativeHandler(context.Context, []string, NativeHandler) error
	TransportPlugins(context.Context, protocol.TransportPluginsRequest) (protocol.TransportPluginsResponse, error)
	TelemetryDiagnostics(context.Context, protocol.TelemetryDiagnosticsRequest) (protocol.TelemetryDiagnosticsResponse, error)
	// Hello 握手并取得版本信息（含协议版本）。
	Hello(ctx context.Context) (protocol.Hello, error)
	// CreateSession 创建（或恢复）一个 Agent 会话。
	CreateSession(ctx context.Context, req protocol.SessionRequest) (protocol.SessionResponse, error)
	// ListSessions 列出某工作目录的持久化会话（会话浏览）。
	ListSessions(ctx context.Context, req protocol.ListSessionsRequest) (protocol.ListSessionsResponse, error)
	SetSessionArchived(ctx context.Context, req protocol.SetSessionArchivedRequest) error
	SearchSessions(context.Context, protocol.SearchSessionsRequest) (protocol.SearchSessionsResponse, error)
	ReadSession(context.Context, protocol.ReadSessionRequest) (protocol.ReadSessionResponse, error)
	// CloseSession 释放一个会话（停止流、释放资源）。
	CloseSession(ctx context.Context, req protocol.CloseSessionRequest) error
	// DeleteSession 删除持久化会话（IT-2）。
	DeleteSession(ctx context.Context, req protocol.DeleteSessionRequest) error
	// Prompt 向会话发送用户消息；应答以事件流送达。
	Prompt(ctx context.Context, req protocol.PromptRequest) error
	RunStatus(context.Context, protocol.RunStatusRequest) (protocol.RunStatusResponse, error)
	// Abort 停止会话当前回合（部分输出保留）。
	Abort(ctx context.Context, req protocol.AbortRequest) error
	// CompactSession 调用 Pi SDK 的手动上下文压缩。
	CompactSession(ctx context.Context, req protocol.CompactSessionRequest) (protocol.CompactionResult, error)
	SetThinkingLevel(ctx context.Context, req protocol.SetThinkingLevelRequest) (protocol.SetThinkingLevelResponse, error)
	// ListModels 列可用模型（渠道页）。
	SubscriptionAuth(ctx context.Context, req protocol.SubscriptionAuthRequest) (protocol.SubscriptionAuthResponse, error)
	InspectProvider(ctx context.Context, req protocol.InspectProviderRequest) (protocol.InspectProviderResponse, error)
	ListModels(ctx context.Context) (protocol.ListModelsResponse, error)
	// SetModelsConfig 新增或更新用户配置的真实模型。
	SetModelsConfig(ctx context.Context, req protocol.SetModelsConfigRequest) (protocol.ListModelsResponse, error)
	// ListSkills 列 Skills（Agent 页；global + project）。
	ListSkills(ctx context.Context, projectRoot string) (protocol.ListSkillsResponse, error)
	InstallSkill(ctx context.Context, req protocol.InstallSkillRequest) (protocol.InstallSkillResponse, error)
	SetSkillEnabled(ctx context.Context, req protocol.SetSkillEnabledRequest) (protocol.SkillInfo, error)
	ReadSkill(ctx context.Context, req protocol.SkillDocumentRequest) (protocol.SkillDocument, error)
	SaveSkill(ctx context.Context, req protocol.SaveSkillRequest) (protocol.SkillDocument, error)
	// ListMCPServers 列 MCP server 状态（Agent 页）。
	ListMCPServers(ctx context.Context) (protocol.ListMCPServersResponse, error)
	// SetMCPConfig 覆写 MCP 配置并热重载（R-M3.4）。
	SetMCPConfig(ctx context.Context, servers []protocol.McpServerConfig) (protocol.ListMCPServersResponse, error)
	// ReloadMCP 重新读配置连接（R-M3.4）。
	ReloadMCP(ctx context.Context) (protocol.ListMCPServersResponse, error)
	ConnectMCPServer(ctx context.Context, req protocol.ConnectMCPServerRequest) (protocol.ListMCPServersResponse, error)
	// ImportSession 迁移导入旧会话（R-M4.1）。
	ImportSession(ctx context.Context, req protocol.ImportSessionRequest) (protocol.SessionResponse, error)
	// ResolvePermission 裁决一条 permission-request（权限确认 UI）。
	ResolvePermission(ctx context.Context, req protocol.ResolvePermissionRequest) error
	// ListMemory 列记忆文件（global + project；PP-01）。
	ListMemory(ctx context.Context, req protocol.ListMemoryRequest) (protocol.ListMemoryResponse, error)
	GetMemoryPreferences(ctx context.Context) (protocol.MemoryPreferences, error)
	SetMemoryPreferences(ctx context.Context, prefs protocol.MemoryPreferences) (protocol.MemoryPreferences, error)
	// ReadMemory 读一个记忆文件（含历史版本列表）。
	ReadMemory(ctx context.Context, req protocol.ReadMemoryRequest) (protocol.ReadMemoryResponse, error)
	// WriteMemory 写一个记忆文件；rev 冲突返回 ErrRevConflict 包装错误。
	WriteMemory(ctx context.Context, req protocol.WriteMemoryRequest) (protocol.WriteMemoryResponse, error)
	// ArchiveMemory 归档项目专题（移入 archive/ 并移除索引入口）。
	ArchiveMemory(ctx context.Context, req protocol.ArchiveMemoryRequest) error
	// ResolveQuestion 提交 AskUser 用户选择（questionId 配对事件）。
	ResolveQuestion(ctx context.Context, req protocol.ResolveQuestionRequest) error

	// ListDelegations 查看父会话的委派看板（PP-06）。
	ListDelegations(ctx context.Context, req protocol.ListDelegationsRequest) (protocol.ListDelegationsResponse, error)
	// GetDelegationResults 精读委派结果（full 单 ID）。
	GetDelegationResults(ctx context.Context, req protocol.GetDelegationResultsRequest) (protocol.GetDelegationResultsResponse, error)
	// StopDelegation 停止委派（running/pending）。
	StopDelegation(ctx context.Context, id string) (protocol.DelegationInfo, error)
	// 规划组（PP-03，D-PP3：数据落 sidecar，Go 消费）。
	ListTodos(ctx context.Context, req protocol.ListTodosRequest) (protocol.ListTodosResponse, error)
	CreateTodo(ctx context.Context, req protocol.CreateTodoRequest) (protocol.Todo, error)
	UpdateTodo(ctx context.Context, req protocol.UpdateTodoRequest) (protocol.Todo, error)
	CompleteTodo(ctx context.Context, id string) error
	ListCalendarEvents(ctx context.Context, req protocol.ListCalendarEventsRequest) (protocol.ListCalendarEventsResponse, error)
	CreateCalendarEvent(ctx context.Context, req protocol.CreateCalendarEventRequest) (protocol.CalendarEvent, error)
	UpdateCalendarEvent(ctx context.Context, req protocol.UpdateCalendarEventRequest) (protocol.CalendarEvent, error)
	ListReminders(ctx context.Context) (protocol.ListRemindersResponse, error)
	CreateReminder(ctx context.Context, req protocol.CreateReminderRequest) (protocol.PlanningReminder, error)
	AckReminder(ctx context.Context, id string) error
	ListPlanningGroups(ctx context.Context) (protocol.ListGroupsResponse, error)
	CreatePlanningGroup(ctx context.Context, req protocol.CreateGroupRequest) (protocol.PlanningGroup, error)
	ListPlanningTags(ctx context.Context) (protocol.ListTagsResponse, error)
	CreatePlanningTag(ctx context.Context, name string) (protocol.PlanningTag, error)
	// HelloInfo 返回握手缓存的版本信息（环境检测等展示用）。
	HelloInfo() protocol.Hello
	// Events 返回事件通道；连接关闭后通道关闭。
	Events() <-chan protocol.Event
	// Close 结束连接并回收 sidecar 进程。
	Close() error
}

// client 是 Client 的实现：sidecar 子进程 + WebSocket JSON-RPC。
type client struct {
	nativeConfigMu sync.Mutex
	closeOnce      sync.Once
	cmd            *exec.Cmd
	transport      *transport
	hello          protocol.Hello
}

// Connect 启动 sidecar 子进程、等待 READY、建立 WebSocket 连接并
// 完成一次 hello 握手。连接建立后即可使用。
func Connect(ctx context.Context) (Client, error) {
	cmd, port, token, err := startSidecar(ctx)
	if err != nil {
		return nil, err
	}
	tr, err := dialTransport(ctx, port, token)
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, err
	}
	c := &client{cmd: cmd, transport: tr}
	// 连接后立即握手一次：尽早暴露协议/版本不匹配。
	h, err := c.Hello(ctx)
	if err != nil {
		_ = c.Close()
		return nil, err
	}
	if err := checkProtocol(h); err != nil {
		_ = c.Close()
		return nil, err
	}
	c.hello = h
	return c, nil
}

// Hello 实现 Client.Hello。
func (c *client) Hello(ctx context.Context) (protocol.Hello, error) {
	var h protocol.Hello
	err := c.transport.call(ctx, "hello", struct{}{}, &h)
	return h, err
}

// checkProtocol 校验 sidecar 的协议版本与编译期一致（v1 冻结规则：
// 破坏性变更递增版本号；不匹配属部署错误，直接报错）。
func checkProtocol(h protocol.Hello) error {
	if h.ProtocolVersion != protocol.ProtocolVersion {
		return fmt.Errorf("pi: protocol version mismatch: sidecar v%d, client v%d", h.ProtocolVersion, protocol.ProtocolVersion)
	}
	return nil
}

// CreateSession 实现 Client.CreateSession。
func (c *client) CreateSession(ctx context.Context, req protocol.SessionRequest) (protocol.SessionResponse, error) {
	if req.BotCapabilities != nil && !slices.Contains(c.hello.Capabilities, "scoped-capabilities") {
		return protocol.SessionResponse{}, fmt.Errorf("pi: sidecar does not support scoped capabilities")
	}
	if req.BotConfig != nil && !slices.Contains(c.hello.Capabilities, "scoped-bot-config") {
		return protocol.SessionResponse{}, fmt.Errorf("pi: sidecar does not support scoped Bot configuration")
	}
	req.AttachedDirs = slices.Clone(req.AttachedDirs)
	var res protocol.SessionResponse
	err := c.transport.call(ctx, "createSession", req, &res)
	if err == nil {
		c.transport.registerNativeSession(req, res.SessionID)
	}
	return res, err
}

// Prompt 实现 Client.Prompt。RPC 返回只代表消息已受理；应答
// 流以 Events() 上的事件序列送达，session-end 终态。
func (c *client) Prompt(ctx context.Context, req protocol.PromptRequest) error {
	if err := c.transport.beginNativeRun(&req); err != nil {
		return err
	}
	err := c.transport.call(ctx, "prompt", req, nil)
	if err != nil {
		c.transport.endNativeRun(req.SessionID, req.RunID)
	}
	return err
}

// SetThinkingLevel 实现 Client.SetThinkingLevel。
func (c *client) SetThinkingLevel(ctx context.Context, req protocol.SetThinkingLevelRequest) (protocol.SetThinkingLevelResponse, error) {
	var res protocol.SetThinkingLevelResponse
	err := c.transport.call(ctx, "setThinkingLevel", req, &res)
	return res, err
}

// CompactSession 实现 Client.CompactSession；摘要结果同时会经
// compaction-end 事件进入 Chat，用于工作台 checkpoint。
func (c *client) CompactSession(ctx context.Context, req protocol.CompactSessionRequest) (protocol.CompactionResult, error) {
	var res protocol.CompactionResult
	err := c.transport.call(ctx, "compactSession", req, &res)
	return res, err
}

// DeleteSession 实现 Client.DeleteSession（删除持久化会话）。
func (c *client) DeleteSession(ctx context.Context, req protocol.DeleteSessionRequest) error {
	if err := c.requireScopedHistory(req.Scope); err != nil {
		return err
	}
	if req.Scope == nil {
		c.transport.endNativeRun(req.SessionID, "")
	}
	err := c.transport.call(ctx, "deleteSession", req, nil)
	if err == nil {
		c.transport.forgetNativeSession(req.SessionID)
	}
	return err
}

// Abort 实现 Client.Abort（「停止」按钮）。
func (c *client) Abort(ctx context.Context, req protocol.AbortRequest) error {
	// The sidecar must latch cancellation before it receives a native error.
	// Cancelling locally first can settle the prompt as failed before abort lands.
	return c.transport.callAfterWrite(ctx, "abort", req, nil, func() {
		c.transport.endNativeRun(req.SessionID, req.RunID)
	})
}

func (c *client) RunStatus(ctx context.Context, req protocol.RunStatusRequest) (protocol.RunStatusResponse, error) {
	var res protocol.RunStatusResponse
	err := c.transport.call(ctx, "runStatus", req, &res)
	return res, err
}

func (c *client) ReadRunResult(ctx context.Context, req protocol.ReadRunResultRequest) (protocol.ReadRunResultResponse, error) {
	var res protocol.ReadRunResultResponse
	err := c.transport.call(ctx, "readRunResult", req, &res)
	return res, err
}

func (c *client) QuiesceRun(ctx context.Context, req protocol.QuiesceRunRequest) (protocol.QuiesceRunResponse, error) {
	var res protocol.QuiesceRunResponse
	if !slices.Contains(c.hello.Capabilities, "scoped-run-quiescence") {
		return res, errors.New("pi: sidecar does not support scoped run quiescence")
	}
	err := c.transport.call(ctx, "quiesceRun", req, &res)
	if err == nil && res.Quiesced {
		c.transport.forgetNativeSession(req.SessionID)
	}
	return res, err
}

// ListSessions 实现 Client.ListSessions。
func (c *client) ListSessions(ctx context.Context, req protocol.ListSessionsRequest) (protocol.ListSessionsResponse, error) {
	if err := c.requireScopedHistory(req.Scope); err != nil {
		return protocol.ListSessionsResponse{}, err
	}
	var res protocol.ListSessionsResponse
	err := c.transport.call(ctx, "listSessions", req, &res)
	return res, err
}

// ListModels 实现 Client.ListModels（渠道页数据源）。
// SetModelsConfig 实现 Client.SetModelsConfig（写入用户模型配置）。
// ListSkills 实现 Client.ListSkills。
// ListMCPServers 实现 Client.ListMCPServers。
// ImportSession 实现 Client.ImportSession。
func (c *client) ImportSession(ctx context.Context, req protocol.ImportSessionRequest) (protocol.SessionResponse, error) {
	var res protocol.SessionResponse
	err := c.transport.call(ctx, "importSession", req, &res)
	return res, err
}

// SetMCPConfig 实现 Client.SetMCPConfig。
func (c *client) SetMCPConfig(ctx context.Context, servers []protocol.McpServerConfig) (protocol.ListMCPServersResponse, error) {
	var res protocol.ListMCPServersResponse
	err := c.transport.call(ctx, "setMCPConfig", struct {
		Servers []protocol.McpServerConfig `json:"servers"`
	}{servers}, &res)
	return res, err
}

// ReloadMCP 实现 Client.ReloadMCP。
func (c *client) ReloadMCP(ctx context.Context) (protocol.ListMCPServersResponse, error) {
	var res protocol.ListMCPServersResponse
	err := c.transport.call(ctx, "reloadMCP", struct{}{}, &res)
	return res, err
}

func (c *client) ConnectMCPServer(ctx context.Context, req protocol.ConnectMCPServerRequest) (protocol.ListMCPServersResponse, error) {
	var res protocol.ListMCPServersResponse
	err := c.transport.call(ctx, "connectMCPServer", req, &res)
	return res, err
}

func (c *client) ListMCPServers(ctx context.Context) (protocol.ListMCPServersResponse, error) {
	var res protocol.ListMCPServersResponse
	err := c.transport.call(ctx, "listMCPServers", struct{}{}, &res)
	return res, err
}

func (c *client) ListSkills(ctx context.Context, projectRoot string) (protocol.ListSkillsResponse, error) {
	var res protocol.ListSkillsResponse
	err := c.transport.call(ctx, "listSkills", struct {
		ProjectRoot string `json:"projectRoot"`
	}{projectRoot}, &res)
	return res, err
}

func (c *client) InstallSkill(ctx context.Context, req protocol.InstallSkillRequest) (protocol.InstallSkillResponse, error) {
	var res protocol.InstallSkillResponse
	err := c.transport.call(ctx, "installSkill", req, &res)
	return res, err
}

func (c *client) SetSkillEnabled(ctx context.Context, req protocol.SetSkillEnabledRequest) (protocol.SkillInfo, error) {
	var res struct {
		Skill protocol.SkillInfo `json:"skill"`
	}
	err := c.transport.call(ctx, "setSkillEnabled", req, &res)
	return res.Skill, err
}

func (c *client) ListModels(ctx context.Context) (protocol.ListModelsResponse, error) {
	var res protocol.ListModelsResponse
	err := c.transport.call(ctx, "listModels", struct{}{}, &res)
	return res, err
}

func (c *client) SetModelsConfig(ctx context.Context, req protocol.SetModelsConfigRequest) (protocol.ListModelsResponse, error) {
	var res protocol.ListModelsResponse
	err := c.transport.call(ctx, "setModelsConfig", req, &res)
	return res, err
}

// ResolvePermission 实现 Client.ResolvePermission。
func (c *client) ResolvePermission(ctx context.Context, req protocol.ResolvePermissionRequest) error {
	return c.transport.call(ctx, "resolvePermission", req, nil)
}

// ListMemory 列记忆文件（global + project）。
func (c *client) ListMemory(ctx context.Context, req protocol.ListMemoryRequest) (protocol.ListMemoryResponse, error) {
	if err := c.scopedMemory(req.Context); err != nil {
		return protocol.ListMemoryResponse{}, err
	}
	var res protocol.ListMemoryResponse
	err := c.transport.call(ctx, "listMemory", req, &res)
	return res, err
}

// ReadMemory 读一个记忆文件。
func (c *client) ReadMemory(ctx context.Context, req protocol.ReadMemoryRequest) (protocol.ReadMemoryResponse, error) {
	if err := c.scopedMemory(req.Context); err != nil {
		return protocol.ReadMemoryResponse{}, err
	}
	var res protocol.ReadMemoryResponse
	err := c.transport.call(ctx, "readMemory", req, &res)
	return res, err
}

// WriteMemory 写一个记忆文件。
func (c *client) WriteMemory(ctx context.Context, req protocol.WriteMemoryRequest) (protocol.WriteMemoryResponse, error) {
	if err := c.scopedMemory(req.Context); err != nil {
		return protocol.WriteMemoryResponse{}, err
	}
	var res protocol.WriteMemoryResponse
	err := c.transport.call(ctx, "writeMemory", req, &res)
	return res, err
}

// ArchiveMemory 归档项目专题。
func (c *client) ArchiveMemory(ctx context.Context, req protocol.ArchiveMemoryRequest) error {
	if err := c.scopedMemory(req.Context); err != nil {
		return err
	}
	return c.transport.call(ctx, "archiveMemory", req, nil)
}

// ResolveQuestion 提交 AskUser 用户选择。
func (c *client) ResolveQuestion(ctx context.Context, req protocol.ResolveQuestionRequest) error {
	return c.transport.call(ctx, "resolveQuestion", req, nil)
}

// 委派组（PP-06）。

// ListDelegations 查看父会话的委派看板。
func (c *client) ListDelegations(ctx context.Context, req protocol.ListDelegationsRequest) (protocol.ListDelegationsResponse, error) {
	var res protocol.ListDelegationsResponse
	err := c.transport.call(ctx, "listDelegations", req, &res)
	return res, err
}

// GetDelegationResults 精读委派结果（full 单 ID）。
func (c *client) GetDelegationResults(ctx context.Context, req protocol.GetDelegationResultsRequest) (protocol.GetDelegationResultsResponse, error) {
	var res protocol.GetDelegationResultsResponse
	err := c.transport.call(ctx, "getDelegationResults", req, &res)
	return res, err
}

// StopDelegation 停止委派（running/pending）。
func (c *client) StopDelegation(ctx context.Context, id string) (protocol.DelegationInfo, error) {
	var res struct {
		Delegation protocol.DelegationInfo `json:"delegation"`
	}
	err := c.transport.call(ctx, "stopDelegation", protocol.StopDelegationRequest{ID: id}, &res)
	return res.Delegation, err
}

// 规划组（PP-03）。

func (c *client) ListTodos(ctx context.Context, req protocol.ListTodosRequest) (protocol.ListTodosResponse, error) {
	var res protocol.ListTodosResponse
	err := c.transport.call(ctx, "listTodos", req, &res)
	return res, err
}

func (c *client) CreateTodo(ctx context.Context, req protocol.CreateTodoRequest) (protocol.Todo, error) {
	var res protocol.Todo
	err := c.transport.call(ctx, "createTodo", req, &res)
	return res, err
}

func (c *client) UpdateTodo(ctx context.Context, req protocol.UpdateTodoRequest) (protocol.Todo, error) {
	var res protocol.Todo
	err := c.transport.call(ctx, "updateTodo", req, &res)
	return res, err
}

func (c *client) CompleteTodo(ctx context.Context, id string) error {
	return c.transport.call(ctx, "completeTodo", protocol.CompleteTodoRequest{ID: id}, nil)
}

func (c *client) ListCalendarEvents(ctx context.Context, req protocol.ListCalendarEventsRequest) (protocol.ListCalendarEventsResponse, error) {
	var res protocol.ListCalendarEventsResponse
	err := c.transport.call(ctx, "listCalendarEvents", req, &res)
	return res, err
}

func (c *client) CreateCalendarEvent(ctx context.Context, req protocol.CreateCalendarEventRequest) (protocol.CalendarEvent, error) {
	var res protocol.CalendarEvent
	err := c.transport.call(ctx, "createCalendarEvent", req, &res)
	return res, err
}

func (c *client) UpdateCalendarEvent(ctx context.Context, req protocol.UpdateCalendarEventRequest) (protocol.CalendarEvent, error) {
	var res protocol.CalendarEvent
	err := c.transport.call(ctx, "updateCalendarEvent", req, &res)
	return res, err
}

func (c *client) ListReminders(ctx context.Context) (protocol.ListRemindersResponse, error) {
	var res protocol.ListRemindersResponse
	err := c.transport.call(ctx, "listReminders", struct{}{}, &res)
	return res, err
}

func (c *client) CreateReminder(ctx context.Context, req protocol.CreateReminderRequest) (protocol.PlanningReminder, error) {
	var res protocol.PlanningReminder
	err := c.transport.call(ctx, "createReminder", req, &res)
	return res, err
}

func (c *client) AckReminder(ctx context.Context, id string) error {
	return c.transport.call(ctx, "ackReminder", protocol.AckReminderRequest{ID: id}, nil)
}

func (c *client) ListPlanningGroups(ctx context.Context) (protocol.ListGroupsResponse, error) {
	var res protocol.ListGroupsResponse
	err := c.transport.call(ctx, "listGroups", struct{}{}, &res)
	return res, err
}

func (c *client) CreatePlanningGroup(ctx context.Context, req protocol.CreateGroupRequest) (protocol.PlanningGroup, error) {
	var res protocol.PlanningGroup
	err := c.transport.call(ctx, "createGroup", req, &res)
	return res, err
}

func (c *client) ListPlanningTags(ctx context.Context) (protocol.ListTagsResponse, error) {
	var res protocol.ListTagsResponse
	err := c.transport.call(ctx, "listTags", struct{}{}, &res)
	return res, err
}

func (c *client) CreatePlanningTag(ctx context.Context, name string) (protocol.PlanningTag, error) {
	var res protocol.PlanningTag
	err := c.transport.call(ctx, "createTag", protocol.CreateTagRequest{Name: name}, &res)
	return res, err
}

// CloseSession 实现 Client.CloseSession。
func (c *client) CloseSession(ctx context.Context, req protocol.CloseSessionRequest) error {
	c.transport.endNativeRun(req.SessionID, "")
	err := c.transport.call(ctx, "closeSession", req, nil)
	if err == nil {
		c.transport.forgetNativeSession(req.SessionID)
	}
	return err
}

// HelloInfo 实现 Client.HelloInfo。
func (c *client) HelloInfo() protocol.Hello { return c.hello }

// Events 实现 Client.Events。
func (c *client) Events() <-chan protocol.Event { return c.transport.events }

// DroppedEvents is retained for the throughput probe; the lossless queue never
// evicts received events to make room for new ones.
func (c *client) DroppedEvents() int64 { return 0 }

// Close 实现 Client.Close：先断连接再回收进程（SIGKILL 兜底；
// sidecar 对 SIGTERM 优雅退出，见 main.ts 的 shutdown）。
func (c *client) Close() error {
	c.closeOnce.Do(func() {
		_ = c.transport.close()
		if c.cmd == nil || c.cmd.Process == nil {
			return
		}
		// Let the sidecar flush SDK gates/children, then bound shutdown and reap it.
		if err := c.cmd.Process.Signal(os.Interrupt); err != nil {
			_ = c.cmd.Process.Kill()
		}
		done := make(chan struct{})
		go func() { _ = c.cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			_ = c.cmd.Process.Kill()
			<-done
		}
	})
	return nil
}

var _ Client = (*client)(nil)

// errNotImplemented 保留给未来扩展方法。
var errNotImplemented = fmt.Errorf("pi: not implemented")

func (c *client) InspectProvider(ctx context.Context, req protocol.InspectProviderRequest) (protocol.InspectProviderResponse, error) {
	var res protocol.InspectProviderResponse
	err := c.transport.call(ctx, "inspectProvider", req, &res)
	return res, err
}

func (c *client) SubscriptionAuth(ctx context.Context, req protocol.SubscriptionAuthRequest) (protocol.SubscriptionAuthResponse, error) {
	var res protocol.SubscriptionAuthResponse
	err := c.transport.call(ctx, "subscriptionAuth", req, &res)
	return res, err
}

func (c *client) MutatePlanning(ctx context.Context, req protocol.PlanningMutation) error {
	return c.transport.call(ctx, "mutatePlanning", req, nil)
}

func (c *client) ReadSkill(ctx context.Context, req protocol.SkillDocumentRequest) (protocol.SkillDocument, error) {
	var res protocol.SkillDocument
	err := c.transport.call(ctx, "readSkill", req, &res)
	return res, err
}
func (c *client) SaveSkill(ctx context.Context, req protocol.SaveSkillRequest) (protocol.SkillDocument, error) {
	var res protocol.SkillDocument
	err := c.transport.call(ctx, "saveSkill", req, &res)
	return res, err
}

func (c *client) TelemetryDiagnostics(ctx context.Context, req protocol.TelemetryDiagnosticsRequest) (protocol.TelemetryDiagnosticsResponse, error) {
	var res protocol.TelemetryDiagnosticsResponse
	err := c.transport.call(ctx, "telemetryDiagnostics", req, &res)
	return res, err
}
