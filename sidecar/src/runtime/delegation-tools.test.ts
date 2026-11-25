// delegation_* 工具组测试（PP-06 Task 4）：fake engine（记录调用）+
// 真 engine 冒烟（委派链路已在 engine.test 覆盖，此处测工具封包）。
import { beforeEach, expect, test } from "bun:test";
import { mkdir } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import type { DelegationInfo } from "../protocol";
import { DelegationRegistry } from "../delegation/registry";
import { DelegationEngine } from "../delegation/engine";
import { delegationToolsFor } from "./delegation-tools";
import type { ChildSpawner } from "../delegation/engine";
import type { Event, SessionRequest } from "../protocol";

let root: string;

beforeEach(async () => {
  root = join(tmpdir(), `dlg-tools-${crypto.randomUUID()}`);
  await mkdir(root, { recursive: true });
});

function newEngine(spawner?: ChildSpawner) {
  const registry = new DelegationRegistry(root);
  const fake: ChildSpawner =
    spawner ??
    (async (req: SessionRequest, emit: (e: Event) => void) => {
      const id = `c-${Math.random().toString(36).slice(2, 6)}`;
      return {
        id,
        prompt: async (text: string) => {
          emit({ type: "message-end", sessionId: id, role: "assistant", text: `完成：${text}` });
        },
        abort: async () => {},
        setThinkingLevel: (level: string) => ({ level, available: ["off"] }),
        compact: async () => ({ summary: "", firstKeptEntryId: "", tokensBefore: 0 }),
        close: async () => {},
      };
    });
  return new DelegationEngine(registry, "p1", { projectRoot: "/tmp" }, () => {}, fake);
}

const find = (tools: ReturnType<typeof delegationToolsFor>, name: string) => {
  const t = tools.find((x) => x.name === name);
  if (!t) throw new Error(`tool missing: ${name}`);
  return t as unknown as { execute: (id: string, params: unknown) => Promise<{ content: Array<{ text?: string }>; isError?: boolean }> };
};

async function run(tool: ReturnType<typeof find>, params: unknown) {
  const r = await tool.execute("call-1", params);
  return r.content[0]?.text ?? "";
}

test("工具面完整：8 个工具", () => {
  const tools = delegationToolsFor(newEngine());
  expect(tools.map((t) => t.name).sort()).toEqual([
    "continue_delegation", "delegate_agent", "delegate_agents",
    "get_delegation_results", "list_delegations", "stop_delegation",
    "stop_delegations", "wait_for_delegations",
  ]);
});

test("delegate_agent 发起即返回，含 ID 与状态", async () => {
  const e = newEngine();
  const text = await run(find(delegationToolsFor(e), "delegate_agent"), { task: "调研 A" });
  expect(text).toMatch(/^已派发 dlg-[a-f0-9]+（pending|running）/);
});

test("delegate_agents 批量 + sharedContext 拼接", async () => {
  const e = newEngine();
  const text = await run(find(delegationToolsFor(e), "delegate_agents"), {
    items: [{ task: "A" }, { task: "B" }],
    sharedContext: "背景 X",
  });
  expect(text).toContain("已批量派发 2 个");
  const list = await e.listForParent();
  expect(list.every((d) => d.task.startsWith("【共享背景】背景 X"))).toBe(true);
});

test("wait_for_delegations 等到全部收敛并带预览", async () => {
  const e = newEngine(); // fake prompt 立即完成
  await run(find(delegationToolsFor(e), "delegate_agent"), { task: "任务 Q" });
  const text = await run(find(delegationToolsFor(e), "wait_for_delegations"), { mode: "all" });
  expect(text).toMatch(/completed/);
  expect(text).toContain("dlg-");
});

test("get_delegation_results full 单 ID 校验与全文", async () => {
  const e = newEngine();
  await run(find(delegationToolsFor(e), "delegate_agent"), { task: "任务 Z" });
  await run(find(delegationToolsFor(e), "wait_for_delegations"), {});
  const list = await e.listForParent();
  const id = list[0].id;
  const text = await run(find(delegationToolsFor(e), "get_delegation_results"), { ids: [id], full: true });
  expect(text).toContain("完成：任务 Z");
  // full 多 ID 拒绝。
  const bad = await run(find(delegationToolsFor(e), "get_delegation_results"), { ids: [id, id], full: true });
  expect(bad).toContain("只允许单个");
});

test("stop_delegation 与 list_delegations", async () => {
  const e = newEngine();
  const t = await run(find(delegationToolsFor(e), "delegate_agent"), { task: "s" });
  const id = /dlg-[a-f0-9]+/.exec(t)![0];
  await Bun.sleep(15); // 等 launch 注册句柄
  const stopped = await run(find(delegationToolsFor(e), "stop_delegation"), { id });
  expect(stopped).toContain("stopped");
  const list = await run(find(delegationToolsFor(e), "list_delegations"), {});
  expect(list).toContain(id);
});

test("错误路径：stop 不存在 ID", async () => {
  const e = newEngine();
  const r = await find(delegationToolsFor(e), "stop_delegation").execute("c", { id: "dlg-x" });
  expect(r.isError).toBe(true);
});
