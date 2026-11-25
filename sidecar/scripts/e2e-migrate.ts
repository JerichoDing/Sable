// R-M4.1 迁移端到端：模拟旧会话（临时 HOME）→ importSession →
// listSessions 可见 → createSession(sessionId) 恢复 → 历史回放完整。
import { spawn } from "node:child_process";
import { mkdtempSync, mkdirSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import WebSocket from "ws";

const home = mkdtempSync(join(tmpdir(), "mygo-mig-home-"));
const proj = mkdtempSync(join(tmpdir(), "mygo-mig-proj-"));
mkdirSync(join(home, ".mygo-pilot", "agent-sessions"), { recursive: true });
writeFileSync(
  join(home, ".mygo-pilot", "agent-sessions", "old1.jsonl"),
  `{"type":"user","message":{"content":[{"type":"text","text":"旧会话的问题：架构是什么"}]}}
{"type":"assistant","message":{"content":[{"type":"text","text":"架构是 Go 原生 UI + Pi sidecar"}]}}
`,
);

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

// 1. 导入前：列表空。
let list = await call("listSessions", { projectRoot: proj });
console.log("before:", list.sessions.length);

// 2. 导入。
const imp = await call("importSession", {
  projectRoot: proj,
  messages: [
    { role: "user", text: "旧会话的问题：架构是什么" },
    { role: "assistant", text: "架构是 Go 原生 UI + Pi sidecar" },
  ],
});
console.log("imported:", imp.sessionId);

// 3. 列表可见（首消息预览）。
list = await call("listSessions", { projectRoot: proj });
const hit = list.sessions.find((s: any) => s.id === imp.sessionId);
console.log("listed:", !!hit, "firstMessage:", hit?.firstMessage?.slice(0, 20));
if (!hit) {
  console.log("RESULT: FAIL（导入后列表不可见）");
  process.exit(1);
}

// 4. 恢复并收历史回放。
events.length = 0;
const resumed = await call("createSession", { projectRoot: proj, sessionId: imp.sessionId });
await new Promise((r) => setTimeout(r, 800));
const userEnd = events.find((e) => e.type === "message-end" && e.role === "user");
const assistantEnd = events.find((e) => e.type === "message-end" && e.role === "assistant");
console.log("replay user:", userEnd?.text?.slice(0, 20));
console.log("replay assistant:", assistantEnd?.text?.slice(0, 30));
console.log(
  userEnd?.text?.includes("架构是什么") && assistantEnd?.text?.includes("Pi sidecar")
    ? "RESULT: PASS（导入→列表→恢复回放全链路）"
    : "RESULT: FAIL",
);
ws.close();
proc.kill("SIGTERM");
