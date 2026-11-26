// MCP transport & client tests built directly on @earendil-works/pi-mcp (no official MCP SDK / zod).
import { afterEach, describe, expect, test } from "bun:test";
import { McpClient, StdioTransport, StreamableHttpTransport } from "@earendil-works/pi-mcp";
import { createInMemoryTransportPair } from "@earendil-works/pi-mcp/testing";
import { makeTransport } from "./mcp";

const servers: Array<ReturnType<typeof Bun.serve>> = [];

afterEach(async () => {
  for (const srv of servers.splice(0)) await srv.stop(true);
});

describe("MCP transport factory", () => {
  test("legacy config defaults to stdio", () => {
    const transport = makeTransport({ command: "bun", args: ["--version"] });
    expect(transport).toBeInstanceOf(StdioTransport);
  });

  test("creates Streamable HTTP transport", () => {
    const transport = makeTransport({ type: "http", url: "http://127.0.0.1:43123/mcp" });
    expect(transport).toBeInstanceOf(StreamableHttpTransport);
  });

  test("rejects deprecated legacy SSE transport with explicit unsupported message", () => {
    expect(() => makeTransport({ type: "sse" as "http", url: "http://127.0.0.1:43123/sse" })).toThrow("不再支持");
  });

  test("rejects incomplete configs", () => {
    expect(() => makeTransport({ type: "http" })).toThrow("requires url");
    expect(() => makeTransport({ type: "stdio" })).toThrow("requires command");
    expect(() => makeTransport({ type: "unknown" as "stdio" })).toThrow("unsupported");
  });

  test("connects to a real local Streamable HTTP MCP server with headers", async () => {
    const server = Bun.serve({
      hostname: "127.0.0.1",
      port: 0,
      async fetch(req) {
        if (req.headers.get("authorization") !== "Bearer http-fixture") {
          return new Response("forbidden", { status: 403 });
        }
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
              serverInfo: { name: "pp10-test", version: "1.0.0" },
            },
          });
        }
        if (body.method === "tools/list") {
          return Response.json({
            jsonrpc: "2.0",
            id: body.id,
            result: {
              tools: [
                {
                  name: "greet",
                  description: "return a greeting",
                  inputSchema: { type: "object", properties: { name: { type: "string" } }, required: ["name"] },
                },
              ],
            },
          });
        }
        if (body.method === "tools/call") {
          return Response.json({
            jsonrpc: "2.0",
            id: body.id,
            result: { content: [{ type: "text", text: `hello ${body.params?.arguments?.name ?? ""}` }] },
          });
        }
        return Response.json({ jsonrpc: "2.0", id: body.id, error: { code: -32601, message: "not found" } });
      },
    });
    servers.push(server);

    const client = new McpClient({ name: "pp10-test-client", version: "1.0.0" });
    try {
      await client.connect(
        makeTransport({
          type: "http",
          url: `http://127.0.0.1:${server.port}/mcp`,
          headers: { Authorization: "Bearer http-fixture" },
        }),
      );
      const tools = await client.listTools();
      expect(tools.map((tool) => tool.name)).toEqual(["greet"]);
      const called = await client.callTool("greet", { name: "Sable" });
      expect(called.content).toEqual([{ type: "text", text: "hello Sable" }]);
    } finally {
      await client.close();
    }
  });

  test("paginates tools/list across nextCursor via in-memory transport", async () => {
    const { client: clientTransport, server: serverTransport } = createInMemoryTransportPair();
    await serverTransport.start();
    serverTransport.onMessage((msg) => {
      if (!("id" in msg) || !("method" in msg)) return;
      if (msg.method === "initialize") {
        void serverTransport.send({
          jsonrpc: "2.0",
          id: msg.id,
          result: { protocolVersion: "2025-11-25", capabilities: { tools: {} }, serverInfo: { name: "paged", version: "1" } },
        });
      } else if (msg.method === "tools/list") {
        const cursor = (msg.params as { cursor?: string } | undefined)?.cursor;
        if (!cursor) {
          void serverTransport.send({
            jsonrpc: "2.0",
            id: msg.id,
            result: { tools: [{ name: "first", inputSchema: { type: "object" } }], nextCursor: "p2" },
          });
        } else {
          void serverTransport.send({
            jsonrpc: "2.0",
            id: msg.id,
            result: { tools: [{ name: "second", inputSchema: { type: "object" } }] },
          });
        }
      }
    });
    const client = new McpClient({ name: "paged-client", version: "1.0.0" });
    try {
      await client.connect(clientTransport);
      const tools = await client.listTools();
      expect(tools.map((t) => t.name)).toEqual(["first", "second"]);
    } finally {
      await client.close();
      await serverTransport.close();
    }
  });
});

test("stdio transport starts in the imported working directory", async () => {
  const { mkdtemp, realpath, rm } = await import("node:fs/promises");
  const { tmpdir } = await import("node:os");
  const { join } = await import("node:path");
  const dir = await mkdtemp(join(tmpdir(), "mcp-cwd-"));
  const transport = makeTransport({
    command: process.execPath,
    args: [
      "-e",
      'console.log(JSON.stringify({jsonrpc:"2.0",method:"fixture",params:{cwd:process.cwd(),marker:process.env.IMPORT_MARKER}}));process.stdin.resume()',
    ],
    cwd: dir,
    env: { IMPORT_MARKER: "fixture-only" },
  });
  try {
    const message = new Promise<any>((resolve, reject) => {
      transport.onMessage(resolve);
      transport.onError(reject);
    });
    await transport.start();
    const result = await message;
    expect(await realpath(result.params.cwd)).toBe(await realpath(dir));
    expect(result.params.marker).toBe("fixture-only");
  } finally {
    await transport.close();
    await rm(dir, { recursive: true, force: true });
  }
}, 20_000);
