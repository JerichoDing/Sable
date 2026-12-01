import { expect, test } from "bun:test";
import { SessionManager } from "@earendil-works/pi-coding-agent";
import { messageDeletionTargets } from "./message-deletion";

const assistant = (id: string) => ({ role: "assistant", content: [{ type: "text", text: "answer" }, { type: "toolCall", id, name: "read", arguments: {} }], timestamp: 1 } as never);
const result = (id: string) => ({ role: "toolResult", toolCallId: id, toolName: "read", content: [{ type: "text", text: "result" }], isError: false, timestamp: 2 } as never);

test("deletion plans the chosen assistant and its tool results only on the active branch", () => {
  const manager = SessionManager.inMemory();
  const user = manager.appendMessage({ role: "user", content: "same", timestamp: 1 });
  const first = manager.appendMessage(assistant("reused"));
  const firstResult = manager.appendMessage(result("reused"));
  manager.appendMessage({ role: "user", content: "same", timestamp: 1 });
  const second = manager.appendMessage(assistant("reused"));
  const secondResult = manager.appendMessage(result("reused"));
  expect(messageDeletionTargets(manager, user)).toEqual([user]);
  expect(messageDeletionTargets(manager, first)).toEqual([first, firstResult]);
  expect(messageDeletionTargets(manager, second)).toEqual([second, secondResult]);
  manager.branch(user);
  const sibling = manager.appendMessage(assistant("reused"));
  const siblingResult = manager.appendMessage(result("reused"));
  expect(messageDeletionTargets(manager, sibling)).toEqual([sibling, siblingResult]);
  expect(messageDeletionTargets(manager, first)).toEqual([]);
});

test("rejects missing and non-message entries, and permits previously omitted messages", () => {
  const manager = SessionManager.inMemory();
  const user = manager.appendMessage({ role: "user", content: "question", timestamp: 1 });
  const custom = manager.appendCustomEntry("fixture", {});
  expect(() => messageDeletionTargets(manager, "missing")).toThrow("not found");
  expect(() => messageDeletionTargets(manager, custom)).toThrow("conversation message");
  manager.appendContextEdit(user, null);
  expect(messageDeletionTargets(manager, user)).toEqual([user]);
});

test("refuses ambiguous tool calls instead of omitting an unrelated result", () => {
  const manager = SessionManager.inMemory();
  const id = manager.appendMessage({ role: "assistant", content: [
    { type: "toolCall", id: "duplicate", name: "read", arguments: {} },
    { type: "toolCall", id: "duplicate", name: "read", arguments: {} },
  ], timestamp: 1 } as never);
  expect(() => messageDeletionTargets(manager, id)).toThrow("duplicate tool call IDs");
});

test("omitting an assistant also omits its tool result without touching later calls", async () => {
  const { deleteMessageFromContext, deletedMessageType } = await import("./message-deletion");
  const manager = SessionManager.inMemory();
  manager.appendMessage({ role: "user", content: "question", timestamp: 1 });
  const first = manager.appendMessage(assistant("reused"));
  const firstResult = manager.appendMessage(result("reused"));
  manager.appendMessage({ role: "user", content: "next", timestamp: 2 });
  const second = manager.appendMessage(assistant("reused"));
  const secondResult = manager.appendMessage(result("reused"));
  let refreshes = 0;
  deleteMessageFromContext({ sessionManager: manager, isIdle: true, refreshContext() { refreshes++; } }, first);
  const branch = manager.getBranch();
  const edits = branch.filter(e => e.type === "context_edit");
  expect(edits.map(e => e.targetId)).toEqual([first, firstResult]);
  expect(branch.some(e => e.type === "custom" && e.customType === deletedMessageType)).toBe(true);
  expect(refreshes).toBe(1);
  expect(manager.getEntry(second)).toBeDefined();
  expect(manager.getEntry(secondResult)).toBeDefined();
  const roles = manager.buildSessionContext().messages.map(m => m.role);
  expect(roles).toEqual(["user", "user", "assistant", "toolResult"]);
});

test("refreshes the live projection if a later SDK append fails", async () => {
  const { deleteMessageFromContext } = await import("./message-deletion");
  const manager = SessionManager.inMemory();
  const id = manager.appendMessage(assistant("call"));
  manager.appendMessage(result("call"));
  const append = manager.appendContextEdit.bind(manager);
  let attempts = 0, refreshes = 0;
  manager.appendContextEdit = (target, replacement) => {
    if (++attempts === 2) throw new Error("disk failure");
    return append(target, replacement);
  };
  expect(() => deleteMessageFromContext({ sessionManager: manager, isIdle: true, refreshContext() { refreshes++; } }, id)).toThrow("disk failure");
  expect(refreshes).toBe(1);
});

test("an interrupted deletion resumes after opening the persisted session and remains idempotent", async () => {
  const { mkdtemp, rm } = await import("node:fs/promises");
  const { tmpdir } = await import("node:os");
  const { join } = await import("node:path");
  const { deleteMessageFromContext, finishPendingMessageDeletions, deletedMessageType } = await import("./message-deletion");
  const root = await mkdtemp(join(tmpdir(), "sable-deletion-"));
  try {
    const manager = SessionManager.create(root, root);
    manager.appendMessage({ role: "user", content: "question", timestamp: 1 });
    const id = manager.appendMessage(assistant("call"));
    const resultId = manager.appendMessage(result("call"));
    const append = manager.appendContextEdit.bind(manager);
    let writes = 0;
    manager.appendContextEdit = (target, replacement) => {
      if (++writes === 2) throw new Error("disk failure");
      return append(target, replacement);
    };
    expect(() => deleteMessageFromContext({ sessionManager: manager, isIdle: true, refreshContext() {} }, id)).toThrow("disk failure");
    const file = manager.getSessionFile()!;
    const reopened = SessionManager.open(file, root);
    let refreshes = 0;
    const session = { sessionManager: reopened, isIdle: true, refreshContext() { refreshes++; } };
    finishPendingMessageDeletions(session);
    expect(refreshes).toBe(1);
    expect(reopened.getBranch().filter(e => e.type === "context_edit").map(e => e.targetId)).toEqual([id, resultId]);
    expect(reopened.buildSessionContext().messages.map(m => m.role)).toEqual(["user"]);
    finishPendingMessageDeletions(session);
    deleteMessageFromContext(session, id);
    expect(refreshes).toBe(1);
    expect(reopened.getBranch().filter(e => e.type === "custom" && e.customType === deletedMessageType)).toHaveLength(1);
  } finally { await rm(root, { recursive: true, force: true }); }
});

test("deleting an inactive message is idempotent and leaves active SDK context untouched", async () => {
  const { deleteMessageFromContext, deletedMessageType } = await import("./message-deletion");
  const manager = SessionManager.inMemory();
  const root = manager.appendMessage({ role:"user", content:"root", timestamp:1 });
  const old = manager.appendMessage(assistant("old-call"));
  manager.appendMessage(result("old-call"));
  manager.branch(root);
  manager.appendMessage(assistant("active-call"));
  manager.appendMessage(result("active-call"));
  const before = JSON.stringify(manager.buildSessionContext().messages);
  let refreshes = 0;
  const session = {sessionManager:manager, isIdle:true, refreshContext() { refreshes++; }};
  deleteMessageFromContext(session, old);
  deleteMessageFromContext(session, old);
  expect(JSON.stringify(manager.buildSessionContext().messages)).toBe(before);
  expect(refreshes).toBe(0);
  expect(manager.getBranch().filter(e => e.type === "context_edit")).toHaveLength(0);
  const markers = manager.getBranch().filter(e => e.type === "custom" && e.customType === deletedMessageType);
  expect(markers).toHaveLength(1);
  expect(markers[0]).toMatchObject({data:{entryId:old, targets:[]}});
});
