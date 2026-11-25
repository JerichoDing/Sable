import { expect, test } from "bun:test";
import { teamToolsFor } from "./team-tools";
import type { NativeSession } from "../native/bridge";

test("goal tools require group capability and forward no caller identities", async () => {
  const calls: unknown[][] = [];
  const native: NativeSession = { has: c => c === "team", call: async (...args) => { calls.push(args); return { goal: { state: "paused" } }; } };
  expect(teamToolsFor(native)).toEqual([]);
  expect(teamToolsFor(undefined, true)).toEqual([]);
  expect(teamToolsFor(native, true, true)).toEqual([]);
  const tool = teamToolsFor(native, true)[0]!;
  const params = { action: "pause", goalId: "g", revision: 1, requestId: "r" };
  const abort = new AbortController();
  const result = await (tool.execute as any)("call", params, abort.signal);
  expect(calls).toEqual([["team", "goal", params, abort.signal]]);
  expect(JSON.parse(result.content[0].text).goal.state).toBe("paused");
  expect((tool.parameters as any).additionalProperties).toBe(false);
  expect((tool.parameters as any).properties.actor).toBeUndefined();
  abort.abort();
  await expect((tool.execute as any)("call", params, abort.signal)).rejects.toThrow("cancelled");
  expect(calls).toHaveLength(1);
  native.call = async () => { throw new Error("revoked"); };
  await expect((tool.execute as any)("call", params)).rejects.toThrow("revoked");
});

test("handoff tool forwards stable request and cancellation without source identities", async () => {
  const calls: unknown[][] = [];
  const native: NativeSession = { has: c => c === "team", call: async (...args) => { calls.push(args); return { id: "work", state: "open" }; } };
  const tool = teamToolsFor(native, true).find(t => t.name === "group_handoff")!;
  const args = { action: "send", requestId: "same-key", target: "peer", message: "check evidence" };
  const abort = new AbortController();
  await (tool.execute as any)("call", args, abort.signal);
  expect(calls).toEqual([["team", "handoff", args, abort.signal]]);
  expect((tool.parameters as any).properties.sourceRun).toBeUndefined();
  expect((tool.parameters as any).properties.actor).toBeUndefined();
  expect((tool.parameters as any).additionalProperties).toBe(false);
  abort.abort();
  await expect((tool.execute as any)("call", args, abort.signal)).rejects.toThrow("cancelled");
  expect(calls).toHaveLength(1);
});

test("scoped direct bot sessions expose DS-Bot roster, messaging, group and secret tools without goal/handoff", async () => {
  const calls: unknown[][] = [];
  const native: NativeSession = {
    has: c => c === "team",
    call: async (...args) => {
      calls.push(args);
      return { ok: true };
    },
  };
  const directTools = teamToolsFor(native, false, false, true);
  const names = directTools.map(t => t.name);
  expect(names).toContain("list_bots");
  expect(names).toContain("create_bot");
  expect(names).toContain("update_bot");
  expect(names).toContain("stop_bot");
  expect(names).toContain("message_bot");
  expect(names).toContain("create_group");
  expect(names).toContain("request_secret");
  expect(names).not.toContain("group_goal");
  expect(names).not.toContain("group_handoff");

  const msgTool = directTools.find(t => t.name === "message_bot")!;
  await (msgTool.execute as any)("call-1", { to: "coder", message: "run tests", replyTo: "me" });
  expect(calls[0]?.slice(0, 3)).toEqual(["team", "message_bot", { to: "coder", message: "run tests", replyTo: "me" }]);
});
