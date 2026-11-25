// Compare two real, standalone sidecars using the same loopback model and synthetic project.
// Usage: bun scripts/compare-pi-binaries.ts OLD_BIN OLD_SDK NEW_BIN NEW_SDK [samples=20]
// Run on an otherwise idle host; this is a release check, not a timing-sensitive unit test.
import assert from "node:assert/strict";
import { randomBytes, randomUUID } from "node:crypto";
import { mkdir, mkdtemp, rm, stat, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import WebSocket from "ws";

const [oldBin, oldVersion, newBin, newVersion, count = "20"] = process.argv.slice(2);
const samples = Number(count);
if (!oldBin || !oldVersion || !newBin || !newVersion || !Number.isInteger(samples) || samples < 1) {
  throw Error("Expected OLD_BIN OLD_SDK NEW_BIN NEW_SDK [positive sample count]");
}
const root = await mkdtemp(join(tmpdir(), "sable-sdk-compare-"));
const project = join(root, "project");
const response = "Local release fixture. ".repeat(192);
// All trials and turns are serial. Stamp arrival at the fixture on the same
// monotonic clock as prompt submission and the first token seen on the socket.
let providerArrival = 0, providerRequests = 0;
const server = Bun.serve({ hostname: "127.0.0.1", port: 0, fetch(req) {
  if (req.method !== "POST" || new URL(req.url).pathname !== "/v1/chat/completions") return new Response(null, { status: 404 });
  providerArrival = performance.now(); providerRequests++;
  const chunk = (delta: object, stop: string | null) => `data: ${JSON.stringify({id:"fixture",object:"chat.completion.chunk",choices:[{index:0,delta,finish_reason:stop}]})}\n\n`;
  return new Response(chunk({ content: response }, null) + chunk({}, "stop") + "data: [DONE]\n\n", { headers: { "Content-Type": "text/event-stream" } });
}});
function timeout<T>(p: Promise<T>, name: string, ms = 30000): Promise<T> {
  let timer: Timer;
  return Promise.race([p, new Promise<never>((_, reject) => {timer = setTimeout(() => reject(Error(`${name} timed out`)), ms)})]).finally(() => clearTimeout(timer));
}
const manifests = [ { bin: resolve(oldBin), version: oldVersion, dir: "old" }, { bin: resolve(newBin), version: newVersion, dir: "new" } ];
const percentile = (values: number[], q: number) => +[...values].sort((a,b) => a-b)[Math.ceil(values.length * q) - 1]!.toFixed(2);
const p95 = (values: number[]) => percentile(values, .95);
const timings = (values: number[]) => ({ p50: percentile(values, .5), p95: p95(values) });
const mib = (bytes: number) => +(bytes / 1048576).toFixed(2);
// Sample process RSS; the separate retention probe checks JS reachability.
const checkpoints = [0, 8, 16, 32, 64, 96, 128];
const children = (pid: number) => {
  const ps = Bun.spawnSync(["ps", "-A", "-o", "ppid="]);
  assert.equal(ps.exitCode, 0);
  return ps.stdout.toString().split(/\s+/).filter(ppid => ppid === String(pid)).length;
};
const rssKiB = (pid: number) => {
  const ps = Bun.spawnSync(["ps", "-o", "rss=", "-p", String(pid)]);
  assert.equal(ps.exitCode, 0); const value = Number(ps.stdout.toString().trim()); assert(value > 0); return value;
};
async function trial(build: typeof manifests[number], soak: boolean) {
  const home = join(root, build.dir), data = join(home, ".sable-test"), agent = join(data, "agent"), token = randomBytes(32).toString("hex");
  const began = performance.now();
  const proc = Bun.spawn([build.bin], { cwd: project, stdout: "pipe", stderr: "pipe", env: {
    PATH: process.env.PATH, HOME: home, USERPROFILE: home, SABLE_ENV: "test", MYGO_PILOT_ROOT: data,
    PI_CODING_AGENT_DIR: agent, MYGO_PI_AUTH_TOKEN: token, PILOT_MCP_SECRET_DIR: join(data, "secrets"),
  }});
  const stderr = new Response(proc.stderr).text();
  let ws: WebSocket | undefined;
  let maxRSS = 0;
  const idle: number[] = [];
  const childCounts: number[] = [];
  const sampleIdle = () => { idle.push(rssKiB(proc.pid)); childCounts.push(children(proc.pid)); };
  let helloMs = 0, createMs = 0;
  const turns: { first: number; beforeProvider: number; afterProvider: number }[] = [];
  let capabilities: string[] = [];
  try {
    const reader = proc.stdout.getReader(); let line = "";
    try {
      while (!line.includes("\n")) {
        const { done, value } = await timeout(reader.read(), "ready");
        if (done) throw Error(`exited before ready: ${await stderr}`);
        line += new TextDecoder().decode(value);
      }
    } finally { reader.releaseLock(); }
    const ready = JSON.parse(line.split("\n")[0]!); assert.equal(ready.event, "ready");
    const socket = ws = new WebSocket(`ws://127.0.0.1:${ready.port}`, { headers: { Authorization: `Bearer ${token}` }});
    const pending = new Map<number, ReturnType<typeof Promise.withResolvers<any>>>();
    let id = 0, active: {id: string; sid: string; start: number; delta?: number; text: string; end: ReturnType<typeof Promise.withResolvers<void>>} | undefined;
    let terminalCount = 0;
    socket.on("message", data => {
      const m = JSON.parse(data.toString());
      if (m.id !== undefined) {
        const wait = pending.get(m.id); pending.delete(m.id);
        if (m.error) wait?.reject(Error(m.error.message)); else wait?.resolve(m.result);
      } else if (m.method === "event" && m.params.type === "session-end") {
        terminalCount++;
        if (active && active.id === m.params.runId && active.sid === m.params.sessionId) {
          if (m.params.outcome === "succeeded") active.end.resolve(); else active.end.reject(Error(JSON.stringify(m.params)));
        }
      } else if (m.method === "event" && m.params.type === "message-delta" && active?.id === m.params.runId && active) {
        active.delta ??= performance.now() - active.start; active.text += m.params.text;
      }
    });
    await timeout(new Promise<void>((res, rej) => {socket.once("open", res); socket.on("error", rej);}), "socket");
    function rpc(method: string, params: object = {}) {
      const wait = Promise.withResolvers<any>(); const rid = ++id; pending.set(rid, wait);
      socket.send(JSON.stringify({ jsonrpc: "2.0", id: rid, method, params }));
      return timeout(wait.promise, method).finally(() => pending.delete(rid));
    }
    const hello = await rpc("hello"); helloMs = performance.now() - began;
    assert.equal(hello.protocolVersion, 2); assert.equal(hello.piSdkVersion, build.version); capabilities = [...hello.capabilities].sort();
    const opts = { projectRoot: project, model: "release-fixture/local", readOnly: true };
    const createStart = performance.now();
    const { sessionId } = await rpc("createSession", opts); createMs = performance.now() - createStart;
    const nTurns = soak ? 12 : 3;
    for (let i=0; i < nTurns; i++) {
      const before = providerRequests;
      active = { id: randomUUID(), sid: sessionId, start: performance.now(), text: "", end: Promise.withResolvers<void>() };
      await Promise.all([rpc("prompt", { runId: active.id, sessionId, text: `Synthetic release check ${i}` }), timeout(active.end.promise,"turn")]);
      assert.equal(active.text, response); assert.notEqual(active.delta, undefined);
      assert.equal(providerRequests, before + 1, "unexpected provider request count");
      const beforeProvider = providerArrival - active.start;
      turns.push({ first: active.delta!, beforeProvider, afterProvider: active.delta! - beforeProvider });
      active = undefined;
    }
    await rpc("closeSession", {sessionId});
    if (soak) {
      sampleIdle();
      for (let i = 1; i <= checkpoints.at(-1)!; i++) {
        const resumed = await rpc("createSession", {...opts, sessionId});
        assert.equal(resumed.sessionId, sessionId); assert(resumed.replayEvents >= 24, "empty restore");
        await rpc("closeSession", {sessionId});
        if (checkpoints.includes(i)) sampleIdle();
      }
    }
    assert.equal(terminalCount, nTurns);
  } finally {
    ws?.terminate(); proc.kill("SIGTERM");
    try { await timeout(proc.exited, "shutdown", 6000); }
    catch (err) { proc.kill("SIGKILL"); await proc.exited; throw err; }
    const errors = await stderr;
    if (proc.exitCode !== 0 || /MaxListenersExceededWarning/.test(errors)) throw Error(`sidecar shutdown ${proc.exitCode}: ${errors}`);
    maxRSS = proc.resourceUsage()?.maxRSS ?? 0;
  }
  return { helloMs, createMs, turns, maxRSS, idle, childCounts, capabilities };
}
try {
  await mkdir(project);
  const results: Awaited<ReturnType<typeof trial>>[][] = [[], []];
  for (const build of manifests) {
    const agent = join(root, build.dir, ".sable-test", "agent"); await mkdir(agent, { recursive: true });
    await writeFile(join(agent, "models.json"), JSON.stringify({ providers: { "release-fixture": {
      baseUrl: `http://127.0.0.1:${server.port}/v1`, api: "openai-completions", apiKey: "offline-fixture",
      models: [{ id: "local", name: "Local", reasoning: false, input: ["text"], contextWindow: 128000, maxTokens: 4096 }],
    }}}));
  }
  // Alternate order; exclude one warm-up launch of each build.
  for (let i = -1; i < samples; i++) for (const k of (i % 2 === 0 ? [0,1] : [1,0])) {
    const r = await trial(manifests[k]!, false); if (i >= 0) results[k]!.push(r);
  }
  assert.deepEqual(results[0]![0]!.capabilities, results[1]![0]!.capabilities);
  for (const [k, build] of manifests.entries()) {
    const rows = results[k]!, long = await trial(build, true);
    const stages = (turns: typeof long.turns) => ({ firstDelta: timings(turns.map(t => t.first)),
      toProvider: timings(turns.map(t => t.beforeProvider)), fromProvider: timings(turns.map(t => t.afterProvider)) });
    console.log(JSON.stringify({ version: build.version, samples, fileBytes: (await stat(build.bin)).size,
      helloP95Ms: p95(rows.map(r => r.helloMs)), firstDeltaP95Ms: p95(rows.map(r => r.turns[0]!.first)),
      createSessionMs: timings(rows.map(r => r.createMs)), coldMs: stages(rows.map(r => r.turns[0]!)), warmMs: stages(rows.flatMap(r => r.turns.slice(1))),
      coldPeakRssP95MiB: mib(p95(rows.map(r => r.maxRSS))), longPeakRssMiB: mib(long.maxRSS),
      closedSessions: checkpoints, directChildren: long.childCounts, postCloseRssMiB: long.idle.map(kib => mib(kib * 1024)),
    }));
  }
} finally { server.stop(true); await rm(root, { recursive: true, force: true }); }
