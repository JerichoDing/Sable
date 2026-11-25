import { afterEach, expect, test } from "bun:test";
import { createAssistantMessageEventStream, fauxAssistantMessage, getCurrentTools, getCurrentSystemPrompt } from "@earendil-works/pi-ai";
import type { ModelRuntime } from "@earendil-works/pi-coding-agent";
import { SideQuestions, sideSnapshotText } from "./side-question";
import { __modelTestHooks } from "./model";
import { makeCtx, fakeSession } from "../rpc/testing";
import { lifecycleFor } from "./session-lifecycle";
import type { SideQuestionRequest } from "../protocol";

afterEach(() => __modelTestHooks.reset());
const model = { id: "side-fixture", provider: "side-test", api: "openai-completions", baseUrl: "http://127.0.0.1", name: "Side fixture" };
const req: SideQuestionRequest = { projectRoot: "/side-fixture", sessionId: "source", questionId: "question", question: "What is done?", scope: { teamId: "team", botId: "bot", contextId: "context" } };
async function setup(stream: (context: any, options: any) => ReturnType<typeof createAssistantMessageEventStream>) {
  const sourceMessages = [{ role: "user", content: "Review the code" }, { role: "assistant", content: [{ type: "thinking", thinking: "SECRET_REASONING" }, { type: "text", text: "First check complete" }] }];
  const session = fakeSession("source", { sideSnapshot: () => ({ model: "side-test/side-fixture", messages: sourceMessages }) });
  const h = makeCtx(async () => ({ session }));
  const connection = new AbortController(); h.ctx.signal = connection.signal;
  await lifecycleFor(h.ctx).create({ ...req, botConfig: { name: "Bot", instructions: "", revision: 1 } }, h.ctx);
  session.calls.length = 0; // Creation replay is outside the side-question operation.
  __modelTestHooks.setRuntimeFactory(async () => ({ getModels: () => [model], hasConfiguredAuth: () => false, streamSimple: (_model: unknown, context: unknown, options: unknown) => stream(context, options) }) as unknown as ModelRuntime);
  return { ...h, session, connection, sourceMessages, questions: new SideQuestions(h.ctx) };
}
function response(text: string) {
  const stream = createAssistantMessageEventStream();
  const message = fauxAssistantMessage(text);
  stream.push({ type: "done", reason: "stop", message });
  return stream;
}

test("side snapshot omits reasoning/images and marks bounded history", () => {
  const p = sideSnapshotText([{ role: "user", content: "OLD_".repeat(40000) }, { role: "assistant", content: [{ type: "thinking", thinking: "secret" }, { type: "image", data: "secret-image" }, { type: "text", text: "recent" }] }]);
  expect(p.text).toContain("recent"); expect(p.text).not.toContain("secret"); expect(p.truncated).toBe(true);
  expect(Buffer.byteLength(p.text)).toBeLessThanOrEqual(128 * 1024);
});

test("side call freezes a fresh snapshot, deduplicates and never mutates the source", async () => {
  const calls: any[] = [];
  const f = await setup(context => { calls.push(context); return response("First check finished"); });
  const before = JSON.stringify(f.sourceMessages);
  const [a, b] = await Promise.all([f.questions.ask(req), f.questions.ask(req)]);
  expect(a).toEqual(b); expect(a.state).toBe("done"); expect(a.snapshot?.live).toBe(true);
  expect(calls).toHaveLength(1); expect(getCurrentTools(calls[0].messages)).toEqual([]); expect(getCurrentSystemPrompt(calls[0].messages)).toContain("Do not call tools");
  expect(JSON.stringify(calls)).not.toContain("SECRET_REASONING"); expect(JSON.stringify(f.sourceMessages)).toBe(before);
  expect(f.session.calls).toEqual([]); // No source Prompt, Abort, Close or compaction.
  expect(() => f.questions.ask({ ...req, question: "changed" })).toThrow("conflict");
  f.sourceMessages.push({ role: "user", content: "NEW_PROGRESS" });
  const next = await f.questions.ask({ ...req, questionId: "followup", history: [{ question: req.question, answer: a.answer }] });
  expect(next.snapshot?.revision).not.toBe(a.snapshot?.revision);
  expect(JSON.stringify(calls[1])).toContain("NEW_PROGRESS"); expect(JSON.stringify(calls[1])).toContain(a.answer);
});

test("tool requests retry text-only once and never dispatch a tool", async () => {
  let calls = 0;
  const f = await setup(context => {
    calls++; expect(getCurrentTools(context.messages)).toEqual([]);
    const stream = createAssistantMessageEventStream();
    const message = { ...fauxAssistantMessage("I wrote a file"), stopReason: "toolUse" as const, content: [{ type: "toolCall" as const, id: "write", name: "write", arguments: { path: "/must-not-write", content: "denied" } }] };
    stream.push({ type: "done", reason: "toolUse", message }); return stream;
  });
  const result = await f.questions.ask(req);
  expect(result.state).toBe("failed"); expect(result.answer).toBe(""); expect(calls).toBe(2); expect(result.attempts).toHaveLength(2);
  expect(f.session.calls).toEqual([]); expect(f.events.some(e => e.type === "tool-start")).toBe(false);
});

test("early cancel tombstone and foreign scope both prevent any model call", async () => {
  let calls = 0;
  const f = await setup(() => { calls++; return response("unexpected"); });
  f.questions.cancel(req);
  expect((await f.questions.ask(req)).state).toBe("cancelled");
  const foreign = await f.questions.ask({ ...req, questionId: "foreign", scope: { ...req.scope!, botId: "other" } });
  expect(foreign.state).toBe("failed"); expect(foreign.error).toContain("scope mismatch"); expect(calls).toBe(0);
  expect(() => f.questions.cancel({ ...req, scope: { ...req.scope!, botId: "other" } })).toThrow("conflict");
});

test("persisted-result acknowledgement releases capacity without enabling replay", async () => {
  let calls = 0;
  const f = await setup(() => { calls++; return response("stored answer"); });
  for (let i = 0; i < 260; i++) {
    const request = { ...req, questionId: `persisted-${i}`, historyTruncated: true };
    const result = await f.questions.ask(request);
    expect(result.state).toBe("done"); expect(result.snapshot?.historyTruncated).toBe(true);
    await f.questions.acknowledge(request);
  }
  expect(calls).toBe(260);
  expect(() => f.questions.ask({ ...req, questionId: "persisted-0", historyTruncated: true })).toThrow("persisted");
  await expect(f.questions.acknowledge({ ...req, questionId: "persisted-0", scope: { ...req.scope!, botId: "foreign" } })).rejects.toThrow("conflict");
  expect(calls).toBe(260);
});

for (const operation of ["cancel", "disconnect"] as const) test(`${operation} stops only the side request and ignores a late provider success`, async () => {
  let entered!: () => void;
  const ready = new Promise<void>(resolve => { entered = resolve; });
  const f = await setup((_context, options) => {
    const stream = createAssistantMessageEventStream();
    options.signal.addEventListener("abort", () => stream.push({ type: "done", reason: "stop", message: fauxAssistantMessage("late success") }), { once: true });
    entered(); return stream;
  });
  const task = f.questions.ask(req); await ready;
  if (operation === "cancel") f.questions.cancel(req); else f.connection.abort();
  const result = await task;
  expect(result.state).toBe("cancelled"); expect(result.answer).toBe(""); expect(f.session.calls).toEqual([]);
});
