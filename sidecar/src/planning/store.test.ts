// 规划存储测试（PP-03 Task 2）：CRUD、持久化、损坏容错、过滤。
import { beforeEach, describe, expect, test } from "bun:test";
import { mkdtemp, writeFile, readFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { PlanningStore } from "./store";

let root: string;

beforeEach(async () => {
  root = await mkdtemp(join(tmpdir(), "pilot-plan-"));
  });

describe("PlanningStore", () => {
  test("todo CRUD + 过滤 + 全量更新清字段", async () => {
        const s = new PlanningStore(root);
    const t = await s.createTodo({ title: "检查构建", priority: "high", dueAt: 100 });
    expect(t.id).toMatch(/^todo-/);
    expect(t.status).toBe("open");

    const upd = await s.updateTodo({ id: t.id, title: "检查构建", status: "open" });
    expect(upd.priority).toBeUndefined(); // 零值清除
    expect(upd.dueAt).toBeUndefined();

    await s.completeTodo(t.id);
    const open = await s.listTodos({ status: "open" });
    expect(open).toHaveLength(0);
    const all = await s.listTodos();
    expect(all).toHaveLength(1);
    expect(all[0].status).toBe("completed");

    await expect(s.completeTodo("todo-none")).rejects.toThrow(/unknown todo/);
  });

  test("event 创建/范围过滤/更新", async () => {
    const s = new PlanningStore(root);
    const e1 = await s.createEvent({ title: "评审", startAt: 1000, endAt: 2000 });
    await s.createEvent({ title: "晚些", startAt: 5000 });
    expect(e1.id).toMatch(/^ev-/);
    const window = await s.listEvents({ startAt: 500, endAt: 3000 });
    expect(window.map((e) => e.title)).toEqual(["评审"]);
    const upd = await s.updateEvent({ ...e1, notes: "改期说明" });
    expect(upd.notes).toBe("改期说明");
    await expect(s.updateEvent({ id: "ev-x", title: "t", startAt: 1 })).rejects.toThrow(/unknown event/);
  });

  test("reminder 创建/ack；group/tag", async () => {
    const s = new PlanningStore(root);
    const t = await s.createTodo({ title: "x" });
    const r = await s.createReminder({ targetType: "todo", targetId: t.id!, triggerAt: 42 });
    expect(r.acked).toBe(false);
    await s.ackReminder(r.id!);
    expect((await s.listReminders())[0].acked).toBe(true);
    await expect(s.ackReminder("rem-nope")).rejects.toThrow(/unknown reminder/);

    const g = await s.createGroup({ name: "工作", scope: "todo" });
    const tag = await s.createTag({ name: "急" });
    expect((await s.listGroups())[0].id).toBe(g.id);
    expect((await s.listTags())[0].name).toBe("急");
  });

  test("持久化：新实例读到旧数据", async () => {
    const s = new PlanningStore(root);
    await s.createTodo({ title: "持久化项" });
    const s2 = new PlanningStore(root);
    const all = await s2.listTodos();
    expect(all.map((t) => t.title)).toContain("持久化项");
    // 文件确实落盘。
    const raw = JSON.parse(await readFile(join(root, "planning-v1.json"), "utf8"));
        expect(raw.todos).toHaveLength(1);
  });

  test("损坏文件报错且不覆盖", async () => {
    await writeFile(join(root,"todos.json"),"{broken json");
    const store=new PlanningStore(root);
    await expect(store.listTodos()).rejects.toThrow();
    await expect(store.createTodo({title:"must not write"})).rejects.toThrow();
    expect(await readFile(join(root,"todos.json"),"utf8")).toBe("{broken json");
  });
  test("并发实例原子提交且保留原文件", async()=>{
    await writeFile(join(root,"todos.json"),JSON.stringify([{id:"legacy",title:"old",status:"open"}]));
    await Promise.all(Array.from({length:30},(_,i)=>new PlanningStore(root).createTodo({title:String(i)})));
    const store=new PlanningStore(root);
    expect(await store.listTodos()).toHaveLength(31);
    expect(JSON.parse(await readFile(join(root,"todos.json"),"utf8"))).toHaveLength(1);
    const todos=await store.listTodos();todos[0].title="mutated";
    expect((await store.listTodos())[0].title).toBe("old");
  });
  test("删除目标同时移除提醒；送达不等于确认；推迟重置送达",async()=>{
    const s=new PlanningStore(root);const todo=await s.createTodo({title:"task"});
    const r=await s.createReminder({targetId:todo.id,targetType:"todo",triggerAt:10});
    await s.change({entity:"reminder",action:"delivered",id:r.id,triggerAt:11});
    expect((await s.listReminders())[0]).toMatchObject({acked:false,deliveredAt:11});
    await s.change({entity:"reminder",action:"snooze",id:r.id,triggerAt:20});
    expect((await s.listReminders())[0].deliveredAt).toBeUndefined();
    await s.change({entity:"todo",action:"delete",id:todo.id});
    expect(await s.listReminders()).toHaveLength(0);
  });
});
