// 迁移域 handler 测试：importSession。
// 断言：参数校验消息逐字等价；经 SessionManager 权威 API 落盘后可
// 读回（messageCount/firstMessage）；时间戳单调递增（乱序 ts 输入
// 仍严格递增输出）。
// 注意：本文件 import 链不拉起 ../channel.ts（rpc/import.ts 对
// ./index 只有 type-only import）——保证 bun test 字母序下
// models.test.ts 的夹具时机不被破坏。
import { describe, expect, test, beforeAll, afterAll } from "bun:test";
import { mkdtemp, readFile, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { SessionManager } from "@earendil-works/pi-coding-agent";
import { importRoutes } from "./import";
import { PILOT_AGENT_ROOT, sessionDirFor } from "../runtime/store";
import { makeCtx } from "./testing";

const importSession = importRoutes.importSession as (
  p: unknown,
  c: ReturnType<typeof makeCtx>["ctx"],
) => Promise<{ sessionId: string }>;

let root: string;
beforeAll(async () => {
  root = await mkdtemp(join(tmpdir(), "sc3-imp-root-"));
});
afterAll(async () => {
  await rm(sessionDirFor(root), { recursive: true, force: true });
  await rm(root, { recursive: true, force: true });
});

describe("importSession", () => {
  test("缺 projectRoot 或 messages 非数组：抛错（消息逐字等价）", async () => {
    const ctx = makeCtx().ctx;
    expect(importSession(undefined, ctx)).rejects.toThrow("projectRoot and messages are required");
    expect(importSession({ messages: [] }, ctx)).rejects.toThrow("projectRoot and messages are required");
    expect(importSession({ projectRoot: root, messages: "nope" }, ctx)).rejects.toThrow(
      "projectRoot and messages are required",
    );
  });

  test("落盘可读回：sessionId 命中 SessionManager.list，消息数/首条消息正确", async () => {
    const res = await importSession(
      {
        projectRoot: root,
        messages: [
          { role: "user", text: "你好", ts: 1000 },
          { role: "assistant", text: "在的", thinking: "想一下", ts: 1002 },
        ],
      },
      makeCtx().ctx,
    );
    expect(typeof res.sessionId).toBe("string");
    expect(res.sessionId.length).toBeGreaterThan(0);
    const infos = await SessionManager.list(root, sessionDirFor(root));
    const hit = infos.find((i) => i.id === res.sessionId);
    expect(hit).toBeTruthy();
    expect(hit!.messageCount).toBe(2);
    expect(hit!.firstMessage).toBe("你好");
  });

  test("时间戳单调递增：乱序 ts 输入仍严格递增（覆盖 Math.max 分支）", async () => {
    const res = await importSession(
      {
        projectRoot: root,
        messages: [
          { role: "user", text: "a", ts: 5000 }, // 乱序：先大后小
          { role: "assistant", text: "b", ts: 1000 },
          { role: "user", text: "c" }, // 无 ts：用导入时刻
        ],
      },
      makeCtx().ctx,
    );
    const infos = await SessionManager.list(root, sessionDirFor(root));
    const hit = infos.find((i) => i.id === res.sessionId)!;
    const sm = SessionManager.open(hit.path, sessionDirFor(root));
    const ts = sm
      .getEntries()
      .filter((e) => (e as { type: string }).type === "message")
      .map((e) => ((e as { message?: { timestamp?: number } }).message?.timestamp ?? 0));
    expect(ts.length).toBe(3);
    expect(ts.slice(0, 2)).toEqual([5000, 5001]); // don't re-date old messages to import time
    for (let i = 1; i < ts.length; i++) {
      expect(ts[i]).toBeGreaterThan(ts[i - 1]); // 严格递增（last+1 语义）
    }
  });

  test("thinking 块落盘（第二条消息含 thinking 内容）", async () => {
    const res = await importSession(
      { projectRoot: root, messages: [{ role: "assistant", text: "t", thinking: "思考内容" }] },
      makeCtx().ctx,
    );
    const infos = await SessionManager.list(root, sessionDirFor(root));
    const hit = infos.find((i) => i.id === res.sessionId)!;
    const sm = SessionManager.open(hit.path, sessionDirFor(root));
    const msg = sm.getEntries().find((e) => (e as { type: string }).type === "message") as {
      message: { content: Array<{ type: string; thinking?: string; text?: string }> };
    };
    const types = msg.message.content.map((c) => c.type);
    expect(types).toEqual(["thinking", "text"]); // thinking 在前
    expect(msg.message.content[0].thinking).toBe("思考内容");
  });
});

test("legacy text imports reject system messages and never downgrade scoped requests to personal", async () => {
  const p = { projectRoot: root, sourceId: "invalid-import", messages: [{ role: "user", text: "test" }] };
  const before = await SessionManager.list(root, sessionDirFor(root));
  await expect(importSession({ ...p, messages: [...p.messages, { role: "system", text: "not conversation" }] }, makeCtx().ctx)).rejects.toThrow("invalid legacy message");
  await expect(importSession({ ...p, scope: { teamId: "team", botId: "bot", contextId: "context" } }, makeCtx().ctx)).rejects.toThrow("scoped legacy import");
  expect(await SessionManager.list(root, sessionDirFor(root))).toEqual(before);
});

test("a colliding cwd is not a successful retry of another project's import", async () => {
  const a = join(root, "a", "b"), b = join(root, "a-b");
  expect(sessionDirFor(a)).toBe(sessionDirFor(b));
  const p = { sourceId: "same-source", messages: [{ role: "user", text: "original" }] };
  const previous = process.env.PI_CODING_AGENT_DIR;
  process.env.PI_CODING_AGENT_DIR = PILOT_AGENT_ROOT;
  try {
    const { sessionId } = await importSession({ ...p, projectRoot: a }, makeCtx().ctx);
    const file = join(sessionDirFor(a), `${sessionId}.jsonl`), before = await readFile(file);
    await expect(importSession({ ...p, projectRoot: b }, makeCtx().ctx)).rejects.toThrow("destination conflict");
    expect(await readFile(file)).toEqual(before);
    expect((await SessionManager.list(a, sessionDirFor(a))).map(i => [i.id, i.cwd])).toEqual([[sessionId, a]]);
  } finally {
    if (previous === undefined) delete process.env.PI_CODING_AGENT_DIR;
    else process.env.PI_CODING_AGENT_DIR = previous;
    await rm(sessionDirFor(a), { recursive: true, force: true });
  }
});

test("concurrent retries publish one complete user-only import", async () => {
  const p = { projectRoot: root, sourceId: "fixture-source", messages: [{ role: "user", text: "only user" }] };
  const [a, b] = await Promise.all([importSession(p, makeCtx().ctx), importSession(p, makeCtx().ctx)]);
  expect(a.sessionId).toBe(b.sessionId);
  const infos = await SessionManager.list(root, sessionDirFor(root));
  expect(infos.filter(i => i.id === a.sessionId).map(i => i.firstMessage)).toEqual(["only user"]);
});
