import { afterEach, describe, expect, test } from "bun:test";
import { mkdtempSync, mkdirSync, symlinkSync, writeFileSync, rmSync, realpathSync, unlinkSync } from "node:fs";
import { homedir, tmpdir } from "node:os";
import { join, parse } from "node:path";
import { pathToFileURL } from "node:url";
import { createReadTool } from "@earendil-works/pi-coding-agent";
import { allowedRootsFor, PermissionGate } from "./permissions";
import type { Event } from "./protocol";
import { sessionRoutes } from "./rpc/sessions";
import { fakeSession, makeCtx } from "./rpc/testing";

const temps: string[] = [];
afterEach(() => { for (const p of temps.splice(0)) rmSync(p, { recursive: true, force: true }); });
function fixture() {
  const dir = mkdtempSync(join(tmpdir(), "permission-security-")); temps.push(dir);
  const root = join(dir, "Project"); const outside = join(dir, "outside");
  mkdirSync(root); mkdirSync(outside); writeFileSync(join(outside, "secret"), "fixture");
  const events: Event[] = [];
  return { dir, root, outside, events, gate: new PermissionGate("s", e => events.push(e), allowedRootsFor(root)) };
}

describe("fail-closed approvals", () => {
  for (const method of ["abort", "closeSession", "deleteSession"]) {
    test(`${method}: pending and late tools have zero side effects; stale approval rejected`, async () => {
      const { gate, events, root } = fixture(); let effects = 0;
      const execute = async () => { const result = await gate.handle({ toolName: "write", input: { path: "output", content: "x" } }); if (!result.block) effects++; };
      const pending = execute(); const id = events[0].requestId!;
      const { ctx } = makeCtx(); ctx.sessions.set("s", fakeSession("s", {
        permissions: gate,
        abort: async () => { await execute(); },
        close: async () => { await execute(); },
      }));
      const stopped = sessionRoutes[method]({ sessionId: "s", projectRoot: root }, ctx);
      await pending;
      expect(effects).toBe(0);
      await stopped;
      expect(effects).toBe(0); expect(events).toHaveLength(1);
      expect(gate.resolve(id, true)).toBe(false);
      expect((await gate.handle({ toolName: "read", input: { path: "output" } })).block).toBe(true);
    });
  }
  test("pending is registered before synchronous approval event delivery", async () => {
    let resolved = false;
    const gate = new PermissionGate("s", event => { resolved = gate.resolve(event.requestId!, true); });
    const result = gate.handle({ toolName: "bash", input: { command: "echo ok" } });
    expect(resolved).toBe(true); expect(await result).toEqual({});
  });
  test("emit failure rejects the request without leaving it pending", async () => {
    let id = "";
    const gate = new PermissionGate("s", event => { id = event.requestId!; throw new Error("transport closed"); });
    expect((await gate.handle({ toolName: "bash" })).block).toBe(true);
    expect(gate.resolve(id, true)).toBe(false);
  });
  test("approval cards show the requested action and redact assigned values", async () => {
    const { root } = fixture();
    const value = "fixture-credential-92";
    const events: Event[] = [];
    const gate = new PermissionGate("s", event => events.push(event), [root], root, [], [], true,
      [{ name: "BUILD", value }]);
    const cases = [
      { toolName: "bash", input: { command: `echo ${value}` }, visible: "echo [secret:BUILD]" },
      { toolName: "edit", input: { path: "notes.md", edits: [{ oldText: "old entry", newText: "new entry" }] }, visible: "new entry" },
      { toolName: "mcp_lookup", input: { query: "meeting notes", password: value }, visible: "meeting notes" },
    ];
    for (const { toolName, input, visible } of cases) {
      const waiting = gate.handle({ toolName, input });
      const request = events.at(-1)!;
      expect(request.toolInput).toContain(visible);
      expect(request.toolInput).not.toContain(value);
      gate.resolve(request.requestId!, false);
      await waiting;
    }
  });
  test("safe preview hides commands, content, credentials and unknown nested structures", async () => {
    const { gate, events } = fixture();
    const inputs = [
      { toolName: "bash", input: { command: "TOKEN=secret-env curl -H 'Authorization: Bearer secret-header' https://user:secret-password@host/?key=secret-query", password: "secret-field" } },
      { toolName: "write", input: { path: "notes.md", content: "secret-content", metadata: { auth: "secret-nested" } } },
      { toolName: "mcp_unknown", input: { payload: ["secret-opaque"] } },
    ];
    for (const input of inputs) {
      const waiting = gate.handle(input); const event = events.at(-1)!;
      expect(typeof event.toolInput).toBe("string"); expect(event.toolInput!.length).toBeLessThanOrEqual(1024);
      expect(JSON.stringify(event)).not.toContain("secret-");
      gate.resolve(event.requestId!, false); await waiting;
    }
    expect(events[1].toolInput).toContain("notes.md");
  });
});

describe("canonical path boundary", () => {
  test("existing symlink, new target below symlink, dangling link and loop cannot escape", async () => {
    const { gate, root, outside } = fixture();
    symlinkSync(outside, join(root, "escape"));
    symlinkSync(join(outside, "missing"), join(root, "dangling"));
    symlinkSync("loop", join(root, "loop"));
    for (const path of ["escape/secret", "escape/new/child", "dangling", "dangling/child", "loop/child"]) {
      expect((await gate.handle({ toolName: "read", input: { path } })).block).toBe(true);
    }
  });
  test("approval rechecks a parent symlink swapped while permission was pending", async () => {
    const { gate, root, outside, events } = fixture(); mkdirSync(join(root, "inside"));
    const alias = join(root, "alias"); symlinkSync(join(root, "inside"), alias);
    const waiting = gate.handle({ toolName: "write", input: { path: "alias/new", content: "fixture" } });
    unlinkSync(alias); symlinkSync(outside, alias);
    expect(gate.resolve(events[0].requestId!, true)).toBe(true);
    expect((await waiting).block).toBe(true);
  });
  test("a replaced cwd symlink does not change the previously authorized root", async () => {
    const { root, outside, dir } = fixture(); const cwd = join(dir, "cwd"); symlinkSync(root, cwd);
    const gate = new PermissionGate("s", () => {}, allowedRootsFor(cwd), cwd);
    unlinkSync(cwd); symlinkSync(outside, cwd);
    expect((await gate.handle({ toolName: "read", input: { path: "secret" } })).block).toBe(true);
  });
  test("safe symlink, nearest existing parent and canonical root aliases are allowed", async () => {
    const { root, dir, gate } = fixture(); mkdirSync(join(root, "inside"));
    symlinkSync(join(root, "inside"), join(root, "alias"));
    expect(await gate.handle({ toolName: "read", input: { path: "alias/new/deep/file" } })).toEqual({});
    const rootAlias = join(dir, "root-alias"); symlinkSync(root, rootAlias);
    expect(allowedRootsFor(rootAlias, [root])).toEqual([realpathSync(root)]);
  });
  test("filesystem root is retained, home paths use HOME, relative roots resolve", async () => {
    const fsRoot = parse(homedir()).root;
    expect(allowedRootsFor(fsRoot)).toEqual([fsRoot]);
    expect(await new PermissionGate("s", () => {}, [fsRoot]).handle({ toolName: "read", input: { path: homedir() } })).toEqual({});
    const homeGate = new PermissionGate("s", () => {}, allowedRootsFor(homedir()));
    expect(await homeGate.handle({ toolName: "read", input: { path: "~/test-does-not-exist" } })).toEqual({});
    expect(allowedRootsFor(".")[0]).toBe(realpathSync(process.cwd()));
  });
  test("sibling prefix, invalid paths, missing required path and file parents fail closed", async () => {
    const { gate, root } = fixture(); writeFileSync(join(root, "file"), "x");
    for (const path of [root + "-sibling/x", "bad\0path", "", 42, {}, "~someone/secret", "file/child"]) {
      expect((await gate.handle({ toolName: "read", input: { path } })).block).toBe(true);
    }
    expect((await gate.handle({ toolName: "read", input: {} })).block).toBe(true);
    expect(await gate.handle({ toolName: "ls", input: {} })).toEqual({});
    expect(() => allowedRootsFor("\0")).toThrow();
  });
  test("SDK @ prefix/file URL/Unicode-space/read fallback cannot bypass canonical checks", async () => {
    const { gate, root, outside } = fixture();
    symlinkSync(outside, join(root, "white space"));
    symlinkSync(outside, join(root, "curly’s"));
    for (const path of ["@" + join(outside, "secret"), pathToFileURL(join(outside, "secret")).href, "white\u00a0space/secret", "curly's/secret"]) {
      expect((await gate.handle({ toolName: "read", input: { path } })).block).toBe(true);
    }
  });
  test("read fallback applied to the full cwd cannot switch to an unauthorized sibling", async () => {
    const { dir } = fixture();
    const root = join(dir, "owner's"); const sibling = join(dir, "owner’s");
    mkdirSync(root); mkdirSync(sibling);
    writeFileSync(join(sibling, "secret"), "outside-cwd-fallback-fixture");
    // This invokes the actual SDK tool (no provider/model). Its fallback changes
    // the cwd component, not just the relative filename supplied to read.
    const result = await createReadTool(root).execute("read-fallback", { path: "secret" });
    expect(JSON.stringify(result)).toContain("outside-cwd-fallback-fixture");
    const gate = new PermissionGate("s", () => {}, allowedRootsFor(root), root);
    expect((await gate.handle({ toolName: "read", input: { path: "secret" } })).block).toBe(true);
    // Once the primary path exists, SDK does not try sibling fallbacks. A valid
    // project name containing an apostrophe must not disable all reads.
    writeFileSync(join(root, "secret"), "inside-primary-fixture");
    expect(await gate.handle({ toolName: "read", input: { path: "secret" } })).toEqual({});
    const primary = await createReadTool(root).execute("read-primary", { path: "secret" });
    expect(JSON.stringify(primary)).toContain("inside-primary-fixture");
  });
  test("project root spelling is not transformed with tool-only Unicode normalization", () => {
    const { dir } = fixture(); const root = join(dir, "root\u00a0name"); mkdirSync(root);
    expect(allowedRootsFor(root)).toEqual([realpathSync(root)]);
  });
  test("case is resolved by filesystem rather than blindly lowercasing paths", async () => {
    const { gate, root, dir } = fixture();
    const lower = join(dir, "project");
    let same = false; try { same = realpathSync(lower) === realpathSync(root); } catch {}
    expect(Boolean((await gate.handle({ toolName: "read", input: { path: join(lower, "new") } })).block)).toBe(!same);
  });
});

test("recursive searches reject ancestors of protected private directories", async () => {
  const { root } = fixture();
  const privatePath = join(root, "private-directory");
  mkdirSync(privatePath);
  const gate = new PermissionGate("s", () => {}, [root], root, [], [privatePath]);
  for (const toolName of ["ls", "grep", "find"]) {
    expect((await gate.handle({ toolName, input: { path: root } })).block).toBe(true);
  }
  expect((await gate.handle({ toolName: "bash", input: { command: "echo fixture" } })).block).toBe(true);
});
