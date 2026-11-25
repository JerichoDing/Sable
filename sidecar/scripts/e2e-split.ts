// R-M2.6 并排会话验收：单连接上两个会话并行 prompt，事件按
// sessionId 正确路由、互不串扰。
import { spawn } from "node:child_process";
import { mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import WebSocket from "ws";

const proj = mkdtempSync(join(tmpdir(), "mygo-split-"));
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

// 两个会话（echo 模式跑得快；语义相同——sessionId 路由）。
const s1 = await call("createSession", { projectRoot: proj });
const s2 = await call("createSession", { projectRoot: proj });
console.log("sessions:", s1.sessionId, s2.sessionId, "distinct:", s1.sessionId !== s2.sessionId);

// 并行 prompt。
await call("prompt", { sessionId: s1.sessionId, text: "左栏问题" });
await call("prompt", { sessionId: s2.sessionId, text: "右栏问题" });
await new Promise<void>((res) => {
  const to = setTimeout(res, 30_000);
  const iv = setInterval(() => {
    const e1 = events.some((e) => e.sessionId === s1.sessionId && e.type === "session-end");
    const e2 = events.some((e) => e.sessionId === s2.sessionId && e.type === "session-end");
    if (e1 && e2) { clearTimeout(to); clearInterval(iv); res(); }
  }, 100);
});

// 断言：各会话的 echo 回复只落在自己的 sessionId 下。
const d1 = events.filter((e) => e.sessionId === s1.sessionId && e.type === "message-delta").map((e) => e.text).join("");
const d2 = events.filter((e) => e.sessionId === s2.sessionId && e.type === "message-delta").map((e) => e.text).join("");
const cross = events.filter((e) => e.sessionId !== s1.sessionId && e.sessionId !== s2.sessionId).length;
console.log("left reply:", d1.slice(0, 30));
console.log("right reply:", d2.slice(0, 30));
console.log("cross-session events:", cross);
console.log(
  d1.includes("左栏问题") && d2.includes("右栏问题") && !d1.includes("右栏") && !d2.includes("左栏") && cross === 0
    ? "RESULT: PASS（双会话并行、事件路由正确）"
    : "RESULT: FAIL",
);
ws.close();
proc.kill("SIGTERM");
