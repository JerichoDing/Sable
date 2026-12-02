// Package protocol 定义 Go 主进程与 Pi sidecar（sidecar/）之间的
// JSON-RPC 消息类型。Go 侧（internal/protocol）与 TS 侧
// （sidecar/src/protocol.ts）必须保持字段一致：改动先改这里，
// 再同步 TS，任何一侧单独改都是 bug。
//
// 传输：WebSocket（主进程连 sidecar 监听的 127.0.0.1:port）。事件
// （通知）从 sidecar 推向主进程。
//
// 协议版本（v1，R-M1.1 冻结）：
//   - 版本号经 Hello.protocolVersion 协商；主进程握手时校验，不匹配
//     即报错（破坏性变更必须递增版本号并双侧同步）。
//   - v1 的破坏性变更（相对 R-M0）：事件 "tool-call" 更名 "tool-start"
//     （工具执行生命周期的开始态，与 tool-update/tool-end 配套）。
//   - 权限组（permission-request 事件 + resolvePermission RPC）在 v1
//     预留信封、不实现；R-M2 Agent 工作台接入时启用。
package protocol

// ProtocolVersion 是当前协议版本。破坏性变更（字段删除/改义/改名）
// 递增此号；新增可选字段不递增。
// v2 requires an authenticated WebSocket upgrade and permits native reverse RPC.
const ProtocolVersion = 2

// ---------------------------------------------------------------------------
// 会话组 RPC
// ---------------------------------------------------------------------------

// Hello 是握手响应：sidecar 报告自身、Pi SDK 与协议的版本。
type Hello struct {
	SidecarVersion  string   `json:"sidecarVersion"`
	PiSDKVersion    string   `json:"piSdkVersion"`
	ProtocolVersion int      `json:"protocolVersion"`
	Capabilities    []string `json:"capabilities,omitempty"`
}

// SessionRequest 要求 sidecar 创建（或恢复）一个 Agent 会话。
// SessionScope identifies a product-owned Bot context. IDs are opaque identifiers,
// never paths. The host resolves ownership before constructing this value.
type SessionScope struct {
	TeamID    string `json:"teamId"`
	BotID     string `json:"botId"`
	ContextID string `json:"contextId"`
}

// SideQuestion reads an immutable source snapshot and calls the model without
// an Agent or tools. It must not append to or stop the source session/Run.
type SideQuestionRequest struct {
	ProjectRoot      string             `json:"projectRoot"`
	Scope            *SessionScope      `json:"scope,omitempty"`
	SessionID        string             `json:"sessionId"`
	QuestionID       string             `json:"questionId"`
	Question         string             `json:"question"`
	History          []SideQuestionPair `json:"history,omitempty"`
	HistoryTruncated bool               `json:"historyTruncated,omitempty"`
}
type SideQuestionPair struct {
	Question string `json:"question"`
	Answer   string `json:"answer"`
}
type CancelSideQuestionRequest struct {
	ProjectRoot string        `json:"projectRoot"`
	Scope       *SessionScope `json:"scope,omitempty"`
	SessionID   string        `json:"sessionId"`
	QuestionID  string        `json:"questionId"`
}
type AcknowledgeSideQuestionRequest = CancelSideQuestionRequest
type SideQuestionSnapshot struct {
	Revision         string `json:"revision"`
	CapturedAt       int64  `json:"capturedAt"`
	Messages         int    `json:"messages"`
	Live             bool   `json:"live"`
	Truncated        bool   `json:"truncated"`
	HistoryTruncated bool   `json:"historyTruncated,omitempty"`
}

// UsageEvidence is the SDK projection, not a provider invoice. All-zero or
// malformed SDK counters remain unknown; SDK estimates do not verify prices.
type UsageEvidence struct {
	Model         string   `json:"model"`
	ResponseModel string   `json:"responseModel,omitempty"`
	Status        string   `json:"status"` // sdk or unknown
	Input         int64    `json:"input"`
	Output        int64    `json:"output"`
	CacheRead     int64    `json:"cacheRead"`
	CacheWrite    int64    `json:"cacheWrite"`
	TotalTokens   int64    `json:"totalTokens"`
	SDKCostUSD    *float64 `json:"sdkCostUSD,omitempty"`
	StopReason    string   `json:"stopReason,omitempty"`
}
type SideQuestionUsage = UsageEvidence

// Advertised tool names are a session snapshot, not permission to execute them.
type ExecutionCapabilities struct {
	ReadOnly        bool                 `json:"readOnly"`
	AdvertisedTools []string             `json:"advertisedTools"`
	MCPToolServers  map[string]string    `json:"mcpToolServers,omitempty"`
	BotRevision     int64                `json:"botRevision,omitempty"`
	Assigned        []CapabilityRevision `json:"assigned,omitempty"`
}
type CapabilityRevision struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Revision int64  `json:"revision"`
}
type ToolResultEvidence struct {
	CallID  string `json:"callId"`
	Name    string `json:"name"`
	IsError bool   `json:"isError"`
}

type SideQuestionResponse struct {
	SessionID  string                `json:"sessionId"`
	QuestionID string                `json:"questionId"`
	State      string                `json:"state"` // done, failed, cancelled
	Answer     string                `json:"answer"`
	Error      string                `json:"error,omitempty"`
	Snapshot   *SideQuestionSnapshot `json:"snapshot,omitempty"`
	Attempts   []SideQuestionUsage   `json:"attempts"`
}

type SessionRequest struct {
	// ProjectTrusted is the desktop owner's decision for this canonical project.
	ProjectTrusted bool `json:"projectTrusted,omitempty"`
	// Host-owned product context; only group sessions receive collaboration tools.
	DirectModelControls bool          `json:"directModelControls,omitempty"` // Host permits per-turn controls on user-sendable Bot private chats.
	GroupConversation   bool          `json:"groupConversation,omitempty"`
	Scope               *SessionScope `json:"scope,omitempty"`
	// BotConfig comes from the team repository, never from prompt text.
	BotConfig *BotConfiguration `json:"botConfig,omitempty"`
	// Host-resolved approved definitions; never accepted from prompt text.
	BotCapabilities *BotCapabilityManifest `json:"botCapabilities,omitempty"`
	// ProjectRoot 是 Agent 的工作目录。
	ProjectRoot string `json:"projectRoot"`
	// Model 是模型 ID（"glm-5.3" 或 "provider/model"，模糊匹配规则
	// 同 pi CLI）；空则用 sidecar 默认（settings.json）。
	Model string `json:"model,omitempty"`
	// SessionID 非空时恢复既有会话（找不到则按该 id 新建）。
	SessionID string `json:"sessionId,omitempty"`
	// ReuseLive lets the application session manager reattach without replaying
	// an already cached transcript. First restoration always replays.
	ReuseLive bool `json:"reuseLive,omitempty"`
	// ReadOnly 是计划模式：只启用只读工具（read/grep/ls/find），
	// 写操作被工具白名单直接拒绝（R-M2.4）。
	ReadOnly bool `json:"readOnly,omitempty"`
	// FullAccess skips interactive tool approvals for this user-selected session.
	FullAccess bool `json:"fullAccess,omitempty"`
	// AttachedDirs 是本会话授权访问的附加目录（绝对路径；PP-04）。
	// 空 = 仅 ProjectRoot。越界路径由 sidecar 权限层拒绝。
	AttachedDirs []string `json:"attachedDirs,omitempty"`
	// Vault 是本会话授权访问的活跃 Obsidian Vault 策略（替代旧裸 VaultRoot）。
	Vault *VaultAccess `json:"vault,omitempty"`
	// PlanningEnabled / CalendarEnabled 控制是否挂载 planning_* 工具组（nil 默认 true）。
	PlanningEnabled *bool `json:"planningEnabled,omitempty"`
	CalendarEnabled *bool `json:"calendarEnabled,omitempty"`
	// ThinkingLevel 是本会话 thinking 档位；空=SDK/模型默认。
	ThinkingLevel string `json:"thinkingLevel,omitempty"`
	// EfficiencyMode 是轻量效率模式提示，默认关闭。
	EfficiencyMode bool `json:"efficiencyMode,omitempty"`
	// ProtectedPaths 是团队内其他私密 Bot 的受保护目录，当前会话禁止读写或执行访问。
	ProtectedPaths []string `json:"protectedPaths,omitempty"`
	// BotSecrets 是授权给当前 Bot 的凭据环境变量（值仅注入执行环境并在输出与上下文中脱敏）。
	BotSecrets []BotSecretEnv `json:"botSecrets,omitempty"`
	// GroupNotice 是群聊共享说明（仅群会话由宿主注入）。
	GroupNotice string `json:"groupNotice,omitempty"`
	// TriggeredBy 标识会话发起来源："user" | "automation" | "delegation"。
	TriggeredBy string `json:"triggeredBy,omitempty"`
	// ParentSessionID / DelegationDepth 标识协作子会话与嵌套深度（Plan 05）。
	ParentSessionID string `json:"parentSessionId,omitempty"`
	DelegationDepth int    `json:"delegationDepth,omitempty"`
	// CollaborationEnabled 控制是否挂载 collab 委派工具与 agent_before_settle 收敛（Team Bot 恒禁用）。
	CollaborationEnabled *bool `json:"collaborationEnabled,omitempty"`
	// AutomationContext 注入定时任务的受管上下文提示（如 notes.md 路径说明）。
	AutomationContext string `json:"automationContext,omitempty"`
	// DelegationGrant 控制协作子会话的工具放行策略（替代旧 NoDelegation）。
	DelegationGrant *DelegationGrant `json:"delegationGrant,omitempty"`
}

// DelegationGrant defines per-child-session capabilities granted by Go collab coordinator.
type DelegationGrant struct {
	ReadOnly     bool `json:"readOnly,omitempty"`
	AllowAskUser bool `json:"allowAskUser,omitempty"`
}

type BotSecretEnv struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type BotConfiguration struct {
	Name         string `json:"name"`
	Instructions string `json:"instructions"`
	Revision     int64  `json:"revision"`
}

type BotCapabilityManifest struct {
	BotRevision int64           `json:"botRevision"`
	Items       []BotCapability `json:"items"`
}
type BotCapability struct {
	Name        string           `json:"name"`
	Kind        string           `json:"kind"`
	Revision    int64            `json:"revision"`
	Description string           `json:"description"`
	MCP         *McpServerConfig `json:"mcp,omitempty"`
	Skill       string           `json:"skill,omitempty"`
}

// ModelControls describes distinct provider choices on the resolved live session.
type ModelControls struct {
	ThinkingToggle bool     `json:"thinkingToggle,omitempty"`
	ThinkingLevel  string   `json:"thinkingLevel,omitempty"`
	ThinkingLevels []string `json:"thinkingLevels,omitempty"`
	ServiceTiers   []string `json:"serviceTiers,omitempty"`
}

type SessionResponse struct {
	ContextUsageRatio *float64       `json:"contextUsageRatio,omitempty"`
	SessionCostUSD    *float64       `json:"sessionCostUSD,omitempty"`
	ModelControls     *ModelControls `json:"modelControls,omitempty"`
	// ReplayEvents gates prompt readiness until the independent event queue drains.
	ReplayEvents *int   `json:"replayEvents,omitempty"`
	SessionID    string `json:"sessionId"`
	// ResolvedModel 是实际使用的模型 ID（解析结果）。
	ResolvedModel string `json:"resolvedModel,omitempty"`
	TextOnlyModel bool   `json:"textOnlyModel,omitempty"` // resolved session model cannot receive image input
	// ModelFallback 非空表示恢复的会话保存了别的模型，已回退到
	// ResolvedModel（透传 SDK 的 modelFallbackMessage）。
	ModelFallback string `json:"modelFallback,omitempty"`
}

// SetThinkingLevelRequest 修改当前会话 thinking 档位。
type SetThinkingLevelRequest struct {
	SessionID string `json:"sessionId"`
	Level     string `json:"level"`
}

// SetSessionModel switches a session without replacing its history.
type SetSessionModelRequest struct {
	SessionID   string        `json:"sessionId"`
	Model       string        `json:"model"`
	ProjectRoot string        `json:"projectRoot,omitempty"`
	Scope       *SessionScope `json:"scope,omitempty"`
}

type SetSessionModelResponse struct {
	SessionID     string         `json:"sessionId"`
	ResolvedModel string         `json:"resolvedModel"`
	TextOnlyModel bool           `json:"textOnlyModel,omitempty"`
	ModelControls *ModelControls `json:"modelControls,omitempty"`
}

// SetThinkingLevelResponse 是 SDK clamp 后的实际档位。
type SetThinkingLevelResponse struct {
	Level     string   `json:"level"`
	Available []string `json:"available,omitempty"`
}

// CompactSessionRequest 请求 sidecar 调用 Pi SDK 的手动压缩入口。
// 摘要算法、token 预算和 session JSONL 均由 SDK 权威管理。
type CompactSessionRequest struct {
	SessionID          string `json:"sessionId"`
	CustomInstructions string `json:"customInstructions,omitempty"`
}

// CompactionResult 是 Pi SDK 压缩结果的协议投影。
type CompactionResult struct {
	Summary              string `json:"summary"`
	FirstKeptEntryID     string `json:"firstKeptEntryId"`
	TokensBefore         int64  `json:"tokensBefore"`
	EstimatedTokensAfter int64  `json:"estimatedTokensAfter,omitempty"`
	Details              any    `json:"details,omitempty"`
}

// ListSessionsRequest 列出某工作目录下的持久化会话。
type ListSessionsRequest struct {
	Scope       *SessionScope `json:"scope,omitempty"`
	ProjectRoot string        `json:"projectRoot"`
	// Archive: active (default), archived, all.
	Archive        string `json:"archive,omitempty"`
	IncludePreview bool   `json:"includePreview,omitempty"`
}

// SetSessionArchivedRequest changes visibility only, never the SDK transcript.
type SetSessionArchivedRequest struct {
	Scope       *SessionScope `json:"scope,omitempty"`
	ProjectRoot string        `json:"projectRoot"`
	SessionID   string        `json:"sessionId"`
	Archived    bool          `json:"archived"`
}

type GetSessionArchivedRequest struct {
	Scope       *SessionScope `json:"scope,omitempty"`
	ProjectRoot string        `json:"projectRoot"`
	SessionID   string        `json:"sessionId"`
}

type GetSessionArchivedResponse struct {
	Archived  bool    `json:"archived"`
	Pinned    bool    `json:"pinned"`
	Name      string  `json:"name,omitempty"`
	GroupRoot *string `json:"groupRoot,omitempty"`
}

// SessionTopic keeps a snapshot of a selected message without changing Pi history.
type SessionTopic struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Text string `json:"text"`
}

type SessionTopicsRequest struct {
	Scope       *SessionScope `json:"scope,omitempty"`
	ProjectRoot string        `json:"projectRoot"`
	SessionID   string        `json:"sessionId"`
}

type CreateSessionTopicRequest struct {
	Scope       *SessionScope `json:"scope,omitempty"`
	ProjectRoot string        `json:"projectRoot"`
	SessionID   string        `json:"sessionId"`
	Name        string        `json:"name"`
	Text        string        `json:"text"`
}

type DeleteSessionTopicRequest struct {
	Scope       *SessionScope `json:"scope,omitempty"`
	ProjectRoot string        `json:"projectRoot"`
	SessionID   string        `json:"sessionId"`
	TopicID     string        `json:"topicId"`
}

type CreateSessionTopicResponse struct {
	Topic SessionTopic `json:"topic"`
}

type SessionTopicsResponse struct {
	Topics []SessionTopic `json:"topics"`
}

// DeleteSessionMessageRequest identifies one persisted conversation entry.
type DeleteSessionMessageRequest struct {
	Scope       *SessionScope `json:"scope,omitempty"`
	ProjectRoot string        `json:"projectRoot"`
	SessionID   string        `json:"sessionId"`
	EntryID     string        `json:"entryId"`
}

// EditSessionMessageRequest updates a user message only if its visible text
// still matches the value the editor opened with.
type EditSessionMessageRequest struct {
	Scope        *SessionScope `json:"scope,omitempty"`
	ProjectRoot  string        `json:"projectRoot"`
	SessionID    string        `json:"sessionId"`
	EntryID      string        `json:"entryId"`
	ExpectedText string        `json:"expectedText"`
	Text         string        `json:"text"`
}

type SetSessionPinnedRequest struct {
	Scope       *SessionScope `json:"scope,omitempty"`
	ProjectRoot string        `json:"projectRoot"`
	SessionID   string        `json:"sessionId"`
	Pinned      bool          `json:"pinned"`
}

type RenameSessionRequest struct {
	Scope       *SessionScope `json:"scope,omitempty"`
	ProjectRoot string        `json:"projectRoot"`
	SessionID   string        `json:"sessionId"`
	Name        string        `json:"name"`
}

// MoveSessionRequest changes the sidebar project grouping, not the execution directory.
type MoveSessionRequest struct {
	Scope       *SessionScope `json:"scope,omitempty"`
	ProjectRoot string        `json:"projectRoot"`
	SessionID   string        `json:"sessionId"`
	GroupRoot   string        `json:"groupRoot"`
}

// SessionInfo 是会话列表项（对应 SDK SessionManager 的 SessionInfo）。
type SessionInfo struct {
	ID           string `json:"id"`
	Path         string `json:"path"`
	Name         string `json:"name,omitempty"`
	Cwd          string `json:"cwd,omitempty"`
	ModifiedMS   int64  `json:"modifiedMs"`
	MessageCount int    `json:"messageCount"`
	// FirstMessage 是首条用户消息的截断预览（会话列表展示用）。
	FirstMessage string  `json:"firstMessage,omitempty"`
	LastMessage  string  `json:"lastMessage,omitempty"`
	Archived     bool    `json:"archived,omitempty"`
	Pinned       bool    `json:"pinned,omitempty"`
	GroupRoot    *string `json:"groupRoot,omitempty"`
}

// ListSessionsResponse 是会话列表。
type ListSessionsResponse struct {
	Sessions []SessionInfo `json:"sessions"`
}

// History queries read persisted transcripts without constructing an Agent.
type SearchSessionsRequest struct {
	Revision     string        `json:"revision,omitempty"`
	Scope        *SessionScope `json:"scope,omitempty"`
	ProjectRoots []string      `json:"projectRoots"`
	Query        string        `json:"query,omitempty"`
	Archive      string        `json:"archive,omitempty"`
	Offset       int           `json:"offset,omitempty"`
	Limit        int           `json:"limit,omitempty"`
}
type SearchSessionsResponse struct {
	Revision   string        `json:"revision,omitempty"`
	Sessions   []SessionInfo `json:"sessions"`
	Total      int           `json:"total"`
	NextOffset int           `json:"nextOffset"`
}
type ReadSessionRequest struct {
	Scope       *SessionScope `json:"scope,omitempty"`
	ProjectRoot string        `json:"projectRoot"`
	SessionID   string        `json:"sessionId"`
	Offset      int           `json:"offset,omitempty"`
	Limit       int           `json:"limit,omitempty"`
	Revision    string        `json:"revision,omitempty"`
}
type ReadSessionResponse struct {
	Events     []Event `json:"events"`
	Revision   string  `json:"revision"`
	NextOffset int     `json:"nextOffset"`
	Total      int     `json:"total"`
}

// ReadRunResult reads assistant text by durable receipt entry IDs, never by
// replay display IDs or "the last answer" in a shared context.
type ReadRunResultRequest struct {
	ProjectRoot string       `json:"projectRoot"`
	Scope       SessionScope `json:"scope"`
	SessionID   string       `json:"sessionId"`
	RunID       string       `json:"runId"`
	Offset      int          `json:"offset,omitempty"`
	Limit       int          `json:"limit,omitempty"`
	// TextOffset continues the entry at Offset from this UTF-16 position.
	// Only valid with Chunked, which lets one entry larger than the page
	// budget arrive in bounded parts instead of failing the whole page.
	TextOffset int  `json:"textOffset,omitempty"`
	Chunked    bool `json:"chunked,omitempty"`
}
type RunResultMessage struct {
	EntryID string `json:"entryId"`
	Text    string `json:"text"`
	// TextOffset is where Text starts inside the entry (UTF-16 units);
	// Partial means more of this entry follows at NextTextOffset.
	TextOffset int  `json:"textOffset,omitempty"`
	Partial    bool `json:"partial,omitempty"`
}
type ReadRunResultResponse struct {
	SessionID  string             `json:"sessionId"`
	RunID      string             `json:"runId"`
	State      string             `json:"state"`
	Messages   []RunResultMessage `json:"messages"`
	Total      int                `json:"total"`
	NextOffset int                `json:"nextOffset"`
	// NextTextOffset is non-zero only when the last message is Partial.
	NextTextOffset int `json:"nextTextOffset,omitempty"`
}

// Team tools carry commands only. The host derives team/group/actor from the
// authenticated native session and Run; those identities are not tool args.
type GroupGoalTaskSpec struct {
	Bot  string `json:"bot"`
	Task string `json:"task"`
}
type GroupGoalStageSpec struct {
	Title      string              `json:"title"`
	Acceptance string              `json:"acceptance"`
	Tasks      []GroupGoalTaskSpec `json:"tasks"`
}
type GroupGoalCommand struct {
	Action      string               `json:"action"`
	RequestID   string               `json:"requestId,omitempty"`
	GoalID      string               `json:"goalId,omitempty"`
	Revision    int64                `json:"revision,omitempty"`
	Title       string               `json:"title,omitempty"`
	Objective   string               `json:"objective,omitempty"`
	Acceptance  string               `json:"acceptance,omitempty"`
	Constraints []string             `json:"constraints,omitempty"`
	Stages      []GroupGoalStageSpec `json:"stages,omitempty"`
	Evidence    string               `json:"evidence,omitempty"`
	Summary     string               `json:"summary,omitempty"`
	Reason      string               `json:"reason,omitempty"`
}

// Handoff selectors never supply caller identity. BatchID identifies the
// source turn whose children are being read; the host authorizes that binding.
type GroupHandoffCommand struct {
	Action    string `json:"action"`
	RequestID string `json:"requestId,omitempty"`
	Target    string `json:"target,omitempty"`
	Message   string `json:"message,omitempty"`
	HandoffID string `json:"handoffId,omitempty"`
	BatchID   string `json:"batchId,omitempty"`
	Reason    string `json:"reason,omitempty"`
	Offset    int    `json:"offset,omitempty"`
	Limit     int    `json:"limit,omitempty"`
}

// TeamBotCommand is carried over authenticated native team RPC for DS-Bot
// roster management (create_bot, update_bot, stop_bot). Caller identity comes
// exclusively from the live Run on the Go Host.
type TeamBotCommand struct {
	Action       string  `json:"action"`
	RequestID    string  `json:"requestId,omitempty"`
	BotID        string  `json:"botId,omitempty"`
	Name         string  `json:"name,omitempty"`
	RoleTitle    *string `json:"roleTitle,omitempty"`
	Instructions *string `json:"instructions,omitempty"`
	Model        *string `json:"model,omitempty"`

	AvatarShape *string `json:"avatarShape,omitempty"`
	AvatarColor *string `json:"avatarColor,omitempty"`
	SectionID   *string `json:"sectionId,omitempty"`
	Reason      string  `json:"reason,omitempty"`
}

// TeamMessageCommand sends a durable direct Bot-to-Bot message/task.
type TeamMessageCommand struct {
	RequestID string `json:"requestId,omitempty"`
	To        string `json:"to"`
	Message   string `json:"message"`
	ReplyTo   string `json:"replyTo,omitempty"` // me | user
}

// TeamGroupCommand manages or interacts with group chats from a Bot session.
type TeamGroupCommand struct {
	Action    string   `json:"action"` // create | update | delete | post | read
	RequestID string   `json:"requestId,omitempty"`
	GroupID   string   `json:"groupId,omitempty"`
	Name      *string  `json:"name,omitempty"`
	Admin     *string  `json:"admin,omitempty"`
	Members   []string `json:"members,omitempty"`
	Mode      *string  `json:"mode,omitempty"` // admin | everyone
	Notice    *string  `json:"notice,omitempty"`

	Message string `json:"message,omitempty"`
	Limit   int    `json:"limit,omitempty"`
}

// TeamSecretCommand requests a user secret card or lists secret metadata.
type TeamSecretCommand struct {
	Action  string `json:"action"` // list | request
	Name    string `json:"name,omitempty"`
	Purpose string `json:"purpose,omitempty"`
}

// CloseSessionRequest 释放一个会话（停止流、释放 SDK 资源）。
type CloseSessionRequest struct {
	SessionID string `json:"sessionId"`
}

// DeleteSessionRequest 删除一个持久化会话（文件 + 内存；IT-2）。
type DeleteSessionRequest struct {
	Scope       *SessionScope `json:"scope,omitempty"`
	SessionID   string        `json:"sessionId"`
	ProjectRoot string        `json:"projectRoot,omitempty"`
}

// 权限组（R-M2.1）。

// ResolvePermissionRequest 裁决一条 permission-request。
type ResolvePermissionRequest struct {
	SessionID string `json:"sessionId"`
	RequestID string `json:"requestId"`
	Allow     bool   `json:"allow"`
	Reason    string `json:"reason,omitempty"`
}

// 渠道组（R-M1.3，向后兼容扩展：新增方法不递增协议版本）。

// VaultAccess carries the host-resolved active Obsidian vault policy for a session.
type VaultAccess struct {
	Enabled      bool     `json:"enabled"`
	ActiveRoot   string   `json:"activeRoot,omitempty"`
	DisplayName  string   `json:"displayName,omitempty"`
	AllowedRoots []string `json:"allowedRoots,omitempty"`
	AllowWrites  bool     `json:"allowWrites,omitempty"`
	InboxPath    string   `json:"inboxPath,omitempty"`
}

// VaultUserContext carries the user's current reading focus & optional selection quote for one prompt turn.
type VaultUserContext struct {
	VaultName    string `json:"vaultName"`
	RootPath     string `json:"rootPath"`
	Kind         string `json:"kind"` // "file" | "folder"
	RelativePath string `json:"relativePath"`
	Source       string `json:"source,omitempty"` // "user" | "agent"
	Quote        string `json:"quote,omitempty"`  // ≤ 2000 chars selection quote
}

// SkillUsageStats aggregates skill activations across recent sessions.
type SkillUsageStats struct {
	Count      int   `json:"count"`
	LastUsedAt int64 `json:"lastUsedAt,omitempty"`
}

// SkillInfo 是 Skill 项（统一能力中心）。
type SkillInfo struct {
	ID          string `json:"id,omitempty"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Source："global" | "project" | "default"。
	Source       string           `json:"source"`
	Path         string           `json:"path"`
	Enabled      bool             `json:"enabled,omitempty"`
	Version      string           `json:"version,omitempty"`
	Group        string           `json:"group,omitempty"`
	IsDefault    bool             `json:"isDefault,omitempty"`
	IsCore       bool             `json:"isCore,omitempty"`
	ImportSource string           `json:"importSource,omitempty"`
	HasUpdate    bool             `json:"hasUpdate,omitempty"`
	Usage        *SkillUsageStats `json:"usage,omitempty"`
}

type DeleteSkillRequest struct {
	ProjectRoot string `json:"projectRoot"`
	ID          string `json:"id"`
	Scope       string `json:"scope"`
}

type SkillFileEntry struct {
	RelativePath string `json:"relativePath"`
	Name         string `json:"name"`
	IsDir        bool   `json:"isDir"`
	Size         int64  `json:"size,omitempty"`
	IsText       bool   `json:"isText,omitempty"`
}

type ListSkillFilesRequest struct {
	ProjectRoot string `json:"projectRoot"`
	ID          string `json:"id"`
	Scope       string `json:"scope"`
}

type ListSkillFilesResponse struct {
	Files []SkillFileEntry `json:"files"`
}

type ReadSkillFileRequest struct {
	ProjectRoot  string `json:"projectRoot"`
	ID           string `json:"id"`
	Scope        string `json:"scope"`
	RelativePath string `json:"relativePath"`
}

type ReadSkillFileResponse struct {
	RelativePath string `json:"relativePath"`
	Content      string `json:"content"`
	IsText       bool   `json:"isText"`
	Size         int64  `json:"size"`
	Revision     string `json:"revision"`
}

type WriteSkillFileRequest struct {
	ProjectRoot  string `json:"projectRoot"`
	ID           string `json:"id"`
	Scope        string `json:"scope"`
	RelativePath string `json:"relativePath"`
	Content      string `json:"content"`
	Revision     string `json:"revision,omitempty"`
}

type WriteSkillFileResponse struct {
	Revision string `json:"revision"`
}

type CreateSkillEntryRequest struct {
	ProjectRoot  string `json:"projectRoot"`
	ID           string `json:"id"`
	Scope        string `json:"scope"`
	RelativePath string `json:"relativePath"`
	IsDir        bool   `json:"isDir,omitempty"`
	Content      string `json:"content,omitempty"`
}

type DeleteSkillEntryRequest struct {
	ProjectRoot  string `json:"projectRoot"`
	ID           string `json:"id"`
	Scope        string `json:"scope"`
	RelativePath string `json:"relativePath"`
}

type RenameSkillEntryRequest struct {
	ProjectRoot string `json:"projectRoot"`
	ID          string `json:"id"`
	Scope       string `json:"scope"`
	FromPath    string `json:"fromPath"`
	ToPath      string `json:"toPath"`
}

type ListOtherWorkspaceSkillsRequest struct {
	ProjectRoot string   `json:"projectRoot"`
	OtherRoots  []string `json:"otherRoots"`
}

type WorkspaceSkillCandidate struct {
	WorkspaceRoot string    `json:"workspaceRoot"`
	Skill         SkillInfo `json:"skill"`
}

type ListOtherWorkspaceSkillsResponse struct {
	Candidates []WorkspaceSkillCandidate `json:"candidates"`
}

type BatchImportSkillsRequest struct {
	TargetProjectRoot string `json:"targetProjectRoot"`
	TargetScope       string `json:"targetScope"` // "global" | "project"
	Items             []struct {
		SourcePath string `json:"sourcePath"`
		Slug       string `json:"slug"`
	} `json:"items"`
}

type BatchImportSkillsResponse struct {
	Imported []SkillInfo `json:"imported"`
	Errors   []string    `json:"errors,omitempty"`
}

type UpdateSkillFromSourceRequest struct {
	ProjectRoot string `json:"projectRoot"`
	ID          string `json:"id"`
	Scope       string `json:"scope"`
}

type UpdateSkillFromSourceResponse struct {
	Skill   SkillInfo `json:"skill"`
	Updated bool      `json:"updated"`
}

type GetSkillUsageRequest struct {
	ProjectRoot string `json:"projectRoot,omitempty"`
}

type GetSkillUsageResponse struct {
	Usage map[string]SkillUsageStats `json:"usage"`
}

type SkillActivation struct {
	Slug      string `json:"slug"`
	Source    string `json:"source"` // "explicit" | "read"
	Path      string `json:"path,omitempty"`
	Timestamp int64  `json:"timestamp"`
}

// InstallSkillRequest 请求 sidecar 安装本地目录或直接 SKILL.md URL。
type InstallSkillRequest struct {
	ProjectRoot string `json:"projectRoot"`
	Source      string `json:"source"`
	Scope       string `json:"scope"` // global | project
}

// InstallSkillResponse 是安装后的 Skill 投影。
type InstallSkillResponse struct {
	Skill SkillInfo `json:"skill"`
}

// SetSkillEnabledRequest 切换已安装 Skill 的加载状态。
type SetSkillEnabledRequest struct {
	ProjectRoot string `json:"projectRoot"`
	ID          string `json:"id"`
	Scope       string `json:"scope"`
	Enabled     bool   `json:"enabled"`
}

// SkillDocumentRequest identifies a skill within the selected resource root.
type SkillDocumentRequest struct {
	ProjectRoot string `json:"projectRoot"`
	ID          string `json:"id"`
	Scope       string `json:"scope"`
}

// SkillDocument retains a revision so external edits cannot be silently overwritten.
type SkillDocument struct {
	Skill    SkillInfo `json:"skill"`
	Content  string    `json:"content"`
	Revision string    `json:"revision"`
}

type SaveSkillRequest struct {
	ProjectRoot string `json:"projectRoot"`
	ID          string `json:"id"` // empty creates a new skill from name
	Scope       string `json:"scope"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Content     string `json:"content"`
	Revision    string `json:"revision"` // required for edits
}

// ListSkillsResponse 是 Skills 列表。
type ListSkillsResponse struct {
	Skills []SkillInfo `json:"skills"`
}

// ImportMessage 是迁移导入的一条旧会话消息。
type ImportMessage struct {
	Role     string `json:"role"` // user | assistant
	Text     string `json:"text"`
	Thinking string `json:"thinking,omitempty"`
	TS       int64  `json:"ts,omitempty"` // Unix 毫秒
}

// ImportSessionRequest 把旧会话消息导入为 SDK 会话文件。
type ImportSessionRequest struct {
	SourceID    string          `json:"sourceId,omitempty"`
	ProjectRoot string          `json:"projectRoot"`
	Messages    []ImportMessage `json:"messages"`
}

// OAuthMeta 是 MCP OAuth 的非敏感元数据。client secret、token 与
// code verifier 不进入配置文件，后续由 sidecar 的 secret store 保存。
type OAuthMeta struct {
	ClientID             string   `json:"clientId,omitempty"`
	AuthorizeURL         string   `json:"authorizeUrl,omitempty"`
	TokenURL             string   `json:"tokenUrl,omitempty"`
	RegisterURL          string   `json:"registerUrl,omitempty"`
	Scopes               []string `json:"scopes,omitempty"`
	ClientSecretRequired bool     `json:"clientSecretRequired,omitempty"`
}

// McpOAuthMeta is kept as an alias for compatibility with PP-10 callers.
type McpOAuthMeta = OAuthMeta

// McpTestResult records the last fail-closed validation result for an MCP server.
type McpTestResult struct {
	Success   bool   `json:"success"`
	Message   string `json:"message,omitempty"`
	Timestamp int64  `json:"timestamp"`
}

// McpCredentialMeta carries strictly non-secret metadata referencing a Go mygo.Secrets entry.
type McpCredentialMeta struct {
	Kind        string `json:"kind"` // "header" | "env" | "oauth"
	HeaderName  string `json:"headerName,omitempty"`
	EnvName     string `json:"envName,omitempty"`
	ValuePrefix string `json:"valuePrefix,omitempty"`
	HasSecret   bool   `json:"hasSecret"`
}

// McpServerConfig 是 MCP server 定义（写侧，R-M3.4/PP-10）。
type McpServerConfig struct {
	Description    string             `json:"description,omitempty"`
	Name           string             `json:"name"`
	Type           string             `json:"type,omitempty"` // stdio | http
	Command        string             `json:"command,omitempty"`
	URL            string             `json:"url,omitempty"`
	Args           []string           `json:"args,omitempty"`
	Env            map[string]string  `json:"env,omitempty"`
	Headers        map[string]string  `json:"headers,omitempty"`
	Cwd            string             `json:"cwd,omitempty"`
	OAuth          *OAuthMeta         `json:"oauth,omitempty"`
	Disabled       bool               `json:"disabled,omitempty"`
	TimeoutSec     int                `json:"timeoutSec,omitempty"`
	Required       *bool              `json:"required,omitempty"`
	LastTestResult *McpTestResult     `json:"lastTestResult,omitempty"`
	CredentialRef  *McpCredentialMeta `json:"credentialRef,omitempty"`
}

// McpServerInfo 是 MCP server 状态（统一能力中心）。
type McpServerInfo struct {
	Name           string         `json:"name"`
	Status         string         `json:"status"` // ok | error | disabled
	Error          string         `json:"error,omitempty"`
	NeedsAuth      bool           `json:"needsAuth,omitempty"`
	LastTestResult *McpTestResult `json:"lastTestResult,omitempty"`
	Tools          []struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	} `json:"tools"`
	// Config 是原始定义（读回/启停切换用；连接失败时也有）。
	Config *McpServerConfigData `json:"config,omitempty"`
}

// McpServerConfigData 是 server 定义的数据面（McpServerConfig 去 name）。
type McpServerConfigData struct {
	Description    string             `json:"description,omitempty"`
	Type           string             `json:"type,omitempty"` // stdio | http
	Command        string             `json:"command,omitempty"`
	URL            string             `json:"url,omitempty"`
	Args           []string           `json:"args,omitempty"`
	Env            map[string]string  `json:"env,omitempty"`
	Headers        map[string]string  `json:"headers,omitempty"`
	Cwd            string             `json:"cwd,omitempty"`
	OAuth          *OAuthMeta         `json:"oauth,omitempty"`
	Disabled       bool               `json:"disabled,omitempty"`
	TimeoutSec     int                `json:"timeoutSec,omitempty"`
	Required       *bool              `json:"required,omitempty"`
	LastTestResult *McpTestResult     `json:"lastTestResult,omitempty"`
	CredentialRef  *McpCredentialMeta `json:"credentialRef,omitempty"`
}

type ValidateMCPServerRequest struct {
	Server McpServerConfig `json:"server"`
}

type ValidateMCPServerResponse struct {
	Result McpTestResult `json:"result"`
	Tools  []struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	} `json:"tools,omitempty"`
	NeedsAuth bool `json:"needsAuth,omitempty"`
}

type UpsertMCPServerRequest struct {
	Server   McpServerConfig `json:"server"`
	Validate bool            `json:"validate,omitempty"`
}

type UpsertMCPServerResponse struct {
	Server McpServerInfo `json:"server"`
}

type SetMCPEnabledRequest struct {
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
}

type SetMCPEnabledResponse struct {
	Server McpServerInfo `json:"server"`
}

type DeleteMCPServerRequest struct {
	Name string `json:"name"`
}

type RefreshMCPServersRequest struct {
	Names []string `json:"names,omitempty"`
}

type RefreshMCPServersResponse struct {
	Servers []McpServerInfo `json:"servers"`
}

type CLIIntegrationStatus struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Command       string `json:"command"`
	Installed     bool   `json:"installed"`
	Authenticated bool   `json:"authenticated"`
	Enabled       bool   `json:"enabled"`
	Version       string `json:"version,omitempty"`
	Detail        string `json:"detail,omitempty"`
}

type ListCLIIntegrationsRequest struct {
	ProjectRoot string `json:"projectRoot,omitempty"`
}

type ListCLIIntegrationsResponse struct {
	Items []CLIIntegrationStatus `json:"items"`
}

type SetCLIIntegrationEnabledRequest struct {
	ProjectRoot string `json:"projectRoot,omitempty"`
	ID          string `json:"id"`
	Enabled     bool   `json:"enabled"`
}

type IntegrationCatalogItem struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Category    string          `json:"category"`
	Description string          `json:"description"`
	DocsURL     string          `json:"docsUrl,omitempty"`
	Template    McpServerConfig `json:"template"`
}

type ListIntegrationCatalogResponse struct {
	Items []IntegrationCatalogItem `json:"items"`
}

// ListMCPServersResponse 是 MCP server 状态列表。
type ListMCPServersResponse struct {
	Servers []McpServerInfo `json:"servers"`
}

// ConnectMCPServerRequest identifies the server the user chose to connect interactively.
type ConnectMCPServerRequest struct {
	Name string `json:"name"`
}

// ModelInfo 是可用模型项（渠道页列表）。
type ModelInfo struct {
	// ID 是全限定 "provider/model"。
	ID       string `json:"id"`
	Provider string `json:"provider"`
	Name     string `json:"name"`
	// Source 仅表示来自用户配置的 models.json。
	Source         string   `json:"source"`
	ThinkingLevels []string `json:"thinkingLevels,omitempty"`
	ContextWindow  int      `json:"contextWindow,omitempty"`
}

// ListModelsResponse 是可用模型列表。
type ListModelsResponse struct {
	Subscriptions []SubscriptionInfo  `json:"subscriptions,omitempty"`
	Models        []ModelInfo         `json:"models"`
	Presets       []ProviderPreset    `json:"presets,omitempty"`
	Providers     []ModelProviderInfo `json:"providers,omitempty"`
}

// SubscriptionInfo contains public account status only; credentials stay in sidecar.
type SubscriptionInfo struct {
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	LoggedIn bool              `json:"loggedIn"`
	Models   []ConfiguredModel `json:"models"`
}

type SubscriptionAuthRequest struct {
	LoginMethod string `json:"loginMethod,omitempty"` // browser | device_code | interactive; omitted lets SDK prompt
	Action      string `json:"action"`                // start | status | answer | cancel | logout
	ProviderID  string `json:"providerId"`
	FlowID      string `json:"flowId,omitempty"`
	PromptID    string `json:"promptId,omitempty"`
	Answer      string `json:"answer,omitempty"`
}

type SubscriptionAuthResponse struct {
	ProviderID    string        `json:"providerId"`
	FlowID        string        `json:"flowId,omitempty"`
	Status        string        `json:"status"` // pending | success | cancelled | error | logged-out
	Message       string        `json:"message,omitempty"`
	URL           string        `json:"url,omitempty"`
	UserCode      string        `json:"userCode,omitempty"`
	PromptID      string        `json:"promptId,omitempty"`
	PromptType    string        `json:"promptType,omitempty"`
	PromptMessage string        `json:"promptMessage,omitempty"`
	Options       []PresetModel `json:"options,omitempty"`
}

// ProviderPreset 是 sidecar 提供的厂商目录；配置前不会进入可用模型列表。
type ProviderPreset struct {
	ID      string        `json:"id"`
	Name    string        `json:"name"`
	BaseURL string        `json:"baseUrl"`
	API     string        `json:"api"`
	Models  []PresetModel `json:"models"`
}

type PresetModel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ModelProviderInfo 仅回传配置元信息，绝不回传密钥。
type ModelProviderInfo struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	BaseURL   string            `json:"baseUrl"`
	API       string            `json:"api"`
	PresetID  string            `json:"presetId,omitempty"`
	HasAPIKey bool              `json:"hasApiKey"`
	Models    []ConfiguredModel `json:"models,omitempty"`
}

type ConfiguredModel struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	Source  string `json:"source,omitempty"` // preset | fetched | manual
}

// InspectProviderRequest tests or fetches using an unsaved draft. Empty APIKey
// reuses the saved credential only for the same origin; no configuration is written.
type InspectProviderRequest struct {
	Operation  string `json:"operation"` // test | fetch
	ProviderID string `json:"providerId"`
	PresetID   string `json:"presetId,omitempty"`
	BaseURL    string `json:"baseUrl"`
	API        string `json:"api,omitempty"`
	APIKey     string `json:"apiKey,omitempty"`
	APIKeyEnv  string `json:"apiKeyEnv,omitempty"`
	ModelID    string `json:"modelId,omitempty"`
}
type InspectProviderResponse struct {
	Message string        `json:"message"`
	Models  []PresetModel `json:"models,omitempty"`
}

// SetModelsConfigRequest 保存厂商预设或自定义模型。省略 APIKey 保留已有
// 凭据；APIKey 与旧版 APIKeyEnv 互斥。密钥仅写入受限的本地配置文件。
type SetModelsConfigRequest struct {
	Models *[]ConfiguredModel `json:"models,omitempty"` // authoritative draft; omitted preserves legacy save behavior
	// Empty Action saves configuration; select-models changes new-session
	// choices; delete-provider removes local configuration without ending sessions.
	Action          string    `json:"action,omitempty"`
	EnabledModelIDs *[]string `json:"enabledModelIds,omitempty"`
	ProviderID      string    `json:"providerId"`
	ProviderName    string    `json:"providerName,omitempty"`
	BaseURL         string    `json:"baseUrl"`
	API             string    `json:"api,omitempty"`
	APIKeyEnv       string    `json:"apiKeyEnv,omitempty"`
	APIKey          string    `json:"apiKey,omitempty"`
	PresetID        string    `json:"presetId,omitempty"`
	ModelID         string    `json:"modelId,omitempty"`
	ModelName       string    `json:"modelName,omitempty"`
}

// 记忆组（PP-01，additive 扩展：新增方法不递增协议版本）。
// 格式规范见 docs/memory-format.md（v1 冻结）。

// MemoryPreferences applies to the existing global/project memory scopes.
// Limits are UTF-16 code units, advisory for writes; existing content is retained.
type MemoryPreferences struct {
	AutoUpdateProject bool `json:"autoUpdateProject"`
	AutoRecall        bool `json:"autoRecall"`
	GlobalLimit       int  `json:"globalLimit"`
	ProjectLimit      int  `json:"projectLimit"`
}

const (
	MemoryLimitMin = 1000
	MemoryLimitMax = 200000
)

// MemoryFile 是一个记忆文件（全局或项目）。
type MemoryFile struct {
	Budget int    `json:"budget,omitempty"` // Effective configured limit; zero for unbounded topics.
	Scope  string `json:"scope"`            // "global" | "project"
	Name   string `json:"name"`             // 文件名，如 "user_profile.md"、"MEMORY.md"
	// Chars 是当前字符数（预算提示用）。
	Chars int    `json:"chars"`
	Rev   string `json:"rev,omitempty"` // 内容哈希，乐观并发用
}

// ListMemoryRequest 列出记忆文件（全局 + 指定项目根）。
type ListMemoryRequest struct {
	Context     *MemoryContext `json:"context,omitempty"`
	ProjectRoot string         `json:"projectRoot"`
}

type ListMemoryResponse struct {
	Files []MemoryFile `json:"files"`
}

// ReadMemoryRequest 读一个记忆文件（含历史版本列表）。
// ProjectRoot 空 = 全局层；Version 非空时读该历史快照（只读）。
type ReadMemoryRequest struct {
	Context     *MemoryContext `json:"context,omitempty"`
	ProjectRoot string         `json:"projectRoot,omitempty"`
	Name        string         `json:"name"`
	Version     string         `json:"version,omitempty"`
}

type ReadMemoryResponse struct {
	Content  string   `json:"content"`
	Rev      string   `json:"rev"`
	Versions []string `json:"versions,omitempty"` // 历史快照文件名（新→旧）
}

// WriteMemoryRequest 写一个记忆文件；Rev 非空且不匹配当前内容
// 哈希时返回冲突错误（UI 提供覆盖选项 = 忽略 Rev 重写）。
type WriteMemoryRequest struct {
	Context     *MemoryContext `json:"context,omitempty"`
	CreateOnly  bool           `json:"createOnly,omitempty"` // reject an existing file, even without Rev
	ProjectRoot string         `json:"projectRoot,omitempty"`
	Name        string         `json:"name"`
	Content     string         `json:"content"`
	Rev         string         `json:"rev,omitempty"`
}

type WriteMemoryResponse struct {
	Rev   string `json:"rev"`
	Chars int    `json:"chars"`
	// Warn 是预算/规范警告（超限、索引行超长等），不阻断写入。
	Warn string `json:"warn,omitempty"`
}

// ArchiveMemoryRequest 把项目专题文件移入 archive/ 并从索引移除入口。
type ArchiveMemoryRequest struct {
	Context     *MemoryContext `json:"context,omitempty"`
	ProjectRoot string         `json:"projectRoot"`
	Name        string         `json:"name"`
}

// MemoryContext fixes the Bot namespace independently of the selected memory
// layer (an empty request ProjectRoot still selects that Bot's global layer).
type MemoryContext struct {
	ProjectRoot string       `json:"projectRoot"`
	Scope       SessionScope `json:"scope"`
}

// AskUser 组（PP-02，additive 扩展）：Agent 经 ask_user 工具向用户
// 发起结构化选择题；与权限确认同构（事件请求 + RPC 裁决）。

// QuestionOption 是一个选项。
type QuestionOption struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// Question 是一道题（首版 single/multi 两种）。
type Question struct {
	Question    string           `json:"question"`
	Header      string           `json:"header,omitempty"`
	MultiSelect bool             `json:"multiSelect,omitempty"`
	Options     []QuestionOption `json:"options"`
}

// ResolveQuestionRequest 提交用户选择（QuestionID 配对事件）。
// Answers：键为题目原文，值为选项 label（多选逗号连接）。
type ResolveQuestionRequest struct {
	SessionID  string            `json:"sessionId"`
	QuestionID string            `json:"questionId"`
	Answers    map[string]string `json:"answers"`
}

// ErrCodeRunNotActive is returned by steerSession when the target run is no longer active.
const ErrCodeRunNotActive = "run_not_active"

// SteerSessionRequest injects a live steering message into an active run (Plan 05).
type SteerSessionRequest struct {
	SessionID    string               `json:"sessionId"`
	RunID        string               `json:"runId,omitempty"`
	Text         string               `json:"text"`
	Quote        string               `json:"quote,omitempty"`
	Images       []PromptImage        `json:"images,omitempty"`
	Presentation *MessagePresentation `json:"presentation,omitempty"`
}

// SteerSessionResponse reports whether steerSession was accepted by the live run.
type SteerSessionResponse struct {
	Accepted bool   `json:"accepted"`
	Code     string `json:"code,omitempty"`
}

// ---------------------------------------------------------------------------
// 流式组 RPC
// ---------------------------------------------------------------------------

// PromptImage carries image bytes separately from prompt text.
type PromptImage struct {
	Name     string `json:"name,omitempty"`
	MimeType string `json:"mimeType"`
	Data     string `json:"data"` // base64
}

// MessagePresentation records the user's draft and attachment details separately
// from the expanded content sent to the model.
type MessagePresentation struct {
	AutomationName   string           `json:"automationName,omitempty"`
	AutomationSource bool             `json:"automationSource,omitempty"`
	Text             string           `json:"text"`
	Attachments      []TextAttachment `json:"attachments"`
	ImageNames       []string         `json:"imageNames,omitempty"`
	ImageWorkspace   []bool           `json:"imageWorkspace,omitempty"`
}

type TextAttachment struct {
	Name      string `json:"name"`
	Content   string `json:"content"`
	Workspace bool   `json:"workspace,omitempty"`
}

// PromptRequest 向会话发送一条用户消息。
// AutomationGrant is a host-approved, immutable per-run capability snapshot.
// Nil on a prompt means an interactive run; an empty grant means unattended read-only.
type AutomationGrant struct {
	TaskID          string   `json:"taskId"`
	Roots           []string `json:"roots"`
	Tools           []string `json:"tools"`
	Shell           bool     `json:"shell"`
	BrowserSites    []string `json:"browserSites"`
	MCPTools        []string `json:"mcpTools"`
	CalendarTargets []string `json:"calendarTargets"`
}

type PromptRequest struct {
	RetryEntryID  string           `json:"retryEntryId,omitempty"` // Original SDK user entry for a new attempt.
	ThinkingLevel string           `json:"thinkingLevel,omitempty"`
	ServiceTier   string           `json:"serviceTier,omitempty"`
	Automation    *AutomationGrant `json:"automation,omitempty"`
	// RolePurpose is an explicit user choice; empty means general. Never inferred from a name.
	RolePurpose string `json:"rolePurpose,omitempty"` // "" | coding | research | writing | planning
	// RunID is supplied before dispatch so early events can be routed safely.
	RunID           string               `json:"runId,omitempty"`
	SessionID       string               `json:"sessionId"`
	Text            string               `json:"text"`
	Quote           string               `json:"quote,omitempty"`
	Images          []PromptImage        `json:"images,omitempty"`
	Presentation    *MessagePresentation `json:"presentation,omitempty"`
	PlanningContext string               `json:"planningContext,omitempty"`
	VaultContext    *VaultUserContext    `json:"vaultContext,omitempty"`
	BrowserContext  *BrowserUserContext  `json:"browserContext,omitempty"`
	SkillMentions   []string             `json:"skillMentions,omitempty"`
}

// AbortRequest 停止会话当前回合（Agent 跑到一半的「停止」按钮）。
// 已产生的部分输出保留；随后推送 agent-end。
type AbortRequest struct {
	SessionID string `json:"sessionId"`
	RunID     string `json:"runId,omitempty"`
}

// RunStatusRequest queries scoped durable receipts without opening an Agent.
type RunStatusRequest struct {
	ProjectRoot string       `json:"projectRoot"`
	Scope       SessionScope `json:"scope"`
	SessionID   string       `json:"sessionId"`
	RunID       string       `json:"runId"`
}

type RunStatusResponse struct {
	SessionID string `json:"sessionId"`
	RunID     string `json:"runId"`
	// unknown and accepted are not proof that work stopped or can be replayed.
	State        string                 `json:"state"`
	Error        string                 `json:"error,omitempty"`
	Messages     []RunMessageRef        `json:"messages,omitempty"`
	Capabilities *ExecutionCapabilities `json:"capabilities,omitempty"`
}

// QuiesceRun fences late dispatch and closes only this scoped session. An
// acknowledged close does not establish the outcome of prior external effects.
type QuiesceRunRequest = RunStatusRequest
type QuiesceRunResponse struct {
	RunStatusResponse
	Quiesced bool `json:"quiesced"`
}

// RunMessageRef refers to an entry in the SDK-owned transcript, not a UI ID.
type RunMessageRef struct {
	EntryID string              `json:"entryId"`
	Role    string              `json:"role"`
	Usage   *UsageEvidence      `json:"usage,omitempty"`
	Tool    *ToolResultEvidence `json:"tool,omitempty"`
}

// ---------------------------------------------------------------------------
// RPC 信封（JSON-RPC 2.0）
// ---------------------------------------------------------------------------

// Request 是主进程 → sidecar 的 RPC 请求。
// CancelRequest is a connection-local notification targeting an in-flight RPC.
type CancelRequest struct {
	ID int64 `json:"id"`
}

type Request struct {
	JSONRPC string `json:"jsonrpc"` // 固定 "2.0"
	ID      int64  `json:"id"`
	Method  string `json:"method"` // 正向 RPC 由 sidecar/src/rpc/index.ts 的 buildRouteTable 注册。
	Params  any    `json:"params,omitempty"`
}

// Error 是 JSON-RPC 错误对象。
type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Response 是 sidecar → 主进程的 RPC 响应。
type Response struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int64  `json:"id"`
	Result  any    `json:"result,omitempty"`
	Error   *Error `json:"error,omitempty"`
}

// Notification 是 sidecar → 主进程的单向通知。v1 只用
// method="event"，params 为 Event。
type Notification struct {
	JSONRPC string `json:"jsonrpc"`
	Method  string `json:"method"` // 固定 "event"
	Params  Event  `json:"params"`
}

// ---------------------------------------------------------------------------
// 事件面（v1，对齐 Pi SDK AgentEvent 的完整映射）
// ---------------------------------------------------------------------------

// 事件类型常量。
const (
	EventMemoryChanged    = "memory-changed"
	EventPlanningChanged  = "planning-changed"
	EventResourcesChanged = "resources-changed"

	// 消息组：message-start → message-delta* → message-end。
	// 一条消息（user 或 assistant）的完整生命周期；MessageID 配对。
	// 权限组：工具执行前的确认请求（RequestID 配对）。
	EventPermissionRequest = "permission-request"

	// AskUser 组（PP-02）：ask_user 工具挂起等待用户选择
	// （QuestionID 配对 resolveQuestion）。
	EventQuestionRequest = "question-request"

	EventMessageStart = "message-start"
	EventMessageDelta = "message-delta"
	EventMessageEnd   = "message-end"
	// 思考组：thinking-delta 是推理文本增量（产品上可折叠显示）。
	EventThinkingDelta = "thinking-delta"
	// 工具组：tool-start → tool-update* → tool-end。
	EventToolStart  = "tool-start"
	EventToolUpdate = "tool-update"
	EventToolEnd    = "tool-end"
	// 回合组：agent-start / agent-end 界定一次 prompt 的完整回合；
	// agent-end 后会有下一轮 message-start（多轮工具调用）或
	// 会话空闲。WillRetry 为 true 表示自动重试中，不是终态。
	EventAgentStart = "agent-start"
	EventAgentEnd   = "agent-end"
	// 队列组：queue-update 报告 steering（插队）与 followUp（排队）
	// 消息数（AskUser/追问场景）。
	EventQueueUpdate = "queue-update"
	// SessionEnd settles the run. Session metadata can change independently.
	EventSessionEnd          = "session-end"
	EventSessionTitleChanged = "session-title-changed"
	// 压缩组（PP-11）：SDK 原生手动/自动 compaction 生命周期。
	EventCompactionStart      = "compaction-start"
	EventCompactionEnd        = "compaction-end"
	EventThinkingLevelChanged = "thinking-level-changed"

	// EventCollaborationWaiting reports that the parent run is waiting at
	// agent_before_settle for pending child collaborations to converge.
	EventCollaborationWaiting = "collaboration-waiting"

	// EventSkillActivated reports explicit or implicit Skill activations during a turn.
	EventSkillActivated = "skill-activated"
)

// Delegation 委派状态机（PP-06）。
const (
	DelegationPending     = "pending"     // 排队（并发池满）
	DelegationRunning     = "running"     // 子会话执行中
	DelegationCompleted   = "completed"   // 正常完成
	DelegationFailed      = "failed"      // 子会话错误结束
	DelegationStopped     = "stopped"     // 手动停止
	DelegationInterrupted = "interrupted" // sidecar 重启对账标记
)

// DelegationInfo 是一次协作子 Agent 委派的元数据（registry 持久化 +
// delegation-update 事件载荷）。ID 形如 dlg-<rand>。
type DelegationInfo struct {
	// ID 委派标识。
	ID string `json:"id"`
	// ParentID 父会话 id。
	ParentID string `json:"parentId"`
	// SessionID 子会话 id（spawn 后写入）。
	SessionID string `json:"sessionId,omitempty"`
	// Title 看板标题。
	Title string `json:"title,omitempty"`
	// Role explore|research|implement|review|custom。
	Role string `json:"role,omitempty"`
	// Model 是可选的子 Agent 模型 ID（PP-15）。
	Model string `json:"model,omitempty"`
	// Status 见 Delegation* 常量。
	Status string `json:"status"`
	// Task 派发给子 Agent 的完整自包含指令。
	Task string `json:"task"`
	// ExpectedOutput 期望返回格式说明。
	ExpectedOutput string `json:"expectedOutput,omitempty"`
	// StartedAt/EndedAt Unix 毫秒。
	StartedAt int64 `json:"startedAt,omitempty"`
	EndedAt   int64 `json:"endedAt,omitempty"`
	// Error failed 状态的错误文本。
	Error string `json:"error,omitempty"`
	// ResultPreview 结果前 500 字（全文经 getDelegationResults）。
	ResultPreview string `json:"resultPreview,omitempty"`
}

// Event 是 sidecar 推送的事件信封：扁平结构 + Type 判别，各组字段
// 可选（omitempty）；未识别的 Type 必须忽略（向前兼容）。
// AttemptSnapshot is presentation metadata for a historical SDK reply.
type AttemptSnapshot struct {
	ID         string `json:"id"`
	Thinking   string `json:"thinking,omitempty"`
	Tier       string `json:"tier,omitempty"`
	Plan       bool   `json:"plan,omitempty"`
	FullAccess bool   `json:"fullAccess,omitempty"`
}

type Event struct {
	ReplyAttempt *AttemptSnapshot `json:"replyAttempt,omitempty"`
	// Messages are durable SDK entry references on a scoped session-end.
	Messages       []RunMessageRef        `json:"messages,omitempty"`
	Capabilities   *ExecutionCapabilities `json:"capabilities,omitempty"`
	ProjectRoot    string                 `json:"projectRoot,omitempty"`
	ResourceName   string                 `json:"resourceName,omitempty"`
	ResourceScope  string                 `json:"resourceScope,omitempty"`
	ResourceKind   string                 `json:"resourceKind,omitempty"`
	ResourceOrigin string                 `json:"resourceOrigin,omitempty"`
	MemoryContext  *MemoryContext         `json:"memoryContext,omitempty"`
	Activations    []SkillActivation      `json:"activations,omitempty"`
	// Type 是事件类型（见上方常量）。
	Type string `json:"type"`
	// SessionID 是事件所属会话。
	SessionID string `json:"sessionId"`
	// RunID identifies one accepted prompt; replay never represents a live run.
	RunID  string `json:"runId,omitempty"`
	Replay bool   `json:"replay,omitempty"`
	// Outcome is authoritative on session-end: succeeded, failed, cancelled, interrupted.
	Outcome string `json:"outcome,omitempty"`
	// TS 是事件在 sidecar 侧产生的时刻（Unix 毫秒；延迟度量用）。
	TS int64 `json:"ts,omitempty"`
	// MessageTS is the persisted message time, independent of transport/replay TS.
	MessageTS int64 `json:"messageTs,omitempty"`

	// RequestID 是 permission-request 的配对 ID（resolvePermission 用）。
	RequestID string `json:"requestId,omitempty"`

	// --- AskUser 组（PP-02）---
	// QuestionID 配对 question-request / resolveQuestion。
	QuestionID string     `json:"questionId,omitempty"`
	Questions  []Question `json:"questions,omitempty"`

	// --- 消息组 ---
	// MessageID 配对 message-start/delta/end（同一消息相同）。
	MessageID      string `json:"messageId,omitempty"`
	ReplyToEntryID string `json:"replyToEntryId,omitempty"`
	ReplyModel     string `json:"replyModel,omitempty"`
	// EntryID identifies the persisted Pi message across live delivery and replay.
	EntryID string `json:"entryId,omitempty"`
	// Role 是消息角色："user" | "assistant"。
	Role string `json:"role,omitempty"`
	// Text 是 message-delta/thinking-delta 的增量文本；message-end
	// 时是该消息的完整文本（方便 UI 兜底重放）。
	Text         string               `json:"text,omitempty"`
	Quote        string               `json:"quote,omitempty"`
	Images       []PromptImage        `json:"images,omitempty"`
	Presentation *MessagePresentation `json:"presentation,omitempty"`

	// --- 工具组 ---
	// ToolCallID 配对 tool-start/update/end。
	ToolCallID string `json:"toolCallId,omitempty"`
	ToolName   string `json:"toolName,omitempty"`
	// ToolInput 是工具入参 JSON（start/update 时透传 SDK args）。
	ToolInput string `json:"toolInput,omitempty"`
	// ToolResult 是工具结果 JSON（update 的 partialResult 或 end 的
	// 完整 result）。
	ToolResult string `json:"toolResult,omitempty"`
	// ToolIsError 标记 tool-end 的结果是错误。
	ToolIsError bool `json:"toolIsError,omitempty"`

	// --- 回合/队列组 ---
	// WillRetry 标记 agent-end/compaction-end 是自动重试（非终态）。
	WillRetry bool `json:"willRetry,omitempty"`
	// Steering/FollowUp 是 queue-update 的排队数。
	Steering int `json:"steering,omitempty"`
	FollowUp int `json:"followUp,omitempty"`

	// --- 压缩组（PP-11）---
	CompactionReason     string `json:"compactionReason,omitempty"` // manual|threshold|overflow
	CompactionAborted    bool   `json:"compactionAborted,omitempty"`
	CompactionSummary    string `json:"compactionSummary,omitempty"`
	FirstKeptEntryID     string `json:"firstKeptEntryId,omitempty"`
	TokensBefore         int64  `json:"tokensBefore,omitempty"`
	EstimatedTokensAfter int64  `json:"estimatedTokensAfter,omitempty"`
	CompactionDetails    any    `json:"compactionDetails,omitempty"`

	SessionCostUSD *float64 `json:"sessionCostUSD,omitempty"`

	// --- 模型组（PP-15）---
	ThinkingLevel           string   `json:"thinkingLevel,omitempty"`
	AvailableThinkingLevels []string `json:"availableThinkingLevels,omitempty"`

	// --- 协作收敛与上下文配额（Plan 05）---
	PendingCount      int      `json:"pendingCount,omitempty"`
	ContextUsageRatio *float64 `json:"contextUsageRatio,omitempty"`

	// --- 终态 ---
	// Error 非 nil 表示会话错误结束（session-end）。
	Error string `json:"error,omitempty"`
}

// TransportPlugins is an additive RPC. Logs contain sanitized provider
// payloads/events, never the reversible mapping or authentication credentials.
type TransportPluginConfig struct {
	Enabled map[string]bool `json:"enabled"`
	Words   []string        `json:"words"`
}
type TransportPluginInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
}
type TransportLog struct {
	ID         string `json:"id"`
	SessionID  string `json:"sessionId"`
	Provider   string `json:"provider"`
	Model      string `json:"model"`
	StartedAt  string `json:"startedAt"`
	DurationMs int64  `json:"durationMs"`
	Status     string `json:"status"`
	Truncated  bool   `json:"truncated"`
	// Data is formatted JSON for display/export; kept as text across RPC.
	Data string `json:"data"`
}
type TransportPluginsRequest struct {
	Action    string                 `json:"action"` // get | configure | logs | clear
	Config    *TransportPluginConfig `json:"config,omitempty"`
	SessionID string                 `json:"sessionId,omitempty"`
}
type TransportPluginsResponse struct {
	Config  TransportPluginConfig `json:"config"`
	Plugins []TransportPluginInfo `json:"plugins"`
	Logs    []TransportLog        `json:"logs"`
}

// NativeCall runs only against an explicitly advertised host capability:
// "planning" | "browser" | "vault" | "collab" | "automation" | "computer" | "team".
// IDs for reverse RPC are strings (native:<sequence>); forward RPC uses numbers.
type NativeCall struct {
	SessionID   string `json:"sessionId"`
	RunID       string `json:"runId"`
	ProjectRoot string `json:"projectRoot"`
	Capability  string `json:"capability"`
	Action      string `json:"action"`
	Args        any    `json:"args,omitempty"`
	TimeoutMS   int    `json:"timeoutMs,omitempty"`
}
type NativeRequest struct {
	JSONRPC string     `json:"jsonrpc"`
	ID      string     `json:"id"`
	Method  string     `json:"method"`
	Params  NativeCall `json:"params"`
}
type NativeResponse struct {
	JSONRPC string `json:"jsonrpc"`
	ID      string `json:"id"`
	Result  any    `json:"result,omitempty"`
	Error   *Error `json:"error,omitempty"`
}
type NativeCancel struct {
	ID string `json:"id"`
}
type ConfigureNativeRequest struct {
	Capabilities []string `json:"capabilities"`
}
type ConfigureNativeResponse struct {
	Capabilities []string `json:"capabilities"`
}

// BrowserUserContext is the lightweight user browsing focus injected into PromptRequest.
// It intentionally excludes page body text.
type BrowserUserContext struct {
	ActiveTabID string `json:"activeTabId"`
	URL         string `json:"url"`
	Title       string `json:"title"`
}

// BrowserOperation is native.call args for capability=browser. Action is on the
// outer NativeCall. Ownership and filesystem roots are never accepted in args.
type BrowserOperation struct {
	TabID       string   `json:"tabId,omitempty"`
	FrameID     string   `json:"frameId,omitempty"`
	URL         string   `json:"url,omitempty"`
	Present     bool     `json:"present,omitempty"`
	Ref         string   `json:"ref,omitempty"`
	ToRef       string   `json:"toRef,omitempty"`
	SourceRef   string   `json:"sourceRef,omitempty"`
	TargetRef   string   `json:"targetRef,omitempty"`
	Query       string   `json:"query,omitempty"`
	Selector    string   `json:"selector,omitempty"`
	Text        string   `json:"text,omitempty"`
	Key         string   `json:"key,omitempty"`
	Modifiers   []string `json:"modifiers,omitempty"`
	Button      string   `json:"button,omitempty"`
	ClickCount  int      `json:"clickCount,omitempty"`
	DeltaX      float64  `json:"deltaX,omitempty"`
	DeltaY      float64  `json:"deltaY,omitempty"`
	Position    string   `json:"position,omitempty"`
	MaxElements int      `json:"maxElements,omitempty"`
	Role        string   `json:"role,omitempty"`
	Name        string   `json:"name,omitempty"`
	Exact       bool     `json:"exact,omitempty"`
	MaxResults  int      `json:"maxResults,omitempty"`
	WaitKind    string   `json:"waitKind,omitempty"`
	WaitValue   string   `json:"waitValue,omitempty"`
	TimeoutMS   int      `json:"timeoutMs,omitempty"`
	DomAction   string   `json:"domAction,omitempty"`
	Format      string   `json:"format,omitempty"`
	MaxChars    int      `json:"maxChars,omitempty"`
	Value       string   `json:"value,omitempty"`
	Label       string   `json:"label,omitempty"`
	Index       *int     `json:"index,omitempty"`
	Values      []string `json:"values,omitempty"`
	FilePaths   []string `json:"filePaths,omitempty"`
	Paths       []string `json:"paths,omitempty"`
	Script      string   `json:"script,omitempty"`
	Path        string   `json:"path,omitempty"`
	HTML        string   `json:"html,omitempty"`
}

type BrowserTab struct {
	ID               string `json:"id"`
	Title            string `json:"title"`
	URL              string `json:"url"`
	Loading          bool   `json:"loading,omitempty"`
	CanGoBack        bool   `json:"canGoBack,omitempty"`
	CanGoForward     bool   `json:"canGoForward,omitempty"`
	Generation       uint64 `json:"generation"`
	Closed           bool   `json:"closed,omitempty"`
	Retained         bool   `json:"retained"`
	OpenedByAgent    bool   `json:"openedByAgent,omitempty"`
	OpenedByPopup    bool   `json:"openedByPopup,omitempty"`
	LocalPreviewPath string `json:"localPreviewPath,omitempty"`
}

type BrowserElement struct {
	Ref      string  `json:"ref"`
	FrameID  string  `json:"frameId,omitempty"`
	Role     string  `json:"role"`
	Name     string  `json:"name"`
	Tag      string  `json:"tag,omitempty"`
	Editable bool    `json:"editable,omitempty"`
	Disabled bool    `json:"disabled,omitempty"`
	X        float64 `json:"x,omitempty"`
	Y        float64 `json:"y,omitempty"`
	Width    float64 `json:"width,omitempty"`
	Height   float64 `json:"height,omitempty"`
}

type BrowserFrame struct {
	ID       string `json:"id"`
	ParentID string `json:"parentId,omitempty"`
	URL      string `json:"url"`
	Name     string `json:"name,omitempty"`
}

type BrowserObservation struct {
	FrameID    string           `json:"frameId,omitempty"`
	Frames     []BrowserFrame   `json:"frames,omitempty"`
	Title      string           `json:"title"`
	URL        string           `json:"url"`
	Generation uint64           `json:"generation,omitempty"`
	Text       string           `json:"text,omitempty"`
	Elements   []BrowserElement `json:"elements"`
	Total      int              `json:"total,omitempty"`
	Truncated  bool             `json:"truncated"`
}

type BrowserResult struct {
	Tab             *BrowserTab         `json:"tab,omitempty"`
	Tabs            []BrowserTab        `json:"tabs,omitempty"`
	ActiveTabID     string              `json:"activeTabId,omitempty"`
	AgentTabID      string              `json:"agentTabId,omitempty"`
	Observation     *BrowserObservation `json:"observation,omitempty"`
	Matched         []BrowserElement    `json:"matched,omitempty"`
	Wait            any                 `json:"wait,omitempty"`
	DomResult       any                 `json:"domResult,omitempty"`
	ScrollResult    any                 `json:"scrollResult,omitempty"`
	ExtractResult   any                 `json:"extractResult,omitempty"`
	SelectResult    any                 `json:"selectResult,omitempty"`
	ExecutionSource string              `json:"executionSource,omitempty"`
	Trace           any                 `json:"trace,omitempty"`
	Text            string              `json:"text,omitempty"`
	Value           any                 `json:"value,omitempty"`
	ArtifactPath    string              `json:"artifactPath,omitempty"`
	ImageBase64     string              `json:"imageBase64,omitempty"`
	MimeType        string              `json:"mimeType,omitempty"`
}

// Computer Use contracts (Plan 06): managed Cua Driver + CGo Apple Vision OCR + Live Preview.
type NormalizedRect struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

type OCRTextLine struct {
	Text       string  `json:"text"`
	Confidence float64 `json:"confidence"`
	X          int     `json:"x"`
	Y          int     `json:"y"`
	Width      int     `json:"width"`
	Height     int     `json:"height"`
	CenterX    int     `json:"centerX"`
	CenterY    int     `json:"centerY"`
}

type ComputerPreviewRequest struct {
	Action   string `json:"action"`           // "show" | "update" | "finish" | "retry" | "stop"
	Target   string `json:"target,omitempty"` // "window" | "desktop"
	Label    string `json:"label,omitempty"`
	PID      int    `json:"pid,omitempty"`
	WindowID uint64 `json:"windowId,omitempty"`
}

type ComputerPreviewStatus struct {
	SessionID   string `json:"sessionId,omitempty"`
	State       string `json:"state"`
	Source      string `json:"source,omitempty"`
	Target      string `json:"target,omitempty"`
	Label       string `json:"label,omitempty"`
	PID         int    `json:"pid,omitempty"`
	WindowID    uint64 `json:"windowId,omitempty"`
	ErrorCode   string `json:"errorCode,omitempty"`
	Error       string `json:"error,omitempty"`
	Visible     bool   `json:"visible"`
	FrameCount  uint64 `json:"frameCount,omitempty"`
	Width       int    `json:"width,omitempty"`
	Height      int    `json:"height,omitempty"`
	UpdatedAtMS int64  `json:"updatedAtMs,omitempty"`
}

type ComputerReadTextRequest struct {
	PID         int             `json:"pid"`
	WindowID    uint64          `json:"windowId"`
	Session     string          `json:"session"`
	Region      *NormalizedRect `json:"region,omitempty"`
	WaitForText string          `json:"waitForText,omitempty"`
	TimeoutMS   int             `json:"timeoutMs,omitempty"`
}

type ComputerReadTextResult struct {
	CaptureID       string        `json:"captureId"`
	Width           int           `json:"width"`
	Height          int           `json:"height"`
	CoordinateSpace string        `json:"coordinateSpace"`
	Matched         *bool         `json:"matched,omitempty"`
	Lines           []OCRTextLine `json:"lines"`
}

type ComputerCuaCallRequest struct {
	Tool    string         `json:"tool"`
	Args    map[string]any `json:"args,omitempty"`
	Session string         `json:"session,omitempty"`
}

type ComputerCuaCallResult struct {
	Tool           string         `json:"tool"`
	Data           map[string]any `json:"data,omitempty"`
	RawText        string         `json:"rawText,omitempty"`
	CaptureID      string         `json:"captureId,omitempty"`
	LandedOnTarget *bool          `json:"landedOnTarget,omitempty"`
	DegradedReason string         `json:"degradedReason,omitempty"`
}

// TelemetryDiagnosticsRequest queries bounded, privacy-redacted sidecar trace
// diagnostics produced via @earendil-works/pi-telemetry (additive RPC).
type TelemetryDiagnosticsRequest struct {
	Limit int `json:"limit,omitempty"`
}

// TelemetryMetricSummary summarizes a low-cardinality diagnostic metric series.
type TelemetryMetricSummary struct {
	Count int     `json:"count"`
	AvgMs float64 `json:"avgMs,omitempty"`
	MaxMs float64 `json:"maxMs,omitempty"`
	Sum   float64 `json:"sum,omitempty"`
}

// TelemetryDiagnosticsResponse carries strictly non-sensitive span trees and
// latency/token diagnostic summaries for export in Settings -> Advanced.
type TelemetryDiagnosticsResponse struct {
	TraceCount         int                     `json:"traceCount"`
	ErrorTraceCount    int                     `json:"errorTraceCount"`
	RequestDuration    *TelemetryMetricSummary `json:"requestDuration,omitempty"`
	FirstChunkDuration *TelemetryMetricSummary `json:"firstChunkDuration,omitempty"`
	RenderedTraces     string                  `json:"renderedTraces"`
	Truncated          bool                    `json:"truncated,omitempty"`
}
