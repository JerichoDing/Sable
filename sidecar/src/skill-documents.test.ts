import { loadSkillsFromDir } from "@earendil-works/pi-coding-agent";
import { expect, test } from "bun:test";
import { mkdtemp, mkdir, readFile, writeFile, symlink } from "node:fs/promises";
import { join } from "node:path";
import { tmpdir } from "node:os";
import { readSkillDocument, saveSkillDocument, setSkillDocumentEnabled } from "./skill-documents";
import type { SaveSkillRequest } from "./protocol";

async function fixture(): Promise<SaveSkillRequest> {
  return { projectRoot: await mkdtemp(join(tmpdir(), "pilot-skill-edit-")), scope: "project", id: "", name: "sample-skill", description: "介绍", content: "# 说明\n\n执行步骤\n", revision: "" };
}
test("create, edit and reload preserve metadata, comments, assets and disabled state", async () => {
  const req = await fixture();
  const created = await saveSkillDocument(req);
  expect(created.content).toBe(req.content);
  const dir = join(req.projectRoot, ".pi", "skills", created.skill.id!);
  await writeFile(join(dir, "reference.txt"), "asset");
  await writeFile(created.skill.path, '\uFEFF---\r\n# keep this comment\r\nname: sample-skill\r\ndescription: |\r\n  multiline\r\n  description\r\ndisable-model-invocation: true\r\nmetadata:\r\n  owner: tester\r\n---\r\nold body\r\n');
  const target = { ...req, id: created.skill.id! };
  const disabled = await setSkillDocumentEnabled({ ...target, enabled: false });
  const loaded = await readSkillDocument(target);
  expect(loaded.skill.description).toBe("multiline\ndescription\n");
  const saved = await saveSkillDocument({ ...target, revision: loaded.revision, content: "changed\n" });
  expect(saved.skill.enabled).toBe(false);
  expect(saved.skill.path).toBe(disabled.skill.path);
  const raw = await readFile(saved.skill.path, "utf8");
  expect(raw).toContain("# keep this comment");
  expect(raw).toContain("disable-model-invocation: true");
  expect(raw).toContain("owner: tester");
  expect(await readFile(join(dir, "reference.txt"), "utf8")).toBe("asset");
  expect((await readSkillDocument(target)).content).toBe("changed\n");
});
test("external and concurrent edits cannot overwrite an existing revision", async () => {
  const req = await fixture();
  const created = await saveSkillDocument(req);
  const edit = { ...req, id: created.skill.id!, revision: created.revision };
  const results = await Promise.allSettled([saveSkillDocument({ ...edit, content: "first" }), saveSkillDocument({ ...edit, content: "second" })]);
  expect(results.filter(r => r.status === "fulfilled")).toHaveLength(1);
  expect(results.filter(r => r.status === "rejected")).toHaveLength(1);
  const current = await readSkillDocument(edit);
  await writeFile(current.skill.path, "external content");
  await expect(saveSkillDocument({ ...edit, revision: current.revision })).rejects.toThrow("已被修改");
  expect(await readFile(current.skill.path, "utf8")).toBe("external content");
});
test("duplicate create, empty content, unsafe IDs and symlink files are rejected", async () => {
  const req = await fixture();
  const results = await Promise.allSettled([saveSkillDocument(req), saveSkillDocument(req)]);
  expect(results.filter(r => r.status === "fulfilled")).toHaveLength(1);
  await expect(saveSkillDocument({ ...req, name: "../escape" })).rejects.toThrow();
  await expect(saveSkillDocument({ ...req, content: " " })).rejects.toThrow("技能说明");
  await expect(readSkillDocument({ ...req, id: "../escape" })).rejects.toThrow();
  const dir = join(req.projectRoot, ".pi", "skills", "link");
  await mkdir(dir);
  const outside = join(req.projectRoot, "outside.md");
  await writeFile(outside, "untouched");
  await symlink(outside, join(dir, "SKILL.md"));
  await expect(readSkillDocument({ ...req, id: "link" })).rejects.toThrow("普通文件");
  expect(await readFile(outside, "utf8")).toBe("untouched");
});
test("toggle is idempotent and refuses to overwrite a disabled copy", async () => {
  const req = await fixture();
  const created = await saveSkillDocument(req);
  const target = { ...req, id: created.skill.id!, enabled: true };
  expect((await setSkillDocumentEnabled(target)).skill.enabled).toBe(true);
  const disabled = created.skill.path + ".disabled";
  await writeFile(disabled, "existing disabled content");
  await expect(setSkillDocumentEnabled({ ...target, enabled: false })).rejects.toThrow("冲突");
  expect(await readFile(disabled, "utf8")).toBe("existing disabled content");
});

test("saved skill is discoverable by the real SDK; disabled files are excluded", async () => {
  const req = await fixture();
  await expect(saveSkillDocument({ ...req, description: " " })).rejects.toThrow("Agent 无法加载");
  const doc = await saveSkillDocument(req);
  const options = { dir: join(req.projectRoot, ".pi", "skills"), source: "project" };
  const loaded = loadSkillsFromDir(options);
  expect(loaded.skills.map(skill => skill.name)).toEqual([req.name]);
  expect(loaded.diagnostics).toHaveLength(0);
  await setSkillDocumentEnabled({ ...req, id: doc.skill.id!, enabled: false });
  expect(loadSkillsFromDir(options).skills).toHaveLength(0);
});
