import { expect, test } from "bun:test";
import { computerToolsFor } from "./computer-tools";
import type { NativeSession } from "../native/bridge";

test("computer tools need native capability and are absent in read-only sessions", () => {
  const native: NativeSession = { has: () => false, call: async () => ({}) };
  expect(computerToolsFor()).toEqual([]);
  expect(computerToolsFor(native)).toEqual([]);
  native.has = () => true;
  expect(computerToolsFor(native, true)).toEqual([]);
});

test("exposes Plan 06 Cua Driver, preview, and Apple Vision OCR tools without legacy pixel tools", async () => {
  const calls: unknown[][] = [];
  const native: NativeSession = {
    has: (c) => c === "computer",
    call: async (...args) => {
      calls.push(args);
      if (args[1] === "preview") {
        return { state: "streaming", active: true, target: "WeChat", label: "Checking messages" };
      }
      if (args[1] === "read_text") {
        return {
          text: "发送",
          coordinateSpace: "screenshot_pixels_top_left",
          captureId: "cap-1",
          lines: [{ text: "发送", confidence: 0.99, bbox: { x: 100, y: 200, width: 40, height: 20 } }],
        };
      }
      if (args[1] === "cua_call") {
        return { ok: true, tool: "snapshot", output: { nodes: [] }, imageBase64: "pixels", mimeType: "image/png" };
      }
      return { authorized: true };
    },
  };

  const tools = computerToolsFor(native);
  const names = new Set(tools.map((t) => t.name));

  // No grant/target-self-elevation tools and no legacy pure-pixel tools.
  expect(tools.some((t) => /grant|target/.test(t.name))).toBe(false);
  for (const legacy of ["computer_observe", "computer_click", "computer_move", "computer_drag", "computer_scroll", "computer_type", "computer_key"]) {
    expect(names.has(legacy)).toBe(false);
  }
  for (const required of ["computer_status", "computer_permissions", "computer_driver_status", "computer_cua_call", "computer_preview", "computer_stop"]) {
    expect(names.has(required)).toBe(true);
  }
  if (process.platform === "darwin") {
    expect(names.has("computer_read_text")).toBe(true);
  }

  // computer_preview never emits image content.
  const preview = tools.find((t) => t.name === "computer_preview")!;
  const previewRes = await (preview.execute as any)("1", { action: "show", target: "WeChat" });
  expect(calls[0]).toEqual(["computer", "preview", { action: "show", target: "WeChat" }, undefined]);
  expect(previewRes.content).toHaveLength(1);
  expect(previewRes.content[0].type).toBe("text");

  // computer_cua_call forwards abort and splits image content separately.
  const cua = tools.find((t) => t.name === "computer_cua_call")!;
  const controller = new AbortController();
  const cuaRes = await (cua.execute as any)("2", { tool: "snapshot" }, controller.signal);
  expect(cuaRes.content[1]).toEqual({ type: "image", data: "pixels", mimeType: "image/png" });
  expect(cuaRes.content[0].text).not.toContain("pixels");

  controller.abort();
  await expect((cua.execute as any)("3", { tool: "snapshot" }, controller.signal)).rejects.toThrow("cancelled");
});

test("native rejection stays an SDK tool error", async () => {
  const native: NativeSession = { has: () => true, call: async () => { throw new Error("not granted"); } };
  await expect((computerToolsFor(native)[0].execute as any)("1", {})).rejects.toThrow("not granted");
});
