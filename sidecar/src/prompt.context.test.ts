// .context/ 注入（PP-04 Task 4）：README.md 优先，缺省回落一层目录
// 清单；8KB 上限截断；注入位在规范段之后、cwd 行之前。
import { describe, expect, test } from "bun:test";
import { mkdtemp, mkdir, symlink, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { CONTEXT_BUDGET, convergeSystemPrompt, readProjectContext, SECTION_TITLE } from "./prompt";

describe("readProjectContext", () => {
  test("README.md 存在 → 其全文（含来源标注块）", async () => {
    const root = await mkdtemp(join(tmpdir(), "ctx-"));
    await mkdir(join(root, ".context"), { recursive: true });
    await writeFile(join(root, ".context", "README.md"), "# 项目背景\n- 冷知识：橙色海豚 915\n", "utf8");
    const block = await readProjectContext(root);
    expect(block).toContain("# 项目背景");
    expect(block).toContain("橙色海豚");
    expect(block).toContain(".context/");
  });

  test("linked project context is omitted", async () => {
    const root = await mkdtemp(join(tmpdir(), "ctx-"));
    const docs = join(root, "docs");
    await mkdir(docs);
    await writeFile(join(docs, "README.md"), "fixture");
    await symlink(docs, join(root, ".context"));
    expect(await readProjectContext(root)).toBe("");
  });

  // SEC-02: README.md linking outside the project (or to a device) is never read.
  test("README.md symlink to an outside file or device is omitted", async () => {
    const outside = await mkdtemp(join(tmpdir(), "ctx-outside-"));
    await writeFile(join(outside, "secret.txt"), "SECRET-915");
    for (const target of [join(outside, "secret.txt"), "/dev/zero"]) {
      const root = await mkdtemp(join(tmpdir(), "ctx-"));
      await mkdir(join(root, ".context"));
      await symlink(target, join(root, ".context", "README.md"));
      expect(await readProjectContext(root)).toBe("");
    }
  });

  test("README 缺失 → 一层目录清单摘要", async () => {
    const root = await mkdtemp(join(tmpdir(), "ctx-"));
    await mkdir(join(root, ".context", "sub1"), { recursive: true });
    await mkdir(join(root, ".context", "sub2"), { recursive: true });
    await writeFile(join(root, ".context", "note.md"), "x", "utf8");
    const block = await readProjectContext(root);
    expect(block).toContain("sub1/");
    expect(block).toContain("sub2/");
    expect(block).toContain("note.md");
  });

  test(".context 不存在 → 空串（不注入）", async () => {
    const root = await mkdtemp(join(tmpdir(), "ctx-"));
    expect(await readProjectContext(root)).toBe("");
  });

  test("超 8KB 截断并标注", async () => {
    const root = await mkdtemp(join(tmpdir(), "ctx-"));
    await mkdir(join(root, ".context"), { recursive: true });
    await writeFile(join(root, ".context", "README.md"), "x".repeat(CONTEXT_BUDGET + 1000), "utf8");
    const block = await readProjectContext(root);
    expect(block.length).toBeLessThan(CONTEXT_BUDGET + 500);
    expect(block).toContain("已截断");
  });
});

describe("convergeSystemPrompt 注入位", () => {
  test("context 块在规范段之后、cwd 行之前", async () => {
    const root = await mkdtemp(join(tmpdir(), "ctx-"));
    await mkdir(join(root, ".context"), { recursive: true });
    await writeFile(join(root, ".context", "README.md"), "标记：青色燕子 42\n", "utf8");
    const block = await readProjectContext(root);
    const sp = convergeSystemPrompt(
      "You are pi.\n\nAvailable tools:\n- read\n\nCurrent working directory: /tmp\n",
      { contextBlock: block },
    );
    const specIdx = sp.indexOf(SECTION_TITLE);
    const ctxIdx = sp.indexOf("青色燕子");
    const cwdIdx = sp.lastIndexOf("Current working directory:");
    expect(specIdx).toBeGreaterThan(-1);
    expect(ctxIdx).toBeGreaterThan(specIdx);
    expect(cwdIdx).toBeGreaterThan(ctxIdx);
  });

  test("无 context 块时行为与旧版逐字节一致", () => {
    const fixture = "You are pi.\n\nAvailable tools:\n- read\n\nCurrent working directory: /tmp\n";
    expect(convergeSystemPrompt(fixture)).toBe(
      convergeSystemPrompt(fixture, { contextBlock: "" }),
    );
  });
});
