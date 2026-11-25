// 委派执行引擎（PP-06 Task 3）：并发池 + 队列 + 子会话生命周期。
//
// 并发模型：进程级池（默认 3，PILOT_DELEGATION_MAX 可调）；池满入队
// pending，终态回调放行队头。子会话完成判定用 prompt() promise resolve
// （session.ts 契约：回合完成后 resolve）；结果文本取 message-end 事件
// 的 assistant 终态 Text（事件流闭包捕获——不依赖 PiSession 内部状态，
// echo/pi 双实现天然一致）。
//
// 停止语义：stop 调子会话 abort()（SDK 停当前回合）后立即标 stopped，
// 不等 prompt promise（abort 后 resolve/reject 都不再迁移状态——终态
// 幂等保护）。父会话 abort 不级联子会话（D-PP6 决策：子会话独立生命
// 周期，UI 可单独停）。
import type { DelegationInfo, Event, SessionRequest } from "../protocol";
import type { LocalSession, SessionFactory } from "../session";
import { DelegationRegistry } from "./registry";

/** 引擎依赖的子会话 spawn 面（生产 = sessionFactory；测试注入 fake）。 */
export type ChildSpawner = (req: SessionRequest, emit: (e: Event) => void) => Promise<LocalSession>;

export interface DelegateInput {
  parentId: string;
  title?: string;
  role?: string;
  task: string;
  expectedOutput?: string;
  model?: string;
}

function envMax(): number {
  const v = Number(process.env.PILOT_DELEGATION_MAX);
  return Number.isFinite(v) && v > 0 ? Math.floor(v) : 3;
}

// Only active work needs a process-local handle for stopDelegation.
const activeEngines = new Map<string, DelegationEngine>();
export function activeDelegation(id: string) { return activeEngines.get(id); }

export class DelegationEngine {
  private readonly registry: DelegationRegistry;
  private readonly spawner: ChildSpawner;
  /** 父会话请求模板（projectRoot/readOnly 继承；D-PP6c）。 */
  private readonly parentReq: SessionRequest;
  /** 父会话 id（委派归属过滤用；bind 后固定）。 */
  private parentID: string;
  /** dispatch single-flight：避免并发 start 在首个子会话登记前重复占槽。 */
  private dispatchActive = false;
  private dispatchQueued = false;
  /** 父连接的 emit（委派事件经父连接推送 UI）。 */
  private readonly emit: (e: Event) => void;
  /** id → 子会话句柄（running 中）。 */
  private readonly children = new Map<string, { session: LocalSession; settled: boolean; capture: {text: string} }>();
  /** 池上限。 */
  private readonly max: number;

  constructor(
    registry: DelegationRegistry,
    parentID: string,
    parentReq: SessionRequest,
    emit: (e: Event) => void,
    spawner: ChildSpawner,
    max?: number,
  ) {
    this.registry = registry;
    this.parentID = parentID;
    this.parentReq = parentReq;
    this.emit = emit;
    this.spawner = spawner;
    this.max = max ?? envMax();
  }

  /** 父会话 id（工具组绑定用）。 */
  parentId(): string {
    return this.parentID;
  }

  /** bind 会话 id（create 后一次性；占位 "pending" 才覆盖）。 */
  bind(parentID: string): void {
    if (this.parentID === "pending") this.parentID = parentID;
  }

  /** 本父会话的委派列表（工具 list 用）。 */
  async listForParent(): Promise<DelegationInfo[]> {
    return this.registry.listByParent(this.parentID);
  }

  /** 精读结果文本（full=全文；不存在返回 null）。 */
  async resultOf(id: string, full: boolean): Promise<string | null> {
    const d = await this.registry.get(id);
    if (!d || d.parentId !== this.parentId()) return null;
    return full ? d.fullText ?? d.resultPreview ?? "" : `[${d.status}] ${d.resultPreview ?? ""}`;
  }

  /** 发起委派（不等待；池满排队）。返回委派快照。 */
  async start(input: DelegateInput): Promise<DelegationInfo> {
    const d = await this.registry.create(input);
    await this.notify(d);
    void this.dispatch();
    return d;
  }

  /** 尝试把 pending 队头派入池（空位时）。single-flight 保证并发
   * start/finish 不会在 launch 尚未登记 running 时重复占用同一槽位。 */
  private async dispatch(): Promise<void> {
    if (this.dispatchActive) {
      this.dispatchQueued = true;
      return;
    }
    this.dispatchActive = true;
    try {
      do {
        this.dispatchQueued = false;
        const pending = (await this.registry.listAll()).filter(
          (x) => x.status === "pending" && x.parentId === this.parentId() && activeEngines.get(x.id) === this,
        );
        for (const p of pending) {
          if (this.runningCount() >= this.max) break;
          await this.launch(p);
        }
      } while (this.dispatchQueued);
    } finally {
      this.dispatchActive = false;
    }
  }

  private runningCount(): number {
    let n = 0;
    for (const v of this.children.values()) if (!v.settled) n++;
    return n;
  }

  private async launch(d: DelegationInfo): Promise<void> {
    const capture = { text: "" };
    // Collect the child transcript privately for delegation results.
    const childEmit = (e: Event) => {
      if (e.type === "message-end" && e.role === "assistant" && e.text) capture.text = e.text;
      // Child transcript belongs to the child. Parent receives delegation updates.
    };
    try {
      const session = await this.spawner(
        // 继承父请求（projectRoot/readOnly/attachedDirs 等）。
        { ...this.parentReq, sessionId: undefined, model: d.model || this.parentReq.model },
        childEmit,
      );
      if ((await this.registry.get(d.id))?.status !== "pending") { await session.close(); return; }
      const entry = { session, settled: false, capture };
      this.children.set(d.id, entry);
      let running: DelegationInfo;
      try {
        running = await this.registry.transition(d.id, "running", { sessionId: session.id });
      } catch (error) {
        this.children.delete(d.id);
        await session.close();
        throw error;
      }
      if (entry.settled) return;
      await this.notify(running);
      // fire-and-forget：回合终态后结算。
      void session.prompt(d.task).then(
        () => void this.finish(d.id, "completed", capture.text),
        (err: unknown) => void this.finish(d.id, "failed", capture.text, err instanceof Error ? err.message : String(err)),
      );
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      if ((await this.registry.get(d.id))?.status === "stopped") return;
      const failed = await this.registry.transition(d.id, "failed", { error: msg });
      await this.notify(failed);
      void this.dispatch(); // spawn 失败也要放行队列
    }
  }

  /** 终态结算（幂等：二次调用直接返回）。 */
  private async finish(id: string, status: "completed" | "failed", text: string, errMsg?: string): Promise<void> {
    const entry = this.children.get(id);
    if (!entry || entry.settled) return;
    entry.settled = true;
    const done = await this.registry.transition(id, status, {
      resultPreview: DelegationRegistry.preview(text),
      fullText: text,
      error: errMsg,
    });
    await this.notify(done);
    void this.dispatch();
  }

  /** 手动停止（pending 直接终态；running abort 子会话）。 */
  async stop(id: string): Promise<DelegationInfo> {
    const d = await this.registry.get(id);
    if (!d || d.parentId !== this.parentId()) throw new Error(`delegation not found: ${id}`);
    if (d.status === "pending") {
      const stopped = await this.registry.transition(id, "stopped");
      await this.notify(stopped);
      return stopped;
    }
    const entry = this.children.get(id);
    if (!entry) throw new Error(`delegation ${id} not running in this process`);
    entry.settled = true; // 先占终态位，abort 后的 resolve/reject 不再迁移
    try { await entry.session.abort(); } catch (error) { entry.settled = false; throw error; }
    const stopped = await this.registry.transition(id, "stopped");
    await this.notify(stopped);
    void this.dispatch();
    return stopped;
  }

  /** 已完成委派追加指令（复活 running）。 */
  async continue(id: string, message: string): Promise<DelegationInfo> {
    const d = await this.registry.get(id);
    if (!d || d.parentId !== this.parentId()) throw new Error(`delegation not found: ${id}`);
    if (d.status !== "completed") throw new Error(`continue 仅支持 completed（当前 ${d.status}）`);
    if (!d.sessionId) throw new Error("delegation has no session to continue");
    const running = await this.registry.transition(id, "running");
    await this.notify(running);
    // 子会话池复用：句柄仍在则直接 prompt；不在则由上层重建（首版：
    // sidecar 存续期内句柄在）。
    const entry = this.children.get(id);
    if (!entry) {
      const revived = await this.registry.transition(id, "failed", { error: "child session unavailable" });
      await this.notify(revived);
      return revived;
    }
    entry.settled = false;
    entry.capture.text = "";
    void entry.session.prompt(message).then(
      () => void this.finish(id, "completed", [d.fullText, entry.capture.text].filter(Boolean).join("\n\n")),
      (err: unknown) => void this.finish(id, "failed", d.fullText ?? "", err instanceof Error ? err.message : String(err)),
    );
    return running;
  }

  /** delegation-update 事件推送。 */
  private async notify(d: DelegationInfo): Promise<void> {
    if (d.status === "running" || d.status === "pending") activeEngines.set(d.id, this);
    else activeEngines.delete(d.id);
    this.emit({ type: "delegation-update", sessionId: d.parentId, delegation: d });
  }
}
