// Real SDK prompt/auth/preflight/Agent/provider pipeline. No prompt replacement,
// network, real credentials, or real provider: pi-ai's explicit faux provider
// counts actual stream calls and uses an in-memory fixture credential.
import { afterEach, expect, test } from "bun:test";
import { obj } from "@earendil-works/pi-schema";
import { mkdtemp, mkdir, rm } from "node:fs/promises";
import { join } from "node:path";
import { tmpdir } from "node:os";
import { AgentSession, createAgentSession, DefaultResourceLoader, ModelRuntime, SessionManager, SettingsManager, type ToolDefinition } from "@earendil-works/pi-coding-agent";
import { fauxProvider, fauxAssistantMessage, fauxToolCall, InMemoryCredentialStore } from "@earendil-works/pi-ai";
import type { Event } from "../protocol";
import { sessionRoutes } from "../rpc/sessions";
import { makeCtx } from "../rpc/testing";
import { buildPromptExtension, type PromptOptions } from "../prompt";
import { PiSession } from "../session";
import { buildPermissionExtension, PermissionGate } from "../permissions";
import { QuestionsGate } from "./questions";
import { SessionTitle } from "./session-title";
import { buildReplay } from "./replay";
import { quotedPayload } from "./quoted-message";

const dirs: string[] = [];
const sessions: AgentSession[] = [];
afterEach(async () => {
  for (const session of sessions.splice(0)) session.dispose();
  for (const dir of dirs.splice(0)) await rm(dir, { recursive: true, force: true });
});
function deferred() {
  let resolve!: () => void;
  const promise = new Promise<void>(r => { resolve = r; });
  return { resolve, promise };
}
type PreflightWait = "before_agent_start" | "input" | "auth" | "request_auth" | "context";
async function setup({ wait = "before_agent_start", customTools = [], onEvent, cacheable = false }: {
  wait?: PreflightWait;
  customTools?: ToolDefinition[];
  onEvent?: (event: Event) => void;
  cacheable?: boolean;
} = {}) {
  const root = await mkdtemp(join(tmpdir(), "preflight-sdk-")); dirs.push(root);
  const agentDir = join(root, "agent"); await mkdir(agentDir);
  const settingsManager = SettingsManager.inMemory({ compaction: { enabled: false }, retry: { enabled: false }, cacheWarming: "idle" });
  const entered = deferred(); const release = deferred();
  const pause = () => { entered.resolve(); return release.promise; };
  const events: Event[] = [];
  const emit = (event: Event) => { events.push(event); onEvent?.(event); };
  const permissions = new PermissionGate("fixture", emit, [root]);
  const questions = new QuestionsGate("fixture", emit);
  const promptOptions: PromptOptions = {};
  const seenPrompts: string[] = [];
  const resourceLoader = new DefaultResourceLoader({ cwd: root, agentDir, settingsManager, noExtensions: true,
    extensionFactories: [buildPermissionExtension(permissions).factory, buildPromptExtension(promptOptions).factory, api => {
      if (wait === "input") api.on("input", pause);
      if (wait === "context") api.on("context", pause);
      api.on("before_agent_start", async event => {
        seenPrompts.push(event.systemPrompt);
        if (wait === "before_agent_start") await pause();
      });
    }],
  });
  await resourceLoader.reload();
  const faux = fauxProvider({ provider: "offline-preflight", models: [{ id: "fixture-model" }] });
  if (cacheable) {
    const model = faux.getModel();
    model.promptCache = { short: 300 };
    model.cost = { input: 5000, output: 1, cacheRead: 1, cacheWrite: 5000 };
  }
  faux.setResponses([fauxAssistantMessage("completed entirely offline")]);
  const credentials = new InMemoryCredentialStore();
  const runtime = await ModelRuntime.create({ credentials, modelsPath: join(agentDir, "models.json"), modelsStorePath: join(agentDir, "catalog"), refreshOnCreate: false, allowModelNetwork: false });
  runtime.registerNativeProvider({ ...faux.provider, auth: { apiKey: {
    name: "Offline fixture", resolve: async ({ credential }) => credential ? { auth: { apiKey: credential.key } } : undefined,
  } } });
  // Populate the credential after discovery so checkAuth must consult the store.
  await runtime.refresh({ allowNetwork: false });
  await credentials.modify(faux.provider.id, async () => ({ type: "api_key", key: "offline-test-only" }));
  expect(await runtime.checkAuth(faux.provider.id)).toBeDefined();
  const { session } = await createAgentSession({ cwd: root, agentDir, resourceLoader, settingsManager, customTools,
    sessionManager: SessionManager.inMemory(root), modelRuntime: runtime, model: faux.getModel(), tools: ["read", ...customTools.map(t => t.name)],
  });
  sessions.push(session);
  // A warm snapshot skips preflight checkAuth and reaches request-time getAuth.
  if (wait === "request_auth") await runtime.refresh({ allowNetwork: false });
  if (wait === "auth" || wait === "request_auth") {
    const read = credentials.read.bind(credentials);
    credentials.read = async (providerId, options) => {
      if (providerId === faux.provider.id) await pause();
      return read(providerId, options);
    };
  }
  expect(session.prompt).toBe(AgentSession.prototype.prompt);
  const pi = Reflect.construct(PiSession, [session.sessionId, session, emit, permissions, questions, promptOptions]) as PiSession;
  return { root, session, pi, faux, entered, release, permissions, seenPrompts, events };
}

// A watchdog only detects deadlock; correctness is ordered on explicit latches,
// never on "sleep long enough" to hope the preflight/abort race has occurred.
async function expectStopWithoutPreflightRelease(stop: Promise<void>) {
  let timer: ReturnType<typeof setTimeout> | undefined;
  try {
    await Promise.race([stop, new Promise<never>((_, reject) => {
      timer = setTimeout(() => reject(new Error("stop waited for an unresolved preflight")), 1000);
    })]);
  } finally { clearTimeout(timer); }
}

test("real prompt positive control: offline auth and before_agent_start reach the faux provider", async () => {
  const f = await setup();
  const run = f.pi.prompt("positive control"); await f.entered.promise;
  expect(f.faux.state.callCount).toBe(0);
  f.release.resolve(); await run;
  expect(f.faux.state.callCount).toBe(1);
  expect(f.session.messages.some(m => m.role === "assistant")).toBe(true);
  await f.pi.close();
});

test("live message entry IDs match replay even for repeated identical turns", async () => {
  const f = await setup();
  f.faux.setResponses([fauxAssistantMessage("same answer"), fauxAssistantMessage("same answer")]);
  f.release.resolve();
  await f.pi.prompt("same question");
  await f.pi.prompt("same question");
  const live = f.events.filter(e => e.type === "message-end");
  const replay: Event[] = [];
  buildReplay("fixture", f.session.sessionManager, e => replay.push(e))();
  const restored = replay.filter(e => e.type === "message-end");
  expect(live.map(e => e.role)).toEqual(["user", "assistant", "user", "assistant"]);
  expect(live.every(e => typeof e.entryId === "string" && e.entryId.length > 0)).toBe(true);
  expect(new Set(live.map(e => e.entryId)).size).toBe(4);
  expect(live.map(e => e.entryId)).toEqual(restored.map(e => e.entryId));
  await f.pi.close();
});

test("deleting a live message updates the real SDK context and keeps the audit entry", async () => {
  const f = await setup();
  f.release.resolve();
  await f.pi.prompt("remove this question");
  const live = f.events.find(e => e.type === "message-end" && e.role === "user")!;
  expect(live.entryId).toBeDefined();
  f.pi.deleteMessage(live.entryId!);
  expect(f.session.messages.some(m => m.role === "user" && JSON.stringify(m).includes("remove this question"))).toBe(false);
  expect(f.session.sessionManager.getEntry(live.entryId!)).toBeDefined();
  expect(f.session.sessionManager.getBranch().some(e => e.type === "custom" && e.customType === "sable.message-deleted")).toBe(true);
  await f.pi.close();
});

test("editing a live message updates SDK context and survives replay and a subsequent prompt", async () => {
  const f = await setup();
  f.faux.setResponses([fauxAssistantMessage("one"), fauxAssistantMessage("two")]);
  f.release.resolve();
  await f.pi.prompt("original question");
  const id = f.events.find(e => e.type === "message-end" && e.role === "user")!.entryId!;
  f.pi.editMessage(id, "original question", "edited question");
  expect(JSON.stringify(f.session.messages)).toContain("edited question");
  expect(JSON.stringify(f.session.messages)).not.toContain("original question");
  const replay: Event[] = [];
  buildReplay("fixture", f.session.sessionManager, e => replay.push(e))();
  expect(replay.find(e => e.entryId === id)?.text).toBe("edited question");
  await f.pi.prompt("continue");
  expect(f.faux.state.callCount).toBe(2);
  expect(JSON.stringify(f.session.messages)).toContain("edited question");
  await f.pi.close();
});

test("the next real SDK prompt completes a deletion interrupted by a disk error", async () => {
  const f = await setup();
  f.faux.setResponses([fauxAssistantMessage("one"), fauxAssistantMessage("two")]);
  f.release.resolve();
  await f.pi.prompt("remove me");
  const id = f.events.find(e => e.type === "message-end" && e.role === "user")!.entryId!;
  const manager = f.session.sessionManager;
  const append = manager.appendContextEdit.bind(manager);
  manager.appendContextEdit = () => { throw new Error("disk failure"); };
  expect(() => f.pi.deleteMessage(id)).toThrow("disk failure");
  manager.appendContextEdit = append;
  await f.pi.prompt("continue");
  expect(manager.getBranch().some(e => e.type === "context_edit" && e.targetId === id && e.replacement === null)).toBe(true);
  expect(f.session.messages.some(m => m.role === "user" && JSON.stringify(m).includes("remove me"))).toBe(false);
  expect(f.faux.state.callCount).toBe(2);
  await f.pi.close();
});

test("deleting a historical sibling preserves the live SDK context and next prompt", async () => {
  const f = await setup();
  f.faux.setResponses([fauxAssistantMessage("old branch"), fauxAssistantMessage("next reply")]);
  f.release.resolve();
  await f.pi.prompt("root question");
  const user = f.events.find(e => e.type === "message-end" && e.role === "user")!.entryId!;
  const old = f.events.find(e => e.type === "message-end" && e.role === "assistant")!.entryId!;
  f.session.sessionManager.branch(user);
  f.session.sessionManager.appendMessage(fauxAssistantMessage("active branch"));
  f.session.refreshContext();
  const before = JSON.stringify(f.session.messages);
  f.pi.deleteMessage(old);
  expect(JSON.stringify(f.session.messages)).toBe(before);
  const replay: Event[] = [];
  buildReplay("fixture", f.session.sessionManager, e => replay.push(e))();
  expect(replay.some(e => e.entryId === old)).toBe(false);
  await f.pi.prompt("continue");
  expect(f.faux.state.callCount).toBe(2);
  expect(f.session.messages.some(m => m.role === "assistant" && JSON.stringify(m).includes("active branch"))).toBe(true);
  await f.pi.close();
});

test("deleting a message is refused during SDK preflight", async () => {
  const f = await setup();
  const run = f.pi.prompt("in progress");
  await f.entered.promise;
  expect(() => f.pi.deleteMessage("any-entry")).toThrow("会话正在运行");
  f.release.resolve();
  await run;
  await f.pi.close();
});

test("quoted prompt reaches the real SDK and survives its history replay", async () => {
  const f = await setup();
  const quote = "A </quoted_message> & B";
  const run = f.pi.prompt("Explain", undefined, undefined, { quote });
  await f.entered.promise;
  f.release.resolve();
  await run;
  const user = f.session.messages.find(m => m.role === "user");
  expect(JSON.stringify(user)).toContain(quotedPayload("Explain", quote).replaceAll("\n", "\\n"));
  expect(f.events.find(e => e.type === "message-end" && e.role === "user")).toMatchObject({ text: "Explain", quote });
  const replay: Event[] = [];
  buildReplay("fixture", f.session.sessionManager, e => replay.push(e))();
  expect(replay.find(e => e.role === "user")).toMatchObject({ text: "Explain", quote });
  await f.pi.close();
});

test("text attachments and quotes survive real SDK replay", async () => {
  const f = await setup();
  const presentation = { text: "Explain", attachments: [{ name: "notes.md", content: "saved text" }] };
  const text = "Explain\n\n**附件：notes.md**\n\n```md\nsaved text\n```";
  const run = f.pi.prompt(text, undefined, undefined, { quote: "earlier", presentation });
  await f.entered.promise;
  f.release.resolve();
  await run;
  expect(f.events.find(e => e.type === "message-end" && e.role === "user")).toMatchObject({ text: "Explain", quote: "earlier", presentation });
  const replay: Event[] = [];
  buildReplay("fixture", f.session.sessionManager, e => replay.push(e))();
  expect(replay.find(e => e.role === "user")).toMatchObject({ text: "Explain", quote: "earlier", presentation });
  await f.pi.close();
});

test("quoted steering is attached to the delivered SDK message and replayed", async () => {
  const f = await setup();
  const entered = deferred(), release = deferred();
  f.faux.setResponses([async () => {
    entered.resolve();
    await release.promise;
    return fauxAssistantMessage("first answer");
  }, fauxAssistantMessage("steered answer")]);
  f.release.resolve();
  const run = f.pi.prompt("start");
  await entered.promise;
  expect(await f.pi.steer("follow up", undefined, "original passage")).toBe(true);
  release.resolve();
  await run;
  const replay: Event[] = [];
  buildReplay("fixture", f.session.sessionManager, e => replay.push(e))();
  expect(replay.filter(e => e.role === "user").map(e => [e.text, e.quote])).toEqual([
    ["start", undefined], ["follow up", "original passage"],
  ]);
  await f.pi.close();
});

test("steered text attachment follows the delivered SDK message", async () => {
  const f = await setup();
  const entered = deferred(), release = deferred();
  f.faux.setResponses([async () => { entered.resolve(); await release.promise; return fauxAssistantMessage("first"); }, fauxAssistantMessage("second")]);
  f.release.resolve();
  const run = f.pi.prompt("start");
  await entered.promise;
  const presentation = { text: "follow up", attachments: [{ name: "note.txt", content: "context", workspace: true }], imageNames: ["pixel.png"], imageWorkspace: [true] };
  const text = "follow up\n\n**附件：note.txt**\n\n```txt\ncontext\n```";
  const image = { name: "pixel.png", mimeType: "image/png", data: "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+ip1sAAAAASUVORK5CYII=" };
  expect(await f.pi.steer(text, [image], "quoted", presentation)).toBe(true);
  release.resolve();
  await run;
  const replay: Event[] = [];
  buildReplay("fixture", f.session.sessionManager, e => replay.push(e))();
  expect(replay.filter(e => e.role === "user").at(-1)).toMatchObject({ text: "follow up", quote: "quoted", presentation, images: [{ name: "pixel.png" }] });
  expect(f.events.filter(e => e.role === "user" && e.type === "message-end").at(-1)?.images?.[0]).toMatchObject(image);
  await f.pi.close();
});

for (const race of ["rename", "close", "complete"] as const) {
  test(`session title deduplicates requests and respects ${race} while the model is busy`, async () => {
    const f = await setup();
    f.release.resolve();
    await f.pi.prompt("Improve indexing");
    const title = f.pi.title = new SessionTitle(f.session);
    const entered = deferred(), release = deferred();
    f.faux.appendResponses([async () => {
      entered.resolve();
      await release.promise;
      return fauxAssistantMessage("Indexing performance");
    }]);
    const task = title.generate("Improve indexing");
    try {
      await entered.promise;
      await title.generate("another turn");
      if (race === "rename") f.session.setSessionName("My title");
      if (race === "close") await f.pi.close();
    } finally {
      release.resolve();
      await task;
    }
    if (race !== "close") await title.generate("subsequent turn");
    expect(f.faux.state.callCount).toBe(2);
    const names = f.session.sessionManager.getEntries().filter(e => e.type === "session_info").map(e => e.name);
    expect(names).toEqual(race === "close" ? [] : [race === "rename" ? "My title" : "Indexing performance"]);
    await f.pi.close();
  });
}

test("a failed title request leaves chat messages intact and the next turn can retry", async () => {
  const f = await setup();
  f.release.resolve();
  await f.pi.prompt("Improve indexing");
  const title = new SessionTitle(f.session);
  f.faux.appendResponses([fauxAssistantMessage("", { stopReason: "error" }), fauxAssistantMessage("Indexing performance")]);
  const before = structuredClone(f.session.messages);
  await title.generate("Improve indexing");
  expect(f.session.sessionName).toBeUndefined();
  await title.generate("Improve indexing");
  expect(f.session.sessionName).toBe("Indexing performance");
  expect(f.session.messages).toEqual(before);
  await f.pi.close();
});

for (const wait of ["before_agent_start", "input", "auth"] as const) {
  for (const operation of ["abort", "close"] as const) {
    test(`real prompt ${operation} during ${wait}: stop returns before release; late stream stays zero`, async () => {
      const f = await setup({ wait });
      let promptSettled = false;
      const result = f.pi.prompt("must never reach the provider").then(
        () => undefined, (error: Error) => error,
      ).finally(() => { promptSettled = true; });
      await f.entered.promise;
      try {
        expect(f.seenPrompts).toHaveLength(wait === "before_agent_start" ? 1 : 0);
        expect(f.faux.state.callCount).toBe(0);
        await expectStopWithoutPreflightRelease(f.pi[operation]());
        await expectStopWithoutPreflightRelease(f.pi[operation]());
        expect(promptSettled).toBe(false);
        await expect(f.pi.prompt("must not reopen the gate")).rejects.toThrow();
        expect((await f.permissions.handle({ toolName: "read", input: { path: "." } })).block).toBe(true);
      } finally { f.release.resolve(); }
      expect((await result)?.message).toContain("取消");
      expect(f.faux.state.callCount).toBe(0);
      expect(f.events.filter(e => e.type === "tool-start")).toHaveLength(0);
      if (operation === "abort") {
        await f.pi.prompt("fresh turn after cancelled preflight settled");
        expect(f.faux.state.callCount).toBe(1);
        expect(await f.permissions.handle({ toolName: "read", input: { path: "." } })).toEqual({});
        await f.pi.close();
      } else {
        expect(f.events).toHaveLength(0); // Disposed subscriptions stay detached after release.
        await expect(f.pi.prompt("cannot reopen closed session")).rejects.toThrow("关闭");
      }
    });
  }
}

for (const operation of ["abort", "close"] as const) {
  test(`${operation} after request preparation still fences the stream when a context hook resumes`, async () => {
    const f = await setup({ wait: "context" });
    const outcome = f.pi.prompt("blocked after preparation").catch((error: Error) => error);
    await f.entered.promise;
    try {
      expect(f.events.some(e => e.type === "agent-start")).toBe(true);
      await expectStopWithoutPreflightRelease(f.pi[operation]());
      await expect(f.pi.prompt("no overlap")).rejects.toThrow();
    } finally { f.release.resolve(); }
    expect(await outcome).toBeInstanceOf(Error);
    expect(f.faux.state.callCount).toBe(0);
    await f.pi.close();
  });

  test(`${operation} while the transport awaits credentials never dispatches to the provider`, async () => {
    const f = await setup({ wait: "request_auth" });
    const run = f.pi.prompt("cancel while preparing provider authentication");
    await f.entered.promise;
    try {
      expect(f.seenPrompts).toHaveLength(1);
      await expectStopWithoutPreflightRelease(f.pi[operation]());
      await run;
      expect(f.events.filter(e => e.type === "message-end" && e.outcome === "cancelled")).toHaveLength(1);
    } finally { f.release.resolve(); }
    // Let the real credential read and the SDK's remaining auth continuations finish.
    await new Promise<void>(resolve => setImmediate(resolve));
    expect(f.faux.state.callCount).toBe(0);
    await f.pi.close();
  });

  test(`${operation} signals an executing tool and waits for cleanup; the next tool never executes`, async () => {
    const executing = deferred(); const signalled = deferred(); const cleanup = deferred();
    const order: string[] = [];
    const calls: string[] = [];
    const tool: ToolDefinition = {
      name: "hold", label: "hold", description: "Hold until cleanup finishes", parameters: obj({}),
      executionMode: "sequential",
      async execute(callId, _args, signal) {
        calls.push(callId);
        signal!.addEventListener("abort", signalled.resolve, { once: true });
        executing.resolve();
        await cleanup.promise;
        order.push("tool finished");
        return { content: [{ type: "text", text: "released" }], details: {} };
      },
    };
    const f = await setup({ customTools: [tool] });
    f.release.resolve();
    f.faux.setResponses([fauxAssistantMessage([
      fauxToolCall("hold", {}, { id: "first" }), fauxToolCall("hold", {}, { id: "second" }),
    ], { stopReason: "toolUse" }), fauxAssistantMessage("fresh turn")]);
    const run = f.pi.prompt("call both tools");
    await executing.promise;
    const stopping = f.pi[operation]().then(() => { order.push("stop returned"); });
    try {
      await signalled.promise;
      await expect(f.pi.prompt("overlap")).rejects.toThrow();
      expect(order).toEqual([]);
    } finally { cleanup.resolve(); }
    await Promise.all([run, stopping]);
    expect(order).toEqual(["tool finished", "stop returned"]);
    expect(calls).toEqual(["first"]);
    expect(f.events.filter(e => e.type === "agent-end")).toHaveLength(1);
    expect(f.faux.state.callCount).toBe(1);
    if (operation === "abort") {
      await f.pi.prompt("fresh turn");
      expect(f.faux.state.callCount).toBe(2);
    }
    await f.pi.close();
  });
}

test("a cancelled preflight cannot give the transcript to a virtual model router", async () => {
  const f = await setup();
  const model = f.faux.getModel();
  const runtime = f.session.modelRuntime;
  await runtime.refresh({ allowNetwork: false });
  let routed = 0;
  runtime.registerVirtualModel({ provider: model.provider, id: "route", name: "offline router",
    route: () => { routed++; return { model, thinkingLevel: "off" }; },
  });
  await f.session.setModel(runtime.getModel(model.provider, "route")!, { persist: false });
  const outcome = f.pi.prompt("do not route this cancelled turn").catch((error: Error) => error);
  await f.entered.promise;
  try { await expectStopWithoutPreflightRelease(f.pi.abort()); }
  finally { f.release.resolve(); }
  expect(await outcome).toBeInstanceOf(Error);
  expect(routed).toBe(0);
  expect(f.faux.state.callCount).toBe(0);
  await f.pi.prompt("a fresh turn may select the provider");
  expect(routed).toBe(1);
  expect(f.faux.state.callCount).toBe(1);
  await f.pi.close();
});

test("a completed pre-prompt summary does not make the blocked user turn an executing tool or model", async () => {
  const f = await setup();
  f.session.settingsManager.applyOverrides({ compaction: { enabled: true, reserveTokens: 16384, keepRecentTokens: 1 } });
  for (let i = 0; i < 3; i++) {
    f.session.sessionManager.appendMessage({ role: "user", content: `previous request ${i}`, timestamp: Date.now() });
    const previous = fauxAssistantMessage("previous answer");
    previous.provider = f.faux.provider.id; previous.model = f.faux.getModel().id;
    previous.usage.input = previous.usage.totalTokens = 120000;
    f.session.sessionManager.appendMessage(previous);
  }
  f.session.refreshContext();
  f.faux.setResponses([fauxAssistantMessage("offline compaction summary"), fauxAssistantMessage("retained turn summary")]);
  const outcome = f.pi.prompt("stop after the prior context is compacted").catch((error: Error) => error);
  await f.entered.promise;
  const summaryCalls = f.faux.state.callCount;
  try {
    expect(f.events.some(e => e.type === "compaction-end" && !!e.compactionSummary)).toBe(true);
    expect(summaryCalls).toBeGreaterThan(0);
    await expectStopWithoutPreflightRelease(f.pi.abort());
  } finally { f.release.resolve(); }
  expect(await outcome).toBeInstanceOf(Error);
  expect(f.faux.state.callCount).toBe(summaryCalls);
  await f.pi.close();
});

test("stopping a cacheable run leaves no paid replay scheduled outside the stream gate", async () => {
  const f = await setup({ cacheable: true });
  f.release.resolve();
  await f.pi.prompt("a cacheable provider request");
  await f.pi.abort();
  expect(f.session.cacheWarmingStatus?.state).toBe("inactive");
  expect(f.session.settingsManager.getGlobalSettings().cacheWarming).toBe("idle");
  expect(f.faux.state.callCount).toBe(1);
  await f.pi.close();
});

test("a rejected SDK idle wait is observed during preflight and reaches the prompt owner", async () => {
  const f = await setup();
  const outcome = f.pi.prompt("cancel with a failed idle wait").catch((error: Error) => error);
  await f.entered.promise;
  const failure = new Error("fixture idle wait failed");
  const waitForIdle = f.session.waitForIdle.bind(f.session);
  f.session.waitForIdle = async () => { f.session.waitForIdle = waitForIdle; throw failure; };
  try {
    await expectStopWithoutPreflightRelease(f.pi.abort());
    // Bun reports unhandled rejections at the event loop boundary.
    await new Promise<void>(resolve => setImmediate(resolve));
  } finally { f.release.resolve(); }
  expect(await outcome).toBe(failure);
  expect(f.faux.state.callCount).toBe(0);
  await f.pi.close();
});

test("RPC emits one terminal event per real run across repeated preflight cancellation and reuse", async () => {
  let forward: ((event: Event) => void) | undefined;
  const f = await setup({ onEvent: e => forward?.(e) });
  const { ctx, events } = makeCtx(async (_req, emit) => { forward = emit; return { session: f.pi }; });
  let terminal = deferred();
  ctx.emit = e => { events.push(e); if (e.type === "session-end") terminal.resolve(); };
  const sessionId = f.pi.id;
  await sessionRoutes.createSession({ sessionId, projectRoot: f.root }, ctx);
  await sessionRoutes.prompt({ sessionId, runId: "stopped", text: "work" }, ctx);
  await f.entered.promise;
  try {
    const stop = () => sessionRoutes.abort({ sessionId, runId: "stopped" }, ctx);
    await expectStopWithoutPreflightRelease(Promise.all([stop(), stop()]).then(() => {}));
    expect(events.some(e => e.type === "session-end")).toBe(false);
    await expect(sessionRoutes.prompt({ sessionId, runId: "overlap", text: "work" }, ctx)).rejects.toThrow("already running");
  } finally { f.release.resolve(); }
  await terminal.promise;
  expect(f.faux.state.callCount).toBe(0);
  terminal = deferred();
  await sessionRoutes.prompt({ sessionId, runId: "fresh", text: "work" }, ctx);
  await terminal.promise;
  expect(events.filter(e => e.type === "session-end").map(e => [e.runId, e.outcome])).toEqual([
    ["stopped", "cancelled"], ["fresh", "succeeded"],
  ]);
  expect(f.faux.state.callCount).toBe(1);
  await sessionRoutes.closeSession({ sessionId }, ctx);
});

test("native image prompt survives the real SDK and session history", async () => {
 const f = await setup();
 // A decodable 1×1 PNG (including its IDAT CRC); never turn off SDK resizing.
 const data ="iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+ip1sAAAAASUVORK5CYII=";
 const presentation = { text: "", attachments: [], imageNames: ["pixel.png"] };
 const run = f.pi.prompt("", [{name:"pixel.png",mimeType:"image/png",data}], undefined, { presentation });
 await f.entered.promise; f.release.resolve(); await run;
 const message = f.session.messages.find(m=>m.role==="user");
 expect(message?.content).toContainEqual({type:"image",mimeType:"image/png",data});
 const replay: Event[] = [];
 buildReplay("fixture", f.session.sessionManager, e => replay.push(e))();
 expect(replay.find(e => e.role === "user")?.images?.[0]?.name).toBe("pixel.png");
 expect(f.faux.state.callCount).toBe(1);
 await f.pi.close();
});


test("真实 Pi 回合按显式用途更新提示词，通用清除旧偏向", async () => {
  const f = await setup();
  f.release.resolve();
  await f.pi.prompt("review", undefined, "research");
  expect(f.seenPrompts.at(-1)).toContain("可追溯的来源");
  await f.pi.prompt("draft", undefined, "writing");
  expect(f.seenPrompts.at(-1)).toContain("受众、结构、措辞与语气");
  expect(f.seenPrompts.at(-1)).not.toContain("可追溯的来源");
  await f.pi.prompt("general");
  expect(f.seenPrompts.at(-1)).not.toContain("用户选择的角色用途");
});
