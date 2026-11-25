// R-M3.4 MCP 配置写侧验收：setMCPConfig（新增/disabled）→ 热重载 →
// listMCPServers 反映（ok/disabled 状态与配置读回）。
import { spawn } from "node:child_process";
import { mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import WebSocket from "ws";

const home = mkdtempSync(join(tmpdir(), "mygo-mcpcfg-home-"));
const proc = spawn("./dist/pi-sidecar", [], {
  stdio: ["ignore", "pipe", "inherit"],
  env: { ...process.env, HOME: home },
});
const ready = await new Promise((res) => {
  let b = "";
  proc.stdout!.on("data", (d) => {
    b += d;
    const l = b.split("\n").find((x) => x.includes('"ready"'));
    if (l) res(JSON.parse(l));
  });
});
const ws = new WebSocket(`ws://127.0.0.1:${ready.port}/`);
await new Promise((r) => ws.once("open", r));
let id = 0;
const pending = new Map();
ws.on("message", (raw) => {
  const msg = JSON.parse(String(raw));
  if (msg.id !== undefined && pending.has(msg.id)) {
    pending.get(msg.id)(msg);
    pending.delete(msg.id);
  }
});
const call = (m: string, p: unknown) =>
  new Promise((res, rej) => {
    const i = ++id;
    pending.set(i, (r) => (r.error ? rej(new Error(r.error.message)) : res(r.result)));
    ws.send(JSON.stringify({ jsonrpc: "2.0", id: i, method: m, params: p }));
  });

// 1. 初始空。
let list = await call("listMCPServers", {});
console.log("initial:", list.servers.length);

// 2. 新增（用不存在的命令验证 error 降级 + 配置读回）。
const echoServer = join(home, "echo-server.mjs");
const { writeFileSync } = await import("node:fs");
writeFileSync(echoServer, `import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import { StdioServerTransport } from "@modelcontextprotocol/sdk/server/stdio.js";
import { z } from "zod";
const server = new McpServer({ name: "echo", version: "1" });
server.tool("ping", {}, async () => ({ content: [{ type: "text", text: "pong" }] }));
await server.connect(new StdioServerTransport());
`);
list = await call("setMCPConfig", {
  servers: [
    { name: "echo", command: process.execPath, args: [echoServer] },
    { name: "bad", command: "/nonexistent-cmd-xyz" },
  ],
});
const by = Object.fromEntries(list.servers.map((s: any) => [s.name, s]));
console.log("after set: echo=", by.echo?.status, "bad=", by.bad?.status, "(bad 配置读回 command:", by.bad?.config?.command + ")");
const echoOK = by.echo?.status === "ok" && by.echo?.tools?.[0]?.name === "ping";
const badKept = by.bad?.status === "error" && by.bad?.config?.command === "/nonexistent-cmd-xyz";

// 3. 禁用 echo → disabled + 不连接。
list = await call("setMCPConfig", {
  servers: [
    { name: "echo", command: process.execPath, args: [echoServer], disabled: true },
  ],
});
const echo2 = list.servers.find((s: any) => s.name === "echo");
console.log("disabled echo:", echo2?.status, "tools:", echo2?.tools?.length);
const disabledOK = echo2?.status === "disabled" && echo2?.tools?.length === 0;

// 4. 恢复启用 → ok + 工具回来。
list = await call("setMCPConfig", {
  servers: [{ name: "echo", command: process.execPath, args: [echoServer] }],
});
const echo3 = list.servers.find((s: any) => s.name === "echo");
console.log("re-enabled echo:", echo3?.status, echo3?.tools?.[0]?.name);
const reenabledOK = echo3?.status === "ok" && echo3?.tools?.[0]?.name === "ping";

console.log(echoOK && badKept && disabledOK && reenabledOK ? "RESULT: PASS" : `RESULT: FAIL (${echoOK}/${badKept}/${disabledOK}/${reenabledOK})`);
ws.close();
proc.kill("SIGTERM");
