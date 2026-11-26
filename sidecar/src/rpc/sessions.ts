import { validatePromptImages } from "../runtime/prompt-images";
// 会话域 handlers：hello / createSession / listSessions / deleteSession /
// closeSession / prompt / abort。
// why: 会话生命周期 + 流式回合是 sidecar 的主轴，单独成域；所有方法
// 的校验、返回结构、副作用顺序与拆分前 main.ts dispatch 的对应
// case 逐字段等价（Go 侧 internal/pi/client_test.go 的 e2e 依赖这些
// 行为，改动前先对照该测试）。
import { SessionManager } from "@earendil-works/pi-coding-agent";
import { rm } from "node:fs/promises";
import { PROTOCOL_VERSION } from "../protocol";
import type {
  CloseSessionRequest,
  CompactSessionRequest,
  CompactionResult,
  SetThinkingLevelRequest,
  SetThinkingLevelResponse,
  SteerSessionRequest,
  SteerSessionResponse,
  Hello,
  ListSessionsRequest,
  ListSessionsResponse,
  PromptRequest,
  SessionInfo,
  SessionRequest,
  SetSessionArchivedRequest,
  DeleteSessionRequest,
} from "../protocol";
import type { RpcContext, RpcHandler } from "./index";
import { sessionDirFor, scopeKey, scopedAgentRoot } from "../runtime/store";
import { SIDECAR_VERSION, sdkVersion } from "./version";
import { lifecycleFor } from "../runtime/session-lifecycle";
import { projectKey, SessionMetadataStore } from "../runtime/session-metadata";
import { RunReceipts } from "../runtime/run-receipts";
import type { RunStatusRequest } from "../protocol";

export const sessionRoutes: Record<string, RpcHandler> = {
  async hello(): Promise<Hello> {
    return {
      sidecarVersion: SIDECAR_VERSION,
      piSdkVersion: sdkVersion,
      protocolVersion: PROTOCOL_VERSION,
      capabilities: ["zero-tool-side-questions", "persisted-side-questions", "execution-evidence", "scoped-capabilities", "session-archive", "session-runs", "session-history", "scoped-run-receipts", "scoped-run-quiescence", "scoped-session-history", "scoped-bot-config", "scoped-memory", "scoped-run-results", "scoped-team-goals", "scoped-team-handoffs", "authenticated-transport", "native-rpc-v1", "telemetry-diagnostics"],
    };
  },

  async runStatus(params) {
    const p = (params ?? {}) as RunStatusRequest;
    return new RunReceipts(p).read(p.runId);
  },

  async quiesceRun(params, ctx) {
    return lifecycleFor(ctx!).quiesce((params ?? {}) as RunStatusRequest,ctx!);
  },

  async createSession(params, ctx: RpcContext | undefined) {
    const p = (params ?? {}) as SessionRequest;
    if (!p.projectRoot) throw new Error("projectRoot is required");
    return lifecycleFor(ctx!).create(p, ctx!);
  },

  async listSessions(params): Promise<ListSessionsResponse> {
    const p = (params ?? {}) as ListSessionsRequest;
    if (!p.projectRoot) throw new Error("projectRoot is required");
    const project = projectKey(p.projectRoot);
    const filter = p.archive ?? "active";
    if (!["active", "archived", "all"].includes(filter)) throw new Error("invalid archive filter");
    const root=scopedAgentRoot({projectRoot:project,scope:p.scope});
    const dir = sessionDirFor(project,root);
    const metadata = await new SessionMetadataStore(root).read(project);
    const infos = await SessionManager.list(project, dir);
    const out: SessionInfo[] = infos.filter(i => projectKey(i.cwd) === project).map((i) => ({
      id: i.id,
      path: i.path,
      name: i.name,
      cwd: i.cwd,
      modifiedMs: i.modified.getTime(),
      messageCount: i.messageCount,
      firstMessage: i.firstMessage?.slice(0, 200),
      ...(metadata.archived[i.id] === true ? { archived: true } : {}),
    })).filter(i => filter === "all" || !!i.archived === (filter === "archived"));
    return { sessions: out };
  },

  async setSessionArchived(params, ctx: RpcContext | undefined) {
    const p = (params ?? {}) as SetSessionArchivedRequest;
    lifecycleFor(ctx!).assertScope(ctx!, p.sessionId,p.scope);
    const project = projectKey(p.projectRoot);
    const root=scopedAgentRoot({projectRoot:project,scope:p.scope});
    if (typeof p.sessionId !== "string" || !p.sessionId || typeof p.archived !== "boolean") {
      throw new Error("invalid archive request");
    }
    const liveProject = lifecycleFor(ctx!).project(ctx!, p.sessionId);
    if (liveProject && liveProject !== project) throw new Error("session project mismatch");
    if (!liveProject) {
      const infos = await SessionManager.list(project, sessionDirFor(project,root));
      if (!infos.some(i => i.id === p.sessionId && projectKey(i.cwd) === project)) {
        throw new Error(`unknown session: ${p.sessionId}`);
      }
    }
    await new SessionMetadataStore(root).setArchived(project, p.sessionId, p.archived);
    return {};
  },

  async deleteSession(params, ctx: RpcContext | undefined) {
    // 删除持久化会话文件并释放内存会话（IT-2）。
    const p = (params ?? {}) as DeleteSessionRequest;
    const s = ctx!.sessions.get(p.sessionId);
    const lifecycle = lifecycleFor(ctx!);
    lifecycle.assertScope(ctx!, p.sessionId,p.scope);
    if(scopeKey(p.scope) && (!p.projectRoot || lifecycle.running(ctx!,p.sessionId))) throw new Error("scoped deletion requires a project and an idle session");
    const liveProject = lifecycle.project(ctx!, p.sessionId);
    const root = projectKey(p.projectRoot ?? liveProject ?? process.cwd());
    const agentRoot=scopedAgentRoot({projectRoot:root,scope:p.scope});
    if (liveProject && liveProject !== root) throw new Error("session project mismatch");
    lifecycle.cancel(ctx!, p.sessionId);
    if (s) {
      // Remove before awaiting close: no new RPC prompt can reopen a dying run.
      ctx!.sessions.delete(p.sessionId);
      s.permissions?.flush("会话已删除，未授权操作已阻止");
      s.questions?.flush();
      await s.close().catch(() => {});
    }
    const dir = sessionDirFor(root,agentRoot);
    const infos = await SessionManager.list(root, dir);
    const hit = infos.find((i) => i.id === p.sessionId && projectKey(i.cwd) === root);
    if (hit) {
      await rm(hit.path, { force: true });
    }
    await new SessionMetadataStore(agentRoot).setArchived(root, p.sessionId, false);
    return {};
  },

  async closeSession(params, ctx: RpcContext | undefined) {
    const p = (params ?? {}) as CloseSessionRequest;
    const s = ctx!.sessions.get(p.sessionId);
    lifecycleFor(ctx!).cancel(ctx!, p.sessionId);
    if (s) {
      ctx!.sessions.delete(p.sessionId);
      s.permissions?.flush("会话已关闭，未授权操作已阻止");
      s.questions?.flush();
      await s.close().catch(() => {});
    }
    return {};
  },

  async prompt(params, ctx: RpcContext | undefined) {
    const p = (params ?? {}) as PromptRequest;
    validatePromptImages(p.images);
    // prompt 不等待整个回合完成：RPC 立即返回，应答以事件流送达；
    // 回合自然结束或出错时补发 session-end（协议 v1 终态语义）。
    await lifecycleFor(ctx!).prompt(p, ctx!);
    return {};
  },

  async steerSession(params, ctx: RpcContext | undefined): Promise<SteerSessionResponse> {
    const p = (params ?? {}) as SteerSessionRequest;
    validatePromptImages(p.images);
    return lifecycleFor(ctx!).steer(p, ctx!);
  },

  async abort(params, ctx: RpcContext | undefined) {
    const p = (params ?? {}) as { sessionId: string; runId?: string };
    const session = lifecycleFor(ctx!).session(ctx!, p.sessionId);
    if (p.runId !== undefined && (typeof p.runId !== "string" || !p.runId || p.runId.length > 128)) throw new Error("invalid runId");
    if (!lifecycleFor(ctx!).cancel(ctx!, p.sessionId, false, p.runId)) return {};
    // Deny and latch BEFORE SDK abort, which may wait for pending tool hooks.
    session.permissions?.flush();
    session.questions?.flush();
    await session.abort();
    return {};
  },

  async setThinkingLevel(params, ctx: RpcContext | undefined): Promise<SetThinkingLevelResponse> {
    const p = (params ?? {}) as SetThinkingLevelRequest;
    if (!p.sessionId) throw new Error("sessionId is required");
    if (!p.level) throw new Error("level is required");
    const session = lifecycleFor(ctx!).session(ctx!, p.sessionId);
    return session.setThinkingLevel(p.level);
  },

  async compactSession(params, ctx: RpcContext | undefined): Promise<CompactionResult> {
    const p = (params ?? {}) as CompactSessionRequest;
    if (!p.sessionId) throw new Error("sessionId is required");
    const session = lifecycleFor(ctx!).session(ctx!, p.sessionId);
    const result = await session.compact(p.customInstructions);
    // 只返回协议冻结的摘要子集；SDK result 里的 usage 不进入 v1。
    return {
      summary: result.summary,
      firstKeptEntryId: result.firstKeptEntryId,
      tokensBefore: result.tokensBefore,
      estimatedTokensAfter: result.estimatedTokensAfter,
      details: result.details,
    };
  },
};
