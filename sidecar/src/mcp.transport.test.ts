import { afterEach, describe, expect, test } from "bun:test";
import { createServer, type Server } from "node:http";
import { SSEClientTransport } from "@modelcontextprotocol/sdk/client/sse.js";
import { Client } from "@modelcontextprotocol/sdk/client/index.js";
import { StreamableHTTPClientTransport } from "@modelcontextprotocol/sdk/client/streamableHttp.js";
import { StdioClientTransport } from "@modelcontextprotocol/sdk/client/stdio.js";
import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import { SSEServerTransport } from "@modelcontextprotocol/sdk/server/sse.js";
import { StreamableHTTPServerTransport } from "@modelcontextprotocol/sdk/server/streamableHttp.js";
import { createMcpExpressApp } from "@modelcontextprotocol/sdk/server/express.js";
import { z } from "zod";
import { makeTransport } from "./mcp";

let activeServer: Server | undefined;

afterEach(async () => {
  if (!activeServer) return;
  await new Promise<void>((resolve, reject) =>
    activeServer!.close((err: Error | undefined) => (err ? reject(err) : resolve())),
  );
  activeServer = undefined;
});

describe("MCP transport factory", () => {
  test("legacy config defaults to stdio", () => {
    const transport = makeTransport({ command: "bun", args: ["--version"] });
    expect(transport).toBeInstanceOf(StdioClientTransport);
  });

  test("creates Streamable HTTP transport", () => {
    const transport = makeTransport({ type: "http", url: "http://127.0.0.1:43123/mcp" });
    expect(transport).toBeInstanceOf(StreamableHTTPClientTransport);
  });

  test("creates SSE transport for legacy servers", () => {
    const transport = makeTransport({ type: "sse", url: "http://127.0.0.1:43123/sse" });
    expect(transport).toBeInstanceOf(SSEClientTransport);
  });

  test("rejects incomplete remote configs", () => {
    expect(() => makeTransport({ type: "http" })).toThrow("requires url");
    expect(() => makeTransport({ type: "sse" })).toThrow("requires url");
    expect(() => makeTransport({ type: "stdio" })).toThrow("requires command");
    expect(() => makeTransport({ type: "unknown" as "stdio" })).toThrow("unsupported");
  });

  test("connects to a real local legacy SSE MCP server", async () => {
    const transports = new Map<string, SSEServerTransport>();
    const servers = new Map<string, McpServer>();
    const server = createServer(async (req, res) => {
      const url = new URL(req.url ?? "/", "http://127.0.0.1");
      if (req.headers.authorization !== "Bearer sse-fixture") { res.writeHead(403).end(); return; }
      if (req.method === "GET" && url.pathname === "/sse") {
        const mcp = new McpServer({ name: "pp10-sse-test", version: "1.0.0" });
        mcp.registerTool("legacy", { description: "legacy sse", inputSchema: {} }, async () => ({
          content: [{ type: "text", text: "ok" }],
        }));
        const transport = new SSEServerTransport("/messages", res);
        transports.set(transport.sessionId, transport);
        servers.set(transport.sessionId, mcp);
        transport.onclose = () => {
          transports.delete(transport.sessionId);
          servers.delete(transport.sessionId);
        };
        await mcp.connect(transport);
        return;
      }
      if (req.method === "POST" && url.pathname === "/messages") {
        const sessionId = url.searchParams.get("sessionId");
        const transport = sessionId ? transports.get(sessionId) : undefined;
        let raw = "";
        req.on("data", (chunk) => (raw += String(chunk)));
        req.on("end", async () => {
          if (!transport) {
            res.writeHead(404).end();
            return;
          }
          await transport.handlePostMessage(req as any, res, raw ? JSON.parse(raw) : undefined);
        });
        return;
      }
      res.writeHead(404).end();
    });
    activeServer = await new Promise((resolve, reject) => {
      server.once("error", reject);
      server.listen(0, "127.0.0.1", () => resolve(server));
    });
    const listener = activeServer;
    if (!listener) throw new Error("test SSE server did not start");
    const address = listener.address();
    if (!address || typeof address === "string") throw new Error("test SSE server has no TCP address");
    const client = new Client({ name: "pp10-sse-client", version: "1.0.0" }, {});
    await client.connect(makeTransport({ type: "sse", url: `http://127.0.0.1:${address.port}/sse`, headers: { Authorization: "Bearer sse-fixture" } }));
    const result = await client.listTools();
    expect(result.tools.map((tool) => tool.name)).toEqual(["legacy"]);
    await client.close();
    for (const mcp of servers.values()) await mcp.close();
    for (const transport of transports.values()) await transport.close();
  });

  test("connects to a real local Streamable HTTP MCP server", async () => {
    const app = createMcpExpressApp({ host: "127.0.0.1" });
    // Express types are not a sidecar production dependency; this test only
    // needs its JSON middleware and request/response boundary.
    // @ts-expect-error @types/express is intentionally not installed.
    const express = await import("express");
    app.use(express.json());
    app.post("/mcp", async (req: any, res: any) => {
      if (req.headers.authorization !== "Bearer http-fixture") { res.status(403).end(); return; }
      const server = new McpServer({ name: "pp10-test", version: "1.0.0" });
      server.registerTool(
        "greet",
        { description: "return a greeting", inputSchema: { name: z.string() } },
        async ({ name }) => ({ content: [{ type: "text", text: `hello ${name}` }] }),
      );
      const transport = new StreamableHTTPServerTransport({ sessionIdGenerator: undefined });
      await server.connect(transport);
      await transport.handleRequest(req, res, req.body);
      res.on("close", () => {
        void transport.close();
        void server.close();
      });
    });

    activeServer = await new Promise((resolve, reject) => {
      const server = app.listen(0, "127.0.0.1", () => resolve(server));
      server.on("error", reject);
    });
    const listener = activeServer;
    if (!listener) throw new Error("test server did not start");
    const address = listener.address();
    if (!address || typeof address === "string") throw new Error("test server has no TCP address");

    const client = new Client({ name: "pp10-test-client", version: "1.0.0" }, {});
    await client.connect(makeTransport({ type: "http", url: `http://127.0.0.1:${address.port}/mcp`, headers: { Authorization: "Bearer http-fixture" } }));
    const result = await client.listTools();
    expect(result.tools.map((tool) => tool.name)).toEqual(["greet"]);
    await client.close();
  });
});

test("stdio transport starts in the imported working directory", async () => {
  const { mkdtemp, realpath, rm } = await import("node:fs/promises");
  const { tmpdir } = await import("node:os");
  const { join } = await import("node:path");
  const dir = await mkdtemp(join(tmpdir(), "mcp-cwd-"));
  const transport = makeTransport({
    command: process.execPath,
    args: ["-e", 'console.log(JSON.stringify({jsonrpc:"2.0",method:"fixture",params:{cwd:process.cwd(),marker:process.env.IMPORT_MARKER}}));setInterval(()=>{},1000)'],
    cwd: dir, env: { IMPORT_MARKER: "fixture-only" },
  });
  try {
    const message = new Promise<any>((resolve, reject) => { transport.onmessage = resolve; transport.onerror = reject; });
    await transport.start();
    const result = await message;
    expect(await realpath(result.params.cwd)).toBe(await realpath(dir));
    expect(result.params.marker).toBe("fixture-only");
  } finally { await transport.close(); await rm(dir, { recursive: true, force: true }); }
});
