import type { AgentSession, SessionEntry, SessionManager } from "@earendil-works/pi-coding-agent";
import { deletedMessageIDs } from "./message-deletion";
import { quoteEntryType, quotedMessage, quotedPayload, type QuotedMessage } from "./quoted-message";

// A marker makes the user's edit visible in transcript projections, while the
// SDK context edit changes what subsequent model turns see. The original Pi
// message remains an append-only record.
export const editedMessageType = "sable.message-edited";
type Edit = { entryId: string; text: string };
type EditableSession = Pick<AgentSession, "sessionManager" | "refreshContext" | "isIdle">;

function editRecord(data: unknown): Edit {
  if (!data || typeof data !== "object" || !("entryId" in data) || !("text" in data) ||
      typeof data.entryId !== "string" || !data.entryId || typeof data.text !== "string" ||
      !data.text.trim() || Buffer.byteLength(data.text) > 65536) throw new Error("invalid message edit record");
  return data as Edit;
}

export function editedMessages(branch: SessionEntry[]): Map<string, string> {
  const edits = new Map<string, string>();
  for (const entry of branch) {
    if (entry.type === "custom" && entry.customType === editedMessageType) {
      const edit = editRecord(entry.data);
      edits.set(edit.entryId, edit.text);
    }
  }
  return edits;
}

function originalMessage(manager: Pick<SessionManager, "getEntry">, id: string) {
  const entry = manager.getEntry(id);
  if (!entry || entry.type !== "message" || entry.message.role !== "user") throw new Error("只能编辑用户消息");
  const content = entry.message.content;
  const wire = typeof content === "string" ? content : content.filter(block => block.type === "text").map(block => block.text).join("");
  const parent = entry.parentId ? manager.getEntry(entry.parentId) : undefined;
  const imageCount = typeof content === "string" ? 0 : content.filter(block => block.type === "image").length;
  const original = parent?.type === "custom" && parent.customType === quoteEntryType ? quotedMessage(parent.data, wire, imageCount) : undefined;
  return { message: entry.message, wire, original };
}

// Rebuild exactly the text sent with the original attachments and quotation;
// image blocks remain part of the original SDK message.
function editedContent(original: QuotedMessage | undefined, text: string): string {
  let expanded = text;
  for (const item of original?.presentation?.attachments ?? []) {
    const basename = item.name.slice(item.name.lastIndexOf("/") + 1);
    const dot = basename.lastIndexOf(".");
    const extension = dot < 0 ? "" : basename.slice(dot + 1);
    expanded += `\n\n**附件：${item.name}**\n\n\`\`\`${extension}\n${item.content}\n\`\`\``;
  }
  return original?.quote ? quotedPayload(expanded, original.quote) : expanded;
}

export function finishPendingMessageEdits(session: EditableSession): void {
  if (!session.isIdle) throw new Error("会话正在运行，请等待完成后编辑消息");
  const manager = session.sessionManager, branch = manager.getBranch();
  const deleted = deletedMessageIDs(branch);
  const lastMarker = new Map<string, { index: number; text: string }>();
  const lastContextEdit = new Map<string, number>();
  for (const [index, entry] of branch.entries()) {
    if (entry.type === "context_edit") lastContextEdit.set(entry.targetId, index);
    if (entry.type === "custom" && entry.customType === editedMessageType) {
      const edit = editRecord(entry.data);
      lastMarker.set(edit.entryId, { index, text: edit.text });
    }
  }
  let changed = false;
  try {
    for (const [id, marker] of lastMarker) {
      if (deleted.has(id) || (lastContextEdit.get(id) ?? -1) > marker.index) continue;
      const { message, original } = originalMessage(manager, id);
      if (!branch.some(item => item.id === id)) continue;
      const text = editedContent(original, marker.text);
      const content = message.content;
      const replacement = typeof content === "string" ? text : [{ type: "text" as const, text }, ...content.filter(block => block.type === "image")];
      manager.appendContextEdit(id, { content: replacement });
      changed = true;
    }
  } finally {
    if (changed) session.refreshContext();
  }
}

export function editMessageInContext(session: EditableSession, entryId: string, expected: string, text: string): void {
  if (!session.isIdle) throw new Error("会话正在运行，请等待完成后编辑消息");
  if (typeof entryId !== "string" || !entryId || entryId.length > 128 || entryId.includes("\0")) throw new Error("invalid message entry");
  if (typeof text !== "string" || !text.trim()) throw new Error("消息内容不能为空");
  if (Buffer.byteLength(text) > 65536) throw new Error("消息内容不能超过 64 KiB");
  editRecord({ entryId, text });
  finishPendingMessageEdits(session);
  const manager = session.sessionManager, branch = manager.getBranch();
  if (deletedMessageIDs(branch).has(entryId)) throw new Error("消息已删除");
  const { wire, original } = originalMessage(manager, entryId);
  const current = editedMessages(branch).get(entryId) ?? original?.presentation?.text ?? original?.text ?? wire;
  // A previous attempt may have recorded the edit before the SDK write failed
  // or before the RPC response reached the client. The same desired text is
  // already satisfied after recovery, even if the caller still has its old
  // optimistic-concurrency value.
  if (current === text) return;
  if (current !== expected) throw new Error("消息已更改，请重新加载后编辑");
  manager.appendCustomEntry(editedMessageType, { entryId, text });
  finishPendingMessageEdits(session);
}
