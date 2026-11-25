// 委派域 RPC 测试（PP-06 Task 5）。
import { beforeEach, expect, test } from "bun:test";
import { mkdir } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import type { Event } from "../protocol";
import { resetSharedRegistry, sharedRegistry } from "../delegation/registry";
import { delegationRoutes } from "./delegation";
import type { RpcContext } from "./index";

beforeEach(async () => {
  const root = join(tmpdir(), `dlg-rpc-${crypto.randomUUID()}`);
  await mkdir(root, { recursive: true });
  process.env.PILOT_DELEGATION_ROOT = root;
  resetSharedRegistry();
});

const ctx: RpcContext = {
  emit: (_e: Event) => {},
  sessions: new Map(),
  sessionFactory: async () => {
    throw new Error("not used in these tests");
  },
};

test("listDelegations 空与按父过滤", async () => {
  const r = (await delegationRoutes.listDelegations({ sessionId: "p1" }, ctx)) as {
    delegations: unknown[];
  };
  expect(r.delegations).toEqual([]);

  const reg = sharedRegistry();
  await reg.create({ parentId: "p1", task: "a" });
  await reg.create({ parentId: "p2", task: "b" });
  const r2 = (await delegationRoutes.listDelegations({ sessionId: "p1" }, ctx)) as {
    delegations: { task: string }[];
  };
  expect(r2.delegations.map((d) => d.task)).toEqual(["a"]);
});

test("listDelegations 缺 sessionId 报错", async () => {
  await expect(delegationRoutes.listDelegations({}, ctx)).rejects.toThrow("sessionId");
});

test("getDelegationResults preview 与 full", async () => {
  const reg = sharedRegistry();
  const d = await reg.create({ parentId: "p1", task: "x" });
  await reg.transition(d.id, "running");
  await reg.transition(d.id, "completed", {
    resultPreview: "预览文本",
    fullText: "这是完整结论，超过预览。",
  });

  const r = (await delegationRoutes.getDelegationResults({ id: d.id }, ctx)) as {
    delegation: { status: string; resultPreview: string };
    fullText: string;
  };
  expect(r.delegation.status).toBe("completed");
  expect(r.fullText).toBe(""); // 非 full 不带全文

  const r2 = (await delegationRoutes.getDelegationResults({ id: d.id, full: true }, ctx)) as {
    fullText: string;
  };
  expect(r2.fullText).toContain("完整结论");
  // 协议面不带 fullText 字段。
  expect((r2 as unknown as { delegation: Record<string, unknown> }).delegation.fullText).toBeUndefined();
});

test("getDelegationResults 不存在报错", async () => {
  await expect(delegationRoutes.getDelegationResults({ id: "dlg-x" }, ctx)).rejects.toThrow("not found");
});

test("stopDelegation 终态直接返回（幂等）", async () => {
  const reg = sharedRegistry();
  const d = await reg.create({ parentId: "p1", task: "x" });
  await reg.transition(d.id, "running");
  await reg.transition(d.id, "completed");
  const r = (await delegationRoutes.stopDelegation({ id: d.id }, ctx)) as {
    delegation: { status: string };
  };
  expect(r.delegation.status).toBe("completed"); // 终态不动
});
