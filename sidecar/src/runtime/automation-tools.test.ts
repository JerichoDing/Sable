import { describe, expect, test } from "bun:test";
import type { NativeSession } from "../native/bridge";
import { automationToolsFor } from "./automation-tools";

function fakeNative(supported = true) {
  const calls: Array<{ cap: string; action: string; args: unknown }> = [];
  const native: NativeSession = {
    has: (cap) => supported && cap === "automation",
    async call(cap, action, args) {
      calls.push({ cap, action, args });
      return { ok: true, action };
    },
  };
  return { native, calls };
}

describe("automationToolsFor (NativeBridge v2 automation)", () => {
  test("mounts all 7 automation tools for standard sessions", async () => {
    const { native, calls } = fakeNative();
    const tools = automationToolsFor(native);
    expect(tools.map((t) => t.name)).toEqual([
      "list_workspaces",
      "list_automations",
      "get_automation",
      "create_automation",
      "update_automation",
      "delete_automation",
      "run_automation_now",
    ]);

    await (tools[3].execute as any)("tc-1", { name: "Daily Check", prompt: "Check PRs", sched: "daily", at: "09:00" });
    expect(calls[0]).toEqual({
      cap: "automation",
      action: "create_automation",
      args: { name: "Daily Check", prompt: "Check PRs", sched: "daily", at: "09:00" },
    });
  });

  test("restricts readOnly and delegation sessions to read-only queries", () => {
    const { native } = fakeNative();
    expect(automationToolsFor(native, { readOnly: true }).map((t) => t.name)).toEqual([
      "list_workspaces",
      "list_automations",
      "get_automation",
    ]);
    expect(automationToolsFor(native, { triggeredBy: "delegation" }).map((t) => t.name)).toEqual([
      "list_workspaces",
      "list_automations",
      "get_automation",
    ]);
    expect(automationToolsFor(fakeNative(false).native)).toEqual([]);
  });
});
