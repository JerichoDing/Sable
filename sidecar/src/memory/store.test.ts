// MemoryStore 单元测试（PP-01 Task 3）：路径安全、读写往返、乐观锁、
// 历史快照、预算警告、归档语义。格式契约见 docs/memory-format.md。
import { beforeAll, setSystemTime, describe, expect, test } from "bun:test";
import { mkdtemp, mkdir, readdir, writeFile, readFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { existsSync } from "node:fs";
import { join } from "node:path";
import { MemoryStore } from "./store";

describe("MemoryStore", () => {
  let globalRoot: string;
  let projectRoot: string;
  let store: MemoryStore;

  beforeAll(async () => {
    const base = await mkdtemp(join(tmpdir(), "pilot-memory-"));
    globalRoot = join(base, "global");
    projectRoot = join(base, "project");
    await mkdir(globalRoot, { recursive: true });
    await mkdir(projectRoot, { recursive: true });
    store = new MemoryStore({ globalRoot });
  });

  test("写读往返：内容与 rev 一致，返回字符数", async () => {
    const res = await store.write({ scope: "global", name: "user_profile.md", content: "# 画像\n- 一条事实\n" });
    expect(res.chars).toBe("# 画像\n- 一条事实\n".length);
    const rd = await store.read({ scope: "global", name: "user_profile.md" });
    expect(rd.content).toBe("# 画像\n- 一条事实\n");
    expect(rd.rev).toBe(res.rev);
  });

  test("路径安全：拒绝穿越与非法文件名", async () => {
    await expect(store.write({ scope: "global", name: "../evil.md", content: "x" })).rejects.toThrow(/文件名/);
    await expect(store.write({ scope: "global", name: "a/b.md", content: "x" })).rejects.toThrow(/文件名/);
    await expect(store.write({ scope: "global", name: ".hidden", content: "x" })).rejects.toThrow(/文件名/);
    await expect(store.read({ scope: "project", name: "MEMORY.md", projectRoot })).rejects.toThrow(/不存在/);
  });

  test("乐观锁：rev 不匹配返回冲突错误", async () => {
    const w1 = await store.write({ scope: "global", name: "user_profile.md", content: "v1" });
    await expect(
      store.write({ scope: "global", name: "user_profile.md", content: "v2", rev: "stale-rev" }),
    ).rejects.toThrow(/冲突/);
    // rev 匹配可写
    await store.write({ scope: "global", name: "user_profile.md", content: "v2", rev: w1.rev });
    const rd = await store.read({ scope: "global", name: "user_profile.md" });
    expect(rd.content).toBe("v2");
  });

  test("历史快照：写前落一份，版本列表新→旧", async () => {
    await store.write({ scope: "global", name: "user_profile.md", content: "s1" });
    await store.write({ scope: "global", name: "user_profile.md", content: "s2" });
    const rd = await store.read({ scope: "global", name: "user_profile.md" });
    expect(rd.versions!.length).toBeGreaterThanOrEqual(2);
    const first = await readFile(join(globalRoot, "history", "user_profile", rd.versions![0]), "utf8");
    expect(first).toBe("s1");
  });

  test("预算警告：全局画像超 5000、索引超 3500、索引行超 120 字符", async () => {
    const big = "x".repeat(5001);
    const w = await store.write({ scope: "global", name: "user_profile.md", content: big });
    expect(w.warn).toMatch(/5000/);
    const wIdx = await store.write({ scope: "project", name: "MEMORY.md", projectRoot, content: "y".repeat(3501) });
    expect(wIdx.warn).toMatch(/3500/);
    const longLine = "- [t](t.md) — " + "长".repeat(130);
    const w2 = await store.write({ scope: "project", name: "MEMORY.md", projectRoot, content: longLine });
    expect(w2.warn).toMatch(/索引行/);
    // 无警告路径
    const w3 = await store.write({ scope: "project", name: "MEMORY.md", projectRoot, content: "- [t](t.md) — 短行\n" });
    expect(w3.warn ?? "").toBe("");
  });

  test("list：global+project 两层合集，不含 archive/history", async () => {
    await store.write({ scope: "project", name: "topic-a.md", projectRoot, content: "A" });
    await store.write({ scope: "global", name: "user_profile.md", content: "ok" });
    const files = (await store.list(projectRoot)).files;
    const names = files.map((f) => `${f.scope}/${f.name}`);
    expect(names).toContain("global/user_profile.md");
    expect(names).toContain("project/MEMORY.md");
    expect(names).toContain("project/topic-a.md");
  });

  test("归档：移入 archive/、索引入口移除、幂等", async () => {
    await store.write({
      scope: "project",
      name: "MEMORY.md",
      projectRoot,
      content: "# 索引\n\n- [topic-a](topic-a.md) — 场景\n- [keep](topic-a2.md) — 保留\n",
    });
    await store.write({ scope: "project", name: "topic-a.md", projectRoot, content: "A" });
    await store.archive({ projectRoot, name: "topic-a.md" });
    const idx = await store.read({ scope: "project", name: "MEMORY.md", projectRoot });
    expect(idx.content).not.toContain("topic-a.md)");
    expect(idx.content).toContain("topic-a2.md");
    await expect(store.read({ scope: "project", name: "topic-a.md", projectRoot })).rejects.toThrow(/不存在/);
    // 索引无该行时归档仍成功（幂等）
    await store.write({ scope: "project", name: "topic-a2.md", projectRoot, content: "B1" });
    await store.write({ scope: "project", name: "topic-a2.md", projectRoot, content: "B2" });
    await store.archive({ projectRoot, name: "topic-a2.md" });
    // 历史快照在归档后仍可读（B2 写入前快照了 B1）
    const hist = await store.listVersions({ scope: "project", name: "topic-a2.md", projectRoot });
    expect(hist.length).toBeGreaterThanOrEqual(1);
  });

  test("同一秒重复归档同名记忆保留每一份内容", async () => {
    const args = { projectRoot, name: "repeat.md" };
    const archive = join(projectRoot, ".sable", "memory", "archive");
    setSystemTime(new Date(2026, 0, 1));
    try {
      for (const content of ["first", "second"]) {
        await store.write({ ...args, content });
        await store.archive(args);
      }
      const copies = (await readdir(archive)).filter(name => name.startsWith("repeat-"));
      expect((await Promise.all(copies.map(name => readFile(join(archive, name), "utf8")))).sort()).toEqual(["first", "second"]);
    } finally {
      setSystemTime();
    }
  });

  test("按版本读历史快照（只读）；非法版本名拒绝", async () => {
    await store.write({ scope: "global", name: "user_profile.md", content: "v-final" });
    const rd = await store.read({ scope: "global", name: "user_profile.md" });
    const snap = rd.versions![0];
    const snapRd = await store.read({ scope: "global", name: "user_profile.md", version: snap });
    expect(snapRd.content).not.toBe("v-final"); // 是写前快照
    await expect(
      store.read({ scope: "global", name: "user_profile.md", version: "../evil.md" }),
    ).rejects.toThrow(/非法版本名/);
  });

  test("缺 schema 标记的旧文件读侧容错", async () => {
    const p = join(projectRoot, ".sable", "memory", "MEMORY.md");
    await writeFile(p, "# 旧索引，无标记\n", "utf8");
    const rd = await store.read({ scope: "project", name: "MEMORY.md", projectRoot });
    expect(rd.content).toBe("# 旧索引，无标记\n");
  });

  test("Computer Use 扁平应用经验命名 computer-use-<app>-<platform>.md", async () => {
    const name = "computer-use-finder-darwin.md";
    await store.write({ scope: "global", name, content: "# Finder 经验\n- ⌘F 搜索\n" });
    const rd = await store.read({ scope: "global", name });
    expect(rd.content).toContain("Finder 经验");
    const list = await store.list(projectRoot);
    expect(list.files.some((f) => f.scope === "global" && f.name === name)).toBe(true);
  });
});
