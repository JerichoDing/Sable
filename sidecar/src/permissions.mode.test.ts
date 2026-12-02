import { expect, test } from "bun:test";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { PermissionGate } from "./permissions";
import type { Event } from "./protocol";

test("auto approves simple reads, asks about writes and uncertain commands", async () => {
  const events: Event[] = [];
  const root = mkdtempSync(join(tmpdir(), "sable-mode-"));
  try {
    const gate = new PermissionGate("s", e => events.push(e), [root]);
    expect(await gate.handle({toolName: "bash", input: {command: "pwd"}})).toEqual({});
    expect(await gate.handle({toolName: "bash", input: {command: "ls"}})).toEqual({});
    expect(events).toHaveLength(0);
    for (const input of [{toolName: "write", input: {path: "new", content: "x"}}, {toolName: "bash", input: {command: "pwd; rm -rf ."}}, {toolName: "planning_update_todo", input: {id: "task"}}, {toolName: "delete_group", input: {id: "group"}}]) {
      const result = gate.handle(input);
      expect(events).toHaveLength(1);
      gate.resolve(events[0].requestId!, false);
      expect((await result).block).toBe(true);
      events.length = 0;
    }
  } finally { rmSync(root, {recursive: true, force: true}); }
});

test("full access skips approval while enforcing session boundaries and cancellation", async () => {
  const events: Event[] = [];
  const root = mkdtempSync(join(tmpdir(), "sable-mode-"));
  try {
    const gate = new PermissionGate("s", e => events.push(e), [root], root, [], [], true, [], [], [], true);
    expect(await gate.handle({toolName: "write", input: {path: "new", content: "x"}})).toEqual({});
    expect(await gate.handle({toolName: "bash", input: {command: "rm file"}})).toEqual({});
    expect(await gate.handle({toolName: "mcp__test__write", input: {}})).toEqual({});
    expect((await gate.handle({toolName: "write", input: {path: join(root, "..", "outside"), content: "x"}})).block).toBe(true);
    expect(events).toHaveLength(0);
    gate.flush();
    expect((await gate.handle({toolName: "bash", input: {command: "pwd"}})).block).toBe(true);
  } finally { rmSync(root, {recursive: true, force: true}); }
});
