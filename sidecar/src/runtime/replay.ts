// UI history is an audit of the raw transcript (including pre-compaction turns),
// not buildSessionProjection(): a context_edit changes only what the model sees.
import type { AssistantMessage, ToolResultMessage, UserMessage } from "@earendil-works/pi-ai";
import type { SessionEntry, SessionManager, SessionMessageEntry } from "@earendil-works/pi-coding-agent";
import type { Event } from "../protocol";
import { messageTime } from "./message-time";

type TranscriptEntry = Omit<SessionMessageEntry, "message"> & { message: UserMessage | AssistantMessage };

export function isTranscriptEntry(entry: SessionEntry): entry is TranscriptEntry {
  return entry.type === "message" && (entry.message.role === "user" || entry.message.role === "assistant");
}

interface ReplayRow {
  entry: TranscriptEntry;
  results?: Map<string, ToolResultMessage>;
}

// Pages and live replay use the same rows. A result may arrive after other
// entries; a provider call ID may recur in a sibling branch. Carry pending
// calls along parent IDs, sharing the map on linear paths and copying at forks.
export function replayRows(entries: SessionEntry[]): ReplayRow[] {
  const children = new Map<string, number>();
  for (const { parentId } of entries) {
    if (parentId) children.set(parentId, (children.get(parentId) ?? 0) + 1);
  }
  const rows: ReplayRow[] = [];
  const pendingAt = new Map<string, Map<string, ReplayRow>>();
  for (const entry of entries) {
    let pending = entry.parentId ? pendingAt.get(entry.parentId) : undefined;
    if (pending && entry.parentId && (children.get(entry.parentId) ?? 0) > 1) pending = new Map(pending);
    if (isTranscriptEntry(entry)) {
      const row = { entry };
      rows.push(row);
      if (entry.message.role === "assistant" && Array.isArray(entry.message.content)) {
        for (const b of entry.message.content) {
          if (b.type === "toolCall" && b.id) (pending ??= new Map()).set(b.id, row);
        }
      }
    } else if (pending && entry.type === "message" && entry.message.role === "toolResult") {
      const result = entry.message, owner = pending.get(result.toolCallId);
      if (owner) {
        owner.results ??= new Map();
        // One UI card per original call; a later branch cannot replace it.
        if (!owner.results.has(result.toolCallId)) owner.results.set(result.toolCallId, result);
        pending.delete(result.toolCallId);
      }
    }
    if (pending?.size) pendingAt.set(entry.id, pending);
  }
  return rows;
}

export function emitReplayRow(sid: string, { entry, results }: ReplayRow, seq: number, emit: (e: Event) => void): void {
  const msg = entry.message;
  const blocks = typeof msg.content === "string" ? [{ type: "text" as const, text: msg.content }] : msg.content ?? [];
  if (msg.role === "assistant") {
    const thinking = blocks.filter(b => b.type === "thinking").map(b => b.thinking).join("");
    if (thinking) emit({ type: "thinking-delta", sessionId: sid, text: thinking });
    for (const b of blocks) {
      if (b.type !== "toolCall") continue;
      const toolCallId = b.id ?? `hist-tool-${seq}`;
      const base = { sessionId: sid, toolCallId, toolName: b.name ?? "tool" };
      const result = results?.get(b.id);
      emit({ type: "tool-start", ...base, toolInput: JSON.stringify(b.arguments ?? {}) });
      emit({ type: "tool-end", ...base, toolResult: result ? JSON.stringify({
        content: result.content ?? [], isError: result.isError, details: result.details,
      }) : "{}", ...(result?.isError ? { toolIsError: true } : {}) });
    }
  }
  const text = blocks.filter(b => b.type === "text").map(b => b.text).join("");
  const images = msg.role === "user" ? blocks.filter(b => b.type === "image").map((b, i) => ({
    name: `图片 ${i + 1}`, mimeType: b.mimeType, data: b.data,
  })) : [];
  emit({ type: "message-end", sessionId: sid, messageId: `hist-${msg.role}-${seq}`,
    ...messageTime(msg.timestamp, entry.timestamp), role: msg.role, text, ...(images.length ? { images } : {}) });
}

export function buildReplay(sid: string, manager: Pick<SessionManager, "getEntries">, emit: (e: Event) => void): () => void {
  return () => replayRows(manager.getEntries()).forEach((row, i) => emitReplayRow(sid, row, i + 1, emit));
}
