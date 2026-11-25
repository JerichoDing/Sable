// PP-02 AskUser e2e：Agent 主动发起结构化提问 → question-request 事件
// → resolveQuestion 提交选择 → Agent 基于选择继续输出；abort 场景验证
// 挂起提问被清理（resolveQuestion 报 unknown question）。
// 前置：可用模型渠道（当前本机 deepseek key 失效，渠道恢复后跑：
//   cd sidecar && bun run scripts/e2e-askuser.ts）。
import { spawn } from "node:child_process";
import { mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import WebSocket from "ws";

const proj = mkdtempSync(join(tmpdir(), "mygo-ask-"));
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

async function waitTurnEnd(from: number): Promise<void> {
  await new Promise<void>((res) => {
    const to = setTimeout(res, 180_000);
    const iv = setInterval(() => {
      const rest = events.slice(from);
      if (rest.some((e) => e.type === "agent-end" && !e.willRetry) || rest.some((e) => e.type === "session-end")) {
        clearTimeout(to); clearInterval(iv); res();
      }
    }, 200);
  });
}

// ── 场景 1：问 → 答 → 继续 ─────────────────────────────────────────
const s1 = await call("createSession", { projectRoot: proj, model: "pilot-anthropic/glm-5.3" });
const mark1 = events.length;
await call("prompt", {
  sessionId: s1.sessionId,
  text: "请用 ask_user 工具问我一道单选题：问题「想吃什么水果？」，选项 A=苹果（描述：甜脆）、B=香蕉（描述：软糯）。等我选择后，用一句话复述我选的水果。",
});
// 等 question-request（挂起），然后提交选择 A。
let q1: any = null;
{
  const deadline = Date.now() + 120_000;
  while (Date.now() < deadline && !q1) {
    q1 = events.slice(mark1).find((e) => e.type === "question-request");
    if (!q1) await new Promise((r) => setTimeout(r, 200));
  }
}
const gotQuestion = !!q1 && q1.questions?.[0]?.options?.some((o: any) => o.label === "苹果");
if (gotQuestion) {
  await call("resolveQuestion", { sessionId: s1.sessionId, questionId: q1.questionId, answers: { "想吃什么水果？": "苹果" } });
}
await waitTurnEnd(mark1);
const answer1 = events
  .slice(mark1)
  .filter((e) => e.type === "message-end" && e.role === "assistant")
  .map((e) => e.text)
  .join("\n");
const roundtrip = gotQuestion && answer1.includes("苹果");
console.log("S1: question-request received:", gotQuestion);
console.log("S1: answer reflects choice:", answer1.includes("苹果"));
console.log("S1: roundtrip:", roundtrip);

// ── 场景 2：abort 清理挂起提问 ─────────────────────────────────────
const s2 = await call("createSession", { projectRoot: proj, model: "pilot-anthropic/glm-5.3" });
const mark2 = events.length;
await call("prompt", {
  sessionId: s2.sessionId,
  text: "请用 ask_user 工具问我一道单选题：问题「继续吗？」，选项 是/否。",
});
let q2: any = null;
{
  const deadline = Date.now() + 120_000;
  while (Date.now() < deadline && !q2) {
    q2 = events.slice(mark2).find((e) => e.type === "question-request");
    if (!q2) await new Promise((r) => setTimeout(r, 200));
  }
}
let flushCleaned = false;
if (q2) {
  await call("abort", { sessionId: s2.sessionId });
  await new Promise((r) => setTimeout(r, 1500));
  try {
    await call("resolveQuestion", { sessionId: s2.sessionId, questionId: q2.questionId, answers: { 继续吗？: "是" } });
  } catch {
    flushCleaned = true; // unknown question = 已清理
  }
}
console.log("S2: pending cleaned after abort:", flushCleaned);
const pass = roundtrip && flushCleaned;
console.log(pass ? "RESULT: PASS" : "RESULT: FAIL");
ws.close();
proc.kill("SIGTERM");
process.exit(pass ? 0 : 1);
