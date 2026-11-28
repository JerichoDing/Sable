// 记忆工具测试（PP-01 Task 5）：schema 校验、路径拒绝、appendLine
// 单行约束、search 行号命中。工具经 execute 直接调用（与 MCP 包装
// 同构，不经 SDK）。
import { beforeAll, describe, expect, test } from "bun:test";
import { mkdtemp, mkdir } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { MemoryStore } from "./store";
import { memoryToolsFor } from "./tools";

function txt(r: { content: Array<{ type: string; text?: string }>; isError?: boolean }): string {
  return (r.content ?? []).map((c) => c.text ?? "").join("\n");
}

describe("memory tools", () => {
  let globalRoot: string;
  let projectRoot: string;

  beforeAll(async () => {
    const base = await mkdtemp(join(tmpdir(), "pilot-memtools-"));
    globalRoot = join(base, "global");
    projectRoot = join(base, "project");
    await mkdir(globalRoot, { recursive: true });
    await mkdir(projectRoot, { recursive: true });
  });

  function tools(readOnly = false) {
    return memoryToolsFor({ projectRoot, readOnly, store: new MemoryStore({ globalRoot }) });
  }

  test("memory_write + memory_read 往返；name 空读索引", async () => {
    const t = Object.fromEntries(tools().map((x) => [x.name, x]));
    await t.memory_write.execute("id1", { scope: "global", name: "user_profile.md", content: "- 偏好深色主题" });
    await t.memory_write.execute("id2", {
      scope: "project",
      name: "MEMORY.md",
      content: "# 索引\n\n- [主题](topic.md) — 场景\n",
      mode: "replace",
    });
    await t.memory_write.execute("id3", { scope: "project", name: "topic.md", content: "- 项目事实" });

    const idx = await t.memory_read.execute("id4", { scope: "project" });
    expect(txt(idx)).toContain("主题");
    const g = await t.memory_read.execute("id5", { scope: "global" });
    expect(txt(g)).toContain("偏好深色主题");
    const one = await t.memory_read.execute("id6", { scope: "project", name: "topic.md" });
    expect(txt(one)).toContain("项目事实");
  });

  test("appendLine 只收单行条目，多行拒绝", async () => {
    const t = Object.fromEntries(tools().map((x) => [x.name, x]));
    const ok = await t.memory_write.execute("a", {
      scope: "project",
      name: "topic.md",
      content: "- 新条目",
      mode: "appendLine",
    });
    expect(ok.isError).toBeFalsy();
    await expect(t.memory_write.execute("b", {
      scope: "project",
      name: "topic.md",
      content: "- 第一行\n- 第二行",
      mode: "appendLine",
    })).rejects.toThrow(/单行/);
  });

  test("路径穿越拒绝", async () => {
    const t = Object.fromEntries(tools().map((x) => [x.name, x]));
    await expect(t.memory_write.execute("c", { scope: "global", name: "../evil", content: "x" })).rejects.toThrow(/非法文件名|文件名/);
  });

  test("memory_search 命中 file:line", async () => {
    const t = Object.fromEntries(tools().map((x) => [x.name, x]));
    const r = await t.memory_search.execute("d", { query: "深色" });
    const out = txt(r);
    expect(out).toContain("user_profile.md:1");
    expect(out).toContain("深色");
  });

  test("concurrent conversations merge appends, and a correction cannot overwrite a newer UI edit", async () => {
    const tool = (name: string) => tools().find(t => t.name === name);
    const file = { scope: "project", name: "concurrent.md" };
    const writes = await Promise.all(["first", "second", "first"].map(content =>
      tool("memory_write").execute("append", { ...file, content })));
    expect(writes.every(r => !r.isError)).toBe(true);
    const read = txt(await tool("memory_read").execute("read", file));
    const [revision, ...lines] = read.trimEnd().split("\n");
    expect(lines.sort()).toEqual(["- first", "- second"]);
    const rev = revision.replace(/^rev=/, "");
    const store = new MemoryStore({ globalRoot });
    await store.write({ projectRoot, name: file.name, content: "manual change", rev });
    for (const stale of [rev, undefined]) {
      await expect(tool("memory_write").execute("replace", { ...file, content: "lost update", mode: "replace", rev: stale })).rejects.toThrow("内容冲突");
    }
    expect((await store.read({ scope: "project", name: file.name, projectRoot })).content).toBe("manual change");
  });

  test("readOnly 只挂 read/search", () => {
    const names = tools(true).map((x) => x.name);
    expect(names).toContain("memory_read");
    expect(names).toContain("memory_search");
    expect(names).not.toContain("memory_write");
  });

  test("缺必填参数报告执行失败", async () => {
    const t = Object.fromEntries(tools().map((x) => [x.name, x]));
    await expect(t.memory_write.execute("e", { scope: "global" })).rejects.toThrow("必填");
  });
});
