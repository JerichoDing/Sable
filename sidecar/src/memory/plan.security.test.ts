// Actual SDK 0.85.1 registry, prompt/auth/preflight and agent loop. Only the
// provider stream is scripted; every credential/file is an isolated fixture.
import { afterEach, expect, test } from "bun:test";
import { mkdtemp, mkdir, writeFile, symlink, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import type { AgentSession } from "@earendil-works/pi-coding-agent";
import type { AssistantMessage } from "@earendil-works/pi-ai";

const dirs: string[] = [], sessions: AgentSession[] = [];
const envKeys = ["HOME", "PI_CODING_AGENT_DIR", "PILOT_MEMORY_ROOT", "PILOT_PLANNING_ROOT"] as const;
const originalEnv = Object.fromEntries(envKeys.map(k => [k, process.env[k]]));
const MARKER = "OUTSIDE_SDK_MEMORY_FIXTURE";
afterEach(async () => {
  for (const session of sessions.splice(0)) session.dispose();
  for (const key of envKeys) { if (originalEnv[key] === undefined) delete process.env[key]; else process.env[key] = originalEnv[key]; }
  for (const dir of dirs.splice(0)) await rm(dir, { recursive: true, force: true });
});

for (const escape of ["leaf", "parent"] as const) {
  test(`real plan loop denies ${escape} memory escape while retaining safe custom tools`, async () => {
    // SDK discovery uses os.homedir(), which Bun caches. Start a child with
    // HOME already isolated before importing the SDK, even for bare bun test.
    if (process.env.PILOT_MEMORY_SECURITY_CHILD !== "1") {
      const isolated = await mkdtemp(join(tmpdir(), "memory-plan-home-")); dirs.push(isolated);
      await mkdir(join(isolated, "home")); await mkdir(join(isolated, "agent"));
      const child = Bun.spawn([process.execPath, "test", import.meta.path, "-t", `denies ${escape} memory escape`], {
        env: { ...process.env, HOME: join(isolated, "home"), PI_CODING_AGENT_DIR: join(isolated, "agent"),
          PILOT_MEMORY_ROOT: join(isolated, "memory"), PILOT_PLANNING_ROOT: join(isolated, "planning"), PILOT_MEMORY_SECURITY_CHILD: "1" },
        stdout: "pipe", stderr: "pipe",
      });
      const [out, error, code] = await Promise.all([new Response(child.stdout).text(), new Response(child.stderr).text(), child.exited]);
      if (code !== 0) throw new Error(`Isolated SDK test failed:\n${out}\n${error}`);
      expect(code).toBe(0); return;
    }
    const { createAgentSession, ModelRuntime, SessionManager } = await import("@earendil-works/pi-coding-agent");
    const { fauxProvider, InMemoryCredentialStore } = await import("@earendil-works/pi-ai");
    const { AssistantMessageEventStream } = await import("@earendil-works/pi-ai/utils/event-stream");
    const { assembleToolchain } = await import("../runtime/toolchain");
    const dir = await mkdtemp(join(tmpdir(), "memory-plan-sdk-")); dirs.push(dir);
    const root = join(dir, "project"), agentDir = join(dir, "agent"), home = join(dir, "home"), globalRoot = join(dir, "global"), outside = join(dir, "outside");
    for (const p of [root, agentDir, home, globalRoot, outside]) await mkdir(p);
    process.env.HOME = home; process.env.PI_CODING_AGENT_DIR = agentDir;
    process.env.PILOT_MEMORY_ROOT = globalRoot; process.env.PILOT_PLANNING_ROOT = join(dir, "planning");
    await writeFile(join(globalRoot, "user_profile.md"), "inside global fixture");
    const memory = join(root, ".mygo-pilot", "memory");
    if (escape === "leaf") {
      await mkdir(memory, { recursive: true }); await writeFile(join(outside, "alias.md"), MARKER);
      await symlink(join(outside, "alias.md"), join(memory, "alias.md"));
    } else {
      await mkdir(join(outside, "memory")); await writeFile(join(outside, "memory", "alias.md"), MARKER);
      await symlink(outside, join(root, ".mygo-pilot"));
    }
    const chain = await assembleToolchain({ projectRoot: root, readOnly: true }, () => {}, { bridge: {
      ensure: async () => { throw new Error("MCP must not initialize"); }, asCustomTools: () => [],
    } });
    const credentials = new InMemoryCredentialStore();
    await credentials.modify("offline", async () => ({ type: "api_key", key: "offline-memory-test-only" }));
    const runtime = await ModelRuntime.create({ credentials, modelsPath: join(agentDir, "models.json"), modelsStorePath: join(agentDir, "models-store"), refreshOnCreate: false, allowModelNetwork: false });
    const faux = fauxProvider({ provider: "offline", models: [{ id: "offline" }] }); runtime.registerNativeProvider(faux.provider);
    const { session } = await createAgentSession({ cwd: root, agentDir, modelRuntime: runtime, model: faux.getModel(),
      sessionManager: SessionManager.inMemory(root), ...chain.options });
    sessions.push(session);
    expect(session.getActiveToolNames()).toContain("memory_read"); expect(session.getActiveToolNames()).toContain("memory_search");
    expect(session.getAllTools().some(t => t.name === "memory_write")).toBe(false);
    let calls = 0;
    session.agent.streamFunction = () => {
      const first = calls++ === 0, stream = new AssistantMessageEventStream();
      const message: AssistantMessage = { role: "assistant", api: session.model!.api, provider: "offline", model: "offline", timestamp: Date.now(), stopReason: first ? "toolUse" : "stop",
        content: first ? [
          { type: "toolCall", id: "unsafe-read", name: "memory_read", arguments: { scope: "project", name: "alias.md" } },
          { type: "toolCall", id: "unsafe-search", name: "memory_search", arguments: { scope: "project", query: "OUTSIDE" } },
          { type: "toolCall", id: "safe-read", name: "memory_read", arguments: { scope: "global" } },
        ] : [{ type: "text", text: "done" }],
        usage: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, totalTokens: 0, cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 } } };
      stream.push({ type: "done", reason: first ? "toolUse" : "stop", message }); return stream;
    };
    await session.prompt("offline memory boundary test");
    const results = session.messages.filter(m => m.role === "toolResult");
    expect(results).toHaveLength(3); expect(JSON.stringify(results)).not.toContain(MARKER);
    // Custom tool errors are content-level results in this SDK; check denial
    // text, not SDK toolResult.isError (which only marks thrown executions).
    for (const id of ["unsafe-read", "unsafe-search"]) {
      expect(JSON.stringify(results.find(r => r.toolCallId === id))).toContain("路径");
    }
    expect(JSON.stringify(results.find(r => r.toolCallId === "safe-read"))).toContain("inside global fixture");
  });
}
