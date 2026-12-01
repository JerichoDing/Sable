import { createHash } from "node:crypto";
import { SessionManager } from "@earendil-works/pi-coding-agent";
import { readSessionSnapshot } from "../runtime/session-snapshot";
import { lstat } from "node:fs/promises";
import type { Event, ReadSessionRequest, ReadSessionResponse, ReadRunResultRequest, ReadRunResultResponse, SearchSessionsRequest, SearchSessionsResponse, SessionInfo, SessionScope } from "../protocol";
import { RunReceipts } from "../runtime/run-receipts";
import { emitReplayRow, replayRowText, visibleReplayRows } from "../runtime/replay";
import { projectKey, SessionMetadataStore, sessionDisplayName, welcomeEntryID } from "../runtime/session-metadata";
import { sessionDirFor, scopedAgentRoot, scopeKey } from "../runtime/store";
import type { RpcHandler } from "./index";

function page(offset = 0, limit = 50) {
  if (!Number.isSafeInteger(offset) || offset < 0 || !Number.isSafeInteger(limit) || limit < 1 || limit > 100) throw new Error("invalid history page");
  return { offset, limit };
}

async function persisted(root: string, id: string,scope?: SessionScope) {
  const project = projectKey(root);
  const dir = sessionDirFor(project,scopedAgentRoot({projectRoot:project,scope}));
  const info = (await SessionManager.list(project, dir)).find(i => i.id === id && projectKey(i.cwd) === project);
  if (!info) throw new Error("session history not found");
  const stat = await lstat(info.path);
  if (!stat.isFile() || stat.isSymbolicLink()) throw new Error("invalid session history file");
  return { info, revision: `${stat.size}:${stat.mtimeMs}` };
}

const historyPageBytes = 4 * 1024 * 1024;
export const runResultPageBytes = 1024 * 1024;

/** Longest prefix (UTF-16 units) within `budget` UTF-8 bytes, never splitting a surrogate pair. */
function fitPrefix(text: string, budget: number): number {
  let lo = 1, hi = text.length;
  while (lo < hi) {
    const mid = Math.ceil((lo + hi) / 2);
    if (Buffer.byteLength(text.slice(0, mid)) <= budget) lo = mid; else hi = mid - 1;
  }
  const code = text.charCodeAt(lo - 1);
  return lo > 1 && lo < text.length && code >= 0xd800 && code <= 0xdbff ? lo - 1 : lo;
}

// The transcript remains intact on disk. A single tool call, image or message
// can exceed an entire response; show an explicit preview and advance the cursor.
function previewOversize(row: Event[], sessionId: string): Event[] {
  const maxChars = 8192;
  const excerpt = (s?: string) => s && s.length > maxChars ? s.slice(0, maxChars) + "…〔预览已截断〕" : s;
  const preview: Event[] = [];
  let bytes = 0;
  for (const event of row) {
    const next = { ...event, images: undefined, presentation: undefined, text: excerpt(event.text), quote: excerpt(event.quote),
      toolInput: excerpt(event.toolInput), toolResult: excerpt(event.toolResult) };
    bytes += Buffer.byteLength(JSON.stringify(next));
    if (bytes > historyPageBytes / 2) break;
    preview.push(next);
  }
  if (!preview.some(event => event.type === "message-end")) {
    const end = row.find(event => event.type === "message-end");
    if (end) preview.push({ ...end, images: undefined, presentation: undefined, text: excerpt(end.text), quote: excerpt(end.quote) });
  }
  preview.push({ type: "message-end", role: "assistant", sessionId, replay: true,
    text: "此条历史超过 4 MiB，仅显示部分文字与工具记录，原始会话仍保留完整内容。" });
  return preview;
}

export const historyRoutes: Record<string, RpcHandler> = {
  async readRunResult(params): Promise<ReadRunResultResponse> {
    const p = params as ReadRunResultRequest;
    const { offset, limit } = page(p?.offset, p?.limit);
    const textOffset = p?.textOffset ?? 0;
    if (!Number.isSafeInteger(textOffset) || textOffset < 0 || (textOffset > 0 && p?.chunked !== true)) throw new Error("invalid run result cursor");
    const receipt = await new RunReceipts(p).read(p.runId);
    if (!["succeeded", "failed", "cancelled"].includes(receipt.state)) throw new Error("run result is not settled");
    const refs = (receipt.messages ?? []).filter(ref => ref.role === "assistant");
    const selected = refs.slice(offset, offset + limit);
    const messages: ReadRunResultResponse["messages"] = [];
    let nextOffset = offset + selected.length < refs.length ? offset + selected.length : -1;
    let nextTextOffset = 0;
    if (selected.length) {
      const { info } = await persisted(p.projectRoot, p.sessionId, p.scope);
      const snapshot = await readSessionSnapshot(info);
      let bytes = 0;
      for (const [i, ref] of selected.entries()) {
        const entry = snapshot.getEntry(ref.entryId);
        if (!entry || entry.type !== "message" || entry.message.role !== "assistant") throw new Error("run result entry is missing or has changed role");
        const full = entry.message.content.filter(block => block.type === "text").map(block => block.text).join("");
        const start = i === 0 ? textOffset : 0;
        if (start > full.length) throw new Error("run result cursor is past the entry");
        const text = full.slice(start);
        const size = Buffer.byteLength(text);
        const at = start ? { textOffset: start } : {};
        if (bytes + size > runResultPageBytes) {
          // A shorter page keeps every entry whole; the cursor resumes here.
          nextOffset = offset + i;
          if (messages.length) break;
          if (p.chunked !== true) throw new Error("run result page exceeds 1 MiB; request fewer entries");
          const n = fitPrefix(text, runResultPageBytes);
          messages.push({ entryId: ref.entryId, text: text.slice(0, n), ...at, partial: true });
          nextTextOffset = start + n;
          break;
        }
        bytes += size;
        messages.push({ entryId: ref.entryId, text, ...at });
      }
    }
    return { sessionId: p.sessionId, runId: p.runId, state: receipt.state, messages,
      total: refs.length, nextOffset, ...(nextTextOffset ? { nextTextOffset } : {}) };
  },
  async searchSessions(params): Promise<SearchSessionsResponse> {
    const p = params as SearchSessionsRequest;
    if (!Array.isArray(p?.projectRoots) || p.projectRoots.length > 100) throw new Error("invalid history projects");
    scopeKey(p.scope); // Validate even an empty project list; never fall back to legacy.
    const { offset, limit } = page(p.offset, p.limit);
    const archive = p.archive ?? "active";
    if (!["active", "archived", "all"].includes(archive)) throw new Error("invalid archive filter");
    if (p.query !== undefined && typeof p.query !== "string") throw new Error("invalid history query");
    const query = (p.query ?? "").trim().toLocaleLowerCase();
    const sessions: SessionInfo[] = [];
    for (const root of new Set(p.projectRoots.map(projectKey))) {
      const agentRoot=scopedAgentRoot({projectRoot:root,scope:p.scope});
      const dir = sessionDirFor(root,agentRoot);
      const metadata = await new SessionMetadataStore(agentRoot).read(root);
      for (const i of await SessionManager.list(root, dir)) {
        if (projectKey(i.cwd) !== root) continue;
        const archived = metadata.archived[i.id] === true;
        if (archive !== "all" && archived !== (archive === "archived")) continue;
        const name = sessionDisplayName(metadata, i.id, i.name);
        const stat = await lstat(i.path);
        if (!stat.isFile() || stat.isSymbolicLink()) continue;
        const rows = visibleReplayRows(await readSessionSnapshot(i));
        const first = rows.find(row => row.entry.message.role === "user" && replayRowText(row).trim());
        const firstMessage = first ? [...replayRowText(first).trim()].slice(0, 200).join("") : undefined;
        const matches = !query || (name ?? "").toLocaleLowerCase().includes(query) ||
          rows.some(row => replayRowText(row).toLocaleLowerCase().includes(query));
        if (matches) sessions.push({ id: i.id, path: i.path, cwd: root, name, modifiedMs: i.modified.getTime(),
          messageCount: rows.length, ...(firstMessage ? { firstMessage } : {}), archived, pinned: metadata.pinned?.[i.id] === true });
      }
    }
    sessions.sort((a, b) => b.modifiedMs - a.modifiedMs || a.cwd!.localeCompare(b.cwd!) || a.id.localeCompare(b.id));
    const revision = createHash("sha256").update(JSON.stringify(sessions.map(i => [i.cwd, i.id, i.name, i.modifiedMs, i.archived, i.pinned]))).digest("hex");
    if (p.revision && p.revision !== revision) throw new Error("历史已更新，请重新搜索");
    return { revision, sessions: sessions.slice(offset, offset + limit), total: sessions.length,
      nextOffset: offset + limit < sessions.length ? offset + limit : -1 };
  },
  async readSession(params): Promise<ReadSessionResponse> {
    const p = params as ReadSessionRequest;
    if (!p?.sessionId) throw new Error("sessionId is required");
    const { offset, limit } = page(p.offset, p.limit);
    const project = projectKey(p.projectRoot);
    const metadata = new SessionMetadataStore(scopedAgentRoot({ projectRoot: project, scope: p.scope }));
    const welcome = p.scope ? (await metadata.read(project)).welcomes?.[p.sessionId] : undefined;
    let persistedSession: Awaited<ReturnType<typeof persisted>> | undefined;
    try { persistedSession = await persisted(project, p.sessionId, p.scope); }
    catch (error) {
      if (!welcome || !(error instanceof Error) || error.message !== "session history not found") throw error;
    }
    const welcomeRevision = createHash("sha256").update(JSON.stringify(welcome ?? null)).digest("hex");
    const revision = `${persistedSession?.revision ?? "empty"}:${welcomeRevision}`;
    if (p.revision && p.revision !== revision) throw new Error("历史已更新，请重新加载");
    const messages = persistedSession ? visibleReplayRows(await readSessionSnapshot(persistedSession.info)) : [];
    const showWelcome = !!welcome && !welcome.deleted;
    const total = messages.length + (showWelcome ? 1 : 0);
    const events: Event[] = [];
    let count = 0, bytes = 0;
    if (showWelcome && offset === 0) {
      const event: Event = { type: "message-end", role: "assistant", sessionId: p.sessionId, messageId: "hist-welcome", entryId: welcomeEntryID, text: welcome.text, replay: true };
      events.push(event);
      bytes += Buffer.byteLength(JSON.stringify(event));
      count++;
    }
    const messageOffset = Math.max(0, offset - (showWelcome ? 1 : 0));
    for (const message of messages.slice(messageOffset, messageOffset + limit - count)) {
      const row: Event[] = [];
      // Keep the paged API's existing synthetic message IDs (not Pi entry IDs).
      emitReplayRow(p.sessionId, message, 1, e => row.push({ ...e, replay: true,
        ...(e.messageId ? { messageId: `${offset + count}-${e.messageId}` } : {}) }));
      let selectedRow = row;
      let size = Buffer.byteLength(JSON.stringify(row));
      if (size > historyPageBytes) {
        if (count) break;
        selectedRow = previewOversize(row, p.sessionId);
        size = Buffer.byteLength(JSON.stringify(selectedRow));
      }
      if (bytes + size > historyPageBytes) break;
      events.push(...selectedRow);
      bytes += size;
      count++;
    }
    if (persistedSession) {
      const after = await lstat(persistedSession.info.path);
      if (`${after.size}:${after.mtimeMs}` !== persistedSession.revision) throw new Error("历史已更新，请重新加载");
    } else {
      try {
        await persisted(project, p.sessionId, p.scope);
        throw new Error("历史已更新，请重新加载");
      } catch (error) {
        if (!(error instanceof Error) || error.message !== "session history not found") throw error;
      }
    }
    const currentWelcome = p.scope ? (await metadata.read(project)).welcomes?.[p.sessionId] : undefined;
    if (createHash("sha256").update(JSON.stringify(currentWelcome ?? null)).digest("hex") !== welcomeRevision) throw new Error("历史已更新，请重新加载");
    return { events, revision, total, nextOffset: offset + count < total ? offset + count : -1 };
  },
};
