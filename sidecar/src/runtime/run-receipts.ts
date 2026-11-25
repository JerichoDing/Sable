// A durable dispatch barrier and terminal receipt, not another agent loop or
// transcript. An accepted receipt after a crash remains uncertain forever until
// the host reconciles it; opening a session must never repeat that run ID.
import { createHash, randomUUID } from "node:crypto";
import { mkdir, open, readFile, rename, rm } from "node:fs/promises";
import { join } from "node:path";
import type { RunStatusRequest, RunStatusResponse } from "../protocol";
import { validUsage } from "./usage";
import { scopedAgentRoot, scopeKey } from "./store";

export class RunAlreadyAcceptedError extends Error {
  constructor() { super("runId already accepted; query durable outcome"); }
}

export class RunReceipts {
  private readonly dir: string;
  constructor(private readonly request: Omit<RunStatusRequest, "runId">, root?: string) {
    if (!request.projectRoot || !scopeKey(request.scope)) throw new Error("run receipts require a complete scope");
    if (typeof request.sessionId !== "string" || !request.sessionId || request.sessionId.length > 128) throw new Error("invalid sessionId");
    this.dir = join(scopedAgentRoot(request, root), "runs", createHash("sha256").update(request.sessionId).digest("hex"));
  }
  private path(id: string): string {
    if (typeof id !== "string" || !id || id.length > 128) throw new Error("invalid runId");
    return join(this.dir, createHash("sha256").update(id).digest("hex") + ".json");
  }
  async read(id: string): Promise<RunStatusResponse> {
    const file = this.path(id);
    let text: string;
    try { text = await readFile(file, "utf8"); }
    catch (error) {
      if ((error as NodeJS.ErrnoException).code === "ENOENT") return { sessionId: this.request.sessionId, runId: id, state: "unknown" };
      throw error;
    }
    const record = JSON.parse(text) as RunStatusResponse;
    if (record.sessionId !== this.request.sessionId || record.runId !== id ||
      !["accepted", "succeeded", "failed", "cancelled", "interrupted", "needs_attention"].includes(record.state) ||
      (record.error !== undefined && typeof record.error !== "string")) throw new Error("invalid run receipt");
    if (record.messages !== undefined && (!Array.isArray(record.messages) || record.messages.some(m=>!m || typeof m.entryId!=="string" || !m.entryId || !["user","assistant","tool"].includes(m.role)) || new Set(record.messages.map(m=>m.entryId)).size!==record.messages.length)) throw new Error("invalid receipt message references");
    if (record.capabilities !== undefined) {
      const c=record.capabilities;
      if (!c || typeof c.readOnly!=="boolean" || !Array.isArray(c.advertisedTools) || c.advertisedTools.length>2048 || c.advertisedTools.some(n=>typeof n!=="string"||!n||n.length>256) || new Set(c.advertisedTools).size!==c.advertisedTools.length) throw new Error("invalid receipt capabilities");
      if (c.mcpToolServers!==undefined) {
        if (!c.mcpToolServers || typeof c.mcpToolServers!=="object" || Array.isArray(c.mcpToolServers)) throw new Error("invalid receipt MCP tool server map");
        const advertised=new Set(c.advertisedTools);
        for (const [tool,server] of Object.entries(c.mcpToolServers)) {
          if (!/^[A-Z][A-Za-z0-9]*$/.test(tool) || !advertised.has(tool) || typeof server!=="string" || !server || server.length>64) throw new Error("invalid receipt MCP tool server map");
        }
      }
      if (c.botRevision!==undefined && (!Number.isSafeInteger(c.botRevision) || c.botRevision<1)) throw new Error("invalid receipt Bot revision");
      if (c.assigned!==undefined && (!c.botRevision || !Array.isArray(c.assigned) || c.assigned.length>128 || new Set(c.assigned.map(r=>r?.name)).size!==c.assigned.length || c.assigned.some(r=>!r || typeof r.name!=="string" || r.name.length>32 || !/^[a-z][a-z0-9]*(?:-[a-z0-9]+)*$/.test(r.name) || !["mcp","skill"].includes(r.kind) || !Number.isSafeInteger(r.revision) || r.revision<1))) throw new Error("invalid receipt assigned capabilities");
    }
    for (const m of record.messages ?? []) {
      if (m.usage!==undefined && (m.role!=="assistant" || !validUsage(m.usage))) throw new Error("invalid receipt usage");
      if (m.tool!==undefined && (m.role!=="tool" || !m.tool || typeof m.tool.name!=="string" || !m.tool.name || typeof m.tool.callId!=="string" || !m.tool.callId || typeof m.tool.isError!=="boolean")) throw new Error("invalid receipt tool result");
    }
    return record;
  }
  private async syncDirectory(): Promise<void> {
    // Windows does not support opening directories with fs.open. Files still
    // use fsync there; power-loss durability needs its own platform acceptance.
    if (process.platform === "win32") return;
    const directory = await open(this.dir, "r");
    try { await directory.sync(); } finally { await directory.close(); }
  }
  async accept(id: string): Promise<void> {
    const path = this.path(id);
    await mkdir(this.dir, { recursive: true, mode: 0o700 });
    // Exclusive create is the barrier across session reopen and processes.
    // A partial/crashed write fails closed on later reads, never becomes absent.
    const file = await open(path, "wx", 0o600).catch(error=>{
      if ((error as NodeJS.ErrnoException).code === "EEXIST") throw new RunAlreadyAcceptedError();
      throw error;
    });
    try {
      await file.writeFile(JSON.stringify({ sessionId: this.request.sessionId, runId: id, state: "accepted" }));
      await file.sync();
    } finally { await file.close(); }
    await this.syncDirectory();
  }
  async settle(record: RunStatusResponse): Promise<void> {
    const previous = await this.read(record.runId);
    if (record.sessionId !== this.request.sessionId || previous.state !== "accepted" ||
      !["succeeded", "failed", "cancelled", "interrupted", "needs_attention"].includes(record.state)) throw new Error("invalid receipt transition");
    const path = this.path(record.runId);
    const temp = path + "." + randomUUID() + ".tmp";
    try {
      const file = await open(temp, "wx", 0o600);
      try { await file.writeFile(JSON.stringify(record)); await file.sync(); }
      finally { await file.close(); }
      await rename(temp, path);
      await this.syncDirectory();
    } finally { await rm(temp, { force: true }); }
  }
}
