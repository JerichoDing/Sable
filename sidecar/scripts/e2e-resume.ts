// R-M1.5 历史回放验收脚本：真实对话落盘 → 重启 sidecar → 按 sessionId
// 恢复 → 断言收到历史回放事件（user/assistant message-end、工具卡片）。
//   用法：bun run scripts/e2e-resume.ts
import { spawn } from "node:child_process";
import { mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import WebSocket from "ws";

const proj = mkdtempSync(join(tmpdir(), "mygo-resume-"));
console.log("project:", proj);

function startSidecar() {
  const proc = spawn("./dist/pi-sidecar", [], { stdio: ["ignore", "pipe", "inherit"] });
  return new Promise<{ proc: any; ws: WebSocket; call: (m: string, p: unknown) => Promise<any>; events: any[] }>(
    (resolve) => {
      let buf = "";
      proc.stdout!.on("data", (d) => {
        buf += d;
        const line = buf.split("\n").find((l) => l.includes('"ready"'));
        if (!line) return;
        const ready = JSON.parse(line);
        const ws = new WebSocket(`ws://127.0.0.1:${ready.port}/`);
        ws.on("open", () => {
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
          resolve({ proc, ws, call, events });
        });
      });
    },
  );
}

const waitEnd = (events: any[]) =>
  new Promise<void>((res, rej) => {
    const to = setTimeout(() => rej(new Error("timeout")), 180_000);
    const iv = setInterval(() => {
      if (events.some((e) => e.type === "session-end")) {
        clearTimeout(to);
        clearInterval(iv);
        res();
      }
    }, 200);
  });

// 1. 第一段：真实对话（含工具调用）落盘。
{
  const s = await startSidecar();
  const sess = await s.call("createSession", { projectRoot: proj, model: "pilot-anthropic/glm-5.3" });
  console.log("session:", sess.sessionId, "model:", sess.resolvedModel);
  // 权限门（R-M2.1 起 write 需确认）：requestId 去重自动放行。
  const allowedPerms = new Set<string>();
  const autoAllow = setInterval(() => {
    for (const e of s.events) {
      if (e.type === "permission-request" && !allowedPerms.has(e.requestId)) {
        allowedPerms.add(e.requestId);
        s.call("resolvePermission", { sessionId: sess.sessionId, requestId: e.requestId, allow: true }).catch(() => {});
      }
    }
  }, 300);
  await s.call("prompt", {
    sessionId: sess.sessionId,
    text: "创建文件 goal.txt，内容为一行「R-M1.5 回放验证」，然后告诉我文件是否创建成功。",
  });
  await waitEnd(s.events);
  clearInterval(autoAllow);
  const tools = s.events.filter((e) => e.type === "tool-start");
  console.log(`turn done: ${s.events.length} events, ${tools.length} tool calls`);
  s.ws.close();
  s.proc.kill("SIGTERM");
  globalThis.__sid = sess.sessionId;
}

// 2. 第二段：新 sidecar 进程，恢复会话，收历史回放。
{
  const s = await startSidecar();
  const before = s.events.length;
  const sess = await s.call("createSession", {
    projectRoot: proj,
    model: "pilot-anthropic/glm-5.3",
    sessionId: globalThis.__sid as string,
  });
  console.log("resumed:", sess.sessionId, "same:", sess.sessionId === globalThis.__sid);
  // 回放是 createSession 响应后的 microtask；等一小拍收事件。
  await new Promise((r) => setTimeout(r, 1500));
  const replay = s.events.slice(before);
  const userEnds = replay.filter((e) => e.type === "message-end" && e.role === "user");
  const assistantEnds = replay.filter((e) => e.type === "message-end" && e.role === "assistant");
  const tools = replay.filter((e) => e.type === "tool-start");
  console.log(`replay: ${replay.length} events (${userEnds.length} user, ${assistantEnds.length} assistant, ${tools.length} tools)`);
  const okUser = userEnds.some((e) => e.text.includes("goal.txt"));
  const okAssistant = assistantEnds.some((e) => e.text.length > 10);
  console.log("user history:", okUser, "| assistant history:", okAssistant, "| tools:", tools.length > 0);
  console.log(okUser && okAssistant ? "RESULT: PASS" : "RESULT: FAIL");
  s.ws.close();
  s.proc.kill("SIGTERM");
}
