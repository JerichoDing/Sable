// 会话存储（SC-2 拆分自 session.ts 的 PiSession.create 职责一）：
// 本模块是 sidecar 内唯一知道 ~/.mygo-pilot 目录布局与 cwd 编码的地方。
//
// Why 独立成模块：目录布局曾被 session.ts 与 main.ts 各写一份（双份
// 编码规则是漂移隐患）；收拢为单一权威出处后，main.ts 的
// listSessions/deleteSession/importSession 应从这里 import
// sessionDirFor（见 docs/handoff/SC-2-runtime.md 的迁移说明）。
import { SessionManager } from "@earendil-works/pi-coding-agent";
import { pilotDataContainer, pilotHome } from "../home";
import { isAbsolute, join, resolve } from "node:path";
import { lstat } from "node:fs/promises";
import { createHash } from "node:crypto";
import type { SessionRequest, SessionScope } from "../protocol";

/** 数据根下的 sidecar 会话根（~/.sable/agent 或兼容 ~/.mygo-pilot/agent）。 */
export const PILOT_AGENT_ROOT = join(pilotHome(), pilotDataContainer(), "agent");

export function scopeKey(scope: SessionScope | undefined): string {
  if (scope === undefined) return "";
  if (!scope || typeof scope !== "object" || Array.isArray(scope)) throw new Error("invalid session scope");
  const ids = [scope.teamId, scope.botId, scope.contextId];
  if (ids.some(id => typeof id !== "string" || !/^[a-zA-Z0-9_-]{1,128}$/.test(id))) throw new Error("invalid session scope ID");
  return JSON.stringify(ids);
}

export function scopedAgentRoot(req: Pick<SessionRequest, "projectRoot" | "scope">, root = PILOT_AGENT_ROOT): string {
  const scope = scopeKey(req.scope);
  if (!scope) return root;
  const key = createHash("sha256").update(JSON.stringify([resolve(req.projectRoot), scope])).digest("hex");
  return join(root, "scopes", key);
}

/** 复刻 SDK session-manager 的 cwd 编码（目录结构与 SDK 一致）：
 *  去掉开头的 `/` 或 `\`，再把路径分隔符与盘符冒号统一替换为 `-`，
 *  首尾包 `--`。例：`/Users/a/b` → `--Users-a-b--`；
 *  `C:\Users\a` → `--C-Users-a--`。 */
export function encodeCwd(cwd: string): string {
  return `--${cwd.replace(/^[/\\]/, "").replace(/[/\\:]/g, "-")}--`;
}

/** cwd → 会话目录（~/.mygo-pilot/agent/sessions/--<encoded-cwd>--）。
 *  root 可注入：测试用临时目录隔离真实 home；生产路径缺省
 *  PILOT_AGENT_ROOT，调用方（main.ts）只需传 cwd。 */
export function sessionDirFor(cwd: string, root: string = PILOT_AGENT_ROOT): string {
  return join(root, "sessions", encodeCwd(cwd));
}

/** 按 sessionId 恢复，或新建会话；第二返回值表示是否恢复了既有会话。
 *  三分支与旧 session.ts 逐分支等价：
 *    1. 带 id 且在目录中命中 → SessionManager.open（恢复）
 *    2. 带 id 但未命中      → 以该 id 新建（沿用 SDK CLI 行为，
 *                            让 Go 侧的 id 期望保持成立）
 *    3. 不带 id             → 全新 id 新建
 *  root 注入理由同 sessionDirFor。 */
export async function openSessionManager(
  req: Pick<SessionRequest, "projectRoot" | "sessionId" | "scope">,
  root: string = PILOT_AGENT_ROOT,
): Promise<[SessionManager, boolean]> {
  if (typeof req.projectRoot !== "string" || !isAbsolute(req.projectRoot) || req.projectRoot.includes("\0")) {
    throw new Error("projectRoot must be an absolute path");
  }
  const dir = sessionDirFor(req.projectRoot, scopedAgentRoot(req, root));
  if (req.sessionId) {
    // Pi skips cwd filtering in its default directory (Sable's personal store).
    // Both ID and absolute header cwd must match: a/b and a-b encode identically.
    const project = resolve(req.projectRoot);
    const matches = (header: { id: string; cwd: string }) => header.id === req.sessionId &&
      typeof header.cwd === "string" && isAbsolute(header.cwd) && resolve(header.cwd) === project;
    const hit = (await SessionManager.list(req.projectRoot, dir)).find(matches);
    if (hit) {
      if (!(await lstat(hit.path)).isFile()) throw new Error("invalid session history file");
      const manager = SessionManager.open(hit.path, dir);
      const header = manager.getHeader();
      if (!header || !matches(header)) throw new Error("session history changed");
      return [manager, true];
    }
    return [
      SessionManager.create(req.projectRoot, dir, { id: req.sessionId }),
      false,
    ];
  }
  return [SessionManager.create(req.projectRoot, dir), false];
}
