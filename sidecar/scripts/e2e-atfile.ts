// IT-1 @ 文件引用 e2e：真实 Agent 读取 prompt 里 @ 引用的文件并复述
// 内容（@ 引用语义 = 路径原样进 prompt，Agent 用 read 工具读）。
import { spawn } from "node:child_process";
import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import WebSocket from "ws";

const proj = mkdtempSync(join(tmpdir(), "mygo-at-"));
writeFileSync(join(proj, "secret-note.md"), "@ 引用验证标记：飞驰的橙色海豚 915\n");
writeFileSync(join(proj, "docs"), ""); // 占位避免空目录判断（忽略）
const proc = spawn("./dist/pi-sidecar", [], { stdio: ["ignore", "pipe", "inherit"] });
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

const sess = await call("createSession", { projectRoot: proj, model: "pilot-anthropic/glm-5.3" });
// @ 引用 prompt（与 Go 端 applyCompletion 的产物一致）。
await call("prompt", {
  sessionId: sess.sessionId,
  text: "读取 @secret-note.md 文件，复述其中的验证标记原句（含数字）。",
});
await new Promise<void>((res) => {
  const to = setTimeout(res, 180_000);
  const iv = setInterval(() => {
    if (events.some((e) => e.type === "session-end")) {
      clearTimeout(to); clearInterval(iv); res();
    }
  }, 200);
});
const readCall = events.some((e) => e.type === "tool-start" && e.toolName === "read");
const answer = events.filter((e) => e.type === "message-end" && e.role === "assistant").map((e) => e.text).join("\n");
console.log("read tool used:", readCall);
console.log("answer contains mark:", answer.includes("橙色海豚") && /915/.test(answer));
console.log(readCall && answer.includes("橙色海豚") ? "RESULT: PASS" : "RESULT: FAIL");
ws.close();
proc.kill("SIGTERM");
