import type { AgentSession, SessionEntry, SessionManager } from "@earendil-works/pi-coding-agent";

// A provider requires every tool result to have its originating call. Provider
// call IDs may be reused by later messages and on sibling branches.
export function messageDeletionTargets(manager: Pick<SessionManager, "getBranch" | "getEntry">, entryId: string): string[] {
  if (typeof entryId !== "string" || !entryId || entryId.length > 128 || entryId.includes("\0")) throw new Error("invalid message entry");
  const target = manager.getEntry(entryId);
  if (!target) throw new Error("message entry not found");
  if (target.type !== "message" || (target.message.role !== "user" && target.message.role !== "assistant")) throw new Error("entry is not a conversation message");
  const branch = manager.getBranch();
  const index = branch.findIndex(entry => entry.id === entryId);
  // A row from another branch contributes nothing to the current model
  // context. Its deletion needs only an active-branch visibility marker.
  if (index < 0) return [];
  const targets = [entryId];
  if (target.message.role !== "assistant") return targets;
  const callIDs = target.message.content.filter(block => block.type === "toolCall").map(block => block.id);
  const calls = new Set(callIDs);
  if (calls.size !== callIDs.length) throw new Error("duplicate tool call IDs in message");
  if (!calls.size) return targets;
  for (const entry of branch.slice(index + 1)) {
    if (entry.type !== "message") continue;
    if (entry.message.role === "assistant" || entry.message.role === "user") break;
    if (entry.message.role === "toolResult" && calls.has(entry.message.toolCallId)) {
      targets.push(entry.id);
      calls.delete(entry.message.toolCallId);
    }
  }
  return targets;
}

// The custom entry distinguishes user deletion from Pi's internal recovery
// edits. Replay can hide the selected row while retaining the append-only audit.
export const deletedMessageType = "sable.message-deleted";

type EditableSession = Pick<AgentSession, "sessionManager" | "refreshContext" | "isIdle">;

type DeletionIntent = { entryId: string; targets: string[] };
function deletionIntent(data: unknown): DeletionIntent {
  if (!data || typeof data !== "object" || !("entryId" in data) || !("targets" in data) ||
      typeof data.entryId !== "string" || !data.entryId || !Array.isArray(data.targets) ||
      data.targets.some(id => typeof id !== "string" || !id)) {
    throw new Error("invalid message deletion record");
  }
  return data as DeletionIntent;
}

export function deletedMessageIDs(branch: SessionEntry[]): Set<string> {
  const ids = new Set<string>();
  for (const entry of branch) {
    if (entry.type === "custom" && entry.customType === deletedMessageType) ids.add(deletionIntent(entry.data).entryId);
  }
  return ids;
}

// The intent is written first. A crash or disk error during the subsequent
// SDK edits is completed before the next prompt or when the session reopens.
export function finishPendingMessageDeletions(session: EditableSession): void {
  if (!session.isIdle) throw new Error("会话正在运行，请等待完成后删除消息");
  const manager = session.sessionManager;
  const branch = manager.getBranch();
  const lastEdit = new Map<string, { index: number; omitted: boolean }>();
  for (let i = 0; i < branch.length; i++) {
    const entry = branch[i];
    if (entry.type === "context_edit") lastEdit.set(entry.targetId, { index: i, omitted: entry.replacement === null });
  }
  let changed = false;
  try {
    for (let i = 0; i < branch.length; i++) {
      const marker = branch[i];
      if (marker.type !== "custom" || marker.customType !== deletedMessageType) continue;
      const { entryId, targets } = deletionIntent(marker.data);
      const expected = messageDeletionTargets(manager, entryId);
      if (targets.length !== expected.length || targets.some((id, n) => id !== expected[n])) throw new Error("invalid message deletion targets");
      for (const id of targets) {
        const edit = lastEdit.get(id);
        if (edit && edit.index > i && edit.omitted) continue;
        manager.appendContextEdit(id, null);
        changed = true;
        lastEdit.set(id, { index: branch.length, omitted: true });
      }
    }
  } finally {
    if (changed) session.refreshContext();
  }
}

export function deleteMessageFromContext(session: EditableSession, entryId: string): void {
  if (!session.isIdle) throw new Error("会话正在运行，请等待完成后删除消息");
  finishPendingMessageDeletions(session);
  const manager = session.sessionManager;
  const targets = messageDeletionTargets(manager, entryId);
  const alreadyDeleted = manager.getBranch().some(e => e.type === "custom" && e.customType === deletedMessageType && deletionIntent(e.data).entryId === entryId);
  if (!alreadyDeleted) manager.appendCustomEntry(deletedMessageType, { entryId, targets });
  finishPendingMessageDeletions(session);
}
