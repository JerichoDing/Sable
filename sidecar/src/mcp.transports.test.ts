// MCP http/sse 传输测试（PP-10 Task 2）：本地起 StreamableHTTP MCP
// server（bun 原生 http + SDK server 端）→ 桥 connect → listTools。
import { expect, test } from "bun:test";
import { createServer } from "node:http";
import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import { WebStandardStreamableHTTPServerTransport } from "@modelcontextprotocol/sdk/server/webStandardStreamableHttp.js";
import { SSEServerTransport } from "@modelcontextprotocol/sdk/server/sse.js";
import { z } from "zod";
import { MCPBridge } from "./mcp";

/** 起一个 stateless StreamableHTTP MCP server（Bun.serve 原生
 * Request/Response 签名——node:http 兼容层在 notification 空 body
 * 场景 500，见 webStandardStreamableHttp 的 bun 注释）。 */
async function startHttpServer(): Promise<{ url: string; close: () => void }> {
  // stateless 模式：每请求新建 McpServer + transport（SDK 双约束——
  // transport 不可复用；McpServer 也不可连第二个 transport）。
  const newServer = () => {
    const mcp = new McpServer({ name: "test-http", version: "1.0" });
    mcp.tool("echo_http", { text: z.string() }, async ({ text }) => ({
      content: [{ type: "text", text: `http:${text}` }],
    }));
    return mcp;
  };
  const server = Bun.serve({
    port: 0,
    fetch: async (req) => {
      const mcp = newServer();
      const t = new WebStandardStreamableHTTPServerTransport({ sessionIdGenerator: undefined });
      await mcp.connect(t);
      return t.handleRequest(req);
    },
  });
  return {
    url: `http://${server.hostname}:${server.port}/mcp`,
    close: () => server.stop(true),
  };
}

/** 起一个 legacy SSE MCP server。 */
async function startSSEServer(): Promise<{ url: string; close: () => void }> {
  const mcp = new McpServer({ name: "test-sse", version: "1.0" });
  mcp.tool("echo_sse", {}, async () => ({ content: [{ type: "text", text: "sse-ok" }] }));
  let transport: SSEServerTransport | null = null;
  const server = createServer(async (req, res) => {
    if (req.url === "/sse") {
      transport = new SSEServerTransport("/msg", res as never);
      await mcp.connect(transport);
    } else if ((req.url ?? "").startsWith("/msg") && transport) {
      const chunks: Buffer[] = [];
      for await (const ch of req) chunks.push(ch as Buffer);
      (transport as unknown as { handlePostMessage: (r: unknown, q: unknown, b: unknown) => Promise<void> })
        .handlePostMessage(req, res, JSON.parse(Buffer.concat(chunks).toString("utf8") || "{}"));
    }
  });
  await new Promise<void>((r) => server.listen(0, "127.0.0.1", r));
  const addr = server.address() as { port: number };
  return {
    url: `http://127.0.0.1:${addr.port}/sse`,
    close: () => { server.close(); transport?.close(); },
  };
}

test("http 传输：真实握手并列出工具", async () => {
  const srv = await startHttpServer();
  const bridge = new MCPBridge([{ name: "test-http", type: "http", url: srv.url }]);
  try {
    await bridge.ensure();
    const list = bridge.asCustomTools();
    expect(list.some((t) => (t as { name: string }).name.includes("echo_http"))).toBe(true);
  } finally {
    await bridge.close();
    srv.close();
  }
}, 20_000);

test("sse 传输（legacy）：握手列工具", async () => {
  const srv = await startSSEServer();
  const bridge = new MCPBridge([{ name: "test-sse", type: "sse", url: srv.url }]);
  try {
    await bridge.ensure();
    const list = bridge.asCustomTools();
    expect(list.some((t) => (t as { name: string }).name.includes("echo_sse"))).toBe(true);
  } finally {
    await bridge.close();
    srv.close();
  }
}, 20_000);

test("stdio 旧配置回归：无 type 仍走 stdio", async () => {
  // stdio 测试沿用现有 mcp 测试模式（echo 脚本）——这里只验 transport
  // 工厂选择逻辑：无 type 配置不产生 http/sse transport（命令缺失即报
  // connect error 而非 URL 错误）。
  const bridge = new MCPBridge([{ name: "broken", command: "/nonexistent-cmd-xyz" }]);
  try {
    await expect(bridge.ensure()).rejects.toThrow("Assigned MCP unavailable: broken");
    expect(bridge.asCustomTools()).toHaveLength(0);
  } finally { await bridge.close(); }
}, 20_000);
