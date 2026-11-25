// PP-11 恢复语义：checkpoint 只是人类可读投影，LLM 上下文由 SDK
// SessionManager.appendCompaction + buildContextEntries 权威裁剪。
import { beforeEach, expect, test } from "bun:test";
import { SessionManager, buildContextEntries } from "@earendil-works/pi-coding-agent";
import { mkdtemp, rm } from "node:fs/promises";
import { join } from "node:path";
import { tmpdir } from "node:os";

let root = "";

beforeEach(async () => {
  root = await mkdtemp(join(tmpdir(), "pp11-context-"));
});

test("compaction entry makes SDK context keep summary and recent entries only", async () => {
  const manager = SessionManager.create(root, join(root, "sessions"));
  const oldUser = manager.appendMessage({
    role: "user", content: [{ type: "text", text: "old question" }], timestamp: 1,
  } as never);
  manager.appendMessage({
    role: "assistant", content: [{ type: "text", text: "old answer" }], timestamp: 2,
  } as never);
  const recent = manager.appendMessage({
    role: "user", content: [{ type: "text", text: "recent constraint" }], timestamp: 3,
  } as never);
  manager.appendCompaction("keep the API constraint", recent, 900);

  const context = buildContextEntries(manager.getEntries());
  expect(context.map((entry) => entry.type)).toEqual(["compaction", "message"]);
  expect(context[0]).toMatchObject({
    type: "compaction", summary: "keep the API constraint", firstKeptEntryId: recent, tokensBefore: 900,
  });
  expect((context[1] as { message: { content: Array<{ text?: string }> } }).message.content[0]?.text).toBe(
    "recent constraint",
  );
  expect(context.some((entry) => entry.id === oldUser)).toBe(false);

  await rm(root, { recursive: true, force: true });
});
