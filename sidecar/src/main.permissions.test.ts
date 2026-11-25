import { afterEach, expect, test } from "bun:test";
import WebSocket from "ws";
import { startSidecar } from "./main";
import { PermissionGate } from "./permissions";
import { fakeSession } from "./rpc/testing";
import type { Event } from "./protocol";
import type { LocalSession, SessionFactory } from "./session";

const servers: Awaited<ReturnType<typeof startSidecar>>[] = [];
const sockets: WebSocket[] = [];
afterEach(async () => {
  for (const socket of sockets.splice(0)) socket.terminate();
  for (const server of servers.splice(0)) await server.shutdown();
});
const deferred = () => { let resolve!: () => void; const promise = new Promise<void>(r => { resolve = r; }); return { promise, resolve }; };
async function connect(port: number) {
 const authToken = servers.find(s=>s.port===port)!.authToken;
  const ws = new WebSocket(`ws://127.0.0.1:${port}`, {headers:{Authorization:`Bearer ${authToken}`}}); sockets.push(ws);
  await new Promise<void>((resolve, reject) => { ws.once("open", resolve); ws.once("error", reject); });
  let id = 0;
  const call = (method: string, params: unknown = {}) => new Promise<any>((resolve, reject) => {
    const requestId = ++id;
    const listen = (raw: WebSocket.RawData) => { const m = JSON.parse(String(raw)); if (m.id !== requestId) return; ws.off("message", listen); m.error ? reject(new Error(m.error.message)) : resolve(m.result); };
    ws.on("message", listen); ws.send(JSON.stringify({ jsonrpc: "2.0", id: requestId, method, params }));
  });
  return { ws, call };
}
async function until(check: () => boolean) {
  for (let i = 0; i < 100 && !check(); i++) await Bun.sleep(2);
  expect(check()).toBe(true);
}
function controlledFactory() {
  let seq = 0; let effects = 0;
  const entries = new Map<string, { session: LocalSession; events: Event[]; pending: Promise<void>; closed: boolean }>();
  const factory: SessionFactory = async (_req, emit) => {
    const events: Event[] = []; const id = `connection-session-${++seq}`;
    const gate = new PermissionGate(id, e => { events.push(e); emit(e); });
    const entry = { session: undefined as unknown as LocalSession, events, pending: Promise.resolve(), closed: false };
    const execute = async () => { if (!(await gate.handle({ toolName: "bash", input: { command: "fixture-only" } })).block) effects++; };
    entry.session = fakeSession(id, { permissions: gate,
      prompt: async () => { entry.pending = execute(); await entry.pending; },
      close: async () => { entry.closed = true; await entry.pending; await execute(); },
    });
    entries.set(id, entry); return { session: entry.session };
  };
  return { factory, entries, effects: () => effects };
}

test("actual WebSocket close rejects only its owned sessions, no pending/late tool side effects", async () => {
  const f = controlledFactory(); const server = await startSidecar(f.factory); servers.push(server);
  const a = await connect(server.port); const b = await connect(server.port);
  const sa = await a.call("createSession", { projectRoot: "/tmp" }); const sb = await b.call("createSession", { projectRoot: "/tmp" });
  await a.call("prompt", { sessionId: sa.sessionId, text: "a" }); await b.call("prompt", { sessionId: sb.sessionId, text: "b" });
  const ea = f.entries.get(sa.sessionId)!; const eb = f.entries.get(sb.sessionId)!;
  a.ws.close();
  await until(() => ea.closed);
  await ea.pending;
  expect(server.sessions.has(sa.sessionId)).toBe(false); expect(server.sessions.has(sb.sessionId)).toBe(true);
  expect(eb.closed).toBe(false); expect(f.effects()).toBe(0);
  expect(ea.session.permissions!.resolve(ea.events[0].requestId!, true)).toBe(false);
  // Other connection's pending approval remains usable.
  await b.call("resolvePermission", { sessionId: sb.sessionId, requestId: eb.events[0].requestId, allow: false });
  await eb.pending; expect(f.effects()).toBe(0);
});

test("disconnect while factory awaits: late session is denied/closed, never enters global map", async () => {
  const ready = deferred(); const release = deferred(); const f = controlledFactory();
  const server = await startSidecar(async (req, emit) => { ready.resolve(); await release.promise; return f.factory(req, emit); }); servers.push(server);
  const a = await connect(server.port);
  void a.call("createSession", { projectRoot: "/tmp" }); await ready.promise;
  a.ws.close(); await new Promise<void>(r => a.ws.once("close", () => r()));
  release.resolve();
  await until(() => f.entries.size === 1);
  await until(() => [...f.entries.values()][0].closed);
  expect(server.sessions.size).toBe(0); expect(f.effects()).toBe(0);
});

test("explicit close releases connection tracking instead of closing the same session again", async () => {
  const s = fakeSession("explicit-close");
  const server = await startSidecar(async () => ({ session: s })); servers.push(server);
  const a = await connect(server.port); await a.call("createSession", { projectRoot: "/tmp" });
  await a.call("closeSession", { sessionId: s.id });
  a.ws.close(); await new Promise<void>(r => a.ws.once("close", () => r()));
  await server.shutdown();
  expect(s.calls.filter(c => c === "close")).toHaveLength(1);
});

test("a factory ID collision cannot replace another connection’s session", async () => {
  const made: LocalSession[] = [];
  const server = await startSidecar(async (_req, emit) => {
    const s = fakeSession("same-id", { permissions: new PermissionGate("same-id", emit) }); made.push(s); return { session: s };
  }); servers.push(server);
  const a = await connect(server.port); const b = await connect(server.port);
  await a.call("createSession", { projectRoot: "/tmp" });
  await expect(b.call("createSession", { projectRoot: "/tmp" })).rejects.toThrow("already owned");
  expect(server.sessions.get("same-id")).toBe(made[0]);
  expect((made[0] as ReturnType<typeof fakeSession>).calls).not.toContain("close");
  expect((made[1] as ReturnType<typeof fakeSession>).calls).toContain("close");
  a.ws.close(); await until(() => (made[0] as ReturnType<typeof fakeSession>).calls.includes("close"));
});

test("shutdown denies sessions from every authenticated connection before awaiting a close", async () => {
  const gates: PermissionGate[] = []; const entered = deferred(); const release = deferred();
  const server = await startSidecar(async (_req, emit) => {
    const id = `shutdown-${gates.length}`;
    const gate = new PermissionGate(id, emit); gates.push(gate);
    return { session: fakeSession(id, { permissions: gate, close: async () => { entered.resolve(); await release.promise; } }) };
  }); servers.push(server);
  const a = await connect(server.port); const b = await connect(server.port);
  await a.call("createSession", { projectRoot: "/tmp" }); await b.call("createSession", { projectRoot: "/tmp" });
  const waiting = gates.map(gate => gate.handle({ toolName: "bash" }));
  const stopping = server.shutdown(); await entered.promise;
  try { expect((await gates[0].handle({ toolName: "read", input: { path: "/tmp" } })).block).toBe(true); }
  finally { release.resolve(); await stopping; }
  await Promise.all(waiting);
});

test("shutdown denies ALL gates before awaiting any session close", async () => {
  const f = controlledFactory(); const server = await startSidecar(f.factory); servers.push(server);
  const a = await connect(server.port);
  const sa = await a.call("createSession", { projectRoot: "/tmp" }); const sb = await a.call("createSession", { projectRoot: "/tmp" });
  await a.call("prompt", { sessionId: sa.sessionId, text: "a" }); await a.call("prompt", { sessionId: sb.sessionId, text: "b" });
  const first = f.entries.get(sa.sessionId)!; const second = f.entries.get(sb.sessionId)!;
  const release = deferred(); const entered = deferred();
  const close = first.session.close.bind(first.session);
  first.session.close = async () => { entered.resolve(); await release.promise; await close(); };
  let secondSettled = false; void second.pending.then(() => { secondSettled = true; });
  const stopping = server.shutdown(); await entered.promise; await Promise.resolve();
  try { expect(secondSettled).toBe(true); expect(f.effects()).toBe(0); }
  finally { release.resolve(); await stopping; }
  expect(server.sessions.size).toBe(0);
});
