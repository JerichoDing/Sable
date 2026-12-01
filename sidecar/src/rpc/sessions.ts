import { validatePromptImages } from "../runtime/prompt-images";
// 会话域 handlers：hello / createSession / listSessions / deleteSession /
// closeSession / prompt / abort。
// why: 会话生命周期 + 流式回合是 sidecar 的主轴，单独成域；所有方法
// 的校验、返回结构、副作用顺序与拆分前 main.ts dispatch 的对应
// case 逐字段等价（Go 侧 internal/pi/client_test.go 的 e2e 依赖这些
// 行为，改动前先对照该测试）。
import { SessionManager } from "@earendil-works/pi-coding-agent";
import { createHash } from "node:crypto";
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
  SessionTopicsRequest,
  CreateSessionTopicRequest,
  DeleteSessionTopicRequest,
  DeleteSessionMessageRequest,
  EditSessionMessageRequest,
  SetSessionArchivedRequest,
  GetSessionArchivedRequest,
  SetSessionPinnedRequest,
  RenameSessionRequest,
  MoveSessionRequest,
  DeleteSessionRequest,
} from "../protocol";
import type { RpcContext, RpcHandler } from "./index";
import { sessionDirFor, scopeKey, scopedAgentRoot } from "../runtime/store";
import { SIDECAR_VERSION, sdkVersion } from "./version";
import { lifecycleFor } from "../runtime/session-lifecycle";
import { projectKey, SessionMetadataStore, sessionDisplayName, validSessionName } from "../runtime/session-metadata";
import { RunReceipts } from "../runtime/run-receipts";
import { readSessionSnapshot } from "../runtime/session-snapshot";
import { replayRowText, visibleReplayRows } from "../runtime/replay";
import type { RunStatusRequest } from "../protocol";

async function metadataProject(p: SessionTopicsRequest, ctx: RpcContext): Promise<{ project: string; root: string }> {
  lifecycleFor(ctx).assertScope(ctx, p.sessionId, p.scope);
  const project = projectKey(p.projectRoot);
  const root = scopedAgentRoot({ projectRoot: project, scope: p.scope });
  if (typeof p.sessionId !== "string" || !p.sessionId) throw new Error("invalid session id");
  const liveProject = lifecycleFor(ctx).project(ctx, p.sessionId);
  if (liveProject && liveProject !== project) throw new Error("session project mismatch");
  if (!liveProject) {
    const infos = await SessionManager.list(project, sessionDirFor(project, root));
    const scopedID = p.scope && `team-${createHash("sha256").update(`${p.scope.teamId}\0${p.scope.contextId}`).digest("hex")}`;
    if (!infos.some(i => i.id === p.sessionId && projectKey(i.cwd) === project) && scopedID !== p.sessionId) throw new Error(`unknown session: ${p.sessionId}`);
  }
  return { project, root };
}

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
    const eligible = infos.filter(i => projectKey(i.cwd) === project && (filter === "all" || (metadata.archived[i.id] === true) === (filter === "archived")));
    const out: SessionInfo[] = [];
    for (const i of eligible) {
      let firstMessage: string | undefined;
      let lastMessage: string | undefined;
      let messageCount = i.messageCount;
      try {
        const rows = visibleReplayRows(await readSessionSnapshot(i));
        messageCount = rows.length;
        const first = rows.find(row => row.entry.message.role === "user" && replayRowText(row).trim());
        if (first) firstMessage = [...replayRowText(first).trim()].slice(0, 200).join("");
        if (p.includePreview === true) {
          for (let n = rows.length - 1; n >= 0; n--) {
            const value = replayRowText(rows[n]).trim();
            if (value) { lastMessage = [...value].slice(0, 200).join(""); break; }
          }
        }
      } catch { if (p.includePreview === true) lastMessage = "预览暂不可用"; }
      out.push({
      id: i.id,
      path: i.path,
      name: sessionDisplayName(metadata, i.id, i.name),
      cwd: i.cwd,
      modifiedMs: i.modified.getTime(),
      messageCount,
      ...(firstMessage ? { firstMessage } : {}),
      ...(lastMessage ? { lastMessage } : {}),
      ...(metadata.archived[i.id] === true ? { archived: true } : {}),
      ...(metadata.pinned?.[i.id] === true ? { pinned: true } : {}),
      ...(metadata.groups && Object.hasOwn(metadata.groups, i.id) ? { groupRoot: metadata.groups[i.id] } : {}),
      });
    }
    return { sessions: out };
  },

  async setSessionArchived(params, ctx: RpcContext | undefined) {
    const p = (params ?? {}) as SetSessionArchivedRequest;
    if (typeof p.sessionId !== "string" || !p.sessionId || typeof p.archived !== "boolean") {
      throw new Error("invalid archive request");
    }
    const { project, root } = await metadataProject(p, ctx!);
    await new SessionMetadataStore(root).setArchived(project, p.sessionId, p.archived);
    return {};
  },

  async getSessionArchived(params, ctx: RpcContext | undefined) {
    const p = (params ?? {}) as GetSessionArchivedRequest;
    if (typeof p.sessionId !== "string" || !p.sessionId || p.sessionId.length > 128 || p.sessionId.includes("\0")) throw new Error("invalid session id");
    lifecycleFor(ctx!).assertScope(ctx!, p.sessionId, p.scope);
    const project = projectKey(p.projectRoot);
    const liveProject = lifecycleFor(ctx!).project(ctx!, p.sessionId);
    if (liveProject && liveProject !== project) throw new Error("session project mismatch");
    const root = scopedAgentRoot({ projectRoot: project, scope: p.scope });
    const metadata = await new SessionMetadataStore(root).read(project);
    const name = sessionDisplayName(metadata, p.sessionId);
    return { archived: metadata.archived[p.sessionId] === true, pinned: metadata.pinned?.[p.sessionId] === true, ...(name ? { name } : {}), ...(metadata.groups && Object.hasOwn(metadata.groups, p.sessionId) ? { groupRoot: metadata.groups[p.sessionId] } : {}) };
  },

  async listSessionTopics(params, ctx: RpcContext | undefined) {
    const p = (params ?? {}) as SessionTopicsRequest;
    const { project, root } = await metadataProject(p, ctx!);
    const topics = (await new SessionMetadataStore(root).read(project)).topics;
    return { topics: topics && Object.hasOwn(topics, p.sessionId) ? topics[p.sessionId] : [] };
  },

  async createSessionTopic(params, ctx: RpcContext | undefined) {
    const p = (params ?? {}) as CreateSessionTopicRequest;
    const { project, root } = await metadataProject(p, ctx!);
    return { topic: await new SessionMetadataStore(root).createTopic(project, p.sessionId, p.name, p.text) };
  },

  async deleteSessionTopic(params, ctx: RpcContext | undefined) {
    const p = (params ?? {}) as DeleteSessionTopicRequest;
    const { project, root } = await metadataProject(p, ctx!);
    await new SessionMetadataStore(root).deleteTopic(project, p.sessionId, p.topicId);
    return {};
  },

  async deleteSessionMessage(params, ctx: RpcContext | undefined) {
    const p = (params ?? {}) as DeleteSessionMessageRequest;
    if (typeof p.entryId !== "string" || !p.entryId || p.entryId.length > 128 || p.entryId.includes("\0")) throw new Error("invalid message entry");
    await lifecycleFor(ctx!).deleteMessage(p, ctx!);
    return {};
  },

  async editSessionMessage(params, ctx: RpcContext | undefined) {
    const p = (params ?? {}) as EditSessionMessageRequest;
    if (typeof p.entryId !== "string" || !p.entryId || p.entryId.length > 128 || p.entryId.includes("\0") || typeof p.expectedText !== "string" || typeof p.text !== "string") throw new Error("invalid message edit");
    await lifecycleFor(ctx!).editMessage(p, ctx!);
    return {};
  },

  async setSessionPinned(params, ctx: RpcContext | undefined) {
    const p = (params ?? {}) as SetSessionPinnedRequest;
    if (typeof p.sessionId !== "string" || !p.sessionId || typeof p.pinned !== "boolean") throw new Error("invalid pin request");
    const { project, root } = await metadataProject(p, ctx!);
    await new SessionMetadataStore(root).setPinned(project, p.sessionId, p.pinned);
    return {};
  },

  async renameSession(params, ctx: RpcContext | undefined) {
    const p = (params ?? {}) as RenameSessionRequest;
    if (typeof p.sessionId !== "string" || !p.sessionId || !validSessionName(p.name)) throw new Error("invalid session name");
    const { project, root } = await metadataProject(p, ctx!);
    await new SessionMetadataStore(root).rename(project, p.sessionId, p.name);
    return {};
  },

  async moveSession(params, ctx: RpcContext | undefined) {
    const p = (params ?? {}) as MoveSessionRequest;
    if (typeof p.sessionId !== "string" || !p.sessionId || typeof p.groupRoot !== "string") throw new Error("invalid move request");
    const { project, root } = await metadataProject(p, ctx!);
    await new SessionMetadataStore(root).move(project, p.sessionId, p.groupRoot);
    return {};
  },

  async deleteSession(params, ctx: RpcContext | undefined) {
    // 删除持久化会话文件并释放内存会话（IT-2）。
    const p = (params ?? {}) as DeleteSessionRequest;
    const s = ctx!.sessions.get(p.sessionId);
    const lifecycle = lifecycleFor(ctx!);
    const release = lifecycle.reserveMutation(p.sessionId);
    try {
      lifecycle.discardPending(ctx!, p.sessionId, p.projectRoot, p.scope);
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
      await new SessionMetadataStore(agentRoot).remove(root, p.sessionId);
    } finally { release(); }
    return {};
  },

  async closeSession(params, ctx: RpcContext | undefined) {
    const p = (params ?? {}) as CloseSessionRequest;
    lifecycleFor(ctx!).discardPending(ctx!, p.sessionId);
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

  async setSessionModel(params, ctx: RpcContext | undefined) {
    return lifecycleFor(ctx!).setSessionModel((params ?? {}) as import("../protocol").SetSessionModelRequest, ctx!);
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
