import { providerErrorCategory } from "./provider-error";
// UI history is an audit of the raw transcript (including pre-compaction turns),
// not buildSessionProjection(): a context_edit changes only what the model sees.
import type { AssistantMessage, ToolResultMessage, UserMessage } from "@earendil-works/pi-ai";
import type { SessionEntry, SessionManager, SessionMessageEntry } from "@earendil-works/pi-coding-agent";
import type { AttemptSnapshot, Event } from "../protocol";
import { messageTime } from "./message-time";
import { deletedMessageIDs } from "./message-deletion";
import { quoteEntryType, quotedMessage, type QuotedMessage } from "./quoted-message";
import { editedMessages } from "./message-edit";

type TranscriptEntry = Omit<SessionMessageEntry, "message"> & { message: UserMessage | AssistantMessage };

export function isTranscriptEntry(entry: SessionEntry): entry is TranscriptEntry {
  return entry.type === "message" && (entry.message.role === "user" || entry.message.role === "assistant");
}

interface ReplayRow {
  replyToEntryId?: string;
  attempt?: AttemptSnapshot;
  entry: TranscriptEntry;
  results?: Map<string, ToolResultMessage>;
	quoted?: QuotedMessage;
  editedText?: string;
}

// Pages and live replay use the same rows. A result may arrive after other
// entries; a provider call ID may recur in a sibling branch. Carry pending
// calls along parent IDs, sharing the map on linear paths and copying at forks.
export function replayRows(entries: SessionEntry[]): ReplayRow[] {
  const byId = new Map(entries.map(entry => [entry.id, entry]));
  const children = new Map<string, number>();
  for (const { parentId } of entries) {
    if (parentId) children.set(parentId, (children.get(parentId) ?? 0) + 1);
  }
  const rows: ReplayRow[] = [];
  const userRows = new Map<string, number>();
  const ownerAt = new Map<string, string>();
  const attemptAt = new Map<string, AttemptSnapshot>();
  const pendingAt = new Map<string, Map<string, ReplayRow>>();
  for (const entry of entries) {
    let attempt = entry.parentId ? attemptAt.get(entry.parentId) : undefined;
    let owner = entry.parentId ? ownerAt.get(entry.parentId) : undefined;
    let pending = entry.parentId ? pendingAt.get(entry.parentId) : undefined;
    if (pending && entry.parentId && (children.get(entry.parentId) ?? 0) > 1) pending = new Map(pending);
    if (isTranscriptEntry(entry)) {
      const row: ReplayRow = { entry };
      if (entry.message.role === "user" && entry.parentId) {
        const parent = byId.get(entry.parentId);
        if (parent?.type === "custom" && parent.customType === quoteEntryType) {
          const content = entry.message.content;
          const text = typeof content === "string" ? content : content.filter(block => block.type === "text").map(block => block.text).join("");
          const imageCount = typeof content === "string" ? 0 : content.filter(block => block.type === "image").length;
          row.quoted = quotedMessage(parent.data, text, imageCount);
        }
      }
      const previous = row.quoted?.retryEntryId ? userRows.get(row.quoted.retryEntryId) : undefined;
      if (entry.message.role === "user") {
        attempt = row.quoted?.attempt;
        userRows.set(entry.id, previous ?? rows.length);
        owner = previous !== undefined ? rows[previous].entry.id : entry.id;
      } else {
        row.replyToEntryId = owner;
        row.attempt = attempt;
      }
      if (previous === undefined) rows.push(row);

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
    if (owner) ownerAt.set(entry.id, owner);
    if (attempt) attemptAt.set(entry.id, attempt);
    if (pending?.size) pendingAt.set(entry.id, pending);
  }
  return rows;
}

export function emitReplayRow(sid: string, { entry, results, quoted, editedText, replyToEntryId, attempt }: ReplayRow, seq: number, emit: (e: Event) => void): void {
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
    name: quoted?.presentation?.imageNames?.[i] ?? `图片 ${i + 1}`, mimeType: b.mimeType, data: b.data,
  })) : [];
  const presentation = quoted?.presentation && editedText !== undefined ? { ...quoted.presentation, text: editedText } : quoted?.presentation;
  emit({ type: "message-end", sessionId: sid, messageId: `hist-${msg.role}-${seq}`, entryId: entry.id,
    ...messageTime(msg.timestamp, entry.timestamp),
    ...(replyToEntryId ? { replyToEntryId } : {}),
    ...(attempt ? { replyAttempt: attempt } : {}),
    ...(msg.role === "assistant" && msg.provider && msg.model ? {replyModel:msg.provider+"/"+msg.model} : {}),
    ...(msg.role === "assistant" && msg.stopReason === "stop" && replyToEntryId ? {outcome:"succeeded" as const} : {}),
    ...(msg.role === "assistant" && msg.stopReason === "error" ? {outcome:"failed" as const,error:providerErrorCategory(msg.errorMessage)} : {}),
    role: msg.role, text: editedText ?? presentation?.text ?? quoted?.text ?? text, ...(quoted?.quote ? { quote: quoted.quote } : {}), ...(presentation ? { presentation } : {}), ...(images.length ? { images } : {}) });
}

export function replayRowText(row: ReplayRow): string {
  const content = row.entry.message.content;
  return row.editedText ?? row.quoted?.presentation?.text ?? row.quoted?.text ?? (typeof content === "string" ? content : content.filter(block => block.type === "text").map(block => block.text).join(""));
}

export function visibleReplayRows(manager: Pick<SessionManager, "getEntries" | "getBranch">): ReplayRow[] {
  const branch = manager.getBranch(), deleted = deletedMessageIDs(branch), edits = editedMessages(branch);
  return replayRows(manager.getEntries()).filter(row => !deleted.has(row.entry.id)).map(row => {
    const editedText = edits.get(row.entry.id);
    return editedText !== undefined && row.entry.message.role === "user" ? { ...row, editedText } : row;
  });
}

export function buildReplay(sid: string, manager: Pick<SessionManager, "getEntries" | "getBranch">, emit: (e: Event) => void): () => void {
  return () => visibleReplayRows(manager).forEach((row, i) => emitReplayRow(sid, row, i + 1, emit));
}
