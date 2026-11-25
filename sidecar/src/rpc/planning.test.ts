// 规划域 RPC 测试（PP-03 Task 3）：逐方法参数校验与往返（store 语义
// 已在 planning/store.test.ts 覆盖）。
import { beforeAll, describe, expect, test } from "bun:test";
import { mkdtemp } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { PlanningStore } from "../planning/store";
import { planningRoutes, setPlanningStoreForTesting } from "./planning";

describe("planning rpc", () => {
  beforeAll(async () => {
    setPlanningStoreForTesting(new PlanningStore(await mkdtemp(join(tmpdir(), "planrpc-"))));
  });

  test("createTodo → listTodos → completeTodo 全链", async () => {
    const t = (await planningRoutes.createTodo({ title: "检查构建", priority: "high", dueAt: 123 })) as any;
    expect(t.id).toMatch(/^todo-/);
    const open = (await planningRoutes.listTodos({ status: "open" })) as any;
    expect(open.todos).toHaveLength(1);
    await planningRoutes.completeTodo({ id: t.id });
    const after = (await planningRoutes.listTodos({})) as any;
    expect(after.todos[0].status).toBe("completed");
    await expect(planningRoutes.listTodos({ status: "bad" })).rejects.toThrow(/status/);
  });

  test("createTodo 校验：空 title / 非法 priority", async () => {
    await expect(planningRoutes.createTodo({ title: "" })).rejects.toThrow(/title/);
    await expect(planningRoutes.createTodo({ title: "x", priority: "urgent" })).rejects.toThrow(/priority/);
  });

  test("event 校验与往返", async () => {
    const ev = (await planningRoutes.createCalendarEvent({ title: "评审", startAt: 1000, endAt: 2000 })) as any;
    expect(ev.id).toMatch(/^ev-/);
    await expect(planningRoutes.createCalendarEvent({ title: "x" })).rejects.toThrow(/startAt/);
    const upd = (await planningRoutes.updateCalendarEvent({ id: ev.id, title: "改", startAt: 3000 })) as any;
    expect(upd.startAt).toBe(3000);
  });

  test("reminder 校验与 ack", async () => {
    const t = (await planningRoutes.createTodo({ title: "x" })) as any;
    const r = (await planningRoutes.createReminder({ targetType: "todo", targetId: t.id, triggerAt: 99 })) as any;
    expect(r.acked).toBe(false);
    await planningRoutes.ackReminder({ id: r.id });
    await expect(planningRoutes.createReminder({ targetType: "event", targetId: "x", triggerAt: 1 })).rejects.toThrow(/targetType/);
    await expect(planningRoutes.createReminder({ targetType: "todo", targetId: "x", triggerAt: 0 })).rejects.toThrow(/triggerAt/);
  });

  test("group/tag 校验", async () => {
    const g = (await planningRoutes.createGroup({ name: "工作", scope: "todo" })) as any;
    expect((await planningRoutes.listGroups() as any).groups).toHaveLength(1);
    await expect(planningRoutes.createGroup({ name: "x", scope: "both" })).rejects.toThrow(/scope/);
    await planningRoutes.createTag({ name: "急" });
    await expect(planningRoutes.createTag({ name: "" })).rejects.toThrow(/name/);
    void g;
  });
});
