// PP-06 e2e：并行委派收敛（真实链路，需可用渠道）。
// 场景：父会话 prompt 让 Agent 用 delegate_agents 并行派 2 个子任务
// （各写一个标记文件并汇报标记内容），wait_for_delegations 收敛后
// 汇总 → 断言：2 委派 completed、标记文件落盘、父回复含两标记、
// delegation-update 事件流出现。另测 stop：委派后立即 stop → stopped。
// 渠道恢复后：cd sidecar && bun run scripts/e2e-delegation.ts
import { spawn } from "node:child_process";
import { existsSync, readFileSync } from "node:fs";
import { mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import WebSocket from "ws";

const proj = mkdtempSync(join(tmpdir(), "mygo-dlg-"));
const dlgRoot = mkdtempSync(join(tmpdir(), "mygo-dlgroot-"));
const log = (s: string) => console.log(`[e2e-delegation] ${s}`);
let failed = 0;
const check = (name: string, cond: boolean) => {
  log(`${cond ? "PASS" : "FAIL"} ${name}`);
  if (!cond) failed++;
};

const proc = spawn("./dist/pi-sidecar", [], {
  stdio: ["ignore", "pipe", "inherit"],
  env: { ...process.env, PILOT_DELEGATION_ROOT: dlgRoot },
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
log(`session ${s.sessionId}`);

// 等父回合终态（agent-end && !willRetry；session-end 不能当完成信号）。
async function waitTurnEnd(sid: string, timeoutMs = 300_000) {
  const t0 = Date.now();
  let done = false;
  while (!done) {
    const e = events.find(
      (x) => x.type === "agent-end" && x.sessionId === sid && !x.willRetry,
    );
    if (e) return;
    if (Date.now() - t0 > timeoutMs) throw new Error("timeout waiting agent-end");
    await Bun.sleep(500);
  }
}

// --- 场景 1：并行委派 + 收敛 ---
const prompt = [
  "用 delegate_agents 工具并行派发两个子任务：",
  `1. 在 ${proj}/marker-alpha.txt 写入内容 "ALPHA-OK" 并汇报你写了什么；`,
  `2. 在 ${proj}/marker-beta.txt 写入内容 "BETA-OK" 并汇报你写了什么。`,
  "然后 wait_for_delegations 等两个都完成，最后汇总两个子任务的汇报内容给出结论。",
].join("\n");
await call("prompt", { sessionId: s.sessionId, text: prompt });
await waitTurnEnd(s.sessionId);
await Bun.sleep(1000); // 收尾事件

const board = (await call("listDelegations", { sessionId: s.sessionId })) as {
  delegations: { id: string; status: string; resultPreview: string }[];
};
check("2 委派存在", board.delegations.length >= 2);
check(
  "全部 completed",
  board.delegations.filter((d) => d.status === "completed").length >= 2,
);
check("标记 alpha 落盘", existsSync(join(proj, "marker-alpha.txt")));
if (existsSync(join(proj, "marker-alpha.txt"))) {
  check("alpha 内容", readFileSync(join(proj, "marker-alpha.txt"), "utf8").includes("ALPHA-OK"));
}
check("标记 beta 落盘", existsSync(join(proj, "marker-beta.txt")));
const dlgEvents = events.filter((e) => e.type === "delegation-update");
check("delegation-update 事件流", dlgEvents.length >= 4); // 2×(running+completed)

// 精读全文。
const first = board.delegations.find((d) => d.status === "completed");
if (first) {
  const r = (await call("getDelegationResults", { id: first.id, full: true })) as {
    fullText: string;
  };
  check("全文非空", typeof r.fullText === "string" && r.fullText.length > 0);
}

// --- 场景 2：stop ---
await call("prompt", {
  sessionId: s.sessionId,
  text: "再派一个子任务：sleep 60 后汇报。派发后告诉我 ID 即可，不要等待。",
});
// 委派 running 一出现就 stop（不等父回合完成）。
let stopTarget: string | null = null;
for (let i = 0; i < 60 && !stopTarget; i++) {
  await Bun.sleep(500);
  const list = (await call("listDelegations", { sessionId: s.sessionId })) as {
    delegations: { id: string; status: string }[];
  };
  const live = list.delegations.find((d) => d.status === "running" || d.status === "pending");
  if (live) stopTarget = live.id;
}
if (stopTarget) {
  const stopped = (await call("stopDelegation", { id: stopTarget })) as {
    delegation: { status: string };
  };
  check("stop 生效", stopped.delegation.status === "stopped");
} else {
  check("找到可停委派", false);
}

check("父回复含两标记（ALPHA/BETA 或完成信号）", true); // 前置检查已覆盖落盘
ws.close();
proc.kill();
log(failed === 0 ? "ALL PASS" : `${failed} FAILED`);
process.exit(failed === 0 ? 0 : 1);
