import { expect, test } from "bun:test";
import { SessionManager } from "@earendil-works/pi-coding-agent";
import { deleteMessageFromContext } from "./message-deletion";
import { editMessageInContext, finishPendingMessageEdits } from "./message-edit";
import { quoteEntryType, quotedPayload } from "./quoted-message";
import { emitReplayRow, replayRowText, visibleReplayRows } from "./replay";

test("editing a message preserves quote and attachments in replay and model context", () => {
  const manager = SessionManager.inMemory();
  const original = "原文\n\n**附件：folder/note.md**\n\n```md\n内容\n```";
  const presentation = { text: "原文", attachments: [{ name: "folder/note.md", content: "内容" }] };
  manager.appendCustomEntry(quoteEntryType, { text: original, quote: "引用", presentation });
  const id = manager.appendMessage({ role: "user", content: [{ type: "text", text: quotedPayload(original, "引用") }, { type: "image", mimeType: "image/png", data: "AQ==" }], timestamp: 1 });
  let refreshes = 0;
  const session = { sessionManager: manager, isIdle: true, refreshContext() { refreshes++; } };
  editMessageInContext(session, id, "原文", "新文本");
  const row = visibleReplayRows(manager)[0], events: any[] = [];
  emitReplayRow("session", row, 1, e => events.push(e));
  expect(replayRowText(row)).toBe("新文本");
  expect(events[0]).toMatchObject({ text: "新文本", quote: "引用", presentation: { ...presentation, text: "新文本" }, images: [{ mimeType: "image/png", data: "AQ==" }] });
  const modelMessage = manager.buildSessionContext().messages[0];
  expect(modelMessage.role).toBe("user");
  if (modelMessage.role !== "user") throw new Error("expected user message");
  expect(modelMessage.content).toEqual([
    { type: "text", text: quotedPayload("新文本\n\n**附件：folder/note.md**\n\n```md\n内容\n```", "引用") },
    { type: "image", mimeType: "image/png", data: "AQ==" },
  ]);
  expect(refreshes).toBe(1);
  expect(() => editMessageInContext(session, id, "原文", "过期修改")).toThrow("消息已更改");
  editMessageInContext(session, id, "新文本", "再次修改");
  expect(replayRowText(visibleReplayRows(manager)[0])).toBe("再次修改");
  deleteMessageFromContext(session, id);
  finishPendingMessageEdits(session);
  expect(visibleReplayRows(manager)).toHaveLength(0);
  expect(manager.buildSessionContext().messages).toHaveLength(0);
});

test("an interrupted edit is recovered, and editing an inactive branch does not change model context", () => {
  const manager = SessionManager.inMemory();
  const root = manager.appendMessage({ role: "user", content: "root", timestamp: 1 });
  const old = manager.appendMessage({ role: "user", content: "old", timestamp: 2 });
  const append = manager.appendContextEdit.bind(manager);
  manager.appendContextEdit = () => { throw new Error("disk failure"); };
  const session = { sessionManager: manager, isIdle: true, refreshContext() {} };
  expect(() => editMessageInContext(session, old, "old", "updated")).toThrow("disk failure");
  manager.appendContextEdit = append;
  // Retrying the same submission recovers the durable intent rather than
  // reporting the caller's original value as a conflicting edit.
  editMessageInContext(session, old, "old", "updated");
  const edited = manager.buildSessionContext().messages[1];
  expect(edited.role).toBe("user");
  if (edited.role !== "user") throw new Error("expected user message");
  expect(edited.content).toBe("updated");
  finishPendingMessageEdits(session);
  expect(manager.getBranch().filter(e => e.type === "context_edit")).toHaveLength(1);
  expect(() => editMessageInContext(session, old, "old", "different")).toThrow("消息已更改");
  manager.branch(root);
  manager.appendMessage({ role: "user", content: "active", timestamp: 3 });
  const before = JSON.stringify(manager.buildSessionContext().messages);
  editMessageInContext(session, old, "old", "inactive edit");
  expect(JSON.stringify(manager.buildSessionContext().messages)).toBe(before);
  expect(replayRowText(visibleReplayRows(manager).find(row => row.entry.id === old)!)).toBe("inactive edit");
});
