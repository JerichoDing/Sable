// bun scripts/check-pi-retention.ts [/path/to/sidecar] — one source SDK per process.
// Measures JS reachability, not packaged RSS. Keeps the synthetic fixture in TMPDIR.
import assert from "node:assert/strict";
import { getEventListeners } from "node:events";
import { mkdir, mkdtemp, readFile, realpath, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { heapStats } from "bun:jsc";

const source = await realpath(resolve(process.argv[2] ?? join(import.meta.dir, "..")));
if (process.argv[3] !== "--fixture") {
  const home = await realpath(await mkdtemp(join(tmpdir(), "sable-pi-retention-")));
  const data = join(home, ".sable-test"), agent = join(data, "agent"), project = join(home, "project");
  await mkdir(agent, { recursive: true }); await mkdir(project);
  await writeFile(join(agent, "models.json"), JSON.stringify({ providers: { local: {
    baseUrl: "http://127.0.0.1:9/v1", api: "openai-completions", apiKey: "fixture", models: [{id:"fixture",name:"Fixture"}],
  }}}));
  console.error(`Synthetic fixture: ${home}`);
  const proc = Bun.spawn([process.execPath, "--no-install", import.meta.filename, source, "--fixture"], {
    cwd: project, stdout: "inherit", stderr: "inherit", env: { PATH: process.env.PATH, HOME: home, USERPROFILE: home,
      SABLE_ENV: "test", MYGO_PILOT_ROOT: data, PI_CODING_AGENT_DIR: agent, PILOT_MCP_SECRET_DIR: join(home, "secrets") },
  });
  assert.equal(await proc.exited, 0, "retention fixture failed");
} else {
  const home = process.env.HOME!;
  assert(home && home.includes("sable-pi-retention-") && process.env.MYGO_PILOT_ROOT === join(home,".sable-test") && process.cwd() === join(home,"project"), "isolated launcher required");
  const pkg = join(source, "node_modules/@earendil-works/pi-coding-agent");
  const { version } = JSON.parse(await readFile(join(pkg, "package.json"), "utf8"));
  const { AgentSession, SessionManager } = await import(join(pkg, "dist/index.js"));
  const { sessionDirFor } = await import(join(source, "src/runtime/store.ts"));
  const { piSessionFactory } = await import(join(source, "src/session.ts"));
  const { sessionRoutes } = await import(join(source, "src/rpc/sessions.ts"));
  const projectRoot = process.cwd(), sessionId = "retention-fixture";
  function seed() {
    const manager = SessionManager.create(projectRoot, sessionDirFor(projectRoot), {id: sessionId});
    for (let i=0; i<12; i++) {
      manager.appendMessage({role:"user",content:`Question ${i}`,timestamp:2*i+1});
      manager.appendMessage({role:"assistant",content:[{type:"text",text:"Local release fixture. ".repeat(192)}],api:"openai-completions",provider:"local",model:"fixture",stopReason:"stop",timestamp:2*i+2,
        usage:{input:1,output:1,cacheRead:0,cacheWrite:0,totalTokens:2,cost:{input:0,output:0,cacheRead:0,cacheWrite:0,total:0}}});
    }
  }
  seed();
  const owner = new AbortController(), sessions = new Map<string, object>();
  const refs: WeakRef<object>[] = [], sdkRefs: WeakRef<object>[] = [];
  // Instrument only this throwaway process, using the public subscription hook.
  const subscribe = AgentSession.prototype.subscribe;
  AgentSession.prototype.subscribe = function(...args: unknown[]) {
    sdkRefs.push(new WeakRef(this));
    return Reflect.apply(subscribe, this, args);
  };
  const ctx = { emit() {}, signal: owner.signal, sessions, sessionFactory: piSessionFactory };
  const tick = () => new Promise<void>(done => setImmediate(done));
  async function openAndClose(n: number) {
    const r = await sessionRoutes.createSession({projectRoot,sessionId,model:"local/fixture",readOnly:true}, ctx);
    assert(r.replayEvents >= 24 && sessions.has(sessionId));
    refs.push(new WeakRef(sessions.get(sessionId)!));
    if (n === 1) {
      assert(refs[0]!.deref() && sdkRefs.some(r => r.deref() instanceof AgentSession), "missing live session");
      assert(getEventListeners(owner.signal,"abort").length > 0, "missing owner listener");
    }
    await sessionRoutes.closeSession({sessionId}, ctx);
    assert.equal(sessions.size, 0);
  }
  const checkpoints = [1,32,128,256,512,1024,2048];
  // deref() pins a target until this job exits. Report the immediate count as
  // well as whether any previously closed generation survives the next batch.
  const live = (rows: WeakRef<object>[]) => rows.flatMap((r,i) => r.deref() ? [i+1] : []);
  let previous = 0;
  for (let n=1; n<=checkpoints.at(-1)!; n++) {
    await openAndClose(n);
    if (!checkpoints.includes(n)) continue;
    await tick(); Bun.gc(true); await tick(); Bun.gc(true);
    assert.equal(sdkRefs.length, n, "fixture needs exactly one observed SDK session per creation");
    const wraps = live(refs), sdk = live(sdkRefs), listeners = getEventListeners(owner.signal,"abort").length;
    console.log(JSON.stringify({ version, closes:n, liveWrapperGenerations:wraps, liveSDKGenerations:sdk, ownerListeners:listeners,
      heapMiB:+(heapStats().heapSize / 1048576).toFixed(2), rssMiB:+(process.memoryUsage.rss() / 1048576).toFixed(2) }));
    assert.equal(listeners,0);
    assert([...wraps,...sdk].every(i => i > previous), "closed session retained across batches");
    previous = n;
  }
  // Let final I/O completions and the measuring stack unwind. Check *all*
  // sessions at quiescence, not just the most recent batch. No retry loop.
  const idle = () => new Promise<void>(done => setTimeout(done,0));
  await idle(); Bun.gc(true); await idle(); Bun.gc(true);
  const final = {version, quiescent:true, liveWrappers:live(refs), liveSDK:live(sdkRefs), listeners:getEventListeners(owner.signal,"abort").length};
  console.log(JSON.stringify(final));
  assert.equal(final.liveWrappers.length,0); assert.equal(final.liveSDK.length,0); assert.equal(final.listeners,0);
}
