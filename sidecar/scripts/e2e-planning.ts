// PP-03 e2e：对话建清单 → 提醒落盘 → ack 闭环（真实链路，需可用渠道）。
// 场景：prompt 让 Agent 用 planning_create_todo + planning_create_reminder
// 建「检查构建」清单与 2 分钟后提醒 → RPC 断言落盘 → ackReminder →
// planning_list_reminders 确认状态。
// 渠道恢复后：cd sidecar && bun run scripts/e2e-planning.ts
import { spawn } from "node:child_process";
import { mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import WebSocket from "ws";

const proj = mkdtempSync(join(tmpdir(), "mygo-plan-"));
const planningRoot = mkdtempSync(join(tmpdir(), "mygo-planroot-"));
const proc = spawn("./dist/pi-sidecar", [], {
  stdio: ["ignore", "pipe", "inherit"],
  env: { ...process.env, PILOT_PLANNING_ROOT: planningRoot },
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

const s = await call("createSession", { projectRoot: proj, model: "pilot-anthropic/glm-5.3" });
const mark = events.length;
await call("prompt", {
  sessionId: s.sessionId,
  text: "用规划工具帮我安排：1) 创建清单项「跑回归构建」（planning_create_todo）；2) 为它创建 2 分钟后的提醒（planning_create_reminder，triggerAt 用未来的具体时间戳）。完成后简短确认。",
});
await new Promise<void>((res) => {
  const to = setTimeout(res, 180_000);
  const iv = setInterval(() => {
    const rest = events.slice(mark);
    if (rest.some((e) => e.type === "agent-end" && !e.willRetry) || rest.some((e) => e.type === "session-end")) {
      clearTimeout(to); clearInterval(iv); res();
    }
  }, 200);
});
const turn = events.slice(mark);
const toolUsed = (n: string) => turn.some((e) => e.type === "tool-start" && e.toolName === n);
const createdTodo = toolUsed("planning_create_todo");
const createdRem = toolUsed("planning_create_reminder");

// RPC 侧断言：数据落盘、提醒可 ack。
const todos = (await call("listTodos", {})) as { todos: any[] };
const todoOk = todos.todos.some((t) => t.title.includes("回归构建"));
const rems = (await call("listReminders", {})) as { reminders: any[] };
let ackOk = false;
if (rems.reminders.length > 0) {
  await call("ackReminder", { id: rems.reminders[0].id });
  const after = (await call("listReminders", {})) as { reminders: any[] };
  ackOk = after.reminders[0].acked === true;
}

console.log("agent created todo:", createdTodo && todoOk);
console.log("agent created reminder:", createdRem && rems.reminders.length > 0);
console.log("ack roundtrip:", ackOk);
const pass = createdTodo && todoOk && createdRem && rems.reminders.length > 0 && ackOk;
console.log(pass ? "RESULT: PASS" : "RESULT: FAIL");
ws.close();
proc.kill("SIGTERM");
process.exit(pass ? 0 : 1);
