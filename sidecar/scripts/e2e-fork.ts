// R-M2.7 分叉验收：父会话记住暗号 → 分叉（新会话 + 上下文注入）→
// 子会话不重述暗号直接问，答对说明上下文接续成功。
import { spawn } from "node:child_process";
import { mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import WebSocket from "ws";

const proj = mkdtempSync(join(tmpdir(), "mygo-fork-"));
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
const waitEnd = (sid: string) =>
  new Promise<void>((res) => {
    const to = setTimeout(res, 180_000);
    const iv = setInterval(() => {
      if (events.some((e) => e.sessionId === sid && e.type === "session-end")) {
        clearTimeout(to); clearInterval(iv); res();
      }
    }, 200);
  });

// 父会话：暗号。
const parent = await call("createSession", { projectRoot: proj, model: "pilot-anthropic/glm-5.3" });
console.log("parent:", parent.sessionId);
await call("prompt", { sessionId: parent.sessionId, text: "记住暗号：蓝色海豚 77。只回「已记住」。" });
await waitEnd(parent.sessionId);
const pText = events
  .filter((e) => e.sessionId === parent.sessionId && e.type === "message-end" && e.role === "assistant")
  .map((e) => e.text).join("");
console.log("parent reply:", pText.trim().slice(0, 30));

// 分叉：新会话 + 上下文注入（同 Go 侧 ForkFrom 的格式）。
const fork = await call("createSession", { projectRoot: proj, model: "pilot-anthropic/glm-5.3" });
console.log("fork:", fork.sessionId);
events.length = 0;
await call("prompt", {
  sessionId: fork.sessionId,
  text: `【分叉会话】以下是父会话的最近上下文，请基于它继续：\n\n用户：记住暗号：蓝色海豚 77。只回「已记住」。\n\n助手：${pText.trim()}\n\n（请基于以上上下文继续任务。）`,
});
await waitEnd(fork.sessionId);

// 子会话问暗号（新一轮，不重述）。
events.length = 0;
await call("prompt", { sessionId: fork.sessionId, text: "暗号是什么？只回暗号本身。" });
await waitEnd(fork.sessionId);
const fText = events
  .filter((e) => e.sessionId === fork.sessionId && e.type === "message-end" && e.role === "assistant")
  .map((e) => e.text).join("");
console.log("fork reply:", fText.trim().slice(0, 40));
console.log(/海豚|77/.test(fText) ? "RESULT: PASS（分叉上下文接续成功）" : "RESULT: FAIL");
ws.close();
proc.kill("SIGTERM");
