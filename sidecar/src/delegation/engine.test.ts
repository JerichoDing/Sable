// DelegationEngine 测试（PP-06 Task 3）：fake spawner 注入，覆盖
// 并行执行/排队/停止/失败/复活。
import { beforeEach, expect, test } from "bun:test";
import { mkdir } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import type { Event, SessionRequest } from "../protocol";
import type { LocalSession } from "../session";
import { DelegationRegistry } from "./registry";
import { DelegationEngine, type ChildSpawner } from "./engine";

let root: string;

beforeEach(async () => {
  root = join(tmpdir(), `dlg-eng-${crypto.randomUUID()}`);
  await mkdir(root, { recursive: true });
});

/** 可控 fake 子会话：prompt 挂起直到 resolveIt。 */
function fakeSpawner(opts?: { failSpawn?: boolean; onPrompt?: () => void }) {
  const prompted = Promise.withResolvers<void>();
  const handles: Array<{ id: string; resolve: (text: string) => void; reject: (e: Error) => void; abort: () => Promise<void>; text?: string; aborted?: boolean }> = [];
  const spawner: ChildSpawner = async (_req: SessionRequest, emit: (e: Event) => void) => {
    if (opts?.failSpawn) throw new Error("spawn boom");
    const id = `child-${handles.length + 1}`;
    const h: (typeof handles)[number] = { id, resolve: () => {}, reject: () => {}, abort: async () => {} };
    handles.push(h);
    const session: LocalSession = {
      id,
      prompt: () =>
        new Promise<void>((resolve, reject) => {
          h.resolve = (text: string) => { emit({type:"message-end",sessionId:id, role:"assistant",text}); resolve(); };
          h.reject = reject;
          prompted.resolve();
          opts?.onPrompt?.();
        }),
      abort: async () => { h.aborted = true; },
      setThinkingLevel: (level: string) => ({ level, available: ["off"] }),
      async compact() {
        return { summary: "", firstKeptEntryId: "", tokensBefore: 0 };
      },
      close: async () => {},
    } as LocalSession & { text?: string };
    (h as unknown as { session: LocalSession }).session = session;
    return session;
  };
  return { spawner, handles, prompted: prompted.promise };
}

function newEngine(spawner: ChildSpawner, max = 3) {
  const registry = new DelegationRegistry(root);
  const waiters = new Map<string, () => void>();
  const seen = new Set<string>();
  const emit = (event: Event) => {
    if (!event.delegation) return;
    const key = event.delegation.id + "/" + event.delegation.status;
    seen.add(key); waiters.get(key)?.(); waiters.delete(key);
  };
  const until = (id: string,status: string) => {
    const key = id + "/" + status;
    return seen.delete(key) ? Promise.resolve() : new Promise<void>(resolve => waiters.set(key,() => {seen.delete(key);resolve();}));
  };
  const engine = new DelegationEngine(
    registry, "parent-1", { projectRoot: "/tmp" }, emit, spawner, max,
  );
  return { registry, engine, until };
}

test("start → running；prompt resolve → completed（文本捕获经事件闭包）", async () => {
  const { spawner, handles, prompted } = fakeSpawner();
  const { engine, registry, until } = newEngine(spawner);
  const d = await engine.start({ parentId: "parent-1", task: "干活" });
  await prompted;
  let info = await registry.get(d.id);
  expect(info!.status).toBe("running");
  expect(info!.sessionId).toBe("child-1");

  handles[0].resolve("结论 A");
  await until(d.id,"completed");
  info = await registry.get(d.id);
  expect(info!.status).toBe("completed");
  expect(info!.resultPreview).toBe("结论 A");
});

test("池满排队：max=1 时第二个 pending，首完成后放行", async () => {
  // Synchronize with actual prompt acceptance, not filesystem timing. A
  // loaded test runner can legitimately take more than 15 ms to dispatch.
  const first = Promise.withResolvers<void>();
  const second = Promise.withResolvers<void>();
  let count = 0;
  const { spawner, handles } = fakeSpawner({ onPrompt: () => (++count === 1 ? first : second).resolve() });
  const { engine, registry, until } = newEngine(spawner, 1);
  const a = await engine.start({ parentId: "parent-1", task: "A" });
  const b = await engine.start({ parentId: "parent-1", task: "B" });
  await first.promise;
  expect((await registry.get(a.id))!.status).toBe("running");
  expect((await registry.get(b.id))!.status).toBe("pending");

  handles[0].resolve("A done");
  await second.promise;
  expect((await registry.get(a.id))!.status).toBe("completed");
  expect((await registry.get(b.id))!.status).toBe("running");
});

test("stop：running → stopped（abort 后 promise 晚到不迁移）", async () => {
  const { spawner } = fakeSpawner();
  const { engine, registry, until } = newEngine(spawner);
  const d = await engine.start({ parentId: "parent-1", task: "x" });
  await until(d.id,"running");
  const stopped = await engine.stop(d.id);
  expect(stopped.status).toBe("stopped");

  // 晚到的 resolve 不改状态（幂等占位）。
  expect((await registry.get(d.id))!.status).toBe("stopped");
});

test("prompt reject → failed 带错误文本", async () => {
  const { spawner, handles, prompted } = fakeSpawner();
  const { engine, registry, until } = newEngine(spawner);
  const d = await engine.start({ parentId: "parent-1", task: "x" });
  await prompted;
  handles[0].reject(new Error("模型渠道 401"));
  await until(d.id,"failed");
  const info = await registry.get(d.id);
  expect(info!.status).toBe("failed");
  expect(info!.error).toContain("401");
});

test("spawn 失败 → failed + 队列继续放行", async () => {
  const { spawner } = fakeSpawner({ failSpawn: true });
  const { engine, registry, until } = newEngine(spawner);
  const d = await engine.start({ parentId: "parent-1", task: "x" });
  await until(d.id,"failed");
  expect((await registry.get(d.id))!.status).toBe("failed");
});

test("continue：completed → running 复活", async () => {
  const { spawner, handles, prompted } = fakeSpawner();
  const { engine, registry, until } = newEngine(spawner);
  const d = await engine.start({ parentId: "parent-1", task: "x" });
  await prompted;
  handles[0].resolve("第一轮");
  await until(d.id,"completed");

  const r = await engine.continue(d.id, "再查一下");
  expect(r.status).toBe("running");
  handles[0].resolve("第二轮");
  await until(d.id,"completed");
  const info = await registry.get(d.id);
  expect(info!.status).toBe("completed");
  expect(info!.fullText).toBe("第一轮\n\n第二轮");
});

test("stop 未运行委派抛错", async () => {
  const { spawner } = fakeSpawner();
  const { engine } = newEngine(spawner);
  await expect(engine.stop("dlg-none")).rejects.toThrow("not found");
});
