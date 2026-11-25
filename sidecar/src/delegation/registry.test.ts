// DelegationRegistry 表驱动测试（PP-06 Task 2）。
import { beforeEach, expect, test } from "bun:test";
import { mkdir, readFile, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { DelegationRegistry } from "./registry";

let root: string;

beforeEach(async () => {
  root = join(tmpdir(), `dlg-test-${crypto.randomUUID()}`);
  await mkdir(root, { recursive: true });
});

test("create 初始 pending 且持久化（新→旧）", async () => {
  const r = new DelegationRegistry(root);
  const a = await r.create({ parentId: "p1", task: "A" });
  const b = await r.create({ parentId: "p1", task: "B", title: "B 标题" });
  expect(a.status).toBe("pending");
  expect(a.id).toMatch(/^dlg-/);
  const list = await r.listByParent("p1");
  expect(list.map((x) => x.task)).toEqual(["B", "A"]);

  // 新实例读同一文件（写穿生效）。
  const r2 = new DelegationRegistry(root);
  expect((await r2.listByParent("p1")).length).toBe(2);
});

test("迁移表：合法路径与非法路径", async () => {
  const r = new DelegationRegistry(root);
  const d = await r.create({ parentId: "p1", task: "x" });
  await r.transition(d.id, "running");
  await r.transition(d.id, "completed", { resultPreview: "done", fullText: "完整结论" });
  const done = await r.get(d.id);
  expect(done!.status).toBe("completed");
  expect(done!.endedAt).toBeGreaterThan(0);

  // completed → completed 非法。
  await expect(r.transition(d.id, "completed")).rejects.toThrow("illegal transition");

  // pending → completed 非法（必须先 running）。
  const e = await r.create({ parentId: "p1", task: "y" });
  await expect(r.transition(e.id, "completed")).rejects.toThrow("illegal");

  // completed → running 合法（continue 复活）。
  await r.transition(d.id, "running");
});

test("listByParent 只返回本父会话", async () => {
  const r = new DelegationRegistry(root);
  await r.create({ parentId: "p1", task: "a" });
  await r.create({ parentId: "p2", task: "b" });
  expect((await r.listByParent("p1")).map((x) => x.task)).toEqual(["a"]);
});

test("损坏文件备份 .bak 后空集启动", async () => {
  const file = join(root, "delegations.json");
  await writeFile(file, "{not json", "utf8");
  const r = new DelegationRegistry(root);
  expect(await r.listAll()).toEqual([]);
  const raw = await readFile(`${file}.bak`, "utf8");
  expect(raw).toBe("{not json");
});

test("reconcileStale 把 running/pending 标 interrupted", async () => {
  const r = new DelegationRegistry(root);
  const a = await r.create({ parentId: "p1", task: "a" });
  const b = await r.create({ parentId: "p1", task: "b" });
  await r.transition(b.id, "running");
  const c = await r.create({ parentId: "p1", task: "c" });
  await r.transition(c.id, "running");
  await r.transition(c.id, "failed");

  const n = await r.reconcileStale();
  expect(n).toBe(2); // a（pending）+ b（running）
  const all = await r.listAll();
  expect(all.find((x) => x.id === a.id)!.status).toBe("interrupted");
  expect(all.find((x) => x.id === b.id)!.status).toBe("interrupted");
  expect(all.find((x) => x.id === c.id)!.status).toBe("failed"); // 终态不动
});

test("preview 截 500 字", () => {
  expect(DelegationRegistry.preview("短文本")).toBe("短文本");
  const long = "x".repeat(600);
  const p = DelegationRegistry.preview(long);
  expect(p.length).toBe(501);
  expect(p.endsWith("…")).toBe(true);
});
