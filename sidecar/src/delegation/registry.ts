// 委派注册表（PP-06）：进程级 DelegationInfo 存储，写穿
// ~/.mygo-pilot/delegations.json（PILOT_DELEGATION_ROOT 可覆盖，测试隔离用）。
// 状态机：pending → running → completed|failed|stopped；interrupted 仅由
// 启动对账标记（sidecar 重启时 running 无会话）。非法迁移抛错（防引擎
// 与 UI 并发改坏状态）。结果文本存全文（fullText 字段，不出协议——
// getDelegationResults 就地返回；resultPreview 是协议面摘要）。
import { mkdir, readFile, rename, rm, writeFile } from "node:fs/promises";
import { pilotDataContainer, pilotHome } from "../home";
import { join } from "node:path";
import { randomBytes } from "node:crypto";
import type { DelegationInfo, DelegationStatus } from "../protocol";

function rid(): string {
  return `dlg-${randomBytes(4).toString("hex")}`;
}

/** 合法迁移表（状态机唯一裁判）。 */
const TRANSITIONS: Record<DelegationStatus, DelegationStatus[]> = {
  pending: ["running", "failed", "stopped", "interrupted"], // failed=spawn 失败
  running: ["completed", "failed", "stopped", "interrupted"],
  completed: ["running"], // continue_delegation 复活
  failed: [],
  stopped: [],
  interrupted: [],
};

interface PersistedDelegation extends DelegationInfo {
  /** 结果全文（registry 私有；协议面只透 resultPreview）。 */
  fullText?: string;
}

export function delegationSummary({fullText: _, ...info}: PersistedDelegation): DelegationInfo {
  return info;
}

export interface CreateInput {
  parentId: string;
  title?: string;
  role?: string;
  task: string;
  expectedOutput?: string;
  model?: string;
}

/** 测试注入：替换模块级单例（beforeEach 里设 env 后调用）。 */
let shared: DelegationRegistry | null = null;
export function sharedRegistry(): DelegationRegistry {
  if (!shared) shared = new DelegationRegistry();
  return shared;
}
export function resetSharedRegistry(): void {
  shared = null;
}

export class DelegationRegistry {
  private readonly file: string;
  private items: PersistedDelegation[] | null = null;

  private loading?: Promise<PersistedDelegation[]>;
  private writing = Promise.resolve();

  constructor(root?: string) {
    const dir = root ?? process.env.PILOT_DELEGATION_ROOT ?? join(pilotHome(), pilotDataContainer());
    this.file = join(dir, "delegations.json");
  }

  /** 惰性加载 + 容错（损坏备份 .bak 后空集）。 */
  private async load(): Promise<PersistedDelegation[]> {
    if (this.items) return this.items;
    return this.loading ??= this.read();
  }

  private async read(): Promise<PersistedDelegation[]> {
    try {
      const raw = await readFile(this.file, "utf8");
      const parsed = JSON.parse(raw) as PersistedDelegation[];
      this.items = Array.isArray(parsed) ? parsed : [];
    } catch (err) {
      const code = (err as { code?: string }).code;
      if (code !== "ENOENT") await rename(this.file, `${this.file}.bak`).catch(() => {});
      this.items = [];
    }
    return this.items;
  }

  private async save(): Promise<void> {
    const snapshot = JSON.stringify(this.items ?? [], null, 2);
    const commit = this.writing.then(async () => {
      await mkdir(join(this.file, ".."), { recursive: true, mode: 0o700 });
      const tmp = this.file + "." + crypto.randomUUID() + ".tmp";
      try {
        await writeFile(tmp, snapshot, { mode: 0o600, flag: "wx" });
        await rename(tmp, this.file);
      } finally {
        await rm(tmp, { force: true });
      }
    });
    this.writing = commit.catch(() => {});
    await commit;
  }

  /** 新建委派（初始 pending）。 */
  async create(input: CreateInput): Promise<DelegationInfo> {
    const items = await this.load();
    const now = Date.now();
    const d: PersistedDelegation = {
      id: rid(),
      parentId: input.parentId,
      title: input.title,
      role: input.role,
      status: "pending",
      task: input.task,
      expectedOutput: input.expectedOutput,
      model: input.model,
      startedAt: now,
    };
    items.unshift(d); // 新→旧
    await this.save();
    return delegationSummary(d);
  }

  /** 状态迁移（含合法性校验与时间戳维护）。 */
  async transition(id: string, to: DelegationStatus, patch?: Partial<Pick<DelegationInfo, "sessionId" | "error" | "resultPreview" | "title">> & { fullText?: string }): Promise<DelegationInfo> {
    const items = await this.load();
    const d = items.find((x) => x.id === id);
    if (!d) throw new Error(`delegation not found: ${id}`);
    if (!TRANSITIONS[d.status].includes(to)) {
      throw new Error(`illegal transition ${d.status} → ${to} (${id})`);
    }
    d.status = to;
    if (to === "running") d.startedAt = Date.now();
    if (to === "completed" || to === "failed" || to === "stopped") d.endedAt = Date.now();
    if (patch) Object.assign(d, patch);
    await this.save();
    return delegationSummary(d);
  }

  /** 非迁移式字段更新（bind sessionId 等；不改状态）。 */
  async patch(id: string, patch: Partial<Pick<DelegationInfo, "sessionId" | "title" | "resultPreview">> & { fullText?: string }): Promise<DelegationInfo> {
    const items = await this.load();
    const d = items.find((x) => x.id === id);
    if (!d) throw new Error(`delegation not found: ${id}`);
    Object.assign(d, patch);
    await this.save();
    return delegationSummary(d);
  }

  /** 单查（含全文；内部用）。 */
  async get(id: string): Promise<PersistedDelegation | null> {
    const items = await this.load();
    return items.find((x) => x.id === id) ?? null;
  }

  /** 按父会话过滤（新→旧）。 */
  async listByParent(parentId: string): Promise<DelegationInfo[]> {
    const items = await this.load();
    return items.filter((x) => x.parentId === parentId).map(delegationSummary);
  }

  /** 全量（对账/调试用）。 */
  async listAll(): Promise<DelegationInfo[]> {
    const items = await this.load();
    return items.map(delegationSummary);
  }

  /** 启动对账：running/pending 无存活会话 → interrupted。 */
  async reconcileStale(): Promise<number> {
    const items = await this.load();
    let n = 0;
    for (const d of items) {
      if ((d.status === "running" || d.status === "pending") && TRANSITIONS[d.status].includes("interrupted")) {
        d.status = "interrupted";
        d.endedAt = Date.now();
        n++;
      }
    }
    if (n > 0) await this.save();
    return n;
  }

  /** 结果写回（preview 截 500 + 全文）。 */
  static preview(text: string): string {
    return text.length > 500 ? `${text.slice(0, 500)}…` : text;
  }
}
