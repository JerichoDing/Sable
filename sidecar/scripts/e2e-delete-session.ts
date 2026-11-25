// IT-2 会话删除 e2e：echo 会话产生列表项 → deleteSession → listSessions
// 不再出现（临时 HOME 隔离，不动真实数据）。
import { spawn } from "node:child_process";
import { mkdtempSync, mkdirSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import WebSocket from "ws";

const home = mkdtempSync(join(tmpdir(), "mygo-del-home-"));
mkdirSync(join(home, ".mygo-pilot", "agent", "sessions"), { recursive: true });
const proj = mkdtempSync(join(tmpdir(), "mygo-del-proj-"));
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

// 1. 直接造一个会话文件（不经 SDK 写入路径——用 importSession 落盘）。
const imp = await call("importSession", {
  projectRoot: proj,
  messages: [{ role: "user", text: "待删除会话" }, { role: "assistant", text: "好的" }],
});
let list = await call("listSessions", { projectRoot: proj });
const before = list.sessions.some((s: any) => s.id === imp.sessionId);
console.log("listed before delete:", before);

// 2. 删除。
await call("deleteSession", { sessionId: imp.sessionId, projectRoot: proj });
list = await call("listSessions", { projectRoot: proj });
const after = !list.sessions.some((s: any) => s.id === imp.sessionId);
console.log("gone after delete:", after);
console.log(before && after ? "RESULT: PASS" : "RESULT: FAIL");
ws.close();
proc.kill("SIGTERM");
