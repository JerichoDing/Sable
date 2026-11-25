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
  const native: NativeSession = {
    has: c => c === "browser",
    call: async (...args) => {
      calls.push(args);
      return { tab: { id: "tab-a" }, imageBase64: "png-content", mimeType: "image/png", artifactPath: "/workbench/shot.png" };
    },
  };
  const tools = browserToolsFor(native);
  expect(tools.length).toBeGreaterThanOrEqual(23);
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

test("only browser_script requires approval; structured browser tools execute without confirmation", async () => {
  const events: Event[] = [];
  const gate = new PermissionGate("session", e => events.push(e));
  let hook: (e: any) => Promise<any>;
  buildPermissionExtension(gate).factory({ on: (_name: string, fn: any) => { hook = fn; } } as any);

  // Structured browsing tools must not trigger permission-request prompts.
  for (const name of ["browser_navigate", "browser_click", "browser_act", "browser_fill", "browser_press", "browser_hover", "browser_drag", "browser_scroll", "browser_extract", "browser_select_option", "browser_upload", "browser_dom_action", "browser_preview_open", "browser_close_session"]) {
    expect(await hook!({ toolName: name, input: { url: "https://example.com" } })).toEqual({});
  }
  expect(events).toHaveLength(0);

  // browser_script still requires explicit approval.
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

test("exposes all Plan 02 structured browser tools in snake_case", () => {
  const tools = browserToolsFor({ has: () => true, call: async () => ({}) });
  const names = new Set(tools.map(t => t.name));
  for (const required of [
    "browser_list_tabs", "browser_new_tab", "browser_select_tab", "browser_close_tab", "browser_close_session",
    "browser_navigate", "browser_back", "browser_forward", "browser_reload", "browser_preview_open",
    "browser_observe", "browser_find", "browser_wait_for",
    "browser_click", "browser_act", "browser_fill", "browser_press", "browser_hover", "browser_drag",
    "browser_scroll", "browser_extract", "browser_select_option", "browser_upload", "browser_dom_action",
    "browser_screenshot", "browser_script",
  ]) {
    expect(names.has(required)).toBe(true);
  }
  const find = tools.find(t => t.name === "browser_find")!;
  expect((find.parameters as any).properties.frameId).toBeUndefined();
});
