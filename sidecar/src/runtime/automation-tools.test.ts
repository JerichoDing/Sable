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

  test("create and update advertise exactly the schedule options the host can store", async () => {
    const sql = await Bun.file(new URL("../../../internal/orchestration/automation/schema.sql", import.meta.url)).text();
    const columns = { sched: "sched", sessionMode: "session_mode", resultAttentionMode: "result_attention_mode" };
    const tools = automationToolsFor(fakeNative().native);
    for (const [field, column] of Object.entries(columns)) {
      const check = sql.match(new RegExp(`CHECK\\s*\\(\\s*${column}\\s+IN\\s*\\(([^)]+)\\)`, "i"));
      if (!check) throw new Error(`Missing enum constraint for ${column}`);
      const allowed = Array.from(check[1]!.matchAll(/'([^']+)'/g), match => match[1]!).sort();
      for (const name of ["create_automation", "update_automation"]) {
        const tool = tools.find(t => t.name === name)!;
        const schema = tool.parameters as { properties: Record<string, { enum?: string[] }> };
        expect(schema.properties[field]?.enum?.toSorted(), `${name}.${field}`).toEqual(allowed);
      }
    }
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
