import { afterEach, describe, expect, test } from "bun:test";
import { existsSync } from "node:fs";
import { mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { CoreSkillPolicyError } from "./core-skill-policy";
import {
  checkSkillUpdate,
  deleteSkill,
  importSkillFromWorkspace,
  readSkillSourceMeta,
  SOURCE_META_FILENAME,
  toggleSkillEnabled,
  updateSkillFromSource,
} from "./skill-sync";

const tempDirs: string[] = [];
async function makeTempDir(): Promise<string> {
  const dir = await mkdtemp(join(tmpdir(), "sable-skill-sync-"));
  tempDirs.push(dir);
  return dir;
}

afterEach(async () => {
  while (tempDirs.length > 0) {
    await rm(tempDirs.pop()!, { recursive: true, force: true });
  }
});

async function seedSkill(root: string, slug: string, version: string, extraFile?: string): Promise<string> {
  const dir = join(root, slug);
  await mkdir(dir, { recursive: true });
  await writeFile(
    join(dir, "SKILL.md"),
    `---\nname: ${slug}\ndescription: ${slug}\nversion: "${version}"\n---\n\nVersion ${version}\n`,
    "utf8",
  );
  if (extraFile) {
    await writeFile(join(dir, extraFile), `extra-${version}`, "utf8");
  }
  return dir;
}

describe("skill-sync cross-workspace import, update & enablement toggle", () => {
  test("imports skill with .source.json, detects semver update, and upgrades atomically via .updating", async () => {
    const root = await makeTempDir();
    const srcWs = join(root, "ws-a", "skills");
    const dstWs = join(root, "ws-b", "skills");

    await seedSkill(srcWs, "custom-flow", "1.0.0", "notes.md");

    const imported = await importSkillFromWorkspace({
      sourceSkillsDir: srcWs,
      targetSkillsDir: dstWs,
      slug: "custom-flow",
      sourceWorkspace: "ws-a",
      now: () => 1000,
    });

    expect(imported.slug).toBe("custom-flow");
    expect(existsSync(join(imported.targetPath, SOURCE_META_FILENAME))).toBe(true);
    const meta = await readSkillSourceMeta(imported.targetPath);
    expect(meta).toMatchObject({
      sourceWorkspace: "ws-a",
      sourceSlug: "custom-flow",
      version: "1.0.0",
    });

    // No update yet
    const check1 = await checkSkillUpdate(imported.targetPath);
    expect(check1.hasUpdate).toBe(false);
    expect(check1.sourceAvailable).toBe(true);

    // Bump source to 1.2.0
    await seedSkill(srcWs, "custom-flow", "1.2.0", "notes.md");
    const check2 = await checkSkillUpdate(imported.targetPath);
    expect(check2.hasUpdate).toBe(true);
    expect(check2.localVersion).toBe("1.0.0");
    expect(check2.sourceVersion).toBe("1.2.0");

    // Atomic upgrade from source
    const upgraded = await updateSkillFromSource(imported.targetPath, { now: () => 2000 });
    expect(upgraded.updated).toBe(true);
    expect(upgraded.previousVersion).toBe("1.0.0");
    expect(upgraded.newVersion).toBe("1.2.0");
    expect(await readFile(join(imported.targetPath, "notes.md"), "utf8")).toBe("extra-1.2.0");
    expect(existsSync(`${imported.targetPath}.updating`)).toBe(false);

    const check3 = await checkSkillUpdate(imported.targetPath);
    expect(check3.hasUpdate).toBe(false);
  });

  test("serializes concurrent cross-workspace imports to the same target slug", async () => {
    const root = await makeTempDir();
    const srcWs = join(root, "src", "skills");
    const dstWs = join(root, "dst", "skills");
    await seedSkill(srcWs, "parallel-skill", "1.0.0");

    const results = await Promise.allSettled([
      importSkillFromWorkspace({
        sourceSkillsDir: srcWs,
        targetSkillsDir: dstWs,
        slug: "parallel-skill",
        sourceWorkspace: "src",
        overwrite: false,
      }),
      importSkillFromWorkspace({
        sourceSkillsDir: srcWs,
        targetSkillsDir: dstWs,
        slug: "parallel-skill",
        sourceWorkspace: "src",
        overwrite: false,
      }),
    ]);

    const fulfilled = results.filter((r) => r.status === "fulfilled");
    const rejected = results.filter((r) => r.status === "rejected");
    expect(fulfilled.length).toBe(1);
    expect(rejected.length).toBe(1);
  });

  test("toggleSkillEnabled moves between skills/ and skills-inactive/ and protects core sable-coach", async () => {
    const root = await makeTempDir();
    const skillsDir = join(root, "skills");
    const inactiveDir = join(root, "skills-inactive");
    await seedSkill(skillsDir, "docx", "1.0.0");
    await seedSkill(skillsDir, "sable-coach", "1.0.14");

    // Core skill cannot be disabled or deleted or overwritten
    await expect(
      toggleSkillEnabled({ skillsDir, inactiveDir, slug: "sable-coach", enabled: false }),
    ).rejects.toThrow(CoreSkillPolicyError);
    await expect(
      deleteSkill({ skillsDir, inactiveDir, slug: "sable-coach" }),
    ).rejects.toThrow(CoreSkillPolicyError);

    // Non-core skill moves cleanly to skills-inactive and back
    const off = await toggleSkillEnabled({ skillsDir, inactiveDir, slug: "docx", enabled: false });
    expect(off.enabled).toBe(false);
    expect(existsSync(join(skillsDir, "docx"))).toBe(false);
    expect(existsSync(join(inactiveDir, "docx", "SKILL.md"))).toBe(true);

    const on = await toggleSkillEnabled({ skillsDir, inactiveDir, slug: "docx", enabled: true });
    expect(on.enabled).toBe(true);
    expect(existsSync(join(skillsDir, "docx", "SKILL.md"))).toBe(true);
    expect(existsSync(join(inactiveDir, "docx"))).toBe(false);

    // Delete non-core skill works
    const del = await deleteSkill({ skillsDir, inactiveDir, slug: "docx" });
    expect(del.deleted).toBe(true);
    expect(existsSync(join(skillsDir, "docx"))).toBe(false);
  });
});
