import { providerErrorCategory } from "./provider-error";
import { capabilityManifest } from "./capabilities";
import { hasReadOnlyNativeActions, isNativeActionReadOnlyAllowed } from "../native/bridge";
// Connection-owned live sessions. This owns product run identity and lifecycle,
// not the Pi agent loop. A view switch must never construct a second Agent.
import { validRolePurpose } from "../prompt";
import { randomUUID } from "node:crypto";
import type { DeleteSessionMessageRequest, EditSessionMessageRequest, Event, PromptRequest, SessionRequest, SessionResponse, RunStatusResponse, SessionScope, QuiesceRunRequest, QuiesceRunResponse, SteerSessionRequest, SteerSessionResponse, SetSessionModelRequest, SetSessionModelResponse } from "../protocol";
import { validPresentation } from "./quoted-message";
import { ERR_CODE_RUN_NOT_ACTIVE } from "../protocol";
import type { RpcContext } from "../rpc";
import type { LocalSession } from "../session";
import { SessionManager } from "@earendil-works/pi-coding-agent";
import { lstat } from "node:fs/promises";
import { deleteMessageFromContext } from "./message-deletion";
import { editMessageInContext } from "./message-edit";
import { projectKey, sessionMetadata, welcomeEntryID } from "./session-metadata";
import { SessionMetadataStore } from "./session-metadata";
import { scopeKey, scopedAgentRoot, sessionDirFor } from "./store";
import { RunAlreadyAcceptedError, RunReceipts } from "./run-receipts";
import { activeSessionSpan, setActiveSessionSpan, startSableSpan } from "./telemetry";
import { redactSecretsDeep } from "./secrets";

interface Run {
  id: string;
  abort: AbortController;
  cancelled: boolean;
  interrupted: boolean;
  lastOutcome?: Event["outcome"];
  lastError?: string;
  needsAttention?: string;
}

interface LiveSession {
  configuration?: string;
  environment?: string;
  receipts?: RunReceipts;
  scope?: string;
  metadata?: SessionMetadataStore;
  project: string;
  owner: AbortSignal | undefined;
  session?: LocalSession;
  response?: SessionResponse;
  replaying: boolean;
  replayCount?: number;
  run?: Run;
  usedRuns: Set<string>;
  readOnly?: boolean;
  automaticTools?: string[];
}

class SessionLifecycle {
  private readonly live = new Map<string, LiveSession>();
  private readonly creating = new Map<string, Promise<SessionResponse>>();
  private readonly creationBindings = new Map<string, {project:string;scope:string;owner?:AbortSignal}>();
  private readonly pendingManagers = new Map<string, { project: string; scope: string; owner?: AbortSignal; manager: SessionManager; automaticTools?: string[] }>();
  private readonly quiescing = new Set<string>();
  private readonly retiring = new Map<string, Promise<QuiesceRunResponse>>();
  private readonly retiredRuns = new Set<string>();
  private readonly mutations = new Set<string>();

  reserveMutation(id: string): () => void {
    if (typeof id !== "string" || !id || this.mutations.has(id) || this.creating.has(id) || this.quiescing.has(id)) throw new Error("session is changing");
    this.mutations.add(id);
    return () => { this.mutations.delete(id); };
  }

  async setSessionModel(req: SetSessionModelRequest, ctx: RpcContext): Promise<SetSessionModelResponse> {
    if (typeof req.sessionId !== "string" || !req.sessionId || typeof req.model !== "string" || !req.model || req.model.length > 512) throw new Error("invalid session model");
    const entry = this.entry(ctx, req.sessionId);
    if (!entry?.session) throw new Error("session not found");
    if (entry.scope) {
      if (!req.scope || !req.projectRoot || scopeKey(req.scope) !== entry.scope || projectKey(req.projectRoot) !== entry.project) throw new Error("session scope mismatch");
    } else if (req.scope || req.projectRoot) throw new Error("session scope mismatch");
    if (entry.run) throw new Error("会话运行期间不能切换模型");
    if (!entry.session.setSessionModel) throw new Error("当前运行时不支持切换模型");
    const release = this.reserveMutation(req.sessionId);
    try {
      const previous = entry.response?.resolvedModel;
      const result = await entry.session.setSessionModel(req.model);
      if (result.sessionId !== req.sessionId || result.resolvedModel !== req.model) throw new Error("模型切换结果不匹配");
      if (entry.scope) {
        try { await entry.metadata!.setModel(entry.project, req.sessionId, req.model); }
        catch (error) {
          try {
            if (!previous) throw new Error("missing previous model");
            await entry.session.setSessionModel(previous);
          } catch {
            await entry.session.close();
            throw new Error("模型保存失败且无法恢复原模型，请重新连接会话", { cause: error });
          }
          throw error;
        }
      }
      entry.response = { ...entry.response!, ...result };
      return result;
    } finally { release(); }
  }

  async quiesce(req: QuiesceRunRequest, ctx: RpcContext): Promise<QuiesceRunResponse> {
    if (this.mutations.has(req.sessionId)) throw new Error("session is changing");
    const receipts = new RunReceipts(req);
    if (typeof req.runId !== "string" || !req.runId || req.runId.length > 128) throw new Error("invalid runId");
    const verify = () => {
      const creating=this.creationBindings.get(req.sessionId);
      if (creating && (creating.owner!==ctx.signal || creating.project!==projectKey(req.projectRoot) || creating.scope!==scopeKey(req.scope))) throw new Error("creating session scope/owner mismatch");
      this.assertScope(ctx,req.sessionId,req.scope);
      const entry=this.entry(ctx,req.sessionId);
      if (entry && entry.project!==projectKey(req.projectRoot)) throw new Error("session project mismatch");
      if (entry?.run && entry.run.id!==req.runId) throw new Error("another run is active");
      if (!entry && ctx.sessions.has(req.sessionId)) throw new Error("untracked session cannot be quiesced");
    };
    verify();
    const pending=this.retiring.get(req.sessionId);
    if (pending) { await pending; return this.quiesce(req,ctx); }
    this.quiescing.add(req.sessionId);
    const task=(async()=>{
      const creating=this.creating.get(req.sessionId);
      if (creating) await creating;
      verify();
      this.retiredRuns.add(JSON.stringify([req.sessionId,req.runId]));
      this.cancel(ctx,req.sessionId,true,req.runId);
      // Reserve a missing receipt as an uncertain accepted request, never a
      // fabricated success/cancellation. This also fences future connections.
      if ((await receipts.read(req.runId)).state==="unknown") {
        try { await receipts.accept(req.runId); }
        catch (error) {
          if (!(error instanceof RunAlreadyAcceptedError)) throw error;
          // An in-flight accept may have won the exclusive create. Validate it
          // before continuing; never swallow a write/fsync failure as a race.
          if ((await receipts.read(req.runId)).state==="unknown") throw error;
        }
      }
      const session=ctx.sessions.get(req.sessionId);
      if (session) {
        session.permissions?.flush("正在核对未知运行，未授权操作已阻止");
        session.questions?.flush();
        await session.close(); // Unlike legacy closeSession, never swallow failure.
        if (ctx.sessions.get(req.sessionId)===session) ctx.sessions.delete(req.sessionId);
      }
      const receipt=await receipts.read(req.runId);
      this.quiescing.delete(req.sessionId);
      return {...receipt,quiesced:true};
    })();
    this.retiring.set(req.sessionId,task);
    try { return await task; }
    finally { if (this.retiring.get(req.sessionId)===task) this.retiring.delete(req.sessionId); }
    // Failure leaves the session fenced; an explicit retry may finish closing.
  }

  private entry(ctx: RpcContext, id: string): LiveSession | undefined {
    const entry = this.live.get(id);
    if (entry && entry.session === ctx.sessions.get(id)) {
      if (entry.owner !== ctx.signal) throw new Error("session belongs to another connection");
      return entry;
    }
  }

  project(ctx: RpcContext, id: string): string | undefined {
    return this.entry(ctx, id)?.project;
  }

  assertScope(ctx: RpcContext,id: string,scope?: SessionScope): void {
    const key=scopeKey(scope);
    const entry=this.entry(ctx,id);
    if(entry && (entry.scope??"")!==key) throw new Error("scoped metadata/session scope mismatch");
  }

  running(ctx: RpcContext,id: string): boolean { return !!this.entry(ctx,id)?.run; }

  session(ctx: RpcContext, id: string): LocalSession {
    this.entry(ctx, id); // Enforce ownership even for non-prompt RPCs.
    const session = ctx.sessions.get(id);
    if (!session) throw new Error(`unknown session: ${id}`);
    return session;
  }

  async deleteMessage(req: DeleteSessionMessageRequest, ctx: RpcContext): Promise<void> {
    const project = projectKey(req.projectRoot);
    scopeKey(req.scope);
    const release = this.reserveMutation(req.sessionId);
    try {
      if (this.pendingManagers.has(req.sessionId)) throw new Error("session is changing");
      this.assertScope(ctx, req.sessionId, req.scope);
      const entry = this.entry(ctx, req.sessionId);
      if (req.entryId === welcomeEntryID) {
        if (!entry && ctx.sessions.has(req.sessionId)) throw new Error("untracked live session");
        if (!req.scope || (entry && (entry.project !== project || entry.run))) throw new Error("welcome message cannot be deleted in this session");
        const metadata = new SessionMetadataStore(scopedAgentRoot({ projectRoot: project, scope: req.scope }));
        await metadata.deleteWelcome(project, req.sessionId);
        return;
      }
      if (entry) {
        if (entry.project !== project) throw new Error("session project mismatch");
        if (entry.run) throw new Error("会话正在运行，请等待完成后删除消息");
        const session = this.session(ctx, req.sessionId);
        if (!session.deleteMessage) throw new Error("当前会话不支持删除消息");
        session.deleteMessage(req.entryId);
        return;
      }
      if (ctx.sessions.has(req.sessionId)) throw new Error("untracked live session");
      const dir = sessionDirFor(project, scopedAgentRoot({ projectRoot: project, scope: req.scope }));
      const infos = await SessionManager.list(project, dir);
      const hit = infos.find(info => info.id === req.sessionId && projectKey(info.cwd) === project);
      if (!hit) throw new Error("session history not found");
      const stat = await lstat(hit.path);
      if (!stat.isFile() || stat.isSymbolicLink()) throw new Error("invalid session history file");
      ctx.signal?.throwIfAborted();
      ctx.requestSignal?.throwIfAborted();
      const manager = SessionManager.open(hit.path, dir);
      const header = manager.getHeader();
      if (!header || header.id !== req.sessionId || projectKey(header.cwd) !== project) throw new Error("session history changed");
      deleteMessageFromContext({ sessionManager: manager, isIdle: true, refreshContext() {} }, req.entryId);
    } finally { release(); }
  }

  async editMessage(req: EditSessionMessageRequest, ctx: RpcContext): Promise<void> {
    const project = projectKey(req.projectRoot);
    scopeKey(req.scope);
    const release = this.reserveMutation(req.sessionId);
    try {
      if (this.pendingManagers.has(req.sessionId)) throw new Error("session is changing");
      this.assertScope(ctx, req.sessionId, req.scope);
      const entry = this.entry(ctx, req.sessionId);
      if (entry) {
        if (entry.project !== project) throw new Error("session project mismatch");
        if (entry.run) throw new Error("会话正在运行，请等待完成后编辑消息");
        const session = this.session(ctx, req.sessionId);
        if (!session.editMessage) throw new Error("当前会话不支持编辑消息");
        session.editMessage(req.entryId, req.expectedText, req.text);
        return;
      }
      if (ctx.sessions.has(req.sessionId)) throw new Error("untracked live session");
      const dir = sessionDirFor(project, scopedAgentRoot({ projectRoot: project, scope: req.scope }));
      const infos = await SessionManager.list(project, dir);
      const hit = infos.find(info => info.id === req.sessionId && projectKey(info.cwd) === project);
      if (!hit) throw new Error("session history not found");
      const stat = await lstat(hit.path);
      if (!stat.isFile() || stat.isSymbolicLink()) throw new Error("invalid session history file");
      ctx.signal?.throwIfAborted();
      ctx.requestSignal?.throwIfAborted();
      const manager = SessionManager.open(hit.path, dir);
      const header = manager.getHeader();
      if (!header || header.id !== req.sessionId || projectKey(header.cwd) !== project) throw new Error("session history changed");
      editMessageInContext({ sessionManager: manager, isIdle: true, refreshContext() {} }, req.entryId, req.expectedText, req.text);
    } finally { release(); }
  }

  async create(req: SessionRequest, ctx: RpcContext): Promise<SessionResponse> {
    if (req.sessionId && this.quiescing.has(req.sessionId)) throw new Error("session is being quiesced");
    if (req.sessionId && this.mutations.has(req.sessionId)) throw new Error("session is changing");
    const project = projectKey(req.projectRoot);
    const scope = scopeKey(req.scope);
    let pending: { project: string; scope: string; owner?: AbortSignal; manager: SessionManager; automaticTools?: string[] } | undefined;
    if (req.botConfig !== undefined && (!scope || !req.botConfig || typeof req.botConfig.name !== "string" || !req.botConfig.name.trim() ||
      [...req.botConfig.name].length > 40 || typeof req.botConfig.instructions !== "string" ||
      Buffer.byteLength(req.botConfig.instructions) > 32768 || !Number.isSafeInteger(req.botConfig.revision) || req.botConfig.revision < 1)) {
      throw new Error("invalid scoped Bot configuration");
    }
    if (req.groupConversation !== undefined && (typeof req.groupConversation !== "boolean" || req.groupConversation && !scope)) throw new Error("group conversation requires a product scope");
    if (req.directModelControls && (!scope || req.groupConversation)) throw new Error("Bot private chat required for scoped model controls");
    if (req.fullAccess !== undefined && typeof req.fullAccess !== "boolean") throw new Error("invalid full access mode");
    if (req.fullAccess && req.readOnly) throw new Error("full access and plan mode are mutually exclusive");
    req = {...req, botCapabilities: capabilityManifest(req)};
    const configuration = scope ? JSON.stringify([req.model ?? "",req.botConfig?.name ?? "",req.botConfig?.instructions ?? "",req.botConfig?.revision ?? 0,req.groupConversation ?? false,req.botCapabilities ?? null,req.directModelControls ?? false,req.readOnly === true,req.fullAccess === true]) : JSON.stringify([req.projectTrusted === true, req.readOnly === true, req.fullAccess === true]);
    const environment = scope ? JSON.stringify([req.groupNotice ?? "",req.protectedPaths ?? [],req.botSecrets ?? []]) : "";
    let replacing: LiveSession | undefined;
    if (req.sessionId) {
      // Re-check after every awaited creator: a waiting caller may have begun a
      // configuration replacement before this continuation resumes.
      while (this.creating.has(req.sessionId)) await this.creating.get(req.sessionId);
      pending = this.pendingManagers.get(req.sessionId);
      if (pending && (pending.project !== project || pending.scope !== scope || pending.owner !== ctx.signal)) throw new Error("session project/scope/owner mismatch");
      ctx.requestSignal?.throwIfAborted();
      if (this.quiescing.has(req.sessionId)) throw new Error("session is being quiesced");
      if (this.mutations.has(req.sessionId)) throw new Error("session is changing");
      const existing = this.entry(ctx, req.sessionId);
      if (existing) {
        if (existing.project !== project) throw new Error("session project mismatch");
        if ((existing.scope ?? "") !== scope) throw new Error("session scope mismatch");
        if (!scope && existing.configuration !== configuration) {
          if (existing.run) throw new Error("cannot change project trust during a run");
          replacing = existing;
        } else if (scope && existing.configuration !== configuration) {
          if (existing.run) throw new Error("cannot reconfigure a running Bot");
          const oldConfiguration = JSON.parse(existing.configuration!);
          const nextConfiguration = JSON.parse(configuration);
          // A mode change replaces the toolchain without changing the Bot's
          // revision. All Bot configuration changes still require a newer one.
          if (JSON.stringify(oldConfiguration.slice(0, -2)) !== JSON.stringify(nextConfiguration.slice(0, -2)) &&
              (req.botConfig?.revision ?? 0) <= oldConfiguration[3]) throw new Error("stale Bot configuration");
          replacing = existing;
        } else if (scope && existing.environment !== environment) {
          if (existing.run) throw new Error("cannot reconfigure a running Bot");
          replacing = existing;
        }
        if (!replacing) {
        // Compatibility for views that have not adopted the application cache:
        // idle restore can request a fresh transcript, but never a new Agent.
        let replayEvents = 0;
        if (!req.reuseLive && !existing.run) {
          existing.replaying = true;
          const before = existing.replayCount ?? 0;
          try { existing.session!.replay?.(); }
          finally { existing.replaying = false; }
          replayEvents = (existing.replayCount ?? 0) - before;
        }
        return { ...existing.response!, ...existing.session!.sessionUsage?.(), modelControls: existing.session!.modelControls?.(), replayEvents };
        }
      }
      // Never replace an untracked live session (e.g. one created by an import).
      if (!replacing && ctx.sessions.has(req.sessionId)) throw new Error("session already open");
    }
    const create = async () => {
      const sessionManager = replacing?.session?.sessionManagerForReplacement?.() ?? pending?.manager;
      const automaticTools = replacing && !replacing.readOnly ? replacing.session?.activeToolsForReplacement?.() : replacing?.automaticTools ?? pending?.automaticTools;
      if (req.sessionId && sessionManager && !pending) {
        const id = req.sessionId;
        this.pendingManagers.set(id, { project, scope, owner: ctx.signal, manager: sessionManager, automaticTools });
        ctx.signal?.addEventListener("abort", () => { if (this.pendingManagers.get(id)?.manager === sessionManager) this.pendingManagers.delete(id); }, { once: true });
      }
      if (replacing) {
        await replacing.session!.close();
        ctx.sessions.delete(req.sessionId!);
      }
      const entry: LiveSession = { project, owner: ctx.signal, replaying: false, usedRuns: new Set() };
      entry.configuration = configuration;
      entry.environment = environment;
      entry.scope = scope;
      entry.readOnly = req.readOnly === true;
      entry.automaticTools = automaticTools;
      entry.metadata = scope ? new SessionMetadataStore(scopedAgentRoot(req)) : sessionMetadata;
      const native = ctx.native ? {
        has: (capability: string) => ctx.native!.has(capability) && (!req.readOnly || hasReadOnlyNativeActions(capability)),
        call: async (capability: string, action: string, args: unknown, signal?: AbortSignal, timeoutMs?: number) => {
          const run = entry.run;
          if ((req.readOnly && !isNativeActionReadOnlyAllowed(capability, action)) || !run || run.cancelled || run.interrupted || !entry.session) throw new Error("native call requires an active authorized run");
          const signals = [run.abort.signal, ...(ctx.signal ? [ctx.signal] : []), ...(signal ? [signal] : [])];
          return ctx.native!.call({sessionId:entry.session.id,runId:run.id,projectRoot:project,capability,action,args,timeoutMs}, AbortSignal.any(signals));
        },
      } : undefined;
      const savedModel = scope && req.sessionId ? (await entry.metadata.read(project)).models?.[req.sessionId] : undefined;
      const result = await ctx.sessionFactory({ ...req, projectRoot: project, ...(savedModel ? { model: savedModel } : {}) }, (event) => {
        // Only the prompt settlement below can report a terminal run. Echo and
        // older adapters may also emit session-end; those would ring twice.
        if (event.type === "session-end") return;
        if (event.type === "session-title-changed") {
          if (!scope) ctx.emit({ ...event, projectRoot: project });
          return;
        }
        if (entry.replaying) entry.replayCount = (entry.replayCount ?? 0) + 1;
        const run = entry.run;
        if (run && event.type === "message-end" && event.role === "assistant") {
          run.lastOutcome = event.outcome;
          run.lastError = event.error;
        }
        ctx.emit({ ...event,
          ...(run ? { runId: run.id } : {}),
          ...(entry.replaying ? { replay: true } : {}),
        });
      }, { native, sessionManager, activeTools: automaticTools, restoreAutomaticTools: !req.readOnly && (!!scope || !!(replacing || pending)) });
      if (ctx.signal?.aborted || ctx.requestSignal?.aborted) { await result.session.close(); throw new Error("connection closed during session creation"); }
      if ((req.sessionId && result.session.id !== req.sessionId) || ctx.sessions.has(result.session.id)) {
        await result.session.close().catch(() => {});
        throw new Error("session ID mismatched or already owned by a live instance");
      }
      entry.session = result.session;
      if (scope && req.directModelControls && req.botConfig) {
        try { await entry.metadata.ensureWelcome(project, result.session.id, redactSecretsDeep(req.botConfig.name, req.botSecrets)); }
        catch (error) { await result.session.close().catch(() => {}); throw error; }
      }
      if (scope) entry.receipts = new RunReceipts({ projectRoot: project, scope: req.scope!, sessionId: result.session.id });
      entry.response = { sessionId: result.session.id, ...result.session.sessionUsage?.(), modelControls: result.session.modelControls?.(),
        resolvedModel: result.resolvedModel, textOnlyModel: result.textOnlyModel, modelFallback: result.modelFallback };
      this.live.set(result.session.id, entry);
      ctx.sessions.set(result.session.id, result.session);
      const disconnect = () => {
        if (entry.run) { entry.run.interrupted = true; entry.run.abort.abort(); }
      };
      ctx.signal?.addEventListener("abort", disconnect, { once: true });
      const close = result.session.close.bind(result.session);
      result.session.close = async () => {
        if (entry.run) { entry.run.cancelled = true; entry.run.abort.abort(); }
        ctx.signal?.removeEventListener("abort", disconnect);
        await close();
        if (this.live.get(result.session.id) === entry) this.live.delete(result.session.id);
      };
      // Existing client compatibility: initial restore still replays once;
      // the app-level session manager buffers early events before attaching UI.
      entry.replaying = true;
      try {
        if (!replacing || !req.reuseLive) {
          const welcome = scope ? (await entry.metadata.read(project)).welcomes?.[result.session.id] : undefined;
          if (welcome && !welcome.deleted) {
            entry.replayCount = (entry.replayCount ?? 0) + 1;
            ctx.emit({ type: "message-end", sessionId: result.session.id, messageId: "hist-welcome", entryId: welcomeEntryID, role: "assistant", text: welcome.text, replay: true });
          }
          result.session.replay?.();
        }
      }
      catch (error) {
        ctx.sessions.delete(result.session.id);
        await result.session.close().catch(() => {});
        throw error;
      } finally { entry.replaying = false; }
      entry.response.replayEvents = entry.replayCount ?? 0;
      if (req.sessionId) this.pendingManagers.delete(req.sessionId);
      return entry.response;
    };
    if (req.sessionId) this.creationBindings.set(req.sessionId,{project,scope,owner:ctx.signal});
    const task = create();
    if (req.sessionId) this.creating.set(req.sessionId, task);
    try { return await task; }
    finally {
      if (req.sessionId && this.creating.get(req.sessionId) === task) { this.creating.delete(req.sessionId);this.creationBindings.delete(req.sessionId); }
    }
  }

  discardPending(ctx: RpcContext, id: string, project?: string, scope?: SessionScope): void {
    const pending = this.pendingManagers.get(id);
    if (!pending) return;
    if (pending.owner !== ctx.signal || (project !== undefined && (pending.scope !== scopeKey(scope) || pending.project !== projectKey(project)))) throw new Error("session project/scope/owner mismatch");
    this.pendingManagers.delete(id);
  }

  async prompt(req: PromptRequest, ctx: RpcContext): Promise<void> {
	if (req.quote !== undefined && typeof req.quote !== "string") throw new Error("invalid quote");
	if (req.presentation !== undefined && !validPresentation(req.presentation, req.text, req.images?.length ?? 0)) throw new Error("invalid message presentation");
    if (this.quiescing.has(req.sessionId) || this.retiredRuns.has(JSON.stringify([req.sessionId,req.runId]))) throw new Error("run/session has been quiesced");
    if (this.creating.has(req.sessionId) || this.mutations.has(req.sessionId)) throw new Error("session configuration is changing");
    if (req.automation && (req.thinkingLevel !== undefined || req.serviceTier !== undefined) && this.entry(ctx,req.sessionId)?.scope) throw new Error("自动化运行不接受私聊模型选项");
    if (!validRolePurpose(req.rolePurpose)) throw new Error("invalid rolePurpose");
    const session = this.session(ctx, req.sessionId);
    // The fallback exists for directly injected test sessions. Production
    // sessions always enter through create().
    let entry = this.entry(ctx, req.sessionId);
    if (!entry) {
      entry = { project: "", owner: ctx.signal, session, replaying: false, usedRuns: new Set() };
      this.live.set(req.sessionId, entry);
    }
    if (entry.run) throw new Error("session already running");
    if (req.retryEntryId !== undefined && (entry.scope || typeof req.retryEntryId !== "string" || !req.retryEntryId || req.retryEntryId.length > 128)) throw new Error("invalid retry target");
    if (req.runId !== undefined && (typeof req.runId !== "string" || !req.runId || req.runId.length > 128)) {
      throw new Error("invalid runId");
    }
    const run: Run = { abort: new AbortController(), id: req.runId ?? randomUUID(), cancelled: false, interrupted: false };
    if (entry.usedRuns.has(run.id)) throw new Error("runId already used");
    session.permissions?.setAutomation(req.automation, (reason) => {
      run.needsAttention = reason;
      run.abort.abort();
      // Cancel after the tool hook has returned its denial, without awaiting
      // the same SDK turn from inside that hook.
      queueMicrotask(() => { void session.abort().catch(() => {}); });
    });
    entry.run = run;
    entry.usedRuns.add(run.id);
    const capabilities = session.executionCapabilities?.();
    let priorEntries = new Set<string>();
    try {
      if (entry.receipts) await entry.receipts.accept(run.id);
      if (entry.receipts) {
        priorEntries = new Set(session.messageEntryIDs?.() ?? (await session.messageEntries?.() ?? []).map(m=>m.entryId));
      }
      // Merely opening an archived transcript must not unarchive it. Sending
      // does; finish persistence before starting any model/tool work.
      if (entry.project) await (entry.metadata ?? sessionMetadata).setArchived(entry.project, req.sessionId, false);
    } catch (error) {
      entry.run = undefined;
      throw error;
    }
    const settle = async (error?: unknown, rejected = false): Promise<Event["outcome"] | undefined> => {
      if (entry.run !== run) return undefined;
      run.abort.abort();
      const outcome = run.needsAttention ? "needs_attention" : run.interrupted ? "interrupted" : run.cancelled ? "cancelled"
        : rejected || run.lastOutcome === "failed" ? "failed"
        : run.lastOutcome === "cancelled" ? "cancelled" : "succeeded";
      const message = run.needsAttention ?? (error instanceof Error ? error.message
        : rejected ? String(error ?? "任务执行失败") : run.lastError);
      const receipt: RunStatusResponse = { sessionId: req.sessionId, runId: run.id, state: outcome,
        ...(capabilities ? {capabilities} : {}),
        ...((outcome === "failed" || outcome === "needs_attention") && message ? { error: outcome === "failed" ? providerErrorCategory(message) : message } : {}) };
      try {
        if (entry.receipts && session.messageEntries) {
          const messages = (await session.messageEntries()).filter(m=>!priorEntries.has(m.entryId));
          if (messages.length) receipt.messages=messages;
        }
        await entry.receipts?.settle(receipt);
      } catch {
        // Never report a durable success when the receipt did not commit.
        entry.run = undefined;
        ctx.emit({ type: "session-end", sessionId: req.sessionId, runId: run.id, outcome: "interrupted", error: "run receipt could not be persisted" });
        return "interrupted";
      }
      entry.run = undefined;
      ctx.emit({ type: "session-end", sessionId: req.sessionId, runId: run.id, outcome, ...session.sessionUsage?.(), ...(receipt.error ? { error: receipt.error } : {}), ...(receipt.messages ? {messages:receipt.messages} : {}), ...(receipt.capabilities ? {capabilities:receipt.capabilities} : {}) });
      return outcome;
    };
    void Promise.resolve()
      .then(() =>
        startSableSpan()(
          "sable.session.prompt",
          { scoped: Boolean(entry.scope), read_only: Boolean(capabilities?.readOnly) },
          async (span) => {
            setActiveSessionSpan(req.sessionId, span);
            let outcome: Event["outcome"] | undefined;
            try {
              if (run.cancelled || run.interrupted || ctx.signal?.aborted) {
                if (ctx.signal?.aborted) run.interrupted = true;
                outcome = await settle();
              } else {
                try {
                  await session.prompt(req.text, req.images, req.rolePurpose, {
                    runId: run.id,
                    retryEntryId: req.retryEntryId,
                    thinkingLevel: req.thinkingLevel, serviceTier: req.serviceTier,
                    planningContext: req.planningContext,
                    vaultContext: req.vaultContext,
                    skillMentions: req.skillMentions,
					quote: req.quote,
					presentation: req.presentation,
                  });
                  outcome = await settle();
                  if (outcome === "succeeded" && !req.automation && !ctx.signal?.aborted) {
                    void session.title?.generate(req.text).catch(() => {});
                  }
                } catch (error) {
                  outcome = await settle(error, true);
                }
              }
            } finally {
              if (activeSessionSpan(req.sessionId) === span) setActiveSessionSpan(req.sessionId, undefined);
              if (outcome) {
                span.setAttributes({ outcome });
                if (outcome === "failed" || outcome === "interrupted") {
                  span.setStatus({ status: "error" });
                }
              }
            }
          },
        ),
      )
      .catch(() => {});
  }

  cancel(ctx: RpcContext, id: string, interrupted = false, runId?: string): boolean {
    const entry = this.entry(ctx, id);
    const run = entry?.run;
    if (runId && run?.id !== runId) {
      // Cancellation may reach the socket before the prompt. Reserve its ID so
      // that a late request cannot begin work, and never stop a newer run.
      entry?.usedRuns.add(runId);
      return false;
    }
    if (run) {
      run.cancelled = true;
      run.abort.abort();
      run.interrupted ||= interrupted;
    }
    return true;
  }

  async steer(req: SteerSessionRequest, ctx: RpcContext): Promise<SteerSessionResponse> {
    if (!req.sessionId) throw new Error("sessionId is required");
    if (typeof req.text !== "string") throw new Error("text is required");
	if (req.quote !== undefined && typeof req.quote !== "string") throw new Error("invalid quote");
	if (req.presentation !== undefined && !validPresentation(req.presentation, req.text, req.images?.length ?? 0)) throw new Error("invalid message presentation");
    const session = this.session(ctx, req.sessionId);
    const entry = this.entry(ctx, req.sessionId);
    if (!entry?.run || entry.run.cancelled || entry.run.interrupted || (req.runId && entry.run.id !== req.runId)) {
      return { accepted: false, code: ERR_CODE_RUN_NOT_ACTIVE };
    }
    if (!session.steer) {
      return { accepted: false, code: ERR_CODE_RUN_NOT_ACTIVE };
    }
    const accepted = await session.steer(req.text, req.images, req.quote, req.presentation);
    if (!accepted || !entry.run || entry.run.cancelled || entry.run.interrupted || (req.runId && entry.run.id !== req.runId)) {
      return { accepted: false, code: ERR_CODE_RUN_NOT_ACTIVE };
    }
    return { accepted: true };
  }
}

const registries = new WeakMap<Map<string, LocalSession>, SessionLifecycle>();
export function lifecycleFor(ctx: RpcContext): SessionLifecycle {
  let registry = registries.get(ctx.sessions);
  if (!registry) { registry = new SessionLifecycle(); registries.set(ctx.sessions, registry); }
  return registry;
}
