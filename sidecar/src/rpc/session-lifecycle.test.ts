import { afterEach, expect, test } from "bun:test";
import { SessionManager } from "@earendil-works/pi-coding-agent";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import type { Event } from "../protocol";
import { sessionRoutes } from "./sessions";
import { fakeSession, makeCtx } from "./testing";
import { sessionDirFor } from "../runtime/store";
import { sessionMetadata } from "../runtime/session-metadata";

const roots: string[] = [];
afterEach(async () => {
  await Promise.all(roots.splice(0).flatMap(root => [root, sessionDirFor(root)])
    .map(path => rm(path, { recursive: true, force: true })));
});
async function root() { const path = await mkdtemp(join(tmpdir(), "pilot-live-")); roots.push(path); return path; }
function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>(r => { resolve = r; });
  return { promise, resolve };
}

test("并发恢复同一个会话只建一个 Agent；运行中切回不重放、不停止", async () => {
  const projectRoot = await root();
  const ready = deferred<void>();
  const turn = deferred<void>();
  let creates = 0;
  const session = fakeSession("s", { prompt: () => turn.promise });
  const { ctx, events } = makeCtx(async () => { creates++; await ready.promise; return { session }; });
  const first = sessionRoutes.createSession({ projectRoot, sessionId: "s", reuseLive: true }, ctx);
  const second = sessionRoutes.createSession({ projectRoot, sessionId: "s", reuseLive: true }, ctx);
  ready.resolve();
  await Promise.all([first, second]);
  expect(creates).toBe(1);
  expect(session.calls).toEqual(["replay"]);
  await sessionRoutes.prompt({ sessionId: "s", text: "work", runId: "one" }, ctx);
  await sessionRoutes.createSession({ projectRoot, sessionId: "s" }, ctx);
  expect(creates).toBe(1);
  expect(session.calls).toEqual(["replay"]);
  await expect(sessionRoutes.prompt({ sessionId: "s", text: "duplicate", runId: "two" }, ctx))
    .rejects.toThrow("already running");
  const terminal = deferred<Event>();
  ctx.emit = e => { events.push(e); if (e.type === "session-end") terminal.resolve(e); };
  turn.resolve();
  expect(await terminal.promise).toMatchObject({ runId: "one", outcome: "succeeded" });
  await expect(sessionRoutes.prompt({ sessionId: "s", text: "retry", runId: "one" }, ctx))
    .rejects.toThrow("already used");
});

test("另一个连接或项目不能恢复／停止已有会话", async () => {
  const projectRoot = await root();
  const { ctx } = makeCtx(async () => ({ session: fakeSession("s") }));
  ctx.signal = new AbortController().signal;
  await sessionRoutes.createSession({ projectRoot, sessionId: "s" }, ctx);
  await expect(sessionRoutes.createSession({ projectRoot: join(projectRoot, "other"), sessionId: "s" }, ctx))
    .rejects.toThrow("project mismatch");
  const stranger = { ...ctx, signal: new AbortController().signal };
  await expect(sessionRoutes.createSession({ projectRoot, sessionId: "s" }, stranger)).rejects.toThrow("another connection");
  await expect(sessionRoutes.abort({ sessionId: "s" }, stranger)).rejects.toThrow("another connection");
  await expect(sessionRoutes.closeSession({ sessionId: "s" }, stranger)).rejects.toThrow("another connection");
});

test("模型切换保留会话，运行或并发切换时拒绝修改", async () => {
  const projectRoot = await root();
  const entered = deferred<void>(), release = deferred<void>();
  const turn = deferred<void>();
  const session = fakeSession("s", {
    prompt: () => turn.promise,
    setSessionModel: async model => { entered.resolve(); await release.promise; return { sessionId: "s", resolvedModel: model }; },
  });
  const { ctx } = makeCtx(async () => ({ session }));
  ctx.signal = new AbortController().signal;
  await sessionRoutes.createSession({ projectRoot, sessionId: "s" }, ctx);
  const switching = sessionRoutes.setSessionModel({ sessionId: "s", model: "provider/new" }, ctx);
  await entered.promise;
  await expect(sessionRoutes.prompt({ sessionId: "s", text: "work" }, ctx)).rejects.toThrow("changing");
  await expect(sessionRoutes.setSessionModel({ sessionId: "s", model: "provider/other" }, ctx)).rejects.toThrow("changing");
  const stranger = { ...ctx, signal: new AbortController().signal };
  await expect(sessionRoutes.setSessionModel({ sessionId: "s", model: "provider/new" }, stranger)).rejects.toThrow();
  release.resolve();
  expect(await switching).toMatchObject({ sessionId: "s", resolvedModel: "provider/new" });
  expect(await sessionRoutes.createSession({ projectRoot, sessionId: "s", reuseLive: true }, ctx)).toMatchObject({ resolvedModel: "provider/new" });
  await sessionRoutes.prompt({ sessionId: "s", text: "work" }, ctx);
  await expect(sessionRoutes.setSessionModel({ sessionId: "s", model: "provider/other" }, ctx)).rejects.toThrow("运行期间");
  turn.resolve();
});

test("归档运行中的会话不停止，查看不恢复，发送下一轮才恢复", async () => {
  const projectRoot = await root();
  let turn = deferred<void>();
  const terminal = deferred<Event>();
  const session = fakeSession("s", { prompt: () => turn.promise });
  const { ctx } = makeCtx(async () => ({ session }));
  ctx.emit = e => { if (e.type === "session-end") terminal.resolve(e); };
  await sessionRoutes.createSession({ projectRoot, sessionId: "s" }, ctx);
  await sessionRoutes.prompt({ sessionId: "s", text: "work" }, ctx);
  await sessionRoutes.setSessionArchived({ projectRoot, sessionId: "s", archived: true }, ctx);
  await sessionRoutes.createSession({ projectRoot, sessionId: "s" }, ctx);
  expect((await sessionMetadata.read(projectRoot)).archived.s).toBe(true);
  expect(session.calls).toEqual(["replay"]);
  turn.resolve();
  await terminal.promise;
  expect((await sessionMetadata.read(projectRoot)).archived.s).toBe(true);
  turn = deferred<void>();
  await sessionRoutes.prompt({ sessionId: "s", text: "continue" }, ctx);
  expect((await sessionMetadata.read(projectRoot)).archived.s).toBeUndefined();
  turn.resolve();
});

test("取消优先于 SDK 返回的错误，不伪装成成功或失败", async () => {
  const projectRoot = await root();
  const turn = deferred<void>();
  const terminal = deferred<Event>();
  const { ctx, events } = makeCtx(async (_req, emit) => ({
    session: fakeSession("s", {
      prompt: async () => { await turn.promise; emit({ type: "session-end", sessionId: "s" }); throw new Error("aborted"); },
      abort: async () => { turn.resolve(); },
    }),
  }));
  ctx.emit = e => { events.push(e); if (e.type === "session-end") terminal.resolve(e); };
  await sessionRoutes.createSession({ projectRoot }, ctx);
  await sessionRoutes.prompt({ sessionId: "s", runId: "cancelled-run", text: "work" }, ctx);
  await sessionRoutes.abort({ sessionId: "s" }, ctx);
  expect(await terminal.promise).toEqual({ type: "session-end", sessionId: "s", runId: "cancelled-run", outcome: "cancelled" });
  expect(events.filter(e => e.type === "session-end")).toHaveLength(1);
});

test("SDK resolve 但末条 assistant 报错时仍是失败；重试后成功可清除旧错误", async () => {
  const projectRoot = await root();
  let recovered = false;
  const { ctx, events } = makeCtx(async (_req, emit) => ({
    session: fakeSession("s", { prompt: async () => {
      emit({ type: "message-end", sessionId: "s", role: "assistant", outcome: "failed", error: "provider failed" });
      if (recovered) emit({ type: "message-end", sessionId: "s", role: "assistant", text: "ok" });
    } }),
  }));
  let terminal = deferred<Event>();
  ctx.emit = e => { events.push(e); if (e.type === "session-end") terminal.resolve(e); };
  await sessionRoutes.createSession({ projectRoot }, ctx);
  await sessionRoutes.prompt({ sessionId: "s", text: "work", runId: "failed" }, ctx);
  expect(await terminal.promise).toMatchObject({ outcome: "failed", error: "provider unavailable" });
  recovered = true;
  terminal = deferred<Event>();
  await sessionRoutes.prompt({ sessionId: "s", text: "again", runId: "recovered" }, ctx);
  expect(await terminal.promise).toEqual({ type: "session-end", sessionId: "s", runId: "recovered", outcome: "succeeded" });
});

test("首次恢复回放显式标记，实时事件带本轮 ID", async () => {
  const projectRoot = await root();
  const terminal = deferred<Event>();
  const { ctx, events } = makeCtx(async (_req, emit) => ({ session: fakeSession("s", {
    replay: () => emit({ type: "message-end", sessionId: "s", role: "assistant", text: "old" }),
    prompt: async () => emit({ type: "message-delta", sessionId: "s", text: "new" }),
  }) }));
  ctx.emit = e => { events.push(e); if (e.type === "session-end") terminal.resolve(e); };
  const restored = await sessionRoutes.createSession({ projectRoot, sessionId: "s" }, ctx);
  expect(restored).toMatchObject({ replayEvents: 1 });
  const reused = await sessionRoutes.createSession({ projectRoot, sessionId: "s", reuseLive: true }, ctx);
  expect(reused).toMatchObject({ replayEvents: 0 });
  await sessionRoutes.prompt({ sessionId: "s", runId: "new-run", text: "work" }, ctx);
  await terminal.promise;
  expect(events[0]).toMatchObject({ replay: true, text: "old" });
  expect(events[0]?.runId).toBeUndefined();
  expect(events[1]).toMatchObject({ runId: "new-run", text: "new" });
  expect(events[1]?.replay).toBeUndefined();
});

test("提前取消阻止迟到 prompt，旧 run 的取消不停止新 run", async () => {
  const projectRoot = await root();
  const turn = deferred<void>();
  const session = fakeSession("s", { prompt: () => turn.promise });
  const { ctx } = makeCtx(async () => ({ session }));
  await sessionRoutes.createSession({ projectRoot }, ctx);
  await sessionRoutes.abort({ sessionId: "s", runId: "early" }, ctx);
  await expect(sessionRoutes.prompt({ sessionId: "s", runId: "early", text: "late" }, ctx))
    .rejects.toThrow("already used");
  await sessionRoutes.prompt({ sessionId: "s", runId: "current", text: "new" }, ctx);
  await sessionRoutes.abort({ sessionId: "s", runId: "early" }, ctx);
  expect(session.calls).toEqual(["replay"]);
  await sessionRoutes.abort({ sessionId: "s", runId: "current" }, ctx);
  expect(session.calls).toEqual(["replay", "abort"]);
  turn.resolve();
});

 test("用途传递到选中会话；非法用途拒绝执行", async () => {
  const { ctx, sessions } = makeCtx();
  const received = deferred<{ text: string; purpose: unknown }>();
  sessions.set("chosen", fakeSession("chosen", {
    prompt: async (text, _images, purpose) => { received.resolve({ text, purpose }); },
  }));
  await expect(sessionRoutes.prompt({ sessionId: "chosen", text: "work", rolePurpose: "guessed" }, ctx)).rejects.toThrow("invalid rolePurpose");
  await sessionRoutes.prompt({ sessionId: "chosen", text: "work", rolePurpose: "research" }, ctx);
  expect(await received.promise).toEqual({ text: "work", purpose: "research" });
 });

test("cancelling a single create closes a late agent and preserves its connection", async () => {
  const projectRoot = await root();
  const started = deferred<void>();
  const release = deferred<void>();
  const abandoned = fakeSession("cancel-one");
  const replacement = fakeSession("keep-one");
  const { ctx } = makeCtx(async req => {
    if (req.sessionId === abandoned.id) {
      started.resolve();
      await release.promise;
      return { session: abandoned };
    }
    return { session: replacement };
  });
  const controller = new AbortController();
  const creating = sessionRoutes.createSession({ projectRoot, sessionId: abandoned.id }, {
    ...ctx, requestSignal: controller.signal,
  });
  await started.promise;
  controller.abort();
  release.resolve();
  await expect(creating).rejects.toThrow();
  expect(abandoned.calls).toContain("close");
  expect(ctx.sessions.has(abandoned.id)).toBe(false);
  await sessionRoutes.createSession({ projectRoot, sessionId: replacement.id }, ctx);
  expect(ctx.sessions.has(replacement.id)).toBe(true);
});

test("message deletion checks owner, scope, project and idle state before touching the session", async () => {
  const projectRoot = await root();
  const turn = deferred<void>();
  const seen: string[] = [];
  const session = fakeSession("s", { prompt: () => turn.promise, deleteMessage: id => seen.push(id) });
  const { ctx } = makeCtx(async () => ({ session }));
  ctx.signal = new AbortController().signal;
  const req = { projectRoot, sessionId: "s", entryId: "one" };
  await sessionRoutes.createSession({ projectRoot, sessionId: "s" }, ctx);
  await expect(sessionRoutes.deleteSessionMessage({ ...req, projectRoot: join(projectRoot, "other") }, ctx)).rejects.toThrow("project mismatch");
  await expect(sessionRoutes.deleteSessionMessage({ ...req, scope: { teamId:"t", botId:"b", contextId:"c" } }, ctx)).rejects.toThrow("scope");
  await expect(sessionRoutes.deleteSessionMessage(req, { ...ctx, signal: new AbortController().signal })).rejects.toThrow("another connection");
  await sessionRoutes.prompt({ sessionId:"s", text:"work", runId:"run" }, ctx);
  await expect(sessionRoutes.deleteSessionMessage(req, ctx)).rejects.toThrow("正在运行");
  expect(seen).toEqual([]);
  const terminal = deferred<Event>();
  ctx.emit = e => { if (e.type === "session-end") terminal.resolve(e); };
  turn.resolve();
  await terminal.promise;
  await sessionRoutes.deleteSessionMessage(req, ctx);
  expect(seen).toEqual(["one"]);
});


test("offline message deletion fences session creation and whole-session deletion", async () => {
  const projectRoot = await root();
  const sm = SessionManager.create(projectRoot, sessionDirFor(projectRoot));
  const entryId = sm.appendMessage({ role:"user", content:"offline", timestamp:1 });
  sm.appendMessage({ role:"assistant", content:[{type:"text", text:"reply"}], timestamp:2 } as never);
  const sessionId = sm.getSessionId();
  const { ctx } = makeCtx(async () => { throw new Error("offline deletion must not start an Agent"); });
  const entered = deferred<void>(), release = deferred<void>();
  const original = SessionManager.list;
  SessionManager.list = async (...args: Parameters<typeof SessionManager.list>) => {
    entered.resolve(); await release.promise; return original(...args);
  };
  const req = { projectRoot, sessionId, entryId };
  try {
    const pending = sessionRoutes.deleteSessionMessage(req, ctx);
    await entered.promise;
    await expect(sessionRoutes.createSession({ projectRoot, sessionId }, ctx)).rejects.toThrow("changing");
    await expect(sessionRoutes.deleteSession({ projectRoot, sessionId }, ctx)).rejects.toThrow("changing");
    await expect(sessionRoutes.deleteSessionMessage(req, ctx)).rejects.toThrow("changing");
    release.resolve();
    await pending;
  } finally { release.resolve(); SessionManager.list = original; }
  const reopened = SessionManager.open(sm.getSessionFile()!, sessionDirFor(projectRoot));
  expect(reopened.getBranch().some(e => e.type === "context_edit" && e.targetId === entryId && e.replacement === null)).toBe(true);
});

test("whole-session deletion fences an offline message deletion", async () => {
  const projectRoot = await root();
  const sm = SessionManager.create(projectRoot, sessionDirFor(projectRoot));
  const entryId = sm.appendMessage({ role:"user", content:"offline", timestamp:1 });
  sm.appendMessage({ role:"assistant", content:[{type:"text", text:"reply"}], timestamp:2 } as never);
  const sessionId = sm.getSessionId();
  const { ctx } = makeCtx();
  const entered = deferred<void>(), release = deferred<void>();
  const original = SessionManager.list;
  SessionManager.list = async (...args: Parameters<typeof SessionManager.list>) => {
    entered.resolve(); await release.promise; return original(...args);
  };
  try {
    const pending = sessionRoutes.deleteSession({ projectRoot, sessionId }, ctx);
    await entered.promise;
    await expect(sessionRoutes.deleteSessionMessage({ projectRoot, sessionId, entryId }, ctx)).rejects.toThrow("changing");
    release.resolve();
    await pending;
  } finally { release.resolve(); SessionManager.list = original; }
});

test("permission modes rebuild both project and Bot sessions without changing the Bot revision", async () => {
  const projectRoot = await root();
  for (const scope of [undefined, { teamId: "team", botId: "bot", contextId: "direct" }]) {
    const created: Array<{ readOnly?: boolean; fullAccess?: boolean }> = [];
    const sessionId = scope ? "bot-mode" : "project-mode";
    const { ctx } = makeCtx(async req => { created.push(req); return { session: fakeSession(sessionId) }; });
    const base = { projectRoot, sessionId, reuseLive: true, ...(scope ? { scope, botConfig: { name: "Bot", instructions: "", revision: 1 } } : {}) };
    await sessionRoutes.createSession(base, ctx);
    await sessionRoutes.createSession({ ...base, fullAccess: true }, ctx);
    await sessionRoutes.createSession({ ...base, readOnly: true }, ctx);
    await sessionRoutes.createSession(base, ctx);
    expect(created.map(r => [!!r.fullAccess, !!r.readOnly])).toEqual([[false, false], [true, false], [false, true], [false, false]]);
    await expect(sessionRoutes.createSession({ ...base, readOnly: true, fullAccess: true }, ctx)).rejects.toThrow("mutually exclusive");
  }
});
