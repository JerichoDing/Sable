// MCPBridge integration tests: Streamable HTTP handshake, multi-content results, legacy SSE rejection, stdio fallback.
import { afterEach, expect, test } from "bun:test";
import { mkdtemp, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { MCPBridge } from "./mcp";

const servers: Array<ReturnType<typeof Bun.serve>> = [];
const dirs: string[] = [];

afterEach(async () => {
  for (const s of servers.splice(0)) await s.stop(true);
  for (const d of dirs.splice(0)) await rm(d, { recursive: true, force: true });
});

function startHttpServer(): { url: string } {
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
          result: { protocolVersion: "2025-11-25", capabilities: { tools: {} }, serverInfo: { name: "test-http", version: "1.0" } },
        });
      }
      if (body.method === "tools/list") {
        return Response.json({
          jsonrpc: "2.0",
          id: body.id,
          result: {
            tools: [
              { name: "echo_http", description: "echo", inputSchema: { type: "object", properties: { text: { type: "string" } } } },
              { name: "rich_result", description: "returns image and structured content", inputSchema: { type: "object" } },
            ],
          },
        });
      }
      if (body.method === "tools/call") {
        if (body.params?.name === "rich_result") {
          return Response.json({
            jsonrpc: "2.0",
            id: body.id,
            result: {
              content: [
                { type: "text", text: "caption" },
                { type: "image", data: "iVBORw0KGgo=", mimeType: "image/png" },
              ],
              structuredContent: { ok: true, count: 2 },
            },
          });
        }
        return Response.json({
          jsonrpc: "2.0",
          id: body.id,
          result: { content: [{ type: "text", text: `http:${body.params?.arguments?.text ?? ""}` }] },
        });
      }
      return Response.json({ jsonrpc: "2.0", id: body.id, error: { code: -32601, message: "not found" } });
    },
  });
  servers.push(server);
  return { url: `http://127.0.0.1:${server.port}/mcp` };
}

test("http 传输：真实握手、纯 PascalCase 命名与富内容透传", async () => {
  const srv = startHttpServer();
  const bridge = new MCPBridge([{ name: "test-http", type: "http", url: srv.url }]);
  try {
    await bridge.ensure();
    const list = bridge.asCustomTools();
    const echoTool = list.find((t) => t.name === "EchoHttp");
    expect(echoTool).toBeDefined();
    expect(bridge.toolServers()).toEqual({ EchoHttp: "test-http", RichResult: "test-http" });
    const res = await echoTool.execute("c1", { text: "ping" });
    expect(res.content).toEqual([{ type: "text", text: "http:ping" }]);

    const richTool = list.find((t) => t.name === "RichResult");
    expect(richTool).toBeDefined();
    const rich = await richTool.execute("c2", {});
    expect(rich.content).toEqual([
      { type: "text", text: "caption" },
      { type: "image", data: "iVBORw0KGgo=", mimeType: "image/png" },
    ]);
    expect(rich.details).toEqual({ structuredContent: { ok: true, count: 2 } });
  } finally {
    await bridge.close();
  }
}, 20_000);

test("legacy sse 配置：加载时不崩溃，并明确提示不再支持 SSE", async () => {
  const dir = await mkdtemp(join(tmpdir(), "mcp-legacy-sse-"));
  dirs.push(dir);
  const cfgPath = join(dir, "mcp.json");
  await writeFile(cfgPath, JSON.stringify({
    servers: {
      "old-sse": { type: "sse", url: "http://127.0.0.1:9999/sse" },
    },
  }));
  const bridge = new MCPBridge();
  bridge.configPath = () => cfgPath;
  try {
    await bridge.ensure();
    const items = bridge.list();
    expect(items).toHaveLength(1);
    expect(items[0]!.name).toBe("old-sse");
    expect(items[0]!.status).toBe("error");
    expect(items[0]!.error).toContain("不再支持");
    expect(items[0]!.error).toContain("SSE");
    expect(bridge.asCustomTools()).toHaveLength(0);
  } finally {
    await bridge.close();
  }
});

test("stdio 旧配置回归：无 type 仍走 stdio", async () => {
  const bridge = new MCPBridge([{ name: "broken", command: "/nonexistent-cmd-xyz" }]);
  try {
    await expect(bridge.ensure()).rejects.toThrow("Assigned MCP unavailable: broken");
    expect(bridge.asCustomTools()).toHaveLength(0);
  } finally {
    await bridge.close();
  }
}, 20_000);

test("syncServers isolates single-server reconnect and deletion from healthy siblings", async () => {
  let srvAInits = 0;
  let srvBInits = 0;
  const makeSrv = (onInit: () => void) => {
    const srv = Bun.serve({
      hostname: "127.0.0.1",
      port: 0,
      async fetch(req) {
        if (req.method !== "POST") return new Response(null, { status: 405 });
        const body = (await req.json()) as { id?: number | string; method: string };
        if (body.id === undefined) return new Response(null, { status: 202 });
        if (body.method === "initialize") {
          onInit();
          return Response.json({
            jsonrpc: "2.0",
            id: body.id,
            result: { protocolVersion: "2025-11-25", capabilities: { tools: {} }, serverInfo: { name: "srv", version: "1.0" } },
          });
        }
        if (body.method === "tools/list") {
          return Response.json({
            jsonrpc: "2.0",
            id: body.id,
            result: { tools: [{ name: "ping", description: "ping", inputSchema: { type: "object" } }] },
          });
        }
        return Response.json({ jsonrpc: "2.0", id: body.id, error: { code: -32601, message: "not found" } });
      },
    });
    servers.push(srv);
    return `http://127.0.0.1:${srv.port}/mcp`;
  };
  const urlA = makeSrv(() => { srvAInits++; });
  const urlB = makeSrv(() => { srvBInits++; });
  const dir = await mkdtemp(join(tmpdir(), "mcp-sync-"));
  dirs.push(dir);
  const cfgPath = join(dir, "mcp.json");
  await writeFile(cfgPath, JSON.stringify({
    servers: {
      alpha: { type: "http", url: urlA },
      beta: { type: "http", url: urlB },
    },
  }));
  const bridge = new MCPBridge();
  bridge.configPath = () => cfgPath;
  try {
    await bridge.ensure();
    expect(srvAInits).toBe(1);
    expect(srvBInits).toBe(1);

    // Re-syncing only alpha reconnects alpha and leaves beta untouched.
    await bridge.syncServers(["alpha"]);
    expect(srvAInits).toBe(2);
    expect(srvBInits).toBe(1);
    expect(bridge.list().map((s) => `${s.name}:${s.status}`).sort()).toEqual(["alpha:ok", "beta:ok"]);

    // Removing alpha from config and syncing ["alpha"] deletes alpha without reconnecting beta.
    await writeFile(cfgPath, JSON.stringify({ servers: { beta: { type: "http", url: urlB } } }));
    await bridge.syncServers(["alpha"]);
    expect(srvBInits).toBe(1);
    expect(bridge.list().map((s) => s.name)).toEqual(["beta"]);
  } finally {
    await bridge.close();
  }
}, 20_000);
