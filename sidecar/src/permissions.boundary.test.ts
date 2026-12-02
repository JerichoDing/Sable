// 附加目录授权边界（PP-04 Task 2）：allowedRoots = [projectRoot,
// ...attachedDirs]；路径型工具（read/edit/write/grep/ls/find）的入参
// 逐一校验，越界即 block（错误含「未授权目录」）；白名单内照旧
// （只读工具直接放行、写工具走确认）。
import { describe, expect, test } from "bun:test";
import { allowedRootsFor, PermissionGate } from "./permissions";
import type { Event } from "./protocol";
import { realpathSync } from "node:fs";
import { join } from "node:path";

function newGate(roots: string[]) {
  const events: Event[] = [];
  const gate = new PermissionGate("pending", (e) => events.push(e), roots);
  return { gate, events };
}

describe("allowedRootsFor", () => {
  test("归一化：去尾斜杠、去重、保序", () => {
    expect(allowedRootsFor("/tmp/proj/", ["/tmp/a//", "/tmp/a", "/tmp/b/"])).toEqual([
      join(realpathSync("/tmp"), "proj"),
      join(realpathSync("/tmp"), "a"),
      join(realpathSync("/tmp"), "b"),
    ]);
  });
});

describe("path boundary", () => {
  test("read 附加目录内：放行（无确认事件）", async () => {
    const { gate, events } = newGate(allowedRootsFor("/tmp/proj", ["/tmp/extra"]));
    const r = await gate.handle({ toolName: "read", input: { path: "/tmp/extra/notes.md" } });
    expect(r).toEqual({});
    expect(events).toHaveLength(0);
  });

  test("read 白名单外：block，reason 含「未授权目录」", async () => {
    const { gate } = newGate(allowedRootsFor("/tmp/proj", ["/tmp/extra"]));
    const r = await gate.handle({ toolName: "read", input: { path: "/tmp/other/x.md" } });
    expect(r.block).toBe(true);
    expect(r.reason).toMatch(/未授权目录/);
    expect(r.reason).toContain("/tmp/other/x.md");
  });

  test("相对路径按 projectRoot 解析：项目内放行、.. 逃逸 block", async () => {
    const { gate } = newGate(allowedRootsFor("/tmp/proj", []));
    const inside = await gate.handle({ toolName: "read", input: { path: "docs/a.md" } });
    expect(inside).toEqual({});
    const escape = await gate.handle({ toolName: "read", input: { path: "../other/a.md" } });
    expect(escape.block).toBe(true);
    expect(escape.reason).toMatch(/未授权目录/);
  });

  test("write 附加目录内：过边界检查、进确认流程", async () => {
    const { gate, events } = newGate(allowedRootsFor("/tmp/proj", ["/tmp/extra"]));
    const decision = gate.handle({ toolName: "write", input: { path: "/tmp/extra/out.md", content: "x" } });
    expect(events).toHaveLength(1); // 走确认（未被边界拦截）
    expect(events[0].type).toBe("permission-request");
    gate.resolve(events[0].requestId!, true);
    expect(await decision).toEqual({});
  });

  test("write 白名单外：边界拦截优先（不出确认事件）", async () => {
    const { gate, events } = newGate(allowedRootsFor("/tmp/proj", ["/tmp/extra"]));
    const r = await gate.handle({ toolName: "write", input: { path: "/tmp/other/out.md", content: "x" } });
    expect(r.block).toBe(true);
    expect(r.reason).toMatch(/未授权目录/);
    expect(events).toHaveLength(0);
  });

  test("grep 的 filePath 字段同样校验；ls/find 的 path 校验", async () => {
    const { gate } = newGate(allowedRootsFor("/tmp/proj", ["/tmp/extra"]));
    const g = await gate.handle({ toolName: "grep", input: { pattern: "x", filePath: "/tmp/other/a.ts" } });
    expect(g.block).toBe(true);
    const l = await gate.handle({ toolName: "ls", input: { path: "/tmp/extra/sub" } });
    expect(l).toEqual({});
    const f = await gate.handle({ toolName: "find", input: { path: "/tmp/other" } });
    expect(f.block).toBe(true);
  });

  test("~ 开头按 HOME 展开；bash 不做路径校验（走确认）", async () => {
    const { gate, events } = newGate(allowedRootsFor("/tmp/proj", []));
    const r = await gate.handle({ toolName: "read", input: { path: "~/secret.md" } });
    expect(r.block).toBe(true);
    const b = gate.handle({ toolName: "bash", input: { command: "ls -la" } });
    expect(events).toHaveLength(1); // bash 直接进确认
    gate.resolve(events[0].requestId!, true);
    expect(await b).toEqual({});
  });
});
