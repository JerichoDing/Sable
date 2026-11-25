import { existsSync, readFileSync, mkdirSync, writeFileSync, renameSync } from "node:fs";
import { pilotAppSubdir, pilotDataContainer, pilotHome } from "../home";
import { dirname, join } from "node:path";
import { randomUUID } from "node:crypto";
import type { TransportPluginConfig, TransportPluginsResponse, TransportLog } from "../protocol";
import { MaskingSession, scrubLog } from "./masking";

export interface CallInfo { id: string; sessionId: string; provider: string; model: string }
export interface CallHooks {
  request?(value: unknown): unknown;
  event?(value: unknown): unknown;
  observe?(stage: string, value: unknown): void;
  finish?(status: string): void;
}
/** Trusted, bundled sidecar plugins. Ordered request hooks; reverse reply hooks.
 * Each call gets new hooks. Session state is explicitly supplied, never global. */
export interface TransportPlugin {
  id: string; name: string; description: string; defaultEnabled: boolean;
  order: number;
  start(info: CallInfo, config: TransportPluginConfig, session: MaskingSession, host: PluginHost): CallHooks;
}
export class PluginHost {
  private registry = new Map<string, TransportPlugin>();
  private records: TransportLog[] = [];
  private generation = 0;
  private sessionGenerations = new Map<string, number>();
  constructor(readonly path = join(pilotHome(), pilotDataContainer(), pilotAppSubdir(), "transport-plugins.json")) {}
  register(plugin: TransportPlugin) {
    if (this.registry.has(plugin.id)) throw new Error(`重复插件：${plugin.id}`);
    this.registry.set(plugin.id, plugin);
  }
  config(): TransportPluginConfig {
    const defaults = Object.fromEntries([...this.registry.values()].map(p => [p.id, p.defaultEnabled]));
    if (!existsSync(this.path)) return { enabled: defaults, words: [] };
    // Corrupt/unreadable settings must not silently disable privacy.
    return this.validate(JSON.parse(readFileSync(this.path, "utf8")), defaults);
  }
  private validate(value: any, defaults: Record<string, boolean>): TransportPluginConfig {
    if (!value || !value.enabled || typeof value.enabled !== "object" || Array.isArray(value.enabled)
      || !Array.isArray(value.words) || value.words.length > 500
      || value.words.some((w: unknown) => typeof w !== "string" || w.length > 500 || !w.trim())) throw new Error("插件设置无效");
    for (const [id, enabled] of Object.entries(value.enabled)) {
      if (!this.registry.has(id) || typeof enabled !== "boolean") throw new Error("未知插件或开关无效");
    }
    return { enabled: { ...defaults, ...value.enabled }, words: [...new Set<string>(value.words)] };
  }
  configure(value: unknown) {
    const next = this.validate(value, this.config().enabled);
    mkdirSync(dirname(this.path), { recursive: true, mode: 0o700 });
    const tmp = this.path + "." + randomUUID() + ".tmp";
    writeFileSync(tmp, JSON.stringify(next, null, 2), { mode: 0o600 });
    renameSync(tmp, this.path);
    // Existing requests must not repopulate logs after disabling/clearing.
    if (!next.enabled["call-log"]) { this.generation++; this.records = []; this.sessionGenerations.clear(); }
  }
  snapshot(sessionId?: string, logs = false): TransportPluginsResponse {
    const config = this.config();
    return { config, plugins: [...this.registry.values()].map(p => ({ id: p.id, name: p.name, description: p.description, enabled: !!config.enabled[p.id] })),
      logs: logs ? this.records.filter(r => !sessionId || r.sessionId === sessionId).map(r => ({ ...r })).reverse() : [] };
  }
  clear(sessionId?: string) {
    if (sessionId) this.sessionGenerations.set(sessionId, (this.sessionGenerations.get(sessionId) ?? 0) + 1);
    else { this.generation++; this.sessionGenerations.clear(); }
    this.records = sessionId ? this.records.filter(r => r.sessionId !== sessionId) : [];
  }
  start(info: CallInfo, config: TransportPluginConfig, session: MaskingSession): CallHooks[] {
    const hooks: CallHooks[] = [];
    const plugins = [...this.registry.values()].filter(p => config.enabled[p.id] || p.id === "privacy")
      .sort((a,b) => Number(a.id === "privacy") - Number(b.id === "privacy") || a.order-b.order);
    try {
      for (const plugin of plugins) {
        const call = plugin.start(info, config, session, this);
        if (!config.enabled[plugin.id]) delete call.request; // still restore known tokens
        hooks.push(call);
      }
      return hooks;
    } catch (error) {
      for (const call of hooks) { try { call.finish?.("error"); } catch { /* release other observers too */ } }
      throw error;
    }
  }
  logger(info: CallInfo, config: TransportPluginConfig): CallHooks {
    const generation = this.generation;
    const sessionGeneration = this.sessionGenerations.get(info.sessionId) ?? 0;
    const masker = new MaskingSession(); // This map never contains restored upstream values.
    const began = Date.now();
    const record: TransportLog = { ...info, startedAt: new Date().toISOString(), durationMs: 0, status: "running", truncated: false, data: "" };
    const entries: unknown[] = [];
    let size = 0;
    let registered = false;
    const active = () => generation === this.generation && sessionGeneration === (this.sessionGenerations.get(info.sessionId) ?? 0) && (!registered || this.records.includes(record));
    const publish = () => {
      if (!active()) return;
      record.durationMs = Date.now() - began;
      record.data = JSON.stringify({ ...info, startedAt: record.startedAt, durationMs: record.durationMs, status: record.status, truncated: record.truncated, entries }, null, 2);
      if (!registered) { this.records.push(record); registered = true; }
      while (this.records.length > 100 || (this.records.length > 1 && this.records.reduce((n,r) => n+Buffer.byteLength(r.data),0) > 8*1024*1024)) this.records.shift();
    };
    publish();
    return {
      observe: (stage, value) => {
        if (!active() || record.truncated) return;
        let safe: unknown;
        try { safe = scrubLog(value, masker, config.words); }
        catch { safe = "[日志清理失败，内容已省略]"; }
        const entry = { stage, elapsedMs: Date.now() - began, value: safe };
        const length = Buffer.byteLength(JSON.stringify(entry, null, 2)) + 8 * JSON.stringify(entry, null, 2).split("\n").length;
        if (size + length > 250*1024 || entries.length >= 2000) record.truncated = true;
        else { size += length; entries.push(entry); }
        publish();
      },
      finish: status => { record.status = status; publish(); masker.clear(); },
    };
  }
}
export const callLogPlugin: TransportPlugin = {
  id: "call-log", name: "调用日志", description: "查看每次模型请求与流式响应，复制格式化 JSON；仅保存在内存中", defaultEnabled: false, order: 100,
  start: (info, config, _session, host) => host.logger(info, config),
};
