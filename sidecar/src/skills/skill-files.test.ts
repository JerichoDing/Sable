import { afterEach, describe, expect, test } from "bun:test";
import { lstat, mkdir, mkdtemp, readFile, rm, symlink, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import {
  createSkillEntry,
  deleteSkillEntry,
  isTextBuffer,
  listSkillFiles,
  MAX_SKILL_FILE_BYTES,
  readSkillFile,
  renameSkillEntry,
  resolveSkillChildPath,
  writeSkillFile,
} from "./skill-files";

const tempDirs: string[] = [];
async function makeSkillDir(): Promise<string> {
  const dir = await mkdtemp(join(tmpdir(), "sable-skill-files-"));
  tempDirs.push(dir);
  await writeFile(join(dir, "SKILL.md"), "---\nname: demo\ndescription: demo\n---\n\n# Demo\n", "utf8");
  return dir;
}

afterEach(async () => {
  while (tempDirs.length > 0) {
    await rm(tempDirs.pop()!, { recursive: true, force: true });
  }
});

describe("skill-files safe multi-file CRUD", () => {
  test("listSkillFiles puts SKILL.md first, supports nested dirs up to depth 8, and skips symlinks", async () => {
    const dir = await makeSkillDir();
    await mkdir(join(dir, "references"), { recursive: true });
    await writeFile(join(dir, "references", "guide.md"), "Guide", "utf8");
    await writeFile(join(dir, "a.txt"), "A", "utf8");
    await symlink("/etc/hosts", join(dir, "escape-link"));

    const tree = await listSkillFiles(dir);
    expect(tree[0]?.name).toBe("SKILL.md");
    expect(tree[1]).toMatchObject({ name: "references", kind: "directory" });
    expect(tree[1]?.children?.[0]).toMatchObject({ name: "guide.md", path: "references/guide.md", kind: "file" });
    expect(tree.some((n) => n.name === "escape-link")).toBe(false);
  });

  test("resolveSkillChildPath blocks path traversal, absolute paths, depth > 8, and symlinks", async () => {
    const dir = await makeSkillDir();
    const outside = await mkdtemp(join(tmpdir(), "sable-outside-"));
    tempDirs.push(outside);
    await writeFile(join(outside, "secret.txt"), "SECRET", "utf8");
    await symlink(join(outside, "secret.txt"), join(dir, "sym-file.txt"));
    await symlink(outside, join(dir, "sym-dir"));

    await expect(resolveSkillChildPath(dir, "../secret.txt")).rejects.toThrow(/traversal/i);
    await expect(resolveSkillChildPath(dir, "/etc/passwd")).rejects.toThrow(/relative/i);
    await expect(resolveSkillChildPath(dir, "a/b/c/d/e/f/g/h/i.txt")).rejects.toThrow(/maximum depth/i);
    await expect(resolveSkillChildPath(dir, "sym-file.txt")).rejects.toThrow(/symbolic link/i);
    await expect(resolveSkillChildPath(dir, "sym-dir/secret.txt")).rejects.toThrow(/symbolic link/i);

    // Depth 8 is allowed
    const ok = await resolveSkillChildPath(dir, "a/b/c/d/e/f/g/h.txt");
    expect(ok.relativePath).toBe("a/b/c/d/e/f/g/h.txt");
  });

  test("isTextBuffer & readSkillFile detect binary via first 8KB null-byte check and enforce 10 MiB limit", async () => {
    const dir = await makeSkillDir();
    expect(isTextBuffer(Buffer.from("hello utf8\n中文"))).toBe(true);
    expect(isTextBuffer(Buffer.from([0x41, 0x42, 0x00, 0x43]))).toBe(false);

    // Binary file with null byte in first 8KB
    await writeFile(join(dir, "bin.dat"), Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x00, 0x01]));
    const binRes = await readSkillFile(dir, "bin.dat");
    expect(binRes.isText).toBe(false);
    expect(binRes.content).toBeUndefined();

    // Text file
    const textRes = await readSkillFile(dir, "SKILL.md");
    expect(textRes.isText).toBe(true);
    expect(textRes.content).toContain("# Demo");

    // Over 10 MiB write rejected
    const oversized = "x".repeat(MAX_SKILL_FILE_BYTES + 1);
    await expect(writeSkillFile(dir, "huge.txt", oversized)).rejects.toThrow(/maximum file size/i);
  });

  test("writeSkillFile writes in-place (preserving inode & truncating shorter content) and refuses overwriting symlinks", async () => {
    const dir = await makeSkillDir();
    const outside = await mkdtemp(join(tmpdir(), "sable-outside-write-"));
    tempDirs.push(outside);
    const victim = join(outside, "victim.txt");
    await writeFile(victim, "ORIGINAL", "utf8");
    await symlink(victim, join(dir, "link.txt"));

    // Must refuse writing through symlink and leave victim untouched
    await expect(writeSkillFile(dir, "link.txt", "PWNED")).rejects.toThrow(/symbolic link/i);
    expect(await readFile(victim, "utf8")).toBe("ORIGINAL");

    // In-place write preserves inode and truncates shorter content cleanly
    await writeSkillFile(dir, "notes.md", "A much longer initial note body");
    const inodeBefore = (await lstat(join(dir, "notes.md"))).ino;
    await writeSkillFile(dir, "notes.md", "Short");
    const inodeAfter = (await lstat(join(dir, "notes.md"))).ino;
    expect(inodeAfter).toBe(inodeBefore);
    expect(await readFile(join(dir, "notes.md"), "utf8")).toBe("Short");
  });

  test("createSkillEntry, renameSkillEntry, and deleteSkillEntry manage entries and protect SKILL.md", async () => {
    const dir = await makeSkillDir();
    await createSkillEntry(dir, "refs", "directory");
    await createSkillEntry(dir, "refs/a.md", "file", "hello");
    await expect(createSkillEntry(dir, "refs/a.md", "file", "dup")).rejects.toThrow(/already exists/i);

    await renameSkillEntry(dir, "refs/a.md", "refs/b.md");
    expect((await readSkillFile(dir, "refs/b.md")).content).toBe("hello");

    await expect(renameSkillEntry(dir, "SKILL.md", "OTHER.md")).rejects.toThrow(/SKILL\.md/);
    await expect(deleteSkillEntry(dir, "SKILL.md")).rejects.toThrow(/SKILL\.md/);

    await deleteSkillEntry(dir, "refs/b.md");
    await deleteSkillEntry(dir, "refs");
    const tree = await listSkillFiles(dir);
    expect(tree.map((n) => n.name)).toEqual(["SKILL.md"]);
  });
});
