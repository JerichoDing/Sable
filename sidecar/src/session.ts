// 会话实现：AgentSession 的本地封装与编排层（SC-2 重构）。
//
// 本文件只保留：公共类型（LocalSession/SessionFactory*）、PiSession
// 薄封装与 create 编排、工厂导出。原先混杂在 PiSession.create 的六种
// 职责已拆到 runtime/ 单一职责模块（见 docs/handoff/SC-2-runtime.md）：
//   runtime/store.ts     会话恢复（openSessionManager，~/.sable 布局）
//   runtime/model.ts     模型解析（ModelRuntime 缓存 + resolveCliModel）
//   runtime/toolchain.ts 工具面组装（白名单/MCP/权限/资源加载器）
//   runtime/events.ts    事件映射（AgentSessionEvent → 协议 v1）
//   runtime/replay.ts    历史回放（恢复场景补发）
//   runtime/echo.ts      echo mock（原样迁出，导出面经本文件保持不变）
//
// 两种工厂：
//   - piSessionFactory（默认）：Pi SDK 的 createAgentSession 真实接入
//     （R-M0.2），会话持久化于 ~/.sable/agent/sessions/ 目录。
//   - echoSessionFactory：mock，切块流式回发；吞吐基准（R-M0.3）与
//     无凭据环境用它，经 PI_SIDECAR_SESSION_MODE=echo 启用。
import {
  createAgentSession,
  type AgentSession,
  type CreateAgentSessionOptions,
  type SessionManager,
} from "@earendil-works/pi-coding-agent";
import type { ThinkingLevel } from "@earendil-works/pi-ai";
import { existsSync } from "node:fs";
import { readdir, readFile } from "node:fs/promises";
import { basename, join } from "node:path";
import type { NativeSession } from "./native/bridge";
import type { CompactionResult, Event, PromptImage, RolePurpose, ModelControls, RunMessageRef, ExecutionCapabilities, VaultUserContext, SetSessionModelResponse } from "./protocol";
import { readSessionSnapshot } from "./runtime/session-snapshot";
import { SessionTitle } from "./runtime/session-title";
import type { PromptOptions } from "./prompt";
import { PermissionGate } from "./permissions";
import { openSessionManager } from "./runtime/store";
import { modelControls, serviceTiers } from "./runtime/model-controls";
import { resolveSessionModel } from "./runtime/model";
import { assembleToolchain, type RuntimeSessionOptions } from "./runtime/toolchain";
import { computerToolsFor } from "./runtime/computer-tools";
import { browserToolsFor } from "./runtime/browser-tools";
import { teamToolsFor } from "./runtime/team-tools";
import { redactSecretsDeep } from "./runtime/secrets";
import type { QuestionsGate } from "./runtime/questions";
import { createEventMapper } from "./runtime/events";
import { delegationToolsFor } from "./runtime/delegation-tools";
import { pluginStream } from "./plugins/runtime";
import { usageEvidence } from "./runtime/usage";
import { buildReplay } from "./runtime/replay";
import { deleteMessageFromContext, finishPendingMessageDeletions } from "./runtime/message-deletion";
import { editMessageInContext, finishPendingMessageEdits } from "./runtime/message-edit";
import { quoteEntryType, quotedPayload, type QuotedMessage } from "./runtime/quoted-message";
import type { MessagePresentation } from "./protocol";
import {
  ImplicitReadSkillTracker,
  PendingPromptSkillActivationTracker,
  type ActiveSkillDescriptor,
  type SkillActivatedEvent,
  type SkillActivationCustomEntry,
} from "./skills/skill-activation-tracker";
import { parseSkillFrontmatter, resolveDefaultSkillsDir } from "./skills/default-skills";

export interface PromptTurnContext {
  runId?: string;
  retryEntryId?: string;
	quote?: string;
	presentation?: MessagePresentation;
  thinkingLevel?: string;
  serviceTier?: string;
  planningContext?: string;
  vaultContext?: VaultUserContext;
  skillMentions?: string[];
}

/** 一个 Agent 会话：prompt 触发应答，事件经回调推送。
 *  （不含 permissions 字段——main.ts 经模块 augmentation 为
 *  LocalSession 增补可选 permissions，PiSession 实例上仍持有。） */
export interface LocalSession {
  // Detached, synchronous projection; no prompt, replay or transcript mutation.
  sideSnapshot?(): { messages: unknown[]; model: string };
  sessionUsage?(): { contextUsageRatio?: number; sessionCostUSD?: number };
  modelControls?(): ModelControls;
  executionCapabilities?(): ExecutionCapabilities;
  messageEntryIDs?(): string[];
  deleteMessage?(entryId: string): void;
  editMessage?(entryId: string, expected: string, text: string): void;
  messageEntries?(): Promise<RunMessageRef[]>;
  sessionManagerForReplacement?(): SessionManager;
  activeToolsForReplacement?(): string[];
  readonly title?: Pick<SessionTitle, "generate">;
  readonly id: string;
  prompt(text: string, images?: PromptImage[], rolePurpose?: RolePurpose, turnContext?: PromptTurnContext): Promise<void>;
  steer?(text: string, images?: PromptImage[], quote?: string, presentation?: MessagePresentation): Promise<boolean>;
  abort(): Promise<void>;
  compact(customInstructions?: string): Promise<CompactionResult>;
  setThinkingLevel(level: string): { level: string; available: string[] };
  setSessionModel?(model: string): Promise<SetSessionModelResponse>;
  close(): Promise<void>;
  /** 恢复场景的历史回放（main.ts 在 createSession 响应后调用）。 */
  replay?(): void;
}

/** 会话工厂的产物：会话与可选的模型解析结果。 */
export interface SessionFactoryResult {
  session: LocalSession;
  resolvedModel?: string;
  textOnlyModel?: boolean;
  modelFallback?: string;
}

export interface SessionServices { native?: NativeSession; sessionManager?: SessionManager; activeTools?: string[]; restoreAutomaticTools?: boolean }

export type SessionFactory = (
  req: RuntimeSessionOptions,
  emit: (e: Event) => void,
  services?: SessionServices,
) => Promise<SessionFactoryResult>;

// ---------------------------------------------------------------------------
// Pi SDK 真实会话
// ---------------------------------------------------------------------------

interface PromptTurn {
  scopedThinking?: ThinkingLevel | "off";
  serviceTier?: string;
  dispatched: boolean;
  cancelled: boolean;
  drain?: Promise<void>;
}

export class PiSession implements LocalSession {
	 sessionManagerForReplacement(): SessionManager { return this.session.sessionManager; }
	 activeToolsForReplacement(): string[] { return this.session.getActiveToolNames(); }
	private readonly pendingQuotes: Array<QuotedMessage & { wire: string }> = [];
  title?: SessionTitle;
  readonly id: string;
  private readonly session: AgentSession;
  private readonly unsubscribe: () => void;
  private replayFn?: () => void;
  private readonly disposePlugins: () => void;
  private disposeToolchain?: () => Promise<void>;
  private assignment: Pick<ExecutionCapabilities,"botRevision"|"assigned"> = {};
  private mcpToolServers: Record<string, string> = {};
  private readonly explicitSkills: PendingPromptSkillActivationTracker;
  private readonly implicitSkills: ImplicitReadSkillTracker;
  private readonly emit: (e: Event) => void;
  private closed = false;
  private closing?: Promise<void>;
  private turn?: PromptTurn;
  private aborting?: Promise<void>;
  /** permissions 裁决权限请求（resolvePermission RPC 调 gate.resolve）。 */
  permissions: PermissionGate; // 满足 LocalSession 可选字段
  /** questions 裁决 AskUser 挂起提问（resolveQuestion RPC）。 */
  questions: QuestionsGate;

  private constructor(
    id: string,
    session: AgentSession,
    emit: (e: Event) => void,
    permissions: PermissionGate,
    questions: QuestionsGate,
    private readonly promptOptions: PromptOptions = {},
    private readonly isScoped: boolean = false,
    private readonly directModelControls: boolean = false,
  ) {
    this.id = id;
    this.session = session;
    finishPendingMessageDeletions(session);
    finishPendingMessageEdits(session);
    this.emit = emit;
    this.permissions = permissions;
    this.questions = questions;
    const onSkillActivated = (actEvent: SkillActivatedEvent, entry: SkillActivationCustomEntry) => {
      try {
        this.session.sessionManager.appendCustomEntry?.(entry.customType, entry.data);
      } catch {
        // Non-persisted or read-only session managers do not block live events.
      }
      this.emit({
        type: "skill-activated",
        sessionId: this.id,
        ...(actEvent.messageId ? { messageId: actEvent.messageId } : {}),
        activations: actEvent.activations.map((a) => ({
          slug: a.slug,
          source: a.source,
          ...(a.location ? { path: a.location } : {}),
          timestamp: a.timestamp,
        })),
      });
    };
    this.explicitSkills = new PendingPromptSkillActivationTracker({ onActivated: onSkillActivated });
    this.implicitSkills = new ImplicitReadSkillTracker({ onActivated: onSkillActivated });
    // Pi 1.6's cache warmer replays directly via ModelRuntime with its own
    // signal, outside this gate. This SettingsManager belongs to this session;
    // don't use setCacheWarmingMode (writes global settings). Normal provider
    // prompt caching is unchanged; only the unsolicited paid replay is off.
    session.settingsManager.getCacheWarmingMode = () => "off";
    const checkRequest = (signal?: AbortSignal) => {
      // dispose() disconnects the SDK listener that aborts a late agent_start.
      // Also mark the actual Agent signal so Pi settles as aborted, not failed.
      if (this.closed || this.turn?.cancelled) {
        session.agent.abort();
        throw new Error("回合已取消");
      }
      signal?.throwIfAborted();
    };
    const prepare = session.agent.prepareRequest;
    session.agent.prepareRequest = async (request, signal) => {
      // A virtual model's router receives the transcript before streamFunction.
      checkRequest(signal);
      const update = await prepare?.(request, signal);
      checkRequest(signal);
      return update ?? undefined;
    };
    const plugins = pluginStream(session.agent.streamFunction, id);
    this.disposePlugins = plugins.dispose;
    session.agent.streamFunction = (model, context, options) => {
      // Context/auth may have awaited since prepareRequest; fence again before plugins.
      checkRequest(options?.signal);
      // A pre-prompt compaction uses its own signal and can finish before a
      // blocked before_agent_start. It isn't a dispatch of the new user turn.
      if (this.turn && options?.signal && options.signal === session.agent.signal) this.turn.dispatched = true;
      if (!this.turn || options?.signal !== session.agent.signal) return plugins.stream(model, context, options);
      // A private chat also receives Host-initiated work. Its manual choices
      // belong to this user turn only, including all of its tool follow-ups.
      const effort = this.turn.scopedThinking;
      if (effort) options = { ...options, reasoning: effort === "off" ? undefined : effort };
      const tier = this.turn.serviceTier;
      if (!tier) return plugins.stream(model, context, options);
      if (!serviceTiers(model)?.includes(tier)) throw new Error("实际模型不支持所选服务速度");
      return plugins.stream(model, context, { ...options, onPayload: async (payload, m) => {
        const body = await options?.onPayload?.(payload, m) ?? payload;
        if (typeof body !== "object" || !body) throw new Error("模型请求格式错误");
        return { ...body, service_tier: tier };
      } });
    };
    // 事件映射状态（msgSeq）闭包在 mapper 内，每会话一份——必须在
    // subscribe 之前创建一次，逐事件重建会重置计数器。
    const mapEvent = createEventMapper(id, emit, {
      mapUserMessage: (wire) => {
        const index = this.pendingQuotes.findIndex(item => item.wire === wire);
        if (index < 0) return undefined;
        const [item] = this.pendingQuotes.splice(index, 1);
        this.session.sessionManager.appendCustomEntry(quoteEntryType, { text: item.text, quote: item.quote, presentation: item.presentation, retryEntryId: item.retryEntryId, context: item.context, attempt: item.attempt });
        return item;
      },
      onMessageEnd: (message, event) => {
        // Pi notifies subscribers before appending the message. The SDK stores
        // the same message object in its entry immediately after notification;
        // defer to the microtask boundary to read the authoritative ID.
        queueMicrotask(() => {
          const manager = session.sessionManager;
          const leaf = manager.getLeafEntry();
          const entry = leaf?.type === "message" && leaf.message === message ? leaf :
            manager.getEntries().find(e => e.type === "message" && e.message === message);
          emit({ ...event, ...(entry ? { entryId: entry.id } : {}) });
        });
      },
      onAssistantMessageStart: (messageId) => {
        this.explicitSkills.consumeOnMessageStart(id, messageId);
      },
      onToolStart: (ev) => {
        this.implicitSkills.onToolExecutionStart(ev);
      },
      onToolEnd: (ev) => {
        this.implicitSkills.onToolExecutionEnd(ev);
      },
    });
    this.unsubscribe = session.subscribe(mapEvent);
  }

  /** 历史回放：把恢复会话的既有 entry 按 v1 事件序列补发（无
   *  delta/thinking 流，只有终态文本与工具卡片配对）。 */
  replay(): void {
    this.replayFn?.();
  }

  deleteMessage(entryId: string): void {
    if (this.closed || this.aborting || this.turn) throw new Error("会话正在运行或取消，请等待完成");
    deleteMessageFromContext(this.session, entryId);
  }

  editMessage(entryId: string, expected: string, text: string): void {
    if (this.closed || this.aborting || this.turn) throw new Error("会话正在运行或取消，请等待完成");
    editMessageInContext(this.session, entryId, expected, text);
  }

  messageEntryIDs(): string[] {
    // Include unflushed prior messages so a later SDK flush cannot attribute
    // them to the next run. Only the final references require disk evidence.
    return this.session.sessionManager.getEntries().filter(e=>e.type==="message").map(e=>e.id);
  }

  sideSnapshot(): { messages: unknown[]; model: string } {
    const model = this.session.model;
    return { messages: this.session.messages, model: model ? `${model.provider}/${model.id}` : "" };
  }

  modelControls(): ModelControls {
    return this.isScoped && !this.directModelControls ? {} : modelControls(this.session.model, this.session.thinkingLevel);
  }

  async setSessionModel(id: string): Promise<SetSessionModelResponse> {
    if (this.isScoped && !this.directModelControls) throw new Error("仅用户 Bot 会话支持切换模型");
    if (this.closed || this.aborting || this.turn || !this.session.isIdle) throw new Error("会话运行期间不能切换模型");
    const resolved = await resolveSessionModel({ model: id });
    if (!resolved.options.model || resolved.resolvedModel !== id ||
        !resolved.modelRuntime.getModels().some(model => `${model.provider}/${model.id}` === id)) {
      throw new Error("此模型不在可用目录中，请刷新模型列表");
    }
    await this.session.modelRuntime.refresh({ allowNetwork: false });
    if (this.closed || this.aborting || this.turn || !this.session.isIdle) throw new Error("会话运行期间不能切换模型");
    await this.session.setModel(resolved.options.model, { persist: false });
    return { sessionId: this.id, resolvedModel: id, textOnlyModel: this.textOnlyModel, modelControls: this.modelControls() };
  }

  sessionUsage(): { contextUsageRatio?: number; sessionCostUSD?: number } {
    try {
      const { contextUsage, cost, tokens } = this.session.getSessionStats();
      const percent = contextUsage?.percent;
      return {
        contextUsageRatio: typeof percent === "number" && Number.isFinite(percent) ? percent / 100 : undefined,
        // The SDK also reports zero when no price has been configured.
        sessionCostUSD: tokens.total > 0 && Number.isFinite(cost) && cost > 0 ? cost : undefined,
      };
    } catch {
      // A historical entry with incomplete usage must not prevent binding or settling the run.
      return { contextUsageRatio: undefined, sessionCostUSD: undefined };
    }
  }

  executionCapabilities(): ExecutionCapabilities {
    const advertisedTools = [...this.session.getActiveToolNames()].sort();
    const activeSet = new Set(advertisedTools);
    const mcpToolServers: Record<string, string> = {};
    for (const [toolName, server] of Object.entries(this.mcpToolServers)) {
      if (activeSet.has(toolName)) mcpToolServers[toolName] = server;
    }
    return {
      readOnly: !!this.promptOptions.readOnly,
      advertisedTools,
      ...(Object.keys(mcpToolServers).length > 0 ? { mcpToolServers } : {}),
      ...structuredClone(this.assignment),
    };
  }

  async messageEntries(): Promise<RunMessageRef[]> {
    const manager = this.session.sessionManager, path = manager.getSessionFile();
    if (!path) return [];
    // Use only committed entries. An idle/user-only session need not have a disk file yet.
    const snapshot = await readSessionSnapshot({ path, id: manager.getSessionId(), cwd: manager.getCwd() }).catch(error => {
      if ((error as NodeJS.ErrnoException).code === "ENOENT") return undefined;
      throw error;
    });
    const entries = snapshot?.getEntries() ?? [];
    return entries.flatMap<RunMessageRef>(entry => {
      if (entry.type !== "message") return [];
      const role = entry.message.role;
      if (entry.message.role === "toolResult") return [{entryId:entry.id,role:"tool" as const,tool:{callId:entry.message.toolCallId,name:entry.message.toolName,isError:entry.message.isError}}];
      if (entry.message.role === "assistant") return [{entryId:entry.id,role:"assistant",usage:usageEvidence(entry.message)}];
      if (role === "user") return [{entryId:entry.id,role}];
      return [];
    });
  }

  /** 编排：按 store → model → toolchain → createAgentSession 的顺序
   *  调用 runtime/ 各模块（行为与旧巨型 create 逐职责等价，对照表见
   *  handoff）。已知差异：unknown model 抛错现发生在 MCP 连接之前
   *  （旧实现先 bridge.ensure 再解析模型；bridge 是进程级幂等单例，
   *  RPC 面无可观察差异）。 */
  static async create(
    req: RuntimeSessionOptions,
    rawEmit: (e: Event) => void,
    services?: SessionServices,
  ): Promise<SessionFactoryResult & { session: PiSession }> {
    const emit = req.botSecrets?.length ? (e: Event) => rawEmit(redactSecretsDeep(e, req.botSecrets)) : rawEmit;
    const [sessionManager, restored] = services?.sessionManager
      ? [services.sessionManager, true] as const
      : await openSessionManager(req);
    // A new-session default must not override the model saved on a restored branch.
    // Legacy text imports can have assistant messages with no model provenance.
    const restoreSelection = restored && !req.model && sessionManager.getBranch().some(e =>
      (e.type === "model_change" && e.provider && e.modelId) ||
      (e.type === "message" && e.message.role === "assistant" && e.message.provider && e.message.model));
    const model = await resolveSessionModel(req, restoreSelection);
    const toolchain = await assembleToolchain(req, emit, { native: services?.native });
    let created: AgentSession | undefined;
    let disposePlugins: (() => void) | undefined;
    try {
      // 委派工具（Plan 05）：统一走 Go NativeBridge ("collab")；
      // Team Bot 会话（req.scope 存在）、计划模式与协作子会话（noDelegation / triggeredBy === "delegation"）严禁挂载 delegate_*。
      const delegationTools = delegationToolsFor(services?.native, {
        noDelegation: req.noDelegation,
        readOnly: req.readOnly,
        scoped: !!req.scope,
        triggeredBy: req.triggeredBy,
      });
      toolchain.options.customTools = [
        ...(toolchain.options.customTools ?? []),
        ...delegationTools,
        ...browserToolsFor(services?.native, req.readOnly),
        ...computerToolsFor(services?.native, req.readOnly),
        ...teamToolsFor(services?.native, req.groupConversation, req.readOnly, !!req.scope),
      ];
      // options 片段只带命中键（不带 undefined），展开合并不会互相覆盖。
      const options: CreateAgentSessionOptions = {
        cwd: req.projectRoot,
        sessionManager,
        modelRuntime: model.modelRuntime,
        ...model.options,
        ...toolchain.options,
      };
      const { session, modelFallbackMessage } = await createAgentSession(options);
      created = session;
      if (services?.restoreAutomaticTools && !req.readOnly) {
        // SDK restores the last transcript loadout, which may have been the
        // plan allowlist. Restore the prior automatic selection; for a cold
        // plan session use the SDK's configured defaults (1.6 default list).
        const defaults = session.settingsManager.getDefaultTools() ?? ["read", "bash", "edit", "write"];
        const active = services.activeTools ?? [...session.getActiveToolNames(), ...defaults];
        // A scoped toolchain contains only Host-authorized custom tools. A
        // cold restore after plan mode has no prior automatic snapshot, and
        // assignments may have changed while plan mode was active.
        const scopedCustom = req.scope ? (toolchain.options.customTools ?? [])
          .filter(t => (t as { exposure?: string }).exposure !== "deferred")
          .map(t => t.name) : [];
        session.setActiveToolsByName([...new Set([...active, ...scopedCustom])]);
      }
      if (restoreSelection) {
        // Pi may silently pick another authenticated provider on restore. Never send
        // this conversation there unless the user chooses it explicitly.
        if (modelFallbackMessage || !session.model) {
          throw new Error(`无法恢复原会话模型，请先检查渠道或显式选择模型再续聊。${modelFallbackMessage ?? ""}`);
        }
        await model.checkEnabled(session.model);
      }
      const sid = sessionManager.getSessionId();
      toolchain.permissions.bind(sid);
      toolchain.questions.bind(sid);
      const pi = new PiSession(sid, session, emit, toolchain.permissions, toolchain.questions, toolchain.promptOptions, !!req.scope, req.directModelControls === true && !!req.scope && !req.groupConversation);
      if (!req.scope && !req.parentSessionId && (!req.triggeredBy || req.triggeredBy === "user")) pi.title = new SessionTitle(session);
      disposePlugins = pi.disposePlugins;
      pi.disposeToolchain = toolchain.dispose;
      pi.mcpToolServers = toolchain.mcpToolServers;
      if (req.botCapabilities) pi.assignment = {botRevision:req.botCapabilities.botRevision,assigned:req.botCapabilities.items.map(({name,kind,revision})=>({name,kind,revision}))};
      if (restored) {
        pi.replayFn = buildReplay(pi.id, sessionManager, emit);
      }
      return {
        session: pi,
        resolvedModel: session.model ? `${session.model.provider}/${session.model.id}` : model.resolvedModel,
        textOnlyModel: pi.textOnlyModel,
        modelFallback: modelFallbackMessage,
      };
    } catch(error) {
      try { created?.dispose(); disposePlugins?.(); }
      finally { toolchain.permissions.close(); toolchain.questions.flush(); await toolchain.dispose(); }
      throw error;
    }
  }

  private async collectAvailableSkills(includeDefaultFallback: boolean): Promise<ActiveSkillDescriptor[]> {
    const descriptors: ActiveSkillDescriptor[] = [];
    const seen = new Set<string>();
    const loaded = this.session.resourceLoader?.getSkills?.()?.skills ?? [];
    for (const sk of loaded) {
      const slug = (sk.baseDir ? basename(sk.baseDir) : sk.name).trim();
      if (!slug) continue;
      seen.add(slug.toLowerCase());
      descriptors.push({ slug, name: sk.name, location: sk.filePath });
    }
    if (includeDefaultFallback && !this.isScoped) {
      const defDir = resolveDefaultSkillsDir();
      if (existsSync(defDir)) {
        const entries = await readdir(defDir, { withFileTypes: true }).catch(() => []);
        for (const ent of entries) {
          if (!ent.isDirectory() || seen.has(ent.name.toLowerCase())) continue;
          const filePath = join(defDir, ent.name, "SKILL.md");
          if (!existsSync(filePath)) continue;
          const raw = await readFile(filePath, "utf8").catch(() => "");
          if (!raw) continue;
          const fm = parseSkillFrontmatter(raw);
          seen.add(ent.name.toLowerCase());
          descriptors.push({ slug: ent.name, name: fm.name ?? ent.name, location: filePath, content: raw });
        }
      }
    }
    return descriptors;
  }

  private get textOnlyModel(): boolean {
    return !!this.session.model && !this.session.model.input.includes("image");
  }

  private checkImageInput(images?: PromptImage[]): void {
    if (images?.length && this.textOnlyModel) throw new Error("当前会话模型不支持图片输入");
  }

  async prompt(
    text: string,
    images?: PromptImage[],
    rolePurpose?: RolePurpose,
    turnContext?: PromptTurnContext,
  ): Promise<void> {
    if (this.closed) throw new Error("会话已关闭");
    if (this.aborting || this.turn) throw new Error("会话正在运行或取消，请等待完成");
    finishPendingMessageDeletions(this.session);
    finishPendingMessageEdits(this.session);
    this.checkImageInput(images);
    this.promptOptions.rolePurpose = rolePurpose;
    const { thinkingLevel, serviceTier } = turnContext ?? {};
    const turn: PromptTurn = { dispatched: false, cancelled: false, serviceTier };
    if (thinkingLevel !== undefined || serviceTier !== undefined) {
      const controls = this.modelControls();
      if (serviceTier !== undefined && !controls.serviceTiers?.includes(serviceTier)) throw new Error("当前会话模型不支持所选服务速度");
      if (thinkingLevel !== undefined) {
        const level = this.session.getAvailableThinkingLevels().find(l => l === thinkingLevel);
        if (!level || !controls.thinkingLevels?.includes(level)) throw new Error("当前会话模型不支持所选思考强度");
        if (this.isScoped) turn.scopedThinking = level;
        else this.session.setThinkingLevel(level);
      }
    }
    this.turn = turn;
    try {
      let skillContext: string | undefined;
      const wantsSkills = Boolean(turnContext?.skillMentions?.length) || text.includes("/skill:");
      if (wantsSkills) {
        const availableSkills = await this.collectAvailableSkills(true);
        const expanded = await this.explicitSkills.preparePrompt(
          text,
          availableSkills,
          turnContext?.skillMentions,
        );
        if (expanded.activations.length > 0) {
          const suffix = `\n\n${text}`;
          skillContext = expanded.expandedPrompt.endsWith(suffix)
            ? expanded.expandedPrompt.slice(0, expanded.expandedPrompt.length - suffix.length)
            : expanded.expandedPrompt;
        }
      } else {
        this.explicitSkills.clear();
      }
      if (this.closed || turn.cancelled) {
        throw new Error("回合已取消");
      }
      this.promptOptions.planningContext = turnContext?.planningContext?.trim() || undefined;
      this.promptOptions.vaultContext = turnContext?.vaultContext;
      this.promptOptions.skillContext = skillContext;

      this.permissions.beginTurn();
      const quote = turnContext?.quote;
      const presentation = turnContext?.presentation;
      const wire = quote ? quotedPayload(text, quote) : text;
      const retryEntryId = turnContext?.retryEntryId;
      if (retryEntryId) {
        const original = this.session.sessionManager.getEntry(retryEntryId);
        if (this.isScoped || original?.type !== "message" || original.message.role !== "user") throw new Error("原消息不可重试");
        const parent = original.parentId ? this.session.sessionManager.getEntry(original.parentId) : undefined;
        const saved = parent?.type === "custom" && parent.customType === quoteEntryType ? (parent.data as QuotedMessage).context : undefined;
        this.promptOptions.planningContext = saved?.planning;
        this.promptOptions.vaultContext = saved?.vault;
        const result = await this.session.navigateTree(retryEntryId, { summarize: false });
        if (result.cancelled || turn.cancelled) throw new Error("重试已取消");
      }
      const attempt = !this.isScoped && turnContext?.runId ? {
        id: turnContext.runId, thinking: thinkingLevel, tier: serviceTier,
        plan: this.promptOptions.readOnly, fullAccess: this.promptOptions.fullAccess,
      } : undefined;
      if (quote || presentation || retryEntryId || attempt) {
        const context = attempt ? { planning: this.promptOptions.planningContext, vault: this.promptOptions.vaultContext } : undefined;
        this.pendingQuotes.push({ text, quote, presentation, wire, retryEntryId, attempt, context });
      }
      await this.session.prompt(wire, {
        images: images?.map(({ data, mimeType }) => ({ type: "image" as const, data, mimeType })),
        preflightResult: disposition => {
          // An input/auth wait can finish after abort() observed an idle SDK.
          // Arm the new SDK run before agent_start. Throwing here strands it busy.
          if (disposition === "started" && turn.cancelled) this.abortSdk(turn);
        },
      });
      if (turn.cancelled && !turn.dispatched) throw new Error("回合已取消");
    } finally {
      this.promptOptions.planningContext = undefined;
      this.promptOptions.vaultContext = undefined;
      this.promptOptions.skillContext = undefined;
      this.explicitSkills.clear();
      this.implicitSkills.clear();
      this.pendingQuotes.length = 0;
      try { if (turn.drain) await turn.drain; }
      finally { this.turn = undefined; }
    }
  }

  async steer(text: string, images?: PromptImage[], quote?: string, presentation?: MessagePresentation): Promise<boolean> {
    if (this.closed || this.aborting || !this.turn || this.turn.cancelled || this.session.isIdle) {
      return false;
    }
    this.checkImageInput(images);
    const item = quote || presentation ? { text, quote, presentation, wire: quote ? quotedPayload(text, quote) : text } : undefined;
    if (item) this.pendingQuotes.push(item);
    try {
      await this.session.steer(item?.wire ?? text, images?.map(({ data, mimeType }) => ({ type: "image" as const, data, mimeType })));
    } catch (error) {
      if (item) { const index = this.pendingQuotes.indexOf(item); if (index >= 0) this.pendingQuotes.splice(index, 1); }
      throw error;
    }
    return true;
  }

  private abortSdk(turn?: PromptTurn): Promise<void> {
    if (turn?.drain) return turn.drain;
    if (!this.aborting) {
      const drain = this.session.abort();
      this.aborting = drain;
      // A preflight caller can return while this is pending. Observe rejection
      // immediately; the owning prompt still joins the original promise.
      const clear = () => { this.aborting = undefined; };
      void drain.then(clear, clear);
    }
    if (turn) turn.drain = this.aborting;
    return this.aborting;
  }

  private stop(): Promise<void> {
    const turn = this.turn;
    if (turn) turn.cancelled = true;
    this.questions.flush();
    if (turn && !turn.dispatched && !this.session.isCompacting) {
      // The stream gate and tool permissions are revoked synchronously. The
      // original prompt retains this.turn until the SDK releases its hooks.
      if (!this.session.isIdle) this.abortSdk(turn);
      return Promise.resolve();
    }
    // A provider or tool may already have work in progress. Signal it and
    // wait for the SDK to finish it before acknowledging stop or disposing.
    return this.abortSdk(turn);
  }

  abort(): Promise<void> {
    if (this.closing) return this.closing;
    this.permissions.flush();
    return this.stop();
  }

  async compact(customInstructions?: string): Promise<CompactionResult> {
    // SDK 负责摘要算法、token 预算、appendCompaction 与上下文重建。
    return this.session.compact(customInstructions);
  }

  setThinkingLevel(level: string): { level: string; available: string[] } {
    this.session.setThinkingLevel(level as never);
    return {
      level: this.session.thinkingLevel,
      available: this.session.getAvailableThinkingLevels(),
    };
  }

  close(): Promise<void> {
    if (this.closing) return this.closing;
    this.closed = true;
    this.title?.cancel();
    this.title = undefined;
    this.permissions.close();
    this.closing = this.stop().finally(async () => {
      this.unsubscribe();
      try { this.session.dispose(); }
      finally { this.disposePlugins(); await this.disposeToolchain?.(); }
    });
    return this.closing;
  }
}

/** R-M0.2 会话工厂：真实 Pi SDK 会话（含模型解析结果）。 */
export const piSessionFactory: SessionFactory = (req, emit, services) => {
  return PiSession.create(req, emit, services);
};

/** Echo 会话工厂：mock 实现经本文件保持原导出路径（main.ts 不改）。 */
export { echoSessionFactory } from "./runtime/echo";
