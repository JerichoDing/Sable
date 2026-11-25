// 与 Go 侧 internal/protocol/protocol.go 逐字段对齐的 TS 定义。
// 改动规则：先改 Go，再同步这里；两侧不一致就是 bug。
//
// 协议版本 v1（R-M1.1 冻结）：破坏性变更相对 R-M0 是事件
// "tool-call" 更名 "tool-start"；版本号经 hello.protocolVersion 协商。

// v2 requires authenticated WebSocket upgrade; forward message fields remain compatible.
export const PROTOCOL_VERSION = 2;

// ---------------------------------------------------------------------------
// 会话组
// ---------------------------------------------------------------------------

export interface Hello {
  sidecarVersion: string;
  piSdkVersion: string;
  protocolVersion: number;
  capabilities?: string[];
}

export interface SessionScope {
  teamId: string;
  botId: string;
  contextId: string;
}

export interface SideQuestionRequest {
  projectRoot: string;
  scope?: SessionScope;
  sessionId: string;
  questionId: string;
  question: string;
  history?: SideQuestionPair[];
  historyTruncated?: boolean;
}
export interface SideQuestionPair { question: string; answer: string }
export interface CancelSideQuestionRequest {
  projectRoot: string;
  scope?: SessionScope;
  sessionId: string;
  questionId: string;
}
export interface SideQuestionSnapshot {
  revision: string; capturedAt: number; messages: number; live: boolean; truncated: boolean;
  historyTruncated?: boolean;
}
export type AcknowledgeSideQuestionRequest = CancelSideQuestionRequest;
export interface UsageEvidence {
  model: string; responseModel?: string; status: "sdk" | "unknown";
  input: number; output: number; cacheRead: number; cacheWrite: number; totalTokens: number;
  sdkCostUSD?: number; stopReason?: string;
}
export type SideQuestionUsage = UsageEvidence;
export interface CapabilityRevision { name: string; kind: "mcp" | "skill"; revision: number }
export interface ExecutionCapabilities { readOnly: boolean; advertisedTools: string[]; botRevision?: number; assigned?: CapabilityRevision[] }
export interface ToolResultEvidence { callId: string; name: string; isError: boolean }
export interface SideQuestionResponse {
  sessionId: string;
  questionId: string;
  state: "done" | "failed" | "cancelled";
  answer: string;
  error?: string;
  snapshot?: SideQuestionSnapshot;
  attempts: SideQuestionUsage[];
}

export interface SessionRequest {
  projectTrusted?: boolean;
  groupConversation?: boolean;
  scope?: SessionScope;
  botConfig?: BotConfiguration;
  botCapabilities?: BotCapabilityManifest;
  projectRoot: string;
  model?: string;
  sessionId?: string;
  reuseLive?: boolean;
  /** 计划模式：只启用只读工具（read/grep/ls/find）。 */
  readOnly?: boolean;
  /** 本会话授权访问的附加目录（绝对路径；PP-04）。空 = 仅 projectRoot。 */
  attachedDirs?: string[];
  /** Obsidian Vault 根目录；只读工具仅允许访问其内 Markdown（PP-13）。 */
  vaultRoot?: string;
  thinkingLevel?: "off" | "minimal" | "low" | "medium" | "high" | "xhigh" | "max";
  efficiencyMode?: boolean;
  protectedPaths?: string[];
  botSecrets?: BotSecretEnv[];
  groupNotice?: string;
  /** 内部字段（PP-06）：true = 委派 spawn 的子会话，不挂 delegation
   *  工具（防递归）。sidecar 内部使用，不进 Go 侧协议面。 */
  noDelegation?: boolean;
}

export interface BotSecretEnv {
  name: string;
  value: string;
}

export interface TeamBotCommand {
  action: string;
  requestId?: string;
  botId?: string;
  name?: string;
  roleTitle?: string;
  instructions?: string;
  model?: string;
  avatarShape?: string;
  avatarColor?: string;
  sectionId?: string;
  reason?: string;
}

export interface TeamMessageCommand {
  requestId?: string;
  to: string;
  message: string;
  replyTo?: "me" | "user";
}

export interface TeamGroupCommand {
  action: "create" | "update" | "delete" | "post" | "read";
  requestId?: string;
  groupId?: string;
  name?: string;
  admin?: string;
  members?: string[];
  mode?: "admin" | "everyone";
  notice?: string;
  message?: string;
  limit?: number;
}

export interface TeamSecretCommand {
  action: "list" | "request";
  name?: string;
  purpose?: string;
}

export interface BotCapabilityManifest { botRevision: number; items: BotCapability[] }
export interface BotCapability {
  name: string; kind: "mcp" | "skill"; revision: number; description: string;
  mcp?: McpServerConfig; skill?: string;
}

export interface BotConfiguration {
  name: string;
  instructions: string;
  revision: number;
}

export interface SessionResponse {
  replayEvents?: number;
  sessionId: string;
  resolvedModel?: string;
  modelFallback?: string;
}

export interface SetThinkingLevelRequest {
  sessionId: string;
  level: string;
}

export interface SetThinkingLevelResponse {
  level: string;
  available?: string[];
}

export interface CompactSessionRequest {
  sessionId: string;
  customInstructions?: string;
}

export interface CompactionResult {
  summary: string;
  firstKeptEntryId: string;
  tokensBefore: number;
  estimatedTokensAfter?: number;
  details?: unknown;
}

export interface ListSessionsRequest {
  scope?: SessionScope;
  projectRoot: string;
  archive?: "active" | "archived" | "all";
}

export interface SetSessionArchivedRequest {
  scope?: SessionScope;
  projectRoot: string;
  sessionId: string;
  archived: boolean;
}

export interface SessionInfo {
  id: string;
  path: string;
  name?: string;
  cwd?: string;
  modifiedMs: number;
  messageCount: number;
  firstMessage?: string;
  archived?: boolean;
}

export interface ListSessionsResponse {
  sessions: SessionInfo[];
}

export interface CloseSessionRequest {
  sessionId: string;
}

// ---------------------------------------------------------------------------
// 渠道组（R-M1.3，向后兼容扩展：新增方法不递增协议版本）
// ---------------------------------------------------------------------------

/** Skill 项（Agent 页）。 */
export interface SkillInfo {
  /** 安全的安装目录名；旧 sidecar 响应可缺省。 */
  id?: string;
  name: string;
  description: string;
  /** 来源："global"（~/.pi/agent/skills）| "project"（<cwd>/.pi/skills）。 */
  source: "global" | "project";
  /** SKILL.md 路径（禁用时为 SKILL.md.disabled）。 */
  path: string;
  enabled?: boolean;
}

export interface InstallSkillRequest {
  projectRoot: string;
  source: string;
  scope: "global" | "project";
}

export interface InstallSkillResponse {
  skill: SkillInfo;
}

export interface SetSkillEnabledRequest {
  projectRoot: string;
  id: string;
  scope: "global" | "project";
  enabled: boolean;
}


export interface SkillDocumentRequest {
  projectRoot: string;
  id: string;
  scope: "global" | "project";
}
export interface SkillDocument {
  skill: SkillInfo;
  content: string;
  revision: string;
}
export interface SaveSkillRequest extends SkillDocumentRequest {
  name: string;
  description: string;
  content: string;
  revision: string;
}

/** MCP OAuth 非敏感元数据；secret/token 不进入 mcp.json。 */
export interface OAuthMeta {
  clientId?: string;
  authorizeUrl?: string;
  tokenUrl?: string;
  registerUrl?: string;
  scopes?: string[];
  clientSecretRequired?: boolean;
}

/** MCP 配置的 server 定义（R-M3.4/PP-10）。type 缺省等价 stdio。 */
export interface McpServerConfig {
  description?: string;
  name: string;
  type?: "stdio" | "http";
  command?: string;
  url?: string;
  args?: string[];
  env?: Record<string, string>;
  headers?: Record<string, string>;
  cwd?: string;
  oauth?: OAuthMeta;
  disabled?: boolean;
}

/** 迁移导入（R-M4.1）：一条旧会话消息。 */
export interface ImportMessage {
  role: "user" | "assistant";
  text: string;
  thinking?: string;
  /** Unix 毫秒（旧数据时间戳；缺省用导入时刻）。 */
  ts?: number;
}

export interface ImportSessionRequest {
  sourceId?: string;
  projectRoot: string;
  messages: ImportMessage[];
}

/** MCP server 状态（Agent 页）。 */
export interface McpServerInfo {
  name: string;
  status: "ok" | "error" | "disabled";
  error?: string;
  needsAuth?: boolean;
  tools: Array<{ name: string; description: string }>;
  config?: Omit<McpServerConfig, "name">;
}

export interface ConnectMCPServerRequest {
  name: string;
}

/** 可用模型项（渠道页列表）。 */
export interface ModelInfo {
  /** 全限定 ID："provider/model"。 */
  id: string;
  provider: string;
  name: string;
  /** 来源：用户配置的 models.json。 */
  source: "channel";
}

export interface PresetModel { id: string; name: string }
export interface ProviderPreset {
  id: string;
  name: string;
  baseUrl: string;
  api: string;
  models: PresetModel[];
}
export interface ModelProviderInfo {
  id: string;
  name: string;
  baseUrl: string;
  api: string;
  presetId?: string;
  hasApiKey: boolean;
  models?: ConfiguredModel[];
}
export interface ConfiguredModel { id: string; name: string; enabled: boolean; source?: "preset" | "fetched" | "manual" }
export interface ListModelsResponse {
  subscriptions?: SubscriptionInfo[];
  models: ModelInfo[];
  presets?: ProviderPreset[];
  providers?: ModelProviderInfo[];
}

export interface SubscriptionInfo {
  id: string; name: string; loggedIn: boolean; models: ConfiguredModel[];
}
export interface SubscriptionAuthRequest {
  loginMethod?: "browser" | "device_code" | "interactive";
  action: 'start' | 'status' | 'answer' | 'cancel' | 'logout';
  providerId: string; flowId?: string; promptId?: string; answer?: string;
}
export interface SubscriptionAuthResponse {
  providerId: string; flowId?: string;
  status: 'pending' | 'success' | 'cancelled' | 'error' | 'logged-out';
  message?: string; url?: string; userCode?: string;
  promptId?: string; promptType?: string; promptMessage?: string; options?: PresetModel[];
}

export interface InspectProviderRequest {
  operation: "test" | "fetch";
  providerId: string;
  presetId?: string;
  baseUrl: string;
  api?: string;
  apiKey?: string;
  apiKeyEnv?: string;
  modelId?: string;
}
export interface InspectProviderResponse {
  message: string;
  models?: PresetModel[];
}
export interface SetModelsConfigRequest {
  models?: ConfiguredModel[];
  action?: "select-models" | "delete-provider";
  enabledModelIds?: string[];
  providerId: string;
  providerName?: string;
  baseUrl: string;
  api?: string;
  apiKeyEnv?: string;
  apiKey?: string;
  presetId?: string;
  modelId?: string;
  modelName?: string;
}

// ---------------------------------------------------------------------------
// 流式组
// ---------------------------------------------------------------------------

export interface PromptImage {
  name?: string;
  mimeType: string;
  data: string; // base64
}

export type RolePurpose = "" | "coding" | "research" | "writing" | "planning";
export interface AutomationGrant {
  taskId: string;
  roots: string[];
  tools: string[];
  shell: boolean;
  browserSites: string[];
  mcpTools: string[];
  calendarTargets: string[];
}
export interface PromptRequest {
  automation?: AutomationGrant;
  /** Explicit user choice only; omitted/empty means general. */
  rolePurpose?: RolePurpose;
  runId?: string;
  sessionId: string;
  text: string;
  images?: PromptImage[];
}

export interface AbortRequest {
  sessionId: string;
  runId?: string;
}

export interface RunStatusRequest {
  projectRoot: string;
  scope: SessionScope;
  sessionId: string;
  runId: string;
}

export type QuiesceRunRequest = RunStatusRequest;
export interface QuiesceRunResponse extends RunStatusResponse { quiesced: boolean }
export interface RunStatusResponse {
  sessionId: string;
  runId: string;
  state: "unknown" | "accepted" | "succeeded" | "failed" | "cancelled" | "interrupted" | "needs_attention";
  error?: string;
  messages?: RunMessageRef[];
  capabilities?: ExecutionCapabilities;
}
export interface RunMessageRef { entryId: string; role: "user" | "assistant" | "tool"; usage?: UsageEvidence; tool?: ToolResultEvidence }

// ---------------------------------------------------------------------------
// RPC 信封（JSON-RPC 2.0）
// ---------------------------------------------------------------------------

export interface CancelRequest {id: number}

export interface Request {
  jsonrpc: "2.0";
  id: number;
  method:
    | "abort"
    | "acknowledgeSideQuestion"
    | "cancelSideQuestion"
    | "sideQuestion"
    | "ackReminder"
    | "archiveMemory"
    | "closeSession"
    | "compactSession"
    | "completeTodo"
    | "configureNative"
    | "connectMCPServer"
    | "createCalendarEvent"
    | "createGroup"
    | "createReminder"
    | "createSession"
    | "createTag"
    | "createTodo"
    | "deleteSession"
    | "getDelegationResults"
    | "getMemoryPreferences"
    | "hello"
    | "importSession"
    | "inspectProvider"
    | "installSkill"
    | "listCalendarEvents"
    | "listDelegations"
    | "listGroups"
    | "listMCPServers"
    | "listMemory"
    | "listModels"
    | "listReminders"
    | "listSessions"
    | "listSkills"
    | "listTags"
    | "listTodos"
    | "mutatePlanning"
    | "prompt"
    | "quiesceRun"
    | "readMemory"
    | "readRunResult"
    | "readSession"
    | "readSkill"
    | "reloadMCP"
    | "resolvePermission"
    | "resolveQuestion"
    | "runStatus"
    | "saveSkill"
    | "searchSessions"
    | "setMCPConfig"
    | "setMemoryPreferences"
    | "setModelsConfig"
    | "setSessionArchived"
    | "setSkillEnabled"
    | "setThinkingLevel"
    | "stopDelegation"
    | "subscriptionAuth"
    | "transportPlugins"
    | "updateCalendarEvent"
    | "updateTodo"
    | "writeMemory";
  params?: unknown;
}

export interface RpcError {
  code: number;
  message: string;
}

export interface Response {
  jsonrpc: "2.0";
  id: number;
  result?: unknown;
  error?: RpcError;
}

/** Host cancellation is scoped to the WebSocket that owns this request. */
export interface CancelRequest {
  id: number;
}

export interface CancelNotification {
  jsonrpc: "2.0";
  method: "cancelRequest";
  params: CancelRequest;
}

export interface Notification {
  jsonrpc: "2.0";
  method: "event";
  params: Event;
}

// ---------------------------------------------------------------------------
// 记忆组（PP-01，additive 扩展）。格式规范见 docs/memory-format.md。
// ---------------------------------------------------------------------------

/** 一个记忆文件（全局或项目）。 */
export interface MemoryPreferences {
  autoRecall: boolean;
  globalLimit: number;
  projectLimit: number;
}

export interface MemoryFile {
  budget?: number;
  scope: "global" | "project";
  /** 文件名，如 "user_profile.md"、"MEMORY.md"。 */
  name: string;
  /** 当前字符数（预算提示用）。 */
  chars: number;
  /** 内容哈希，乐观并发用。 */
  rev?: string;
}

export interface ListMemoryRequest {
  context?: MemoryContext;
  projectRoot: string;
}

export interface ListMemoryResponse {
  files: MemoryFile[];
}

/** ProjectRoot 空 = 全局层；version 非空时读该历史快照（只读）。 */
export interface ReadMemoryRequest {
  context?: MemoryContext;
  projectRoot?: string;
  name: string;
  version?: string;
}

export interface ReadMemoryResponse {
  content: string;
  rev: string;
  /** 历史快照文件名（新→旧）。 */
  versions?: string[];
}

/** Rev 非空且不匹配当前哈希时返回冲突错误（覆盖 = 忽略 rev 重写）。 */
export interface WriteMemoryRequest {
  context?: MemoryContext;
  createOnly?: boolean;
  projectRoot?: string;
  name: string;
  content: string;
  rev?: string;
}

export interface WriteMemoryResponse {
  rev: string;
  chars: number;
  /** 预算/规范警告（超限、索引行超长等），不阻断写入。 */
  warn?: string;
}

export interface ArchiveMemoryRequest {
  context?: MemoryContext;
  projectRoot: string;
  name: string;
}

export interface MemoryContext {
  projectRoot: string;
  scope: SessionScope;
}

// ---------------------------------------------------------------------------
// 规划组（PP-03，additive 扩展）：数据落 sidecar 域 <数据目录>/planning/。
// ---------------------------------------------------------------------------

export interface PlanningGroup {
  id: string; // "g-<rand>"
  name: string;
  scope: "todo" | "calendar";
}

export interface PlanningTag {
  id: string; // "tag-<rand>"
  name: string;
}

export interface Todo {
  id: string; // "todo-<rand>"
  title: string;
  notes?: string;
  status: "open" | "completed";
  priority?: "low" | "medium" | "high";
  groupId?: string;
  tagIds?: string[];
  /** Unix 毫秒。 */
  dueAt?: number;
}

export interface CalendarEvent {
  id: string; // "ev-<rand>"
  title: string;
  notes?: string;
  startAt: number;
  endAt?: number;
  allDay?: boolean;
  groupId?: string;
  tagIds?: string[];
}

export interface PlanningReminder {
  deliveredAt?: number;
  id: string; // "rem-<rand>"
  targetType: "todo" | "calendar_event";
  targetId: string;
  triggerAt: number;
  acked: boolean;
}

export interface ListTodosRequest {
  status?: "open" | "completed";
  dueBefore?: number;
}

export interface ListTodosResponse {
  todos: Todo[];
}

export interface CreateTodoRequest {
  title: string;
  notes?: string;
  priority?: "low" | "medium" | "high";
  groupId?: string;
  tagIds?: string[];
  dueAt?: number;
}

/** 全量字段（含 id；零值即清除）。 */
export interface UpdateTodoRequest extends Todo {}

export interface CompleteTodoRequest {
  id: string;
}

export interface ListCalendarEventsRequest {
  startAt?: number;
  endAt?: number;
}

export interface ListCalendarEventsResponse {
  events: CalendarEvent[];
}

export interface CreateCalendarEventRequest {
  title: string;
  notes?: string;
  startAt: number;
  endAt?: number;
  allDay?: boolean;
  groupId?: string;
  tagIds?: string[];
}

export interface UpdateCalendarEventRequest extends CalendarEvent {}

export interface ListRemindersResponse {
  reminders: PlanningReminder[];
}

export interface CreateReminderRequest {
  targetType: "todo" | "calendar_event";
  targetId: string;
  triggerAt: number;
}

export interface AckReminderRequest {
  id: string;
}

export interface ListGroupsResponse {
  groups: PlanningGroup[];
}

export interface CreateGroupRequest {
  name: string;
  scope: "todo" | "calendar";
}

export interface ListTagsResponse {
  tags: PlanningTag[];
}

export interface CreateTagRequest {
  name: string;
}

// ---------------------------------------------------------------------------
// AskUser 组（PP-02，additive 扩展）：ask_user 工具挂起等用户选择。
// ---------------------------------------------------------------------------

export interface QuestionOption {
  label: string;
  description?: string;
}

export interface Question {
  question: string;
  header?: string;
  multiSelect?: boolean;
  options: QuestionOption[];
}

/** Answers：键为题目原文，值为选项 label（多选逗号连接）。 */
export interface ResolveQuestionRequest {
  sessionId: string;
  questionId: string;
  answers: Record<string, string>;
}

// ---------------------------------------------------------------------------
// 委派组（PP-06，additive）
// ---------------------------------------------------------------------------

/** 委派状态机。 */
export type DelegationStatus =
  | "pending"
  | "running"
  | "completed"
  | "failed"
  | "stopped"
  | "interrupted";

/** 委派元数据（registry 持久化 + delegation-update 载荷）。 */
export interface DelegationInfo {
  id: string;
  parentId: string;
  sessionId?: string;
  title?: string;
  /** explore|research|implement|review|custom */
  role?: string;
  model?: string;
  status: DelegationStatus;
  task: string;
  expectedOutput?: string;
  startedAt?: number;
  endedAt?: number;
  error?: string;
  /** 结果前 500 字（全文经 getDelegationResults）。 */
  resultPreview?: string;
}

export interface ListDelegationsRequest {
  sessionId: string;
}

export interface ListDelegationsResponse {
  delegations: DelegationInfo[];
}

export interface GetDelegationResultsRequest {
  id: string;
  full?: boolean;
}

export interface GetDelegationResultsResponse {
  delegation: DelegationInfo;
  fullText?: string;
}

export interface StopDelegationRequest {
  id: string;
}

// ---------------------------------------------------------------------------
// 权限组（R-M2.1）
// ---------------------------------------------------------------------------

/** resolvePermission 的参数：裁决一条 permission-request。 */
export interface ResolvePermissionRequest {
  sessionId: string;
  requestId: string;
  /** true 放行工具执行；false 阻止（reason 进工具结果）。 */
  allow: boolean;
  reason?: string;
}

// ---------------------------------------------------------------------------
// 事件面（v1）：扁平结构 + type 判别，未识别 type 必须忽略（向前兼容）
// ---------------------------------------------------------------------------

export type EventType =
  | "memory-changed" | "planning-changed" | "resources-changed"
  | "permission-request"
  | "question-request"
  | "message-start"
  | "message-delta"
  | "message-end"
  | "thinking-delta"
  | "tool-start"
  | "tool-update"
  | "tool-end"
  | "agent-start"
  | "agent-end"
  | "queue-update"
  | "session-end"
  | "compaction-start"
  | "compaction-end"
  | "thinking-level-changed"
  | "delegation-update";

export interface Event {
  /** Persisted message timestamp, distinct from event delivery time. */
  messageTs?: number;
  messages?: RunMessageRef[];
  capabilities?: ExecutionCapabilities;
  projectRoot?: string;
  resourceName?: string;
  resourceScope?: string;
  memoryContext?: MemoryContext;
  runId?: string;
  replay?: boolean;
  outcome?: "succeeded" | "failed" | "cancelled" | "interrupted" | "needs_attention";
  type: EventType;
  sessionId: string;
  /** 权限组：permission-request 的配对 ID（resolvePermission 回填）。 */
  requestId?: string;
  /** AskUser 组：question-request 的配对 ID（resolveQuestion 回填）。 */
  questionId?: string;
  /** AskUser 组：题目列表。 */
  questions?: Question[];
  /** 委派组（PP-06）：delegation-update 的载荷快照。 */
  delegation?: DelegationInfo;
  /** sidecar 侧产生时刻（Unix 毫秒）。 */
  ts?: number;
  // 消息组
  messageId?: string;
  role?: "user" | "assistant";
  text?: string;
  images?: PromptImage[];
  // 工具组
  toolCallId?: string;
  toolName?: string;
  toolInput?: string;
  toolResult?: string;
  toolIsError?: boolean;
  // 回合/队列组
  willRetry?: boolean;
  steering?: number;
  followUp?: number;
  // 模型组（PP-15）
  thinkingLevel?: string;
  availableThinkingLevels?: string[];
  // 压缩组（PP-11）
  compactionReason?: "manual" | "threshold" | "overflow";
  compactionAborted?: boolean;
  compactionSummary?: string;
  firstKeptEntryId?: string;
  tokensBefore?: number;
  estimatedTokensAfter?: number;
  compactionDetails?: unknown;
  // 终态
  error?: string;
}

// Read-only history; never initializes an Agent or resolves a model.
export interface SearchSessionsRequest {
 revision?: string;
 scope?: SessionScope;
 projectRoots: string[]; query?: string; archive?: string; offset?: number; limit?: number;
}
export interface SearchSessionsResponse { revision?: string; sessions: SessionInfo[]; total: number; nextOffset: number }
export interface ReadSessionRequest {
 scope?: SessionScope;
 projectRoot: string; sessionId: string; offset?: number; limit?: number; revision?: string;
}
export interface ReadSessionResponse { events: Event[]; revision: string; nextOffset: number; total: number }

export interface ReadRunResultRequest {
  projectRoot: string;
  scope: SessionScope;
  sessionId: string;
  runId: string;
  offset?: number;
  limit?: number;
  /** Continue the entry at `offset` from this UTF-16 position (needs `chunked`). */
  textOffset?: number;
  /** Allow one entry larger than the page budget to arrive in bounded parts. */
  chunked?: boolean;
}
export interface RunResultMessage {
  entryId: string;
  text: string;
  /** Where `text` starts inside the entry (UTF-16 units). */
  textOffset?: number;
  /** More of this entry follows at `nextTextOffset`. */
  partial?: boolean;
}
export interface ReadRunResultResponse {
  sessionId: string;
  runId: string;
  state: string;
  messages: RunResultMessage[];
  total: number;
  nextOffset: number;
  /** Non-zero only when the last message is partial. */
  nextTextOffset?: number;
}
export interface GroupHandoffCommand {
  action: string;
  requestId?: string;
  target?: string;
  message?: string;
  handoffId?: string;
  batchId?: string;
  reason?: string;
  offset?: number;
  limit?: number;
}
export interface GroupGoalTaskSpec { bot: string; task: string }
export interface GroupGoalStageSpec { title: string; acceptance: string; tasks: GroupGoalTaskSpec[] }
export interface GroupGoalCommand {
  action: string;
  requestId?: string;
  goalId?: string;
  revision?: number;
  title?: string;
  objective?: string;
  acceptance?: string;
  constraints?: string[];
  stages?: GroupGoalStageSpec[];
  evidence?: string;
  summary?: string;
  reason?: string;
}

export interface DeleteSessionRequest { sessionId: string; projectRoot?: string; scope?: SessionScope }

// Additive transport plugin RPC; aligned with internal/protocol/protocol.go.
export interface TransportPluginConfig { enabled: Record<string, boolean>; words: string[] }
export interface TransportPluginInfo { id: string; name: string; description: string; enabled: boolean }
export interface TransportLog {
  id: string; sessionId: string; provider: string; model: string;
  startedAt: string; durationMs: number; status: string; truncated: boolean; data: string;
}
export interface TransportPluginsRequest {
  action: "get" | "configure" | "logs" | "clear";
  config?: TransportPluginConfig; sessionId?: string;
}
export interface TransportPluginsResponse {
  config: TransportPluginConfig; plugins: TransportPluginInfo[]; logs: TransportLog[];
}

export interface NativeCall {
 sessionId: string; runId: string; projectRoot: string;
 capability: string; action: string; args?: unknown; timeoutMs?: number;
}
export interface NativeRequest { jsonrpc: "2.0"; id: string; method: "native.call"; params: NativeCall }
export interface NativeResponse { jsonrpc: "2.0"; id: string; result?: unknown; error?: { code: number; message: string } }
export interface NativeCancel { id: string }
export interface ConfigureNativeRequest { capabilities: string[] }
export interface ConfigureNativeResponse { capabilities: string[] }

export interface BrowserOperation {
 tabId?: string; frameId?: string; url?: string; ref?: string; toRef?: string;
 query?: string; selector?: string; text?: string; key?: string;
 modifiers?: string[]; button?: string; clickCount?: number;
 deltaX?: number; deltaY?: number; values?: string[]; paths?: string[];
 script?: string; path?: string; html?: string;
}
export interface BrowserTab { id: string; title: string; url: string; generation: number; closed: boolean }
export interface BrowserElement {
 ref: string; frameId?: string; role: string; name: string; tag: string; disabled: boolean;
 x: number; y: number; width: number; height: number;
}
export interface BrowserFrame { id: string; parentId?: string; url: string; name?: string }
export interface BrowserObservation { frameId?: string; frames?: BrowserFrame[]; title: string; url: string; text: string; elements: BrowserElement[]; truncated: boolean }
export interface BrowserResult {
 tab?: BrowserTab; tabs?: BrowserTab[]; activeTabId?: string;
 observation?: BrowserObservation; text?: string; value?: unknown;
 artifactPath?: string; imageBase64?: string; mimeType?: string;
}

export interface ComputerOperation {
 captureId?: string; x?: number; y?: number; toX?: number; toY?: number;
 button?: string; clickCount?: number; text?: string; key?: string;
 modifiers?: string[]; deltaX?: number; deltaY?: number;
}
export interface ComputerBounds { x: number; y: number; width: number; height: number }
export interface ComputerTarget { id: string; kind: string; name: string; app?: string; bounds: ComputerBounds }
export interface ComputerPermissions { supported: boolean; screenCapture: boolean; input: boolean; reason?: string }
export interface ComputerStatus { error?: string; granted: boolean; ownerSessionId?: string; target?: ComputerTarget; busy: boolean; stopping: boolean; stopShortcutReady: boolean }
export interface ComputerResult {
 status: ComputerStatus; permissions: ComputerPermissions; captureId?: string;
 width?: number; height?: number; imageBase64?: string; mimeType?: string;
}

export interface PlanningMutation {
 entity: "todo" | "event" | "reminder" | "group" | "tag";
 action: "delete" | "restore" | "update" | "snooze" | "delivered";
 id: string;
 name?: string;
 triggerAt?: number;
}

export interface TelemetryDiagnosticsRequest {
 limit?: number;
}

export interface TelemetryMetricSummary {
 count: number;
 avgMs?: number;
 maxMs?: number;
 sum?: number;
}

export interface TelemetryDiagnosticsResponse {
 traceCount: number;
 errorTraceCount: number;
 requestDuration?: TelemetryMetricSummary;
 firstChunkDuration?: TelemetryMetricSummary;
 renderedTraces: string;
 truncated?: boolean;
}
