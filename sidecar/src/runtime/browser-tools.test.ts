import { expect, test } from "bun:test";
import { browserToolsFor } from "./browser-tools";
import { PermissionGate, buildPermissionExtension } from "../permissions";
import type { NativeSession } from "../native/bridge";
import type { Event } from "../protocol";

test("browser tools require advertised capability and never exist in plan mode", () => {
  const native: NativeSession = { has: () => false, call: async () => ({}) };
  expect(browserToolsFor()).toEqual([]);
  expect(browserToolsFor(native)).toEqual([]);
  native.has = () => true;
  expect(browserToolsFor(native, true)).toEqual([]);
});

test("browser tool binds action, forwards abort, and returns screenshots as image content", async () => {
  const calls: unknown[][] = [];
  const native: NativeSession = { has: c => c === "browser", call: async (...args) => { calls.push(args); return { tab: { id: "tab-a" }, imageBase64: "png-content", mimeType: "image/png", artifactPath: "/workbench/shot.png" }; } };
  const tools = browserToolsFor(native);
  const tool = tools.find(t => t.name === "browser_screenshot")!;
  const controller = new AbortController();
  const result = await (tool.execute as any)("tool-1", { tabId: "tab-a" }, controller.signal);
  expect(calls[0]).toEqual(["browser", "screenshot", { tabId: "tab-a" }, controller.signal]);
  expect(result.content[1]).toEqual({ type: "image", data: "png-content", mimeType: "image/png" });
  expect(result.content[0].text).not.toContain("png-content");
  controller.abort();
  await expect((tool.execute as any)("tool-2", {}, controller.signal)).rejects.toThrow("cancelled");
  expect(calls).toHaveLength(1);
});

test("browser_script passes SDK permission hook and cannot execute before explicit approval", async () => {
  const events: Event[] = [];
  const gate = new PermissionGate("session", e => events.push(e));
  let hook: (e: any) => Promise<any>;
  buildPermissionExtension(gate).factory({ on: (_name: string, fn: any) => { hook = fn; } } as any);
  let settled = false;
  const pending = hook!({ toolName: "browser_script", input: { script: "secret script" } }).then(x => { settled = true; return x; });
  expect(settled).toBe(false);
  expect(events[0].type).toBe("permission-request");
  expect(events[0].toolInput).not.toContain("secret script");
  gate.resolve(events[0].requestId!, false);
  expect((await pending).block).toBe(true);
  const allowed = hook!({ toolName: "browser_script", input: { script: "1 + 1" } });
  gate.resolve(events[1].requestId!, true);
  expect(await allowed).toEqual({});
  gate.flush();
  expect((await hook!({ toolName: "browser_script", input: {} })).block).toBe(true);
});

// These operations need platform APIs the locked native WebView does not expose.
test("native browser does not advertise unsupported CDP operations", () => {
 const tools=browserToolsFor({has:()=>true,call:async()=>({})});
 for(const action of ["hover","drag","key","upload","download"])
  expect(tools.some(t=>t.name===`browser_${action}`)).toBe(false);
 const find=tools.find(t=>t.name==="browser_find")!;
 expect((find.parameters as any).properties.frameId).toBeUndefined();
});
