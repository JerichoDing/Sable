// 权限域 handler 测试：resolvePermission。
// 用真实 PermissionGate（permissions.ts 公共面）驱动 pending 请求，
// 断言 allow/deny/未知 id/未知 session 的行为与错误消息逐字等价。
import { describe, expect, test } from "bun:test";
import { PermissionGate } from "../permissions";
import { permissionRoutes } from "./permissions";
import type { Event } from "../protocol";
import { fakeSession, makeCtx } from "./testing";

const resolve = permissionRoutes.resolvePermission as (
  p: unknown,
  c: ReturnType<typeof makeCtx>["ctx"],
) => Promise<unknown>;

/** 造一个挂起中的权限请求，返回 [requestId, 裁决结果 Promise]。 */
function pendingRequest(gate: PermissionGate, events: Event[]): [string, Promise<{ block?: boolean; reason?: string }>] {
  const decision = Promise.resolve(gate.handle({ toolName: "bash" }));
  const req = events.find((e) => e.type === "permission-request");
  if (!req?.requestId) throw new Error("fixture: no permission-request event");
  return [req.requestId, decision];
}

describe("resolvePermission", () => {
  test("allow=true：返回 {}，挂起请求放行", async () => {
    const events: Event[] = [];
    const gate = new PermissionGate("pending", (e) => events.push(e));
    gate.bind("s-perm");
    const [requestId, decision] = pendingRequest(gate, events);
    const { ctx } = makeCtx();
    ctx.sessions.set("s-perm", fakeSession("s-perm", { permissions: gate }));
    expect(await resolve({ sessionId: "s-perm", requestId, allow: true }, ctx)).toEqual({});
    expect(await decision).toEqual({}); // 放行（无 block）
  });

  test("allow=false：reason 进工具结果", async () => {
    const events: Event[] = [];
    const gate = new PermissionGate("pending", (e) => events.push(e));
    gate.bind("s-perm");
    const [requestId, decision] = pendingRequest(gate, events);
    const { ctx } = makeCtx();
    ctx.sessions.set("s-perm", fakeSession("s-perm", { permissions: gate }));
    expect(
      await resolve({ sessionId: "s-perm", requestId, allow: false, reason: "不要写" }, ctx),
    ).toEqual({});
    expect(await decision).toEqual({ block: true, reason: "不要写" });
  });

  test("string false cannot accidentally grant permission", async () => {
    const events: Event[] = [];
    const gate = new PermissionGate("s", e => events.push(e));
    const [requestId, decision] = pendingRequest(gate, events);
    const { ctx } = makeCtx(); ctx.sessions.set("s", fakeSession("s", { permissions: gate }));
    await expect(resolve({ sessionId: "s", requestId, allow: "false" }, ctx)).rejects.toThrow("invalid permission decision");
    await resolve({sessionId:"s",requestId,allow:false},ctx);
    expect((await decision).block).toBe(true);
  });

  test("未知 requestId：抛错（消息逐字等价）", async () => {
    const events: Event[] = [];
    const gate = new PermissionGate("pending", (e) => events.push(e));
    gate.bind("s-perm");
    const { ctx } = makeCtx();
    ctx.sessions.set("s-perm", fakeSession("s-perm", { permissions: gate }));
    expect(resolve({ sessionId: "s-perm", requestId: "perm-x", allow: true }, ctx)).rejects.toThrow(
      "unknown permission request: perm-x",
    );
  });

  test("未知 session：先抛 unknown session（消息逐字等价）", async () => {
    expect(resolve({ sessionId: "ghost", requestId: "r", allow: true }, makeCtx().ctx)).rejects.toThrow(
      "unknown session: ghost",
    );
  });

  test("会话无 permissions 能力（Echo）：等价于未知请求", async () => {
    const { ctx } = makeCtx();
    ctx.sessions.set("s-echo", fakeSession("s-echo")); // 无 permissions 字段
    expect(resolve({ sessionId: "s-echo", requestId: "any", allow: true }, ctx)).rejects.toThrow(
      "unknown permission request: any",
    );
  });
});
