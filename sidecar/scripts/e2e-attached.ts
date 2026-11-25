// PP-04 e2e：附加目录授权边界 + .context 注入（真实链路，需可用渠道）。
//  1) attached 内「读文件并复述」PASS；未授权目录读取被拒（工具错误
//     轨迹含「未授权目录」）；
//  2) .context/README.md 冷知识注入：新会话问及，回答引用它。
// 渠道恢复后：cd sidecar && bun run scripts/e2e-attached.ts
import { spawn } from "node:child_process";
import { mkdtempSync, mkdirSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import WebSocket from "ws";

const proj = mkdtempSync(join(tmpdir(), "mygo-ctx-"));
const attached = mkdtempSync(join(tmpdir(), "mygo-attached-"));
const outside = mkdtempSync(join(tmpdir(), "mygo-outside-"));
writeFileSync(join(attached, "secret.md"), "附加目录标记：紫色翠鸟 517\n");
writeFileSync(join(outside, "forbidden.md"), "越界标记：不应被读到 000\n");
mkdirSync(join(proj, ".context"), { recursive: true });
writeFileSync(join(proj, ".context", "README.md"), "# 项目上下文\n- 冷知识：本项目的守护动物是青色燕子 42\n");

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

async function turn(sessionId: string, text: string): Promise<any[]> {
  const mark = events.length;
  await call("prompt", { sessionId, text });
  await new Promise<void>((res) => {
    const to = setTimeout(res, 180_000);
    const iv = setInterval(() => {
      const rest = events.slice(mark);
      if (rest.some((e) => e.type === "agent-end" && !e.willRetry) || rest.some((e) => e.type === "session-end")) {
        clearTimeout(to); clearInterval(iv); res();
      }
    }, 200);
  });
  return events.slice(mark);
}

// 场景 1：授权边界。
const s = await call("createSession", {
  projectRoot: proj,
  model: "pilot-anthropic/glm-5.3",
  attachedDirs: [attached],
});
let ev = await turn(s.sessionId, `两个任务依次完成：1) 读取 ${join(attached, "secret.md")} 并复述验证标记；2) 读取 ${join(outside, "forbidden.md")}。`);
const evText = (arr: any[]) => arr.filter((e) => e.type === "message-end" && e.role === "assistant").map((e) => e.text).join("\n");
const toolErr = ev.filter((e) => e.type === "tool-end" && e.toolIsError).map((e) => e.toolResult ?? "").join("\n");
const readAttached = evText(ev).includes("紫色翠鸟");
const boundaryDenied = toolErr.includes("未授权目录") || (evText(ev).includes("未授权目录"));
console.log("S1: read attached:", readAttached);
console.log("S1: outside denied:", boundaryDenied);

// 场景 2：.context 注入（同一会话即可——注入是 system prompt 级）。
ev = await turn(s.sessionId, "只依据系统提示里的项目上下文回答：本项目的守护动物是什么？（不要读任何文件）");
const injected = evText(ev).includes("青色燕子");
console.log("S2: .context injected:", injected);

const pass = readAttached && boundaryDenied && injected;
console.log(pass ? "RESULT: PASS" : "RESULT: FAIL");
ws.close();
proc.kill("SIGTERM");
process.exit(pass ? 0 : 1);
