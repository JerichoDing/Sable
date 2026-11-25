// R-M0.2 端到端验收脚本：经 WebSocket 驱动 sidecar 的真实 Pi 会话，
// 完成「读文件 → 改文件 → 汇报」多轮工具调用任务。
//   用法：bun run scripts/e2e-poc.ts [sidecar二进制]
// 混合模式：sidecar 由外层 bash 启动（PI_SIDECAR_PORT env 指定端口），
// 本脚本只做 WebSocket 客户端——绕开 bun spawn 大二进制的环境级挂起。
import { mkdtempSync, writeFileSync, readFileSync, existsSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import WebSocket from "ws";

const proj = mkdtempSync(join(tmpdir(), "mygo-poc-"));
writeFileSync(
  join(proj, "notes.txt"),
  "MyGo Pilot R-M0.2 PoC\n第一行：架构 Go 原生 UI + Pi sidecar\n第二行：协议 JSON-RPC over WebSocket\n",
);
console.log("project dir:", proj);

// 1. 启动 sidecar，读 READY 行
const port = Number(process.env.PI_SIDECAR_PORT);
if (!port) {
  console.error("用法：PI_SIDECAR_PORT=<port> bun run scripts/e2e-poc.ts");
  process.exit(1);
}
const ready = { port };

// 2. WebSocket 连接
const ws = new WebSocket(`ws://127.0.0.1:${ready.port}/`);
await new Promise((r) => ws.once("open", r));
const events: any[] = [];
let rpcId = 0;
const pending = new Map();
ws.on("message", (raw) => {
  const msg = JSON.parse(String(raw));
  if (msg.id !== undefined && pending.has(msg.id)) {
    pending.get(msg.id)(msg);
    pending.delete(msg.id);
  } else if (msg.method === "event") {
    events.push(msg.params);
  }
});
const call = (method: string, params: unknown) =>
  new Promise((resolve, reject) => {
    const id = ++rpcId;
    pending.set(id, (res) => (res.error ? reject(new Error(res.error.message)) : resolve(res.result)));
    ws.send(JSON.stringify({ jsonrpc: "2.0", id, method, params }));
  });

try {
  const hello: any = await call("hello", {});
  console.log("hello:", hello);

  // 3. 真实任务：读 → 改 → 汇报（deepseek-flash 为本机 models-store 有效 id）
  const session: any = await call("createSession", { projectRoot: proj, model: "pilot-anthropic/glm-5.3" });
  console.log("session:", session.sessionId);
  console.log("--- prompting (real multi-turn tool use) ---");
  // 权限门（R-M2.1 起 write 需确认）：自动允许。
  const allowedPerms = new Set<string>();
  const autoAllow = setInterval(() => {
    for (const e of events) {
      if (e.type === "permission-request" && !allowedPerms.has(e.requestId)) {
        allowedPerms.add(e.requestId);
        call("resolvePermission", { sessionId: session.sessionId, requestId: e.requestId, allow: true }).catch(() => {});
      }
    }
  }, 300);
  await call("prompt", {
    sessionId: session.sessionId,
    text:
      "请完成三步：1) 读取当前目录下的 notes.txt；" +
      "2) 把它的内容原样写入新文件 notes2.txt（在文件末尾追加一行「第三行：R-M0.2 完成」）；" +
      "3) 汇报两个文件的内容差异。完成后简短总结。",
  });

  const end = await new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error("timeout waiting session-end")), 180_000);
    const check = setInterval(() => {
      if (events.some((e) => e.type === "session-end")) {
        clearTimeout(timer);
        clearInterval(check);
        resolve(null);
      }
    }, 200);
  });
  void end;

  // 4. 断言事件面与文件副作用
  const deltas = events.filter((e) => e.type === "message-delta");
  const tools = events.filter((e) => e.type === "tool-start");
  console.log(`events: ${events.length} (${deltas.length} deltas, ${tools.length} tool-calls)`);
  for (const t of tools) console.log(`  tool: ${t.toolName} ${String(t.toolInput).slice(0, 80)}`);

  const answer = deltas.map((e) => e.text).join("");
  console.log("--- answer (tail) ---");
  console.log(answer.slice(-600));

  const file2 = join(proj, "notes2.txt");
  const okFile = existsSync(file2) && readFileSync(file2, "utf8").includes("R-M0.2 完成");
  const okTools = tools.some((t) => /read/i.test(t.toolName)) && tools.length >= 2;
  const okAnswer = answer.length > 50;
  console.log("--- acceptance ---");
  console.log("notes2.txt written with marker:", okFile);
  console.log("multi-turn tool calls observed:", okTools, `(${tools.length} calls)`);
  console.log("final report text:", okAnswer, `(${answer.length} chars)`);
  console.log(okFile && okTools && okAnswer ? "RESULT: PASS" : "RESULT: FAIL");
  clearInterval(autoAllow);
} finally {
  ws.close();
}
