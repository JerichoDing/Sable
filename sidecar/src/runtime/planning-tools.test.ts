import { describe, expect, test } from "bun:test";
import type { NativeSession } from "../native/bridge";
import { planningToolsFor } from "./planning-tools";

function fakeNative(supported = true): {
  native: NativeSession;
  calls: Array<{ capability: string; action: string; args: unknown }>;
} {
  const calls: Array<{ capability: string; action: string; args: unknown }> = [];
  return {
    calls,
    native: {
      has: (cap) => supported && cap === "planning",
      async call(capability, action, args) {
        calls.push({ capability, action, args });
        return { ok: true, action, args };
      },
    },
  };
}

describe("planningToolsFor (NativeBridge v2, 25 tools)", () => {
  test("mounts all 25 planning_* tools when enabled", () => {
    const { native } = fakeNative();
    const tools = planningToolsFor(native);
    expect(tools).toHaveLength(25);
    const names = tools.map((t) => t.name).sort();
    expect(names).toEqual([
      "planning_acknowledge_reminder",
      "planning_complete_todo",
      "planning_create_calendar_event",
      "planning_create_group",
      "planning_create_reminder",
      "planning_create_tag",
      "planning_create_todo",
      "planning_delete_calendar_event",
      "planning_delete_group",
      "planning_delete_reminder",
      "planning_delete_tag",
      "planning_delete_todo",
      "planning_get_calendar_event",
      "planning_get_todo",
      "planning_list_active_reminders",
      "planning_list_calendar_events",
      "planning_list_groups",
      "planning_list_tags",
      "planning_list_todos",
      "planning_snooze_reminder",
      "planning_update_calendar_event",
      "planning_update_group",
      "planning_update_reminder",
      "planning_update_tag",
      "planning_update_todo",
    ]);
  });

  test("filters tools for readOnly and calendarEnabled=false", () => {
    const { native } = fakeNative();
    const ro = planningToolsFor(native, { readOnly: true });
    expect(ro.map((t) => t.name).sort()).toEqual([
      "planning_get_calendar_event",
      "planning_get_todo",
      "planning_list_active_reminders",
      "planning_list_calendar_events",
      "planning_list_groups",
      "planning_list_tags",
      "planning_list_todos",
    ]);

    const noCal = planningToolsFor(native, { calendarEnabled: false });
    expect(noCal).toHaveLength(20);
    expect(noCal.some((t) => t.name.includes("calendar"))).toBe(false);

    expect(planningToolsFor(native, { planningEnabled: false })).toEqual([]);
    expect(planningToolsFor(fakeNative(false).native)).toEqual([]);
  });

  test("normalizes ISO dates and partial patches via NativeBridge", async () => {
    const { native, calls } = fakeNative();
    const byName = new Map(planningToolsFor(native).map((t) => [t.name, t]));

    await (byName.get("planning_create_todo")!.execute as any)("1", {
      title: "写周报",
      dueAt: "2026-11-26T23:59:00+08:00",
    });
    expect(calls[0]).toEqual({
      capability: "planning",
      action: "create_todo",
      args: {
        title: "写周报",
        dueAt: Date.parse("2026-11-26T23:59:00+08:00"),
      },
    });

    // Partial patch does not send omitted fields or force status=open.
    await (byName.get("planning_update_todo")!.execute as any)("2", {
      id: "todo-1",
      priority: "high",
      expectedUpdatedAt: 1000,
    });
    expect(calls[1].args).toEqual({
      id: "todo-1",
      priority: "high",
      expectedUpdatedAt: 1000,
    });

    await expect(
      (byName.get("planning_create_todo")!.execute as any)("3", { title: "bad", dueAt: "not-a-date" }),
    ).rejects.toThrow(/无法解析/);
  });
});
