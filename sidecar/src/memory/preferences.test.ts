import { afterEach, expect, test } from "bun:test";
import { mkdtemp, mkdir, readFile, rm, stat, symlink, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { MemoryStore } from "./store";
import { DEFAULT_MEMORY_PREFERENCES } from "./preferences";
import { recallMemory } from "./recall";

const dirs: string[] = [];
afterEach(async () => { for (const dir of dirs.splice(0)) await rm(dir, { recursive: true, force: true }); });
async function fixture() {
  const root = await mkdtemp(join(tmpdir(), "memory-prefs-")); dirs.push(root);
  const globalRoot = join(root, "global"); const project = join(root, "project"); await mkdir(project);
  return { root, globalRoot, project, store: new MemoryStore({ globalRoot }) };
}

test("preferences persist atomically; dynamic budgets warn without truncating files", async () => {
  const f = await fixture();
  expect(await f.store.preferences.load()).toEqual(DEFAULT_MEMORY_PREFERENCES);
  const next = { autoUpdateProject: false, autoRecall: false, globalLimit: 1000, projectLimit: 2000 };
  await f.store.preferences.save(next);
  expect(await new MemoryStore({ globalRoot: f.globalRoot }).preferences.load()).toEqual(next);
  expect((await stat(join(f.globalRoot, "preferences.json"))).mode & 0o777).toBe(0o600);
  const content = "a".repeat(2500);
  expect((await f.store.write({ name: "user_profile", content })).warn).toContain("1000");
  expect((await f.store.write({ projectRoot: f.project, name: "MEMORY.md", content })).warn).toContain("2000");
  expect((await f.store.read({ scope: "global", name: "user_profile" })).content).toBe(content);
  await f.store.preferences.save({ ...next, globalLimit: 3000 });
  expect((await f.store.write({ name: "user_profile", content })).warn).toBe("");
});

test("invalid settings and unsafe config paths are never overwritten", async () => {
  const f = await fixture(); await mkdir(f.globalRoot);
  expect(() => f.store.preferences.save({ ...DEFAULT_MEMORY_PREFERENCES, globalLimit: 1 })).toThrow();
  const path = join(f.globalRoot, "preferences.json");
  await writeFile(path, "broken");
  await expect(f.store.preferences.save(DEFAULT_MEMORY_PREFERENCES)).rejects.toThrow();
  expect(await readFile(path, "utf8")).toBe("broken");
  await rm(path);
  const outside = join(f.root, "outside.json"); await writeFile(outside, JSON.stringify(DEFAULT_MEMORY_PREFERENCES));
  await symlink(outside, path);
  await expect(f.store.preferences.load()).rejects.toThrow("记忆路径");
  await expect(f.store.preferences.save(DEFAULT_MEMORY_PREFERENCES)).rejects.toThrow("记忆路径");
  expect(JSON.parse(await readFile(outside, "utf8"))).toEqual(DEFAULT_MEMORY_PREFERENCES);
});

test("recall respects live preference, query relevance, revision dedup and project boundary", async () => {
  const f = await fixture();
  await f.store.write({ name: "user_profile.md", content: "- stable profile" });
  await f.store.write({ projectRoot: f.project, name: "build.md", content: "- deployment uses container widget\n- unrelated zebras" });
  await f.store.write({ projectRoot: f.project, name: "chinese.md", content: "- 发布流程需要检查签名\n- unrelated birds" });
  const other = join(f.root, "other"); await mkdir(other);
  await f.store.write({ projectRoot: other, name: "secret.md", content: "- deployment OTHER_PROJECT_SECRET" });
  const first = await recallMemory(f.store, f.project, "deployment 发布流程", new Set());
  expect(first?.content).toContain("stable profile");
  expect(first?.content).toContain("container widget");
  expect(first?.content).toContain("检查签名");
  expect(first?.content).not.toContain("unrelated");
  expect(first?.content).not.toContain("OTHER_PROJECT_SECRET");
  expect(await recallMemory(f.store, f.project, "deployment 发布流程", new Set(first!.details.ids))).toBeUndefined();
  await f.store.preferences.save({ ...DEFAULT_MEMORY_PREFERENCES, autoRecall: false });
  const disabled = await recallMemory(f.store, f.project, "deployment 发布流程", new Set());
  expect(disabled?.content).toContain("stable profile");
  expect(disabled?.content).not.toContain("container widget");
  await f.store.write({ name: "user_profile.md", content: "- updated profile" });
  expect((await recallMemory(f.store, f.project, "", new Set(first!.details.ids)))?.content).toContain("updated profile");
});

test("recall bounds main snapshots and related snippets, preserving source files", async () => {
  const f = await fixture();
  await f.store.preferences.save({ autoRecall: true, globalLimit: 1000, projectLimit: 1000 });
  await f.store.write({ name: "user_profile.md", content: "a".repeat(999) + "😀tail" });
  await f.store.write({ projectRoot: f.project, name: "large.md", content: "needle " + "a".repeat(6000) });
  const result = await recallMemory(f.store, f.project, "needle", new Set());
  expect(result?.content).toContain("已按容量截断");
  expect(result!.content.length).toBeLessThan(4300);
  expect(result?.content).not.toContain("\ud83d（");
  expect((await f.store.read({ scope: "global", name: "user_profile.md" })).content).toEndWith("😀tail");
});
