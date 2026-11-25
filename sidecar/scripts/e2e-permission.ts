// R-M2.1 权限确认验收：真实 Agent 跑写文件任务，工具执行前收到
// permission-request；第一轮「阻止」工具不执行，第二轮「允许」执行。
//   用法：bun run scripts/e2e-permission.ts
import { spawn } from "node:child_process";
import { mkdtempSync, existsSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import WebSocket from "ws";

const proj = mkdtempSync(join(tmpdir(), "mygo-perm-"));
console.log("project:", proj);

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
  } else if (msg.method === "event") {
    events.push(msg.params);
  }
});
const call = (method: string, params: unknown) =>
  new Promise((res, rej) => {
    const i = ++id;
    pending.set(i, (r) => (r.error ? rej(new Error(r.error.message)) : res(r.result)));
    ws.send(JSON.stringify({ jsonrpc: "2.0", id: i, method, params }));
  });

const waitPermOrEnd = () =>
  new Promise<any>((res) => {
    const to = setTimeout(() => res({ type: "timeout" }), 180_000);
    const iv = setInterval(() => {
      const perm = [...events].reverse().find((e) => e.type === "permission-request");
      const end = [...events].reverse().find((e) => e.type === "session-end");
      if (perm) {
        clearTimeout(to);
        clearInterval(iv);
        res(perm);
      } else if (end) {
        clearTimeout(to);
        clearInterval(iv);
        res(end);
      }
    }, 150);
  });

const sess = await call("createSession", { projectRoot: proj, model: "pilot-anthropic/glm-5.3" });
console.log("session:", sess.sessionId);
const target = join(proj, "perm-test.txt");

// --- 第一轮：阻止 ---
await call("prompt", {
  sessionId: sess.sessionId,
  text: `创建文件 ${target}，内容为「权限测试」。如果创建被阻止，直接说明被阻止即可，不要重试。`,
});
const perm1 = await waitPermOrEnd();
if (perm1.type !== "permission-request") {
  console.log("RESULT: FAIL（未收到 permission-request）", perm1.type);
  process.exit(1);
}
console.log(`permission-request: tool=${perm1.toolName} id=${perm1.requestId}`);
await call("resolvePermission", {
  sessionId: sess.sessionId,
  requestId: perm1.requestId,
  allow: false,
  reason: "用户阻止了此次工具调用",
});
// 等回合结束。
await new Promise<void>((res) => {
  const to = setTimeout(res, 180_000);
  const iv = setInterval(() => {
    if (events.some((e) => e.type === "session-end")) {
      clearTimeout(to);
      clearInterval(iv);
      res();
    }
  }, 200);
});
const blocked = !existsSync(target);
console.log("blocked path: 文件未创建 =", blocked);

// --- 第二轮：允许（新 prompt）---
events.length = 0;
await call("prompt", {
  sessionId: sess.sessionId,
  text: `现在请创建文件 ${target}，内容为「权限测试」。`,
});
const perm2 = await waitPermOrEnd();
if (perm2.type === "permission-request") {
  console.log(`permission-request: tool=${perm2.toolName}`);
  await call("resolvePermission", {
    sessionId: sess.sessionId,
    requestId: perm2.requestId,
    allow: true,
  });
  await new Promise<void>((res) => {
    const to = setTimeout(res, 180_000);
    const iv = setInterval(() => {
      if (events.some((e) => e.type === "session-end")) {
        clearTimeout(to);
        clearInterval(iv);
        res();
      }
    }, 200);
  });
}
const allowed = existsSync(target);
console.log("allowed path: 文件已创建 =", allowed);
console.log(blocked && allowed ? "RESULT: PASS" : "RESULT: FAIL");
ws.close();
proc.kill("SIGTERM");
