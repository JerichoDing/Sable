// 记忆域 RPC 测试（PP-01 Task 4）：参数校验 + store 薄封装语义。
// store 本身的行为在 memory/store.test.ts 覆盖，这里只测路由层的
// scope 推导（projectRoot 有无）与必填校验。
import { beforeAll, describe, expect, test } from "bun:test";
import { mkdtemp, mkdir } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { MemoryStore } from "../memory/store";
import { memoryRoutes, setMemoryStoreForTesting } from "./memory";

describe("memory rpc routes", () => {
  let globalRoot: string;
  let projectRoot: string;

  beforeAll(async () => {
    const base = await mkdtemp(join(tmpdir(), "pilot-memrpc-"));
    globalRoot = join(base, "global");
    projectRoot = join(base, "project");
    await mkdir(globalRoot, { recursive: true });
    await mkdir(projectRoot, { recursive: true });
    setMemoryStoreForTesting(new MemoryStore({ globalRoot }));
  });

  test("listMemory 返回 global+project 合集", async () => {
    await memoryRoutes.writeMemory({ name: "user_profile.md", content: "g" });
    await memoryRoutes.writeMemory({ projectRoot, name: "MEMORY.md", content: "- [t](t.md) — x\n" });
    const res = (await memoryRoutes.listMemory({ projectRoot })) as { files: { scope: string; name: string }[] };
    expect(res.files.map((f) => `${f.scope}/${f.name}`)).toContain("global/user_profile.md");
    expect(res.files.map((f) => `${f.scope}/${f.name}`)).toContain("project/MEMORY.md");
  });

  test("readMemory：无 projectRoot 走 global，带版本列表", async () => {
    const rd = (await memoryRoutes.readMemory({ name: "user_profile.md" })) as {
      content: string;
      versions: string[];
    };
    expect(rd.content).toBe("g");
    expect(Array.isArray(rd.versions)).toBe(true);
  });

  test("writeMemory 冲突抛错（rev 不匹配，带 code 供 Go 侧识别）", async () => {
    let code: number | undefined;
    try {
      await memoryRoutes.writeMemory({ name: "user_profile.md", content: "x", rev: "stale" });
    } catch (e) {
      code = (e as { code?: number }).code;
    }
    expect(code).toBe(-32001);
  });

  test("archiveMemory 后索引不再含该入口", async () => {
    await memoryRoutes.writeMemory({
      projectRoot,
      name: "topic.md",
      content: "T",
    });
    await memoryRoutes.archiveMemory({ projectRoot, name: "topic.md" });
    const rd = (await memoryRoutes.readMemory({ projectRoot, name: "MEMORY.md" })) as { content: string };
    expect(rd.content).not.toContain("topic.md)");
  });

  test("必填校验", async () => {
    await expect(memoryRoutes.listMemory({})).rejects.toThrow(/projectRoot/);
    await expect(memoryRoutes.readMemory({})).rejects.toThrow(/name/);
    await expect(memoryRoutes.writeMemory({ content: "x" })).rejects.toThrow(/name/);
    await expect(memoryRoutes.archiveMemory({ name: "a.md" })).rejects.toThrow(/projectRoot/);
  });
});
