import { describe, expect, test } from "bun:test";
import type { NativeSession } from "../native/bridge";
import { vaultToolsFor } from "./vault-tools";

describe("vaultToolsFor (Plan 03)", () => {
  test("exposes only vault_open (old vault_list/vault_read removed) with 8s timeout", async () => {
    const calls: Array<{ cap: string; action: string; args: unknown; timeoutMs?: number }> = [];
    const native: NativeSession = {
      has: (cap) => cap === "vault",
      async call(cap, action, args, _signal, timeoutMs) {
        calls.push({ cap, action, args, timeoutMs });
        return { status: "opened", relativePath: "notes/spec.md" };
      },
    };

    const tools = vaultToolsFor(native, {
      enabled: true,
      activeRoot: "/tmp/my-vault",
      displayName: "My Vault",
      allowWrites: false,
    });
    expect(tools.map((t) => t.name)).toEqual(["vault_open"]);

    const res = await (tools[0].execute as any)("1", {
      relativePath: "notes/spec.md",
      heading: "Architecture",
      focus: true,
    });
    expect(calls).toEqual([
      {
        cap: "vault",
        action: "open",
        args: { relativePath: "notes/spec.md", heading: "Architecture", focus: true },
        timeoutMs: 8_000,
      },
    ]);
    expect((res as any).content[0].text).toContain("opened");
  });

  test("returns empty when vault is disabled or native vault capability is absent", () => {
    const native: NativeSession = {
      has: (cap) => cap === "vault",
      async call() {
        return {};
      },
    };
    expect(vaultToolsFor(native, { enabled: false })).toEqual([]);
    expect(vaultToolsFor(native, { enabled: true, activeRoot: "" })).toEqual([]);
    expect(
      vaultToolsFor(
        { has: () => false, async call() { return {}; } },
        { enabled: true, activeRoot: "/tmp/v" },
      ),
    ).toEqual([]);
  });

  test("rejects empty relativePath and cancelled signal", async () => {
    const native: NativeSession = {
      has: () => true,
      async call() {
        return { status: "opened" };
      },
    };
    const [tool] = vaultToolsFor(native, { enabled: true, activeRoot: "/tmp/v" });
    await expect((tool.execute as any)("1", { relativePath: "   " })).rejects.toThrow(/relativePath/);

    const ac = new AbortController();
    ac.abort();
    await expect((tool.execute as any)("2", { relativePath: "a.md" }, ac.signal)).rejects.toThrow(/cancelled/);
  });
});
