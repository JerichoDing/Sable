// 迁移域 handler：importSession（R-M4.1）。
// why: 旧会话导入是独立的「一次性数据迁移」语义，与会话运行时
// （sessions.ts）不同域；行为与拆分前 main.ts dispatch 的对应
// case 逐字段等价。
import { createHash } from "node:crypto";
import { mkdtemp, mkdir, rm, link, lstat, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { SessionManager } from "@earendil-works/pi-coding-agent";
import type { ImportSessionRequest } from "../protocol";
import type { RpcHandler } from "./index";
import { projectKey } from "../runtime/session-metadata";
import { readSessionSnapshot } from "../runtime/session-snapshot";
import { sessionDirFor } from "../runtime/store";

export const importRoutes: Record<string, RpcHandler> = {
  // 迁移导入（R-M4.1）：经 SessionManager 权威 API 落盘（零格式漂移）。
  async importSession(params) {
    const p = (params ?? {}) as ImportSessionRequest;
    if (!p.projectRoot || !Array.isArray(p.messages)) {
      throw new Error("projectRoot and messages are required");
    }
    // This legacy RPC accepts personal user/assistant text, not Pi JSONL.
    // Never turn an imported role into a model instruction or drop a scope.
    if ("scope" in p) throw new Error("scoped legacy import is not supported");
    if (p.messages.some(m => !m || (m.role !== "user" && m.role !== "assistant") ||
      typeof m.text !== "string" || (m.thinking !== undefined && typeof m.thinking !== "string") ||
      (m.ts !== undefined && !Number.isSafeInteger(m.ts)))) throw new Error("invalid legacy message");
    const project = projectKey(p.projectRoot);
    const dir = sessionDirFor(project);
    const stable = p.sourceId
      ? "legacy-" + createHash("sha256").update(p.sourceId).digest("hex").slice(0, 32)
      : undefined;
    await mkdir(dir, { recursive: true, mode: 0o700 });
    const stage = await mkdtemp(join(dir, ".import-"));
    try {
      const sm = SessionManager.inMemory(project, stable ? { id: stable } : undefined);
      let last = -Infinity;
      for (const m of p.messages) {
        last = Math.max(last + 1, m.ts ?? Date.now());
        if (!Number.isSafeInteger(last)) throw new Error("invalid legacy timestamp");
        const content: Array<Record<string, unknown>> = [];
        if (m.thinking) content.push({ type: "thinking", thinking: m.thinking });
        content.push({ type: "text", text: m.text });
        sm.appendMessage({ role: m.role, content, timestamp: last } as never);
      }
      // Atomic publish is independent of the SDK's first-flush policy
      // (first assistant in 0.85, first user or assistant in 1.6).
      const file = join(stage, "complete");
      const lines = [sm.getHeader(), ...sm.getEntries()].map(entry => JSON.stringify(entry));
      await writeFile(file, lines.join("\n") + "\n", { mode: 0o600 });
      const destination = join(dir, sm.getSessionId() + ".jsonl");
      try {
        await link(file, destination);
      } catch (error) {
        if (!stable || (error as NodeJS.ErrnoException).code !== "EEXIST") throw error;
        // SDK findById skips cwd filtering in the default directory. Check the
        // actual published header, without repairing or reopening it for writing.
        try {
          if (!(await lstat(destination)).isFile()) throw new Error("invalid session history file");
          await readSessionSnapshot({ path: destination, id: stable, cwd: project });
        } catch (cause) { throw new Error("legacy import destination conflict", { cause }); }
      }
      return { sessionId: sm.getSessionId() };
    } finally {
      await rm(stage, { recursive: true, force: true });
    }
  },
};
