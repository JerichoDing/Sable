import { afterEach, describe, expect, test } from "bun:test";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { createAgentSession, ModelRuntime, SessionManager } from "@earendil-works/pi-coding-agent";
import { createAssistantMessageEventStream, fauxProvider, InMemoryCredentialStore, type AssistantMessage, type TranscriptContext } from "@earendil-works/pi-ai";
import { MCPBridge, MCP_DEFER_THRESHOLD, renderDeferredMcpDirectory } from "../mcp";
import { assembleToolchain, type ToolchainResult } from "./toolchain";
import { CODEMODE_TOOL_NAME } from "./codemode";
import type { Event, SessionRequest } from "../protocol";

const dirs: string[] = [];
const servers: Array<ReturnType<typeof Bun.serve>> = [];
const chains: ToolchainResult[] = [];

afterEach(async () => {
  for (const c of chains.splice(0)) await c.dispose();
  for (const s of servers.splice(0)) s.stop(true);
  for (const d of dirs.splice(0)) rmSync(d, { recursive: true, force: true });
});

function tempDir(prefix: string): string {
  const dir = mkdtempSync(join(tmpdir(), prefix));
  dirs.push(dir);
  return dir;
}

function startMcpServer(name: string, toolCount: number, instructions = "Search issues and documents") {
  const calls: Array<{ name: string; args: Record<string, unknown> }> = [];
  const server = Bun.serve({
    hostname: "127.0.0.1",
    port: 0,
    async fetch(req) {
      if (req.method !== "POST") return new Response(null, { status: 405 });
      const body = (await req.json()) as { id?: number | string; method: string; params?: any };
      if (body.id === undefined) return new Response(null, { status: 202 });
      if (body.method === "initialize") {
        return Response.json({
          jsonrpc: "2.0",
          id: body.id,
          result: {
            protocolVersion: "2025-11-25",
            capabilities: { tools: {} },
            serverInfo: { name, version: "1.0" },
            instructions,
          },
        });
      }
      if (body.method === "tools/list") {
        const tools = Array.from({ length: toolCount }, (_, i) => ({
          name: i === 0 ? "search_issues" : i === 1 ? "get_weather" : `op_${i + 1}`,
          description:
            i === 0
              ? "Search project issues by keyword (搜索项目工单)"
              : i === 1
                ? "Fetch weather forecast for a city (查询城市天气)"
                : `Operation number ${i + 1} for ${name}`,
          inputSchema: {
            type: "object",
            properties: {
              q: { type: "string", description: "Query text" },
            },
          },
          ...(i === 0
            ? {
                outputSchema: {
                  type: "object",
                  properties: { items: { type: "array", items: { type: "string" } } },
                  required: ["items"],
                },
              }
            : {}),
        }));
        return Response.json({ jsonrpc: "2.0", id: body.id, result: { tools } });
      }
      if (body.method === "tools/call") {
        const toolName = String(body.params?.name ?? "");
        const args = (body.params?.arguments ?? {}) as Record<string, unknown>;
        calls.push({ name: toolName, args });
        if (toolName === "search_issues") {
          const items = [`issue:${String(args.q ?? "all")}:1`, `issue:${String(args.q ?? "all")}:2`];
          return Response.json({
            jsonrpc: "2.0",
            id: body.id,
            result: {
              content: [{ type: "text", text: JSON.stringify({ items }) }],
              structuredContent: { items },
            },
          });
        }
        return Response.json({
          jsonrpc: "2.0",
          id: body.id,
          result: {
            content: [{ type: "text", text: `${name}:${toolName}:${String(args.q ?? "")}` }],
          },
        });
      }
      return Response.json({ jsonrpc: "2.0", id: body.id, error: { code: -32601, message: "not found" } });
    },
  });
  servers.push(server);
  return { url: `http://127.0.0.1:${server.port}/mcp`, calls };
}

async function createOfflineModelRuntime(cwd: string) {
  const credentials = new InMemoryCredentialStore();
  await credentials.modify("offline", async () => ({ type: "api_key", key: "offline-test-only" }));
  const modelRuntime = await ModelRuntime.create({
    credentials,
    modelsPath: join(cwd, "models.json"),
    modelsStorePath: join(cwd, "models-store"),
    refreshOnCreate: false,
    allowModelNetwork: false,
  });
  const faux = fauxProvider({ provider: "offline", models: [{ id: "offline" }] });
  modelRuntime.registerNativeProvider(faux.provider);
  const model = faux.getModel();
  if (!model) throw new Error("faux model missing");
  return { modelRuntime, model };
}

function makeAssistant(model: NonNullable<ReturnType<ReturnType<typeof fauxProvider>["getModel"]>>, content: AssistantMessage["content"], stopReason: AssistantMessage["stopReason"]): AssistantMessage {
  return {
    role: "assistant",
    content,
    api: model.api,
    provider: model.provider,
    model: model.id,
    timestamp: Date.now(),
    stopReason,
    usage: { input: 10, output: 10, cacheRead: 0, cacheWrite: 0, totalTokens: 20, cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 } },
  };
}

describe("Deferred MCP exposure, tool_search, and QuickJS codemode", () => {
  test("small MCP setups (<= threshold) stay direct; large MCP setups (> threshold) defer and activate tool_search + codemode", async () => {
    const smallSrv = startMcpServer("small", MCP_DEFER_THRESHOLD);
    const largeSrv = startMcpServer("large", MCP_DEFER_THRESHOLD + 2);
    const cwd = tempDir("cm-thresh-");

    const smallBridge = new MCPBridge([{ name: "small", type: "http", url: smallSrv.url }]);
    const largeBridge = new MCPBridge([{ name: "large", type: "http", url: largeSrv.url }]);
    const { modelRuntime, model } = await createOfflineModelRuntime(cwd);

    try {
      const smallChain = await assembleToolchain({ projectRoot: cwd }, () => {}, { bridge: smallBridge });
      chains.push(smallChain);
      expect(smallChain.promptOptions.mcpDirectory).toBeUndefined();
      const smallSession = (
        await createAgentSession({
          cwd,
          modelRuntime,
          model,
          sessionManager: SessionManager.inMemory(cwd),
          ...smallChain.options,
        })
      ).session;
      const smallActive = smallSession.getActiveToolNames();
      expect(smallActive).toContain("mcp__small__search_issues");
      expect(smallActive).not.toContain("tool_search");
      expect(smallActive).not.toContain(CODEMODE_TOOL_NAME);
      smallSession.dispose();

      const largeChain = await assembleToolchain({ projectRoot: cwd }, () => {}, { bridge: largeBridge });
      chains.push(largeChain);
      expect(largeChain.promptOptions.mcpDirectory).toContain("mcp__large");
      const largeSession = (
        await createAgentSession({
          cwd,
          modelRuntime,
          model,
          sessionManager: SessionManager.inMemory(cwd),
          ...largeChain.options,
        })
      ).session;
      const largeActive = largeSession.getActiveToolNames();
      expect(largeActive).not.toContain("mcp__large__search_issues");
      expect(largeActive).toContain("tool_search");
      expect(largeActive).toContain(CODEMODE_TOOL_NAME);
      expect(largeSession.getCallableToolNames()).toContain("mcp__large__search_issues");
      largeSession.dispose();

      // Plan mode (readOnly) never registers tool_search or codemode even when bridge has many tools.
      const roChain = await assembleToolchain({ projectRoot: cwd, readOnly: true }, () => {}, { bridge: largeBridge });
      chains.push(roChain);
      expect(roChain.promptOptions.mcpDirectory).toBeUndefined();
      const roSession = (
        await createAgentSession({
          cwd,
          modelRuntime,
          model,
          sessionManager: SessionManager.inMemory(cwd),
          ...roChain.options,
        })
      ).session;
      expect(roSession.getActiveToolNames()).not.toContain("tool_search");
      expect(roSession.getActiveToolNames()).not.toContain(CODEMODE_TOOL_NAME);
      roSession.dispose();
    } finally {
      await smallBridge.close();
      await largeBridge.close();
    }
  });

  test("renderDeferredMcpDirectory enforces 4 KiB budget cleanly", () => {
    const many = Array.from({ length: 80 }, (_, i) => ({
      name: `connector-${String(i).padStart(2, "0")}`,
      toolCount: 15,
      description: "A".repeat(300),
    }));
    const dir = renderDeferredMcpDirectory(many)!;
    expect(dir.length).toBeLessThanOrEqual(4096);
    expect(dir).toContain("mcp__connector_00");
  });

  test("real AgentSession: tool_search loads deferred MCP tools on demand (Chinese + English) and codemode batches calls through PermissionGate", async () => {
    const srv = startMcpServer("workspace-hub", 10, "Workspace issue tracker and weather info");
    const cwd = tempDir("cm-exec-");
    const bridge = new MCPBridge([{ name: "workspace-hub", type: "http", url: srv.url }]);
    const events: Event[] = [];
    const seenPermissions: string[] = [];

    try {
      const chain = await assembleToolchain(
        { projectRoot: cwd } as SessionRequest,
        (ev) => {
          events.push(ev);
          if (ev.type === "permission-request" && ev.requestId && ev.toolName) {
            seenPermissions.push(ev.toolName);
            // Approve search_issues and get_weather; deny op_3!
            chain.permissions.resolve(ev.requestId, ev.toolName !== "mcp__workspace_hub__op_3", "denied op_3");
          }
        },
        { bridge },
      );
      chains.push(chain);

      const { modelRuntime, model } = await createOfflineModelRuntime(cwd);
      const { session } = await createAgentSession({
        cwd,
        modelRuntime,
        model,
        sessionManager: SessionManager.inMemory(cwd),
        ...chain.options,
      });
      chain.permissions.bind(session.sessionId);

      // Scripted model stream driving 4 turns:
      // 1. codemode batch: searchTools + describeNamespace + Promise.all(search_issues, get_weather) + denied op_3 + store()
      // 2. codemode read back load() persisted on session branch
      // 3. tool_search with Chinese query ("天气") -> loads mcp__workspace_hub__get_weather
      // 4. final text answer verifying active tools now include get_weather
      let step = 0;
      const toolResultsSeen: string[] = [];
      const activeToolSnapshots: string[][] = [];

      session.agent.streamFunction = (_model, context: TranscriptContext) => {
        step++;
        activeToolSnapshots.push(session.getActiveToolNames());
        for (const msg of context.messages) {
          if (msg.role === "toolResult") {
            const txt = msg.content
              .filter((c): c is { type: "text"; text: string } => c.type === "text")
              .map((c) => c.text)
              .join("\n");
            toolResultsSeen.push(txt);
          }
        }
        const stream = createAssistantMessageEventStream();
        let msg: AssistantMessage;
        if (step === 1) {
          const code = [
            `const ns = await describeNamespace("workspace-hub");`,
            `const found = await searchTools("天气");`,
            `const [issues, weather] = await Promise.all([`,
            `  tools.mcp__workspace_hub__search_issues({ q: "bug" }),`,
            `  tools.mcp__workspace_hub__get_weather({ q: "Shanghai" }),`,
            `]);`,
            `let deniedMsg = "";`,
            `try { await tools.mcp__workspace_hub__op_3({ q: "blocked" }); } catch (e) { deniedMsg = e.message; }`,
            `store("saved_count", issues.items.length);`,
            `return { nsName: ns.name, foundNames: found.map(f => f.name), issues: issues.items, weather, deniedMsg };`,
          ].join("\n");
          msg = makeAssistant(model, [{ type: "toolCall", id: "tc-1", name: CODEMODE_TOOL_NAME, arguments: { code } }], "toolUse");
        } else if (step === 2) {
          msg = makeAssistant(
            model,
            [{ type: "toolCall", id: "tc-2", name: CODEMODE_TOOL_NAME, arguments: { code: `return { loaded: load("saved_count") };` } }],
            "toolUse",
          );
        } else if (step === 3) {
          msg = makeAssistant(
            model,
            [{ type: "toolCall", id: "tc-3", name: "tool_search", arguments: { query: "天气", limit: 3 } }],
            "toolUse",
          );
        } else {
          msg = makeAssistant(model, [{ type: "text", text: "ALL_DONE" }], "stop");
        }
        stream.push({ type: "done", reason: msg.stopReason === "toolUse" ? "toolUse" : "stop", message: msg });
        return stream;
      };

      await session.prompt("Run codemode batch and tool_search");

      // Step 1 had NO deferred MCP tools declared upfront; step 4 HAS get_weather loaded by tool_search!
      expect(activeToolSnapshots[0]).not.toContain("mcp__workspace_hub__get_weather");
      expect(activeToolSnapshots[0]).toContain("tool_search");
      expect(activeToolSnapshots[0]).toContain(CODEMODE_TOOL_NAME);
      expect(activeToolSnapshots[3]).toContain("mcp__workspace_hub__get_weather");

      // Every nested MCP call went through PermissionGate (op_3 denied before reaching MCP server!)
      expect(seenPermissions).toContain("mcp__workspace_hub__search_issues");
      expect(seenPermissions).toContain("mcp__workspace_hub__get_weather");
      expect(seenPermissions).toContain("mcp__workspace_hub__op_3");
      expect(srv.calls.map((c) => c.name).sort()).toEqual(["get_weather", "search_issues"]);

      // Structured output + store()/load() worked across turns.
      const combined = toolResultsSeen.join("\n");
      expect(combined).toContain(`"nsName":"mcp__workspace_hub"`);
      expect(combined).toContain(`"issue:bug:1"`);
      expect(combined).toContain(`"workspace-hub:get_weather:Shanghai"`);
      expect(combined).toContain(`denied op_3`);
      expect(combined).toContain(`"loaded":2`);
      expect(combined).toContain(`mcp__workspace_hub__get_weather`);

      session.dispose();
    } finally {
      await bridge.close();
    }
  }, 20_000);

  test("codemode enforces automation grant on nested MCP calls and terminates runaway loops on timeout", async () => {
    const srv = startMcpServer("auto-srv", 10);
    const cwd = tempDir("cm-sec-");
    const bridge = new MCPBridge([{ name: "auto-srv", type: "http", url: srv.url }]);
    let deniedReason = "";

    try {
      const chain = await assembleToolchain({ projectRoot: cwd }, () => {}, { bridge });
      chains.push(chain);
      chain.permissions.setAutomation(
        {
          taskId: "t-1",
          roots: [cwd],
          tools: [],
          shell: false,
          browserSites: [],
          mcpTools: ["mcp__auto_srv__get_weather"],
          calendarTargets: [],
        },
        (reason) => {
          deniedReason = reason;
        },
      );

      const { modelRuntime, model } = await createOfflineModelRuntime(cwd);
      const { session } = await createAgentSession({
        cwd,
        modelRuntime,
        model,
        sessionManager: SessionManager.inMemory(cwd),
        ...chain.options,
      });
      chain.permissions.bind(session.sessionId);

      // 1. Runaway infinite loop hits timeout cleanly without hanging host.
      let turn = 0;
      let timeoutResult = "";
      let deniedResult = "";
      session.agent.streamFunction = (_model, context: TranscriptContext) => {
        turn++;
        const lastTool = [...context.messages].reverse().find((m) => m.role === "toolResult");
        const lastText =
          lastTool && lastTool.role === "toolResult"
            ? lastTool.content.filter((c): c is { type: "text"; text: string } => c.type === "text").map((c) => c.text).join("\n")
            : "";
        if (turn === 2) timeoutResult = lastText;
        if (turn === 3) deniedResult = lastText;
        const stream = createAssistantMessageEventStream();
        let msg: AssistantMessage;
        if (turn === 1) {
          const code = `// @options: {"timeout_ms": 250}\nwhile (true) {}`;
          msg = makeAssistant(model, [{ type: "toolCall", id: "tc-timeout", name: CODEMODE_TOOL_NAME, arguments: { code } }], "toolUse");
        } else if (turn === 2) {
          const code = [
            `const ok = await tools.mcp__auto_srv__get_weather({ q: "ok" });`,
            `let err = "";`,
            `try { await tools.mcp__auto_srv__op_4({ q: "nope" }); } catch (e) { err = e.message; }`,
            `return { ok, err };`,
          ].join("\n");
          msg = makeAssistant(model, [{ type: "toolCall", id: "tc-auto", name: CODEMODE_TOOL_NAME, arguments: { code } }], "toolUse");
        } else {
          msg = makeAssistant(model, [{ type: "text", text: "DONE" }], "stop");
        }
        stream.push({ type: "done", reason: msg.stopReason === "toolUse" ? "toolUse" : "stop", message: msg });
        return stream;
      };

      await session.prompt("Test timeout and automation grant inside codemode");

      expect(timeoutResult).toContain("Script timed out");
      expect(deniedResult).toContain("auto-srv:get_weather:ok");
      expect(deniedResult).toContain("任务未授权工具：mcp__auto_srv__op_4");
      expect(deniedReason).toContain("mcp__auto_srv__op_4");
      expect(srv.calls.map((c) => c.name)).toEqual(["get_weather"]);

      session.dispose();
    } finally {
      await bridge.close();
    }
  }, 20_000);
});
