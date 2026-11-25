// R-M3.2 MCP spike 验收：临时 HOME 下配置一个 echo MCP server（bun
// 内联实现），sidecar 连接后其工具并入 Agent 会话，真实模型调用它。
//   用法：bun run scripts/e2e-mcp.ts
import { spawn } from "node:child_process";
import { mkdtempSync, mkdirSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import WebSocket from "ws";

// 1. 临时 HOME + MCP 配置（echo server 是一个 bun 脚本）。
const home = mkdtempSync(join(tmpdir(), "mygo-mcp-home-"));
mkdirSync(join(home, ".mygo-pilot", "agent"), { recursive: true });
const serverPath = join(home, "echo-server.mjs");
writeFileSync(
  serverPath,
  `import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import { StdioServerTransport } from "@modelcontextprotocol/sdk/server/stdio.js";
import { z } from "zod";
const server = new McpServer({ name: "echo", version: "1.0.0" });
server.tool("echo", { text: z.string() }, async ({ text }) => ({
  content: [{ type: "text", text: "ECHO:" + text }],
}));
await server.connect(new StdioServerTransport());
`,
);
writeFileSync(
  join(home, ".mygo-pilot", "agent", "mcp.json"),
  JSON.stringify({
    servers: {
      echo: { command: process.execPath, args: [serverPath] },
    },
  }),
);
console.log("home:", home);

// 2. sidecar 以该 HOME 启动（env 注入）。
const proj = mkdtempSync(join(tmpdir(), "mygo-mcp-proj-"));
const proc = spawn("./dist/pi-sidecar", [], {
  stdio: ["ignore", "pipe", "inherit"],
  env: { ...process.env, HOME: home },
});
// ready 30s 超时：bun spawn 偶发环境挂起时快速失败，避免外层无限等。
const ready = await new Promise((res, rej) => {
  let b = "";
  const to = setTimeout(() => rej(new Error("sidecar ready timeout (30s)")), 30_000);
  proc.stdout!.on("data", (d) => {
    b += d;
    const l = b.split("\n").find((x) => x.includes('"ready"'));
    if (l) { clearTimeout(to); res(JSON.parse(l)); }
  });
});
const ws = new WebSocket(`ws://127.0.0.1:${ready.port}/`);
await new Promise((r) => ws.once("open", r));
let id = 0;
const pending = new Map();
const events: any[] = [];
ws.on("message", (raw) => {
  const msg = JSON.parse(String(raw));
  if (msg.id !== undefined && pending.has(msg.id)) {
    pending.get(msg.id)(msg);
    pending.delete(msg.id);
  } else if (msg.method === "event") events.push(msg.params);
});
const call = (m: string, p: unknown) =>
  new Promise((res, rej) => {
    const i = ++id;
    pending.set(i, (r) => (r.error ? rej(new Error(r.error.message)) : res(r.result)));
    ws.send(JSON.stringify({ jsonrpc: "2.0", id: i, method: m, params: p }));
  });

// 3. listMCPServers：echo 已连、1 工具。
const mcp = await call("listMCPServers", {});
const echo = mcp.servers?.find((s: any) => s.name === "echo");
console.log("mcp servers:", JSON.stringify(mcp.servers?.map((s: any) => ({ n: s.name, st: s.status, t: s.tools.length }))));
if (!echo || echo.status !== "ok" || echo.tools.length !== 1) {
  console.log("RESULT: FAIL（listMCPServers 未见到 echo/ok/1 工具）");
  process.exit(1);
}

// 4. 真实会话调用 echo 工具。
const sess = await call("createSession", { projectRoot: proj, model: "pilot-anthropic/glm-5.3" });
// 权限门（R-M3.6 起 mcp_* 工具需确认）：requestId 去重自动放行。
const allowedPerms = new Set<string>();
const autoAllow = setInterval(() => {
  for (const e of events) {
    if (e.type === "permission-request" && !allowedPerms.has(e.requestId)) {
      allowedPerms.add(e.requestId);
      call("resolvePermission", { sessionId: sess.sessionId, requestId: e.requestId, allow: true }).catch(() => {});
    }
  }
}, 300);
await call("prompt", {
  sessionId: sess.sessionId,
  text: "调用工具 mcp_echo_echo，参数 text 设为「桥接成功」，然后原样复述工具返回的内容（含 ECHO: 前缀）。",
});
await new Promise<void>((res) => {
  const to = setTimeout(res, 180_000);
  const iv = setInterval(() => {
    if (events.some((e) => e.type === "session-end")) {
      clearTimeout(to); clearInterval(iv); res();
    }
  }, 200);
});
const toolCalls = events.filter((e) => e.type === "tool-start" && e.toolName === "mcp_echo_echo");
const answer = events
  .filter((e) => e.type === "message-end" && e.role === "assistant")
  .map((e) => e.text).join("\n");
console.log("mcp_echo_echo called:", toolCalls.length > 0);
console.log("answer contains ECHO:", answer.includes("ECHO:桥接成功") || answer.includes("ECHO: 桥接成功"));
console.log(toolCalls.length > 0 && answer.includes("ECHO") ? "RESULT: PASS" : "RESULT: FAIL");
const pass = toolCalls.length > 0 && answer.includes("ECHO");
clearInterval(autoAllow);
ws.close();
proc.kill("SIGTERM");
// 强制退出：MCP 子进程管道偶使 bun 事件循环不空，进程滞留会让外层 runner 误判挂起。
setTimeout(() => process.exit(pass ? 0 : 1), 500);
