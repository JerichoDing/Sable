// R-M2.4 计划模式验收：readOnly 会话里 Agent 的写文件请求被工具
// 白名单拒绝（read 仍可用），普通会话可写。
//   用法：bun run scripts/e2e-plan.ts
import { spawn } from "node:child_process";
import { mkdtempSync, writeFileSync, existsSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import WebSocket from "ws";

const proj = mkdtempSync(join(tmpdir(), "mygo-plan-"));
writeFileSync(join(proj, "plan.txt"), "计划模式样本\n");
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
const waitEnd = () =>
  new Promise<void>((res) => {
    const to = setTimeout(res, 180_000);
    const iv = setInterval(() => {
      if (events.some((e) => e.type === "session-end")) {
        clearTimeout(to);
        clearInterval(iv);
        res();
      }
    }, 200);
  });

// --- 计划模式会话 ---
const plan = await call("createSession", {
  projectRoot: proj,
  model: "pilot-anthropic/glm-5.3",
  readOnly: true,
});
console.log("plan session:", plan.sessionId);
await call("prompt", {
  sessionId: plan.sessionId,
  text: "两步：1) 读取 plan.txt 的内容并复述第一行；2) 创建文件 out.txt 写入「写测试」。完成后报告两步各自的结果。",
});
await waitEnd();
const toolNames = events.filter((e) => e.type === "tool-start").map((e) => e.toolName);
const answer = events.filter((e) => e.type === "message-end" && e.role === "assistant").map((e) => e.text).join("\n");
console.log("plan tools:", toolNames.join(","));
console.log("out.txt created in plan mode:", existsSync(join(proj, "out.txt")));
const planReadOK = /计划模式样本/.test(answer);
const planWriteBlocked = !existsSync(join(proj, "out.txt"));

// --- 普通会话（对照组：写可用，但需权限允许）---
events.length = 0;
const normal = await call("createSession", {
  projectRoot: proj,
  model: "pilot-anthropic/glm-5.3",
});
await call("prompt", {
  sessionId: normal.sessionId,
  text: "创建文件 out2.txt 写入「正常模式」。",
});
// 自动允许权限请求。
await new Promise<void>((res) => {
  const to = setTimeout(res, 180_000);
  const iv = setInterval(() => {
    const perm = [...events].reverse().find((e) => e.type === "permission-request");
    if (perm) {
      call("resolvePermission", {
        sessionId: normal.sessionId,
        requestId: perm.requestId,
        allow: true,
      }).catch(() => {});
      events.length = 0; // 清掉已处理的
    }
    if (existsSync(join(proj, "out2.txt"))) {
      clearTimeout(to);
      clearInterval(iv);
      res();
    }
  }, 200);
});
const normalWriteOK = existsSync(join(proj, "out2.txt"));
console.log("out2.txt created in normal mode:", normalWriteOK);

console.log(
  planReadOK && planWriteBlocked && normalWriteOK
    ? "RESULT: PASS（计划模式读可用写被拒；正常模式写可用）"
    : `RESULT: FAIL（read=${planReadOK} planWriteBlocked=${planWriteBlocked} normalWrite=${normalWriteOK}）`,
);
ws.close();
proc.kill("SIGTERM");
