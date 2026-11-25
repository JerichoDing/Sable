// planning 工具测试（PP-03 Task 4）：schema/日期转换/越权 ID。
import { beforeAll, describe, expect, test } from "bun:test";
import { mkdtemp } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { PlanningStore } from "../planning/store";
import { planningToolsFor } from "./planning-tools";

function txt(r: { content: Array<{ text?: string }>; isError?: boolean }): string {
  return r.content.map((c) => c.text ?? "").join("\n");
}

describe("planning tools", () => {
  let tools: Map<string, any>;

  beforeAll(async () => {
    const store = new PlanningStore(await mkdtemp(join(tmpdir(), "plantool-")));
    tools = new Map(planningToolsFor(store).map((t) => [t.name, t]));
  });

  test("create → list → complete 闭环；ISO 日期转换", async () => {
    const c = await tools.get("planning_create_todo")!.execute("1", {
      title: "检查构建",
      priority: "high",
      dueAt: "2026-11-10T10:00:00+08:00",
    });
    expect(txt(c)).toContain("已创建清单");
    const id = /id=(todo-\w+)/.exec(txt(c))![1];

    const l = await tools.get("planning_list_todos")!.execute("2", {});
    expect(txt(l)).toContain("检查构建");

    await tools.get("planning_complete_todo")!.execute("3", { id });
    const after = await tools.get("planning_list_todos")!.execute("4", { status: "open" });
    expect(txt(after)).toContain("无匹配");
  });

  test("event + reminder + ack；数字时间戳透传", async () => {
    const e = await tools.get("planning_create_event")!.execute("5", { title: "评审", startAt: 1794300000000 });
    expect(txt(e)).toContain("已创建日程");
    const evId = /id=(ev-\w+)/.exec(txt(e))![1];

    const r = await tools.get("planning_create_reminder")!.execute("6", {
      targetType: "calendar_event",
      targetId: evId,
      triggerAt: 1794299000000,
    });
    expect(txt(r)).toContain("已设提醒");
    const remId = /id=(rem-\w+)/.exec(txt(r))![1];

    const l = await tools.get("planning_list_reminders")!.execute("7", {});
    expect(txt(l)).toContain("待触发");
    await tools.get("planning_ack_reminder")!.execute("8", { id: remId });
    const after = await tools.get("planning_list_reminders")!.execute("9", {});
    expect(txt(after)).toContain("已确认");
  });

  test("越权/非法输入 isError", async () => {
    const bad = await tools.get("planning_complete_todo")!.execute("a", { id: "todo-none" });
    expect(bad.isError).toBe(true);
    const badDate = await tools.get("planning_create_todo")!.execute("b", { title: "x", dueAt: "不是日期" });
    expect(badDate.isError).toBe(true);
    const badEvent = await tools.get("planning_create_event")!.execute("c", { title: "x", startAt: "啥" });
    expect(badEvent.isError).toBe(true);
  });
});
