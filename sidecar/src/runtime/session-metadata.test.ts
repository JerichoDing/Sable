import { afterEach, expect, test } from "bun:test";
import { mkdtemp, readFile, readdir, rm, symlink, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { SessionMetadataStore } from "./session-metadata";
import { sessionDirFor } from "./store";

const roots: string[] = [];
afterEach(async () => { await Promise.all(roots.splice(0).map(root => rm(root, { recursive: true, force: true }))); });
async function fixture() {
  const root = await mkdtemp(join(tmpdir(), "pilot-session-meta-"));
  roots.push(root);
  return { root, store: new SessionMetadataStore(root), project: join(root, "project") };
}

test("归档并发更新不会丢失，重开后恢复，不修改 JSONL", async () => {
  const { root, store, project } = await fixture();
  await Promise.all(Array.from({ length: 20 }, (_, i) => store.setArchived(project, `s-${i}`, true)));
  const reopened = new SessionMetadataStore(root);
  expect(Object.keys((await reopened.read(project)).archived)).toHaveLength(20);
  const transcript = join(sessionDirFor(project, root), "session.jsonl");
  await writeFile(transcript, "unchanged transcript\n");
  await reopened.setArchived(project, "s-2", false);
  await reopened.setArchived(project, "s-2", false);
  expect((await reopened.read(project)).archived["s-2"]).toBeUndefined();
  expect(await readFile(transcript, "utf8")).toBe("unchanged transcript\n");
});

test("置顶持久化，归档原子取消置顶并拒绝归档会话再次置顶", async () => {
  const { root, store, project } = await fixture();
  await Promise.all([store.setPinned(project, "a", true), store.setPinned(project, "b", true)]);
  const reopened = new SessionMetadataStore(root);
  expect((await reopened.read(project)).pinned).toEqual({ a: true, b: true });
  await reopened.setArchived(project, "a", true);
  expect((await reopened.read(project)).pinned).toEqual({ b: true });
  await expect(reopened.setPinned(project, "a", true)).rejects.toThrow("archived session");
  await reopened.setArchived(project, "a", false);
  expect((await reopened.read(project)).pinned?.a).toBeUndefined();
  await reopened.remove(project, "b");
  expect((await reopened.read(project)).pinned?.b).toBeUndefined();
});

test("重命名与置顶和归档并发更新互不覆盖，删除时清除名称", async () => {
  const { root, store, project } = await fixture();
  await Promise.all([
    store.rename(project, "a", "用户标题"),
    store.setPinned(project, "a", true),
    store.setArchived(project, "b", true),
  ]);
  const reopened = new SessionMetadataStore(root);
  expect(await reopened.read(project)).toMatchObject({ names: { a: "用户标题" }, pinned: { a: true }, archived: { b: true } });
  await reopened.remove(project, "a");
  expect((await reopened.read(project)).names?.a).toBeUndefined();
});

test("会话模型与其他元数据独立保存，删除时清理", async () => {
  const { root, store, project } = await fixture();
  await Promise.all([store.setModel(project, "a", "provider/model"), store.rename(project, "a", "标题"), store.setModel(project, "b", "provider/other")]);
  const reopened = new SessionMetadataStore(root);
  expect(await reopened.read(project)).toMatchObject({ models: { a: "provider/model", b: "provider/other" }, names: { a: "标题" } });
  await expect(reopened.setModel(project, "a", "bad\nmodel")).rejects.toThrow("invalid session model");
  await reopened.remove(project, "a");
  expect((await reopened.read(project)).models).toEqual({ b: "provider/other" });
});

test("欢迎消息首次创建后身份稳定，删除后不会在重开时重建", async () => {
  const { root, store, project } = await fixture();
  await Promise.all([store.ensureWelcome(project, "a", "Writer"), store.setPinned(project, "a", true)]);
  const reopened = new SessionMetadataStore(root);
  expect((await reopened.read(project)).welcomes?.a).toEqual({ text: "你好，我是 Writer。有什么工作可以交给我？", deleted: false });
  await reopened.ensureWelcome(project, "a", "Renamed");
  expect((await reopened.read(project)).welcomes?.a.text).toContain("Writer");
  await reopened.deleteWelcome(project, "a");
  await reopened.ensureWelcome(project, "a", "Writer");
  expect((await reopened.read(project)).welcomes?.a.deleted).toBe(true);
  await reopened.remove(project, "a");
  expect((await reopened.read(project)).welcomes?.a).toBeUndefined();
});

test("SDK 目录编码碰撞不会共享归档状态", async () => {
  const { root, store, project } = await fixture();
  const a = join(project, "a", "b"), b = join(project, "a-b");
  expect(sessionDirFor(a, root)).toBe(sessionDirFor(b, root));
  await store.setArchived(a, "same-id", true);
  expect((await store.read(b)).archived).toEqual({});
});

test("损坏元数据报错且保持原样，修复后可再次更新", async () => {
  const { root, store, project } = await fixture();
  await store.setArchived(project, "s", true);
  const dir = sessionDirFor(project, root);
  const file = join(dir, (await readdir(dir)).find(name => name.endsWith(".json"))!);
  const original = await readFile(file, "utf8");
  await writeFile(file, "broken");
  await expect(store.setArchived(project, "s", false)).rejects.toThrow();
  expect(await readFile(file, "utf8")).toBe("broken");
  await writeFile(file, original);
  await store.setArchived(project, "s", false);
  expect((await store.read(project)).archived).toEqual({});
});

test("元数据符号链接不能读取或覆盖外部文件", async () => {
  const { root, store, project } = await fixture();
  await store.setArchived(project, "s", true);
  const dir = sessionDirFor(project, root);
  const file = join(dir, (await readdir(dir)).find(name => name.endsWith(".json"))!);
  const outside = join(root, "outside");
  await writeFile(outside, "private");
  await rm(file);
  await symlink(outside, file);
  await expect(store.read(project)).rejects.toThrow("路径");
  await expect(store.setArchived(project, "s", false)).rejects.toThrow("路径");
  expect(await readFile(outside, "utf8")).toBe("private");
});
