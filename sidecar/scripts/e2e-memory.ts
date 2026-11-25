// PP-01 跨会话记忆 e2e：会话 A 让 Agent 把一条偏好写进全局画像
// （memory_write），会话 B 冷启动问及该偏好，Agent 必须用记忆工具
// （memory_read/memory_search）取回并作答。PILOT_MEMORY_ROOT 指向
// 临时目录，不污染真实 ~/.mygo-pilot/memory。
import { spawn } from "node:child_process";
import { mkdtempSync, readFileSync, existsSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import WebSocket from "ws";

const proj = mkdtempSync(join(tmpdir(), "mygo-mem-"));
const memRoot = mkdtempSync(join(tmpdir(), "mygo-memroot-"));
const proc = spawn("./dist/pi-sidecar", [], {
  stdio: ["ignore", "pipe", "inherit"],
  env: { ...process.env, PILOT_MEMORY_ROOT: memRoot },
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

async function runTurn(sessionId: string, text: string): Promise<void> {
  await call("prompt", { sessionId, text });
  await new Promise<void>((res) => {
    const to = setTimeout(res, 180_000);
    const iv = setInterval(() => {
      // 回合终态：agent-end（非 willRetry）。session-end 是会话关闭，
      // 不能用作回合完成信号。
      if (events.some((e) => e.type === "agent-end" && !e.willRetry)) {
        clearTimeout(to); clearInterval(iv); res();
      }
    }, 200);
  });
}

// 会话 A：写入稳定偏好。
const markEvents: any[] = [];
const a = await call("createSession", { projectRoot: proj, model: "pilot-anthropic/glm-5.3" });
{
  const before = events.length;
  await runTurn(a.sessionId, "请用 memory_write 工具把这条稳定偏好记进全局画像（appendLine）：用户在深色环境下工作，界面偏好深色主题。只记录这一条，然后简短确认。");
  markEvents.push(...events.slice(before));
}
const aTurn = markEvents;
const writeUsed = aTurn.some((e) => e.type === "tool-start" && e.toolName === "memory_write");
const profilePath = join(memRoot, "user_profile.md");
const fileHas = existsSync(profilePath) && readFileSync(profilePath, "utf8").includes("深色");

// 会话 B：冷启动检索。
const b = await call("createSession", { projectRoot: proj, model: "pilot-anthropic/glm-5.3" });
const bStart = events.length;
await runTurn(b.sessionId, "我的界面主题偏好是什么？请先用记忆工具查全局画像再回答。");
const bTurn = events.slice(bStart);
const memToolUsed = bTurn.some(
  (e) => e.type === "tool-start" && (e.toolName === "memory_read" || e.toolName === "memory_search"),
);
const answer = bTurn.filter((e) => e.type === "message-end" && e.role === "assistant").map((e) => e.text).join("\n");
const answerOk = answer.includes("深色");

console.log("A: memory_write used:", writeUsed);
console.log("A: profile file contains preference:", fileHas);
console.log("B: memory tool used:", memToolUsed);
console.log("B: answer mentions dark:", answerOk);
const pass = writeUsed && fileHas && memToolUsed && answerOk;
console.log(pass ? "RESULT: PASS" : "RESULT: FAIL");
ws.close();
proc.kill("SIGTERM");
process.exit(pass ? 0 : 1);
