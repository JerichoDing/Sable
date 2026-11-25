import { describe, expect, test } from "bun:test";
import type { NativeSession } from "../native/bridge";
import {
  buildCollabBoundaryExtension,
  canMountDelegationTools,
  delegationToolsFor,
} from "./delegation-tools";

function fakeNative(
  handler?: (capability: string, action: string, args: unknown, timeoutMs?: number) => unknown,
  supported = true,
) {
  const calls: Array<{ capability: string; action: string; args: unknown; timeoutMs?: number }> = [];
  const native: NativeSession = {
    has: (cap) => supported && cap === "collab",
    async call(capability, action, args, _signal, timeoutMs) {
      calls.push({ capability, action, args, timeoutMs });
      return handler ? handler(capability, action, args, timeoutMs) : { ok: true, action };
    },
  };
  return { native, calls };
}

describe("delegationToolsFor (NativeBridge v2 collab)", () => {
  test("mounts all 11 delegation tools for normal parent chat", () => {
    const { native } = fakeNative();
    const tools = delegationToolsFor(native);
    expect(tools).toHaveLength(11);
    expect(tools.map((t) => t.name).sort()).toEqual([
      "answer_delegation_question",
      "continue_delegation",
      "delegate_agent",
      "delegate_agents",
      "get_delegation_results",
      "list_available_agent_models",
      "list_delegations",
      "set_delegation_thinking_level",
      "stop_delegation",
      "stop_delegations",
      "wait_for_delegations",
    ]);
  });

  test("strictly forbids mounting for Team Bot, readOnly, noDelegation, or child delegation sessions", () => {
    const { native } = fakeNative();
    expect(canMountDelegationTools(native, { scoped: true })).toBe(false);
    expect(delegationToolsFor(native, { scoped: true })).toEqual([]);
    expect(delegationToolsFor(native, { readOnly: true })).toEqual([]);
    expect(delegationToolsFor(native, { noDelegation: true })).toEqual([]);
    expect(delegationToolsFor(native, { triggeredBy: "delegation" })).toEqual([]);
    expect(delegationToolsFor(fakeNative(undefined, false).native)).toEqual([]);
  });

  test("routes delegate_agent and wait_for_delegations with toolCallId and extended timeout", async () => {
    const { native, calls } = fakeNative();
    const byName = new Map(delegationToolsFor(native).map((t) => [t.name, t]));

    await (byName.get("delegate_agent")!.execute as any)("tc-1", {
      task: "Analyze tests",
      role: "explore",
    });
    expect(calls[0]).toEqual({
      capability: "collab",
      action: "delegate",
      args: { toolCallId: "tc-1", task: "Analyze tests", role: "explore" },
      timeoutMs: undefined,
    });

    await (byName.get("wait_for_delegations")!.execute as any)("tc-2", {
      mode: "all",
      timeoutSeconds: 7200,
    });
    expect(calls[1]).toEqual({
      capability: "collab",
      action: "wait",
      args: { mode: "all", timeoutSeconds: 7200 },
      timeoutMs: 7_230_000,
    });
  });
});

describe("buildCollabBoundaryExtension (agent_before_settle)", () => {
  test("injects hidden sable-collaboration-result and forces continue until settled", async () => {
    let round = 0;
    const { native, calls } = fakeNative((_cap, action, args) => {
      if (action === "boundary") {
        round++;
        if (round === 1) {
          return {
            settled: false,
            continue: true,
            status: "converged",
            summary: "Child d-1 completed with report",
            receipts: [{ id: "d-1", status: "completed", turnCount: 2 }],
          };
        }
        return { settled: true, continue: false, status: "settled" };
      }
      return args;
    });

    let handler: ((event: any) => Promise<any>) | undefined;
    buildCollabBoundaryExtension(native).factory({
      on(name: string, fn: any) {
        if (name === "agent_before_settle") handler = fn;
        return () => {};
      },
    } as any);

    expect(handler).toBeDefined();

    // Aborted runs never block at boundary.
    expect(await handler!({ type: "agent_before_settle", outcome: "aborted" })).toBeUndefined();
    expect(calls).toHaveLength(0);

    // First completed boundary returns undelivered child result & continue=true.
    const first = await handler!({ type: "agent_before_settle", outcome: "completed" });
    expect(first).toEqual({
      continue: true,
      entries: [
        {
          type: "custom_message",
          customType: "sable-collaboration-result",
          content: "Child d-1 completed with report",
          display: false,
          details: {
            status: "converged",
            receipts: [{ id: "d-1", status: "completed", turnCount: 2 }],
            pendingIds: [],
          },
        },
      ],
    });
    expect(calls[0].timeoutMs).toBe(7_230_000);

    // Second completed boundary passes accumulated receipt and settles cleanly.
    const second = await handler!({ type: "agent_before_settle", outcome: "completed" });
    expect(second).toBeUndefined();
    expect(calls[1].args).toEqual({
      receipts: [{ id: "d-1", status: "completed", turnCount: 2 }],
    });
  });

  test("does not register hook for Team Bot sessions", () => {
    const { native } = fakeNative();
    let registered = false;
    buildCollabBoundaryExtension(native, { scoped: true }).factory({
      on() {
        registered = true;
        return () => {};
      },
    } as any);
    expect(registered).toBe(false);
  });
});
