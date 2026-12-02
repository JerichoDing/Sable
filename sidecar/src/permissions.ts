// Tool policy, not an OS sandbox: uncertain or mutating actions require approval in auto mode.
// Canonical path checks reduce accidental/symlink escapes; a concurrent external
// filesystem mutation after the last check cannot be made atomic by this hook.
import { existsSync, lstatSync, realpathSync, statSync } from "node:fs";
import { homedir } from "node:os";
import { basename, dirname, isAbsolute, join, relative, resolve as pathResolve, sep } from "node:path";
import { fileURLToPath } from "node:url";
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";
import { redactSecrets } from "./runtime/secrets";
import { isMcpToolName } from "./mcp";
import type { AutomationGrant, BotSecretEnv, Event } from "./protocol";

const CONFIRM_TOOLS = new Set(["bash", "edit", "write", "powershell", "browser_script", "update_bot", "update_group", "delete_group", "update_automation", "delete_automation"]);
const PATH_TOOLS = new Set(["read", "edit", "write", "grep", "ls", "find"]);
const READ_PATH_TOOLS = new Set(["read", "grep", "ls", "find"]);
const REQUIRED_PATH_TOOLS = new Set(["read", "edit", "write"]);
type Decision = { block?: boolean; reason?: string };

/** Match the SDK's tool path spelling before checking the real target. */
function normalizePath(raw: string, toolInput = false): string {
  if (!raw || /[\x00-\x1f\x7f]/.test(raw)) throw new Error("无效路径");
  // SDK cwd/root normalization does not strip @ or normalize Unicode spaces.
  let p = toolInput ? raw.replace(/[\u00a0\u2000-\u200a\u202f\u205f\u3000]/g, " ") : raw;
  if (toolInput && p.startsWith("@")) p = p.slice(1);
  if (process.platform === "win32" && !p.startsWith("//") && !p.includes("\\")) {
    const drive = p.match(/^\/(?:mnt\/|cygdrive\/)?([a-z])(?:\/(.*))?$/i);
    if (drive) p = `${drive[1].toUpperCase()}:\\${drive[2]?.replaceAll("/", "\\") ?? ""}`;
  }
  if (p === "~") p = homedir();
  else if (p.startsWith("~/") || (process.platform === "win32" && p.startsWith("~\\"))) p = join(homedir(), p.slice(2));
  else if (p.startsWith("~")) throw new Error("不支持命名用户的 home 路径");
  if (p.startsWith("file://")) p = fileURLToPath(p);
  if (!p || /[\x00-\x1f\x7f]/.test(p)) throw new Error("无效路径");
  return p;
}

/** Existing target => realpath; new target => nearest existing real directory.
 * Only ENOENT may ascend. Dangling links, loops, denied access and file parents
 * must never fall back to the unchecked lexical spelling. Stays synchronous. */
function canonicalPath(raw: string, cwd = process.cwd(), alreadyNormalized = false): string {
  let candidate = pathResolve(normalizePath(cwd), alreadyNormalized ? raw : normalizePath(raw));
  const missing: string[] = [];
  for (;;) {
    try {
      lstatSync(candidate); // Distinguish a missing entry from a dangling symlink.
    } catch (error) {
      if ((error as NodeJS.ErrnoException).code !== "ENOENT") throw error;
      const parent = dirname(candidate);
      if (parent === candidate) throw error;
      missing.unshift(basename(candidate)); candidate = parent; continue;
    }
    const real = realpathSync(candidate);
    if (missing.length && !statSync(real).isDirectory()) throw new Error("父路径不是目录");
    return pathResolve(real, ...missing);
  }
}

/** Canonical roots, preserving filesystem roots and the project-first order. */
export function allowedRootsFor(projectRoot: string, attachedDirs: string[] = []): string[] {
  const out: string[] = [];
  for (const p of [projectRoot, ...attachedDirs]) {
    const n = canonicalPath(p);
    try { if (!statSync(n).isDirectory()) throw new Error("授权根必须是目录"); }
    catch (error) { if ((error as NodeJS.ErrnoException).code !== "ENOENT") throw error; }
    if (!out.includes(n)) out.push(n);
  }
  return out;
}

function previewPath(value: unknown): string {
  if (typeof value !== "string" || value.length > 240 || /[\x00-\x1f\x7f]|secret|token|password|credential|api.?key|authorization|bearer|\.env|[?=#@]/i.test(value)) return "[路径已隐藏]";
  return value;
}

/** Bound after redacting, so truncation cannot reveal the prefix of a credential. */
function safePreview(tool: string, input: unknown, secrets: BotSecretEnv[]): string {
  const args = (input && typeof input === "object" ? input : {}) as Record<string, unknown>;
  const excerpt = (value: unknown) => {
    if (typeof value !== "string") return "";
    const text = redactSecrets(value, secrets);
    if (/\b(?:secret|password|passwd|credential|token|authorization|bearer|api[_-]?key)\b|:\/\/[^\s/]+@|[?&][^=\s]+=/i.test(text.replace(/\[secret:[^\]]+\]/g, ""))) return "[已隐藏敏感内容]";
    return text.length > 512 ? text.slice(0, 512) + "…" : text;
  };
  if (tool === "bash" || tool === "powershell") return JSON.stringify({command: excerpt(args.command)});
  if (tool === "browser_script") return JSON.stringify({script: excerpt(args.script)});
  if (tool.startsWith("browser_")) {
    let origin: string | undefined;
    if (typeof args.url === "string") { try { const u = new URL(args.url); origin = u.origin + excerpt(u.pathname); } catch {} }
    return JSON.stringify({action:tool, url:origin, ref:excerpt(args.ref), tabId:excerpt(args.tabId),
      ...(tool === "browser_fill" ? {characters: String(args.text ?? "").length} : {})});
  }
  if (tool === "edit" || tool === "write") {
    const changes = Array.isArray(args.edits) ? args.edits : [args];
    const first = changes[0] as Record<string, unknown> | undefined;
    const path = previewPath(excerpt(args.path ?? args.filePath));
    if (tool === "write") return JSON.stringify({ path, content: excerpt(args.content) });
    return JSON.stringify({ path, changes: changes.length,
      before: excerpt(first?.oldText).slice(0, 240), after: excerpt(first?.newText).slice(0, 240) });
  }
  const parameters = Object.entries(args).slice(0, 6).map(([key, value]) => {
    const field = excerpt(key).slice(0, 40);
    if (/secret|token|password|credential|api.?key|auth|cookie|header/i.test(key)) return [field, "[已隐藏]"];
    if (Array.isArray(value)) return [field, `数组（${value.length} 项）`];
    if (value !== null && typeof value === "object") return [field, "对象"];
    if (typeof value === "string") return [field, excerpt(value).slice(0, 80)];
    return [field, value];
  });
  return JSON.stringify({ action: tool, parameters });
}

export class PermissionGate {
  private pending = new Map<string, (allow: boolean, reason?: string) => void>();
  private seq = 0;
  private sid: string;
  private stoppedReason?: string;
  private closed = false;
  private readonly roots: string[];
  private readonly readOnlyRoots: string[];
  private readonly systemReadOnlyRoots: string[];
  private readonly cwd: string;
  private readonly readFiles: Set<string>;
  private readonly protectedRoots: string[];
  private automation?: AutomationGrant;
  private automationRoots: string[] = [];
  private denied?: (reason: string) => void;

  setAutomation(grant: AutomationGrant | undefined, denied?: (reason: string) => void) {
    if (grant) {
      if (typeof grant.taskId !== "string" || !grant.taskId || typeof grant.shell !== "boolean" ||
        [grant.roots, grant.tools, grant.browserSites, grant.mcpTools, grant.calendarTargets].some(a => !Array.isArray(a) || a.some(x => typeof x !== "string"))) throw new Error("invalid automation grant");
      this.automation = structuredClone(grant);
      this.automationRoots = grant.roots.map(r => canonicalPath(r));
    } else { this.automation = undefined; this.automationRoots = []; }
    this.denied = denied;
  }
  private denyAutomation(reason: string): Decision {
    this.flush(reason); this.denied?.(reason);
    return { block: true, reason };
  }
  private automationDecision(event: { toolName: string; input?: unknown }): Decision {
    const grant = this.automation!;
    const name = event.toolName;
    // No interactive questions or delegated agents with a separate permission gate.
    const isDelegation = name.startsWith("delegate_") || name === "delegations" || name === "list_delegations" || name === "wait_for_delegations" || name === "get_delegation_results" || name === "stop_delegation" || name === "stop_delegations" || name === "continue_delegation" || name === "answer_delegation_question" || name === "set_delegation_thinking_level" || name === "list_available_agent_models";
    const isBrowser = name.startsWith("browser_");
    const browserAllowed = isBrowser && name !== "browser_script" && grant.browserSites.length > 0;
    const forbidden = name === "ask_user" || name === "group_goal" || name === "group_handoff" || name === "create_bot" || name === "update_bot" || name === "stop_bot" || name === "message_bot" || name === "create_group" || name === "update_group" || name === "delete_group" || name === "post_to_group" || name === "request_secret" || isDelegation || (isBrowser && !browserAllowed) || name.startsWith("computer_") || /^planning_delete_/.test(name);
    const read = new Set([
      "read", "grep", "ls", "find", "tool_search",
      "memory_read", "memory_search",
      "planning_list_todos", "planning_get_todo", "planning_list_calendar_events", "planning_get_calendar_event", "planning_list_groups", "planning_list_tags", "planning_list_active_reminders",
      "vault_open",
      "list_workspaces", "list_automations", "get_automation",
      "list_bots", "list_bot_models", "list_secrets", "read_group_chat",
    ]);
    const allowed = !forbidden && (read.has(name) || browserAllowed ||
      (name === "codemode" ? (grant.mcpTools.length > 0 || grant.tools.includes(name)) :
        (name === "bash" || name === "powershell") ? grant.shell :
          isMcpToolName(name) ? grant.mcpTools.includes(name) : grant.tools.includes(name)));
    return allowed ? {} : this.denyAutomation(`任务未授权工具：${name}`);
  }

  constructor(sid: string, private readonly emit: (e: Event) => void, roots: string[] = [], cwd = roots[0] ?? process.cwd(), readFiles: string[] = [], protectedPaths: string[] = [], private readonly interactive = true, private readonly secrets: BotSecretEnv[] = [], readOnlyRoots: string[] = [], systemReadOnlyRoots: string[] = [], private readonly fullAccess = false) {
    this.sid = sid;
    this.cwd = cwd; // Keep actual SDK cwd spelling; a swapped cwd symlink must not escape.
    this.roots = roots.map(r => canonicalPath(r));
    this.readOnlyRoots = readOnlyRoots.filter(Boolean).map(r => canonicalPath(r));
    this.systemReadOnlyRoots = systemReadOnlyRoots.filter(Boolean).map(r => canonicalPath(r));
    this.readFiles = new Set(readFiles.map(p => canonicalPath(p)));
    // Keep both the authorized spelling and its resolved target. Refuse to
    // start if a protected root cannot be resolved safely.
    this.protectedRoots = [...new Set(protectedPaths.filter(Boolean).flatMap(path =>
      [pathResolve(normalizePath(path)), canonicalPath(path)]))];

  }
  bind(sid: string) { this.sid = sid; }

  private isProtected(target: string, recursive: boolean): boolean {
    const key = (path: string) => process.platform === "darwin" || process.platform === "win32"
      ? path.toLowerCase() : path;
    const within = (root: string, path: string) => {
      const rel = relative(key(root), key(path));
      return rel === "" || (rel !== ".." && !rel.startsWith(".." + sep) && !isAbsolute(rel));
    };
    return this.protectedRoots.some(root =>
      within(root, target) || (recursive && within(target, root)));
  }

  private checkProtectedCommand(toolName: string): string {
    if ((toolName === "bash" || toolName === "powershell") && this.protectedRoots.length) {
      return "存在受保护的私密 Bot 目录，已禁用会话命令执行";
    }
    return "";
  }

  private withinRoots(roots: string[], target: string): boolean {
    return roots.some(root => {
      const rel = relative(root, target);
      return rel === "" || (rel !== ".." && !rel.startsWith(`..${sep}`) && !isAbsolute(rel));
    });
  }

  private isAllowed(target: string): boolean {
    const roots = this.automation ? this.automationRoots : this.roots;
    return (!this.automation && roots.length === 0) || this.withinRoots(roots, target);
  }

  private isReadOnlyRoot(target: string): boolean {
    return !this.automation && this.readOnlyRoots.length > 0 && this.withinRoots(this.readOnlyRoots, target);
  }

  private isSystemReadOnlyRoot(target: string): boolean {
    return !this.automation && this.systemReadOnlyRoots.length > 0 && this.withinRoots(this.systemReadOnlyRoots, target);
  }

  private checkPaths(toolName: string, input: unknown): string {
    if (!input || typeof input !== "object" || Array.isArray(input)) return "未授权目录：无效路径参数";
    const inp = input as Record<string, unknown>;
    const paths: string[] = [];
    for (const key of ["path", "filePath"]) {
      if (!(key in inp)) continue;
      if (typeof inp[key] !== "string") return "未授权目录：无效路径参数";
      paths.push(inp[key] as string);
    }
    if (REQUIRED_PATH_TOOLS.has(toolName) && typeof inp.path !== "string") return "未授权目录：缺少 path";
    if (!paths.length) paths.push("."); // ls/grep/find default to SDK cwd.
    for (const raw of paths) {
      try {
        // SDK read retries variants of the FULL resolved path, including cwd.
        // Pick its first existing candidate (or original missing path), so a
        // valid primary file is not rejected due to an unused sibling fallback.
        const normalized = pathResolve(normalizePath(this.cwd), normalizePath(raw, true));
        const candidates = toolName === "read" ? [normalized, normalized.replace(/ (AM|PM)\./gi, "\u202f$1."), normalized.normalize("NFD"), normalized.replace(/'/g, "\u2019"), normalized.normalize("NFD").replace(/'/g, "\u2019")] : [normalized];
        const selected = candidates.find(p => existsSync(p)) ?? normalized;
        // selected is already normalized; do not transform the fallback twice.
        const target = canonicalPath(selected, this.cwd, true);
        if (this.isProtected(target, toolName === "grep" || toolName === "find" || toolName === "ls")) {
          return `受保护的私密 Bot 目录禁止访问：${previewPath(raw)}`;
        }
        if (this.readFiles.has(target)) {
          if (toolName === "read") continue;
          return "已分配 Skill 文件只允许读取";
        }
        if (!this.isAllowed(target)) {
          if (this.isReadOnlyRoot(target)) {
            if (READ_PATH_TOOLS.has(toolName)) continue;
            return `当前本地文档库处于只读模式，禁止写入：${previewPath(raw)}；如需 Agent 写入请在文档面板开启「允许写入」`;
          }
          if (this.isSystemReadOnlyRoot(target)) {
            if (READ_PATH_TOOLS.has(toolName)) continue;
            return `内置资源目录只读，禁止写入：${previewPath(raw)}`;
          }
          return `未授权目录：${previewPath(raw)}；请在授权目录内操作`;
        }
      } catch {
        return `未授权目录：${previewPath(raw)}（无效或无法安全解析路径）`;
      }
    }
    return "";
  }

  handle(event: { toolName: string; input?: unknown }): Decision | Promise<Decision> {
    if (this.stoppedReason) return { block: true, reason: this.stoppedReason };
    const cmdViolation = this.checkProtectedCommand(event.toolName);
    if (cmdViolation) return this.automation ? this.denyAutomation(cmdViolation) : { block: true, reason: cmdViolation };
    if (PATH_TOOLS.has(event.toolName)) {
      const violation = this.checkPaths(event.toolName, event.input);
      if (violation) return this.automation ? this.denyAutomation(violation) : { block: true, reason: violation };
    }
    if (this.automation) return this.automationDecision(event);
    if (this.fullAccess) return {};
    // These exact commands contain no arguments, expansion, redirection, or shell composition.
    if (event.toolName === "bash" && typeof (event.input as {command?: unknown})?.command === "string" &&
      /^(?:pwd|ls|whoami|date|uname)$/.test((event.input as {command: string}).command.trim())) return {};
    if (!CONFIRM_TOOLS.has(event.toolName) && !isMcpToolName(event.toolName) && !/^planning_(?:update|delete)_/.test(event.toolName)) return {};
    if (!this.interactive) return {block: true, reason: "委派子会话无法请求交互审批"};
    const requestId = `perm-${++this.seq}-${Date.now().toString(36)}`;
    return new Promise(resolve => {
      // Register BEFORE emit: in-process/synchronous approval must be resolvable.
      this.pending.set(requestId, (allow, reason) => {
        this.pending.delete(requestId);
        // Approval may be delayed while filesystem topology or protected folders change.
        const violation = allow
          ? this.checkProtectedCommand(event.toolName) || (PATH_TOOLS.has(event.toolName) ? this.checkPaths(event.toolName, event.input) : "")
          : "";
        resolve(allow && !this.stoppedReason && !violation ? {} : { block: true, reason: this.stoppedReason ?? (violation || reason || "用户阻止了此次工具调用") });
      });
      try {
        this.emit({ type: "permission-request", sessionId: this.sid, requestId, toolName: event.toolName, toolInput: safePreview(event.toolName, event.input, this.secrets) });
      } catch {
        this.flush("审批事件无法送达，未授权操作已阻止");
      }
    });
  }

  resolve(requestId: string, allow: boolean, reason?: string): boolean {
    const fn = this.pending.get(requestId);
    if (!fn) return false;
    fn(allow, reason); return true;
  }

  /** Latch before settling: in-flight/late tools stay denied until a NEW turn. */
  flush(reason = "会话已取消，未授权操作已阻止"): void {
    this.stoppedReason = reason;
    for (const settle of [...this.pending.values()]) settle(false, reason);
    this.pending.clear();
  }

  close(reason = "会话已关闭，未授权操作已阻止"): void {
    this.closed = true; this.flush(reason);
  }

  /** Only the session adapter calls this after its previous run/abort settled. */
  beginTurn(): void {
    if (this.closed) throw new Error("会话已关闭");
    this.stoppedReason = undefined;
  }
}

export function buildPermissionExtension(gate: PermissionGate): { name: string; factory: (api: ExtensionAPI) => void } {
  return { name: "sable-permissions", factory: api => {
    api.on("tool_call", async (event: { toolName: string; input?: unknown }) => gate.handle(event));
  } };
}
