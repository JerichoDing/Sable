import type { NativeCall, NativeResponse } from "../protocol";

export const NATIVE_CAPABILITIES: ReadonlySet<string> = new Set([
  "planning",
  "browser",
  "vault",
  "collab",
  "automation",
  "computer",
  "team",
]);

const DEFAULT_TIMEOUT_MS = 30_000;
const MAX_TIMEOUT_MS = 120_000;
const COLLAB_WAIT_MAX_TIMEOUT_MS = 7_230_000; // 7200s + 30s buffer

const READ_ONLY_NATIVE_ACTIONS: Record<string, ReadonlySet<string>> = {
  planning: new Set([
    "list_todos", "get_todo", "list_calendar_events", "get_calendar_event",
    "list_active_reminders", "list_groups", "list_tags",
    "list_sync_profiles", "list_sync_connections",
  ]),
  collab: new Set([
    "list", "list_delegations",
    "get", "get_delegation_results",
    "status",
    "models", "list_available_agent_models",
  ]),
  automation: new Set([
    "list", "get", "runs", "status",
    "list_workspaces", "list_automations", "get_automation",
  ]),
  vault: new Set(["open", "status", "list", "read", "search"]),
  team: new Set(["roster", "models", "list_bots", "list_bot_models", "list_secrets", "read_group_chat"]),
};

export function isNativeActionReadOnlyAllowed(capability: string, action: string): boolean {
  return READ_ONLY_NATIVE_ACTIONS[capability]?.has(action) ?? false;
}

export function hasReadOnlyNativeActions(capability: string): boolean {
  return (READ_ONLY_NATIVE_ACTIONS[capability]?.size ?? 0) > 0;
}

export function maxNativeTimeoutMs(capability: string, action: string): number {
  if (capability === "collab" && (action === "wait" || action === "boundary")) {
    return COLLAB_WAIT_MAX_TIMEOUT_MS;
  }
  return MAX_TIMEOUT_MS;
}

/** Per-connection, host-advertised capability transport. No execution lives here. */
export class NativeBridge {
  private sequence = 0;
  private capabilities = new Set<string>();
  private pending = new Map<string, { resolve: (value: unknown) => void; reject: (e: Error) => void; clean: () => void }>();
  private closed = false;
  constructor(private readonly send: (message: unknown) => void, signal: AbortSignal) {
    signal.addEventListener("abort", () => this.close(), { once: true });
    if (signal.aborted) this.close();
  }

  configure(capabilities: unknown): string[] {
    if (!Array.isArray(capabilities) || capabilities.some(c => typeof c !== "string" || !NATIVE_CAPABILITIES.has(c))) throw new Error("invalid native capabilities");
    // A capability change revokes pending work before installing the new set.
    for (const id of [...this.pending.keys()]) this.cancel(id, "native capabilities changed");
    this.capabilities = new Set(capabilities);
    return [...this.capabilities];
  }
  has(capability: string) { return !this.closed && this.capabilities.has(capability); }

  call(call: NativeCall, signal: AbortSignal): Promise<unknown> {
    if (!this.has(call.capability)) return Promise.reject(new Error("native capability unavailable"));
    if (signal.aborted) return Promise.reject(new Error("native call cancelled"));
    if (this.pending.size >= 64) return Promise.reject(new Error("too many native calls"));
    const timeout = call.timeoutMs ?? DEFAULT_TIMEOUT_MS;
    if (!Number.isInteger(timeout) || timeout < 1 || timeout > maxNativeTimeoutMs(call.capability, call.action)) return Promise.reject(new Error("invalid native timeout"));
    const id = `native:${++this.sequence}`;
    return new Promise((resolve, reject) => {
      const abort = () => this.cancel(id, "native call cancelled");
      const timer = setTimeout(() => this.cancel(id, "native call timed out"), timeout);
      const clean = () => { clearTimeout(timer); signal.removeEventListener("abort", abort); };
      this.pending.set(id, { resolve, reject, clean });
      signal.addEventListener("abort", abort, { once: true });
      try { this.send({ jsonrpc: "2.0", id, method: "native.call", params: { ...call, timeoutMs: timeout } }); }
      catch { this.cancel(id, "native connection unavailable"); }
    });
  }
  /** String responses cannot accidentally fulfill a numeric forward RPC. */
  receive(message: unknown): boolean {
    const m = message as NativeResponse & { method?: unknown };
    if (!m || m.jsonrpc !== "2.0" || typeof m.id !== "string" || !m.id.startsWith("native:") || m.method !== undefined) return false;
    const pending = this.pending.get(m.id);
    if (!pending) return true; // Late/cancelled response has no authority.
    this.pending.delete(m.id); pending.clean();
    if (m.error) pending.reject(new Error(typeof m.error.message === "string" ? m.error.message : "native operation failed"));
    else if ("result" in m) pending.resolve(m.result);
    else pending.reject(new Error("invalid native response"));
    return true;
  }
  private cancel(id: string, reason: string) {
    const pending = this.pending.get(id); if (!pending) return;
    this.pending.delete(id); pending.clean(); pending.reject(new Error(reason));
    try { this.send({ jsonrpc: "2.0", method: "native.cancel", params: { id } }); } catch { /* disconnected */ }
  }
  close() {
    this.closed = true; this.capabilities.clear();
    for (const id of [...this.pending.keys()]) this.cancel(id, "native connection closed");
  }
}

/** Session/run identity is bound by lifecycle code, never accepted from a tool. */
export interface NativeSession {
  has(capability: string): boolean;
  call(capability: string, action: string, args: unknown, signal?: AbortSignal, timeoutMs?: number): Promise<unknown>;
}
