import { afterEach, describe, expect, test } from "bun:test";
import { createHash } from "node:crypto";
import { existsSync } from "node:fs";
import { mkdir, mkdtemp, readdir, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join, relative, sep } from "node:path";
import {
  type DefaultSkillManifest,
  compareSemver,
  distributeDefaultSkills,
  readSkillVersion,
  parseSkillFrontmatter,
  resolveDefaultSkillsDir,
} from "./default-skills";

const tempDirs: string[] = [];
async function makeTempDir(prefix: string): Promise<string> {
  const dir = await mkdtemp(join(tmpdir(), prefix));
  tempDirs.push(dir);
  return dir;
}

afterEach(async () => {
  while (tempDirs.length > 0) {
    await rm(tempDirs.pop()!, { recursive: true, force: true });
  }
});

async function writeSkill(root: string, slug: string, version: string, body = "Body"): Promise<void> {
  const dir = join(root, slug);
  await mkdir(dir, { recursive: true });
  await writeFile(
    join(dir, "SKILL.md"),
    `---\nname: ${slug}\ndescription: test ${slug}\nversion: "${version}"\n---\n\n${body}\n`,
    "utf8",
  );
}

describe("default-skills distributor & real bundled manifest", () => {
  test("compareSemver compares major, minor, patch, and prerelease accurately", () => {
    expect(compareSemver("1.0.1", "1.0.0")).toBeGreaterThan(0);
    expect(compareSemver("1.2.0", "1.10.0")).toBeLessThan(0);
    expect(compareSemver("2.0.0", "1.9.9")).toBeGreaterThan(0);
    expect(compareSemver("1.0.0", "1.0.0-alpha.1")).toBeGreaterThan(0);
    expect(compareSemver("1.0.0", "1.0.0")).toBe(0);
  });

  test("bundled resources/default-skills contains exact 13 clean-room skills with valid manifest", async () => {
    const bundledDir = resolveDefaultSkillsDir();
    const manifestRaw = await readFile(join(bundledDir, "manifest.json"), "utf8");
    const manifest = JSON.parse(manifestRaw) as DefaultSkillManifest;
    const slugs = manifest.skills.map((s) => s.slug).sort();
    expect(slugs).toEqual([
      "agent-collaboration",
      "automation",
      "cua-driver-cli",
      "docx",
      "executing-plans",
      "in-app-browser",
      "pdf",
      "pptx",
      "prompt-clarifier",
      "sable-coach",
      "skill-creator",
      "writing-plans",
      "xlsx",
    ]);
    expect(manifest.skills.filter((s) => s.isCore).map((s) => s.slug)).toEqual(["sable-coach"]);
    for (const s of manifest.skills) {
      const directory = join(bundledDir, s.slug);
      const meta = parseSkillFrontmatter(await readFile(join(directory, "SKILL.md"), "utf8"));
      expect(meta.version, s.slug).toBe(s.version);
      expect(meta.group, s.slug).toBe(s.group);
      const files: Record<string, string> = {};
      for (const entry of await readdir(directory, { recursive: true, withFileTypes: true })) {
        if (!entry.isFile()) continue;
        const path = join(entry.parentPath, entry.name);
        const key = relative(directory, path).split(sep).join("/");
        files[key] = createHash("sha256").update(await readFile(path)).digest("hex");
      }
      expect(s.files, s.slug).toEqual(files);
      const digest = createHash("sha256");
      for (const key of Object.keys(files).sort()) digest.update(key + "\0" + files[key] + "\n");
      expect(s.sha256, s.slug).toBe(digest.digest("hex"));
    }
  });

  test("bundled skill benchmark scores the documented single run from its evidence", async () => {
    const root = await makeTempDir("sable-skill-benchmark-");
    const script = join(resolveDefaultSkillsDir(), "skill-creator", "scripts", "aggregate_benchmark.py");
    const run = join(root, "eval-0", "with_skill");
    await mkdir(join(run, "outputs"), { recursive: true });
    const grade = join(run, "grading.json");
    await writeFile(grade, JSON.stringify({ expectations: [{ text: "opens", passed: true }] }));
    const aggregate = () => Bun.spawnSync(["python3", script, root]);
    expect(aggregate().exitCode).not.toBe(0);
    await writeFile(grade, JSON.stringify({
      expectations: [
        { text: "opens", passed: true, evidence: "Rendered page 1" },
        { text: "fits", passed: false, evidence: "Footer clipped" },
      ],
    }));
    const result = aggregate();
    expect(result.exitCode, result.stderr.toString()).toBe(0);
    const benchmark = JSON.parse(await readFile(join(root, "benchmark.json"), "utf8"));
    expect(benchmark.runs).toHaveLength(1);
    expect(benchmark.runs[0].result).toMatchObject({ total: 2, passed: 1, failed: 1, pass_rate: 0.5 });
  });

  test("two-tier distribution preserves skills-inactive placement on semver upgrade and forces sable-coach active", async () => {
    const root = await makeTempDir("sable-default-skills-");
    const sourceDir = join(root, "bundled");
    const globalTierDir = join(root, "global", "skills");
    const targetSkillsDir = join(root, "ws", "skills");
    const targetInactiveDir = join(root, "ws", "skills-inactive");

    await writeSkill(sourceDir, "sable-coach", "1.2.0", "Coach v1.2");
    await writeSkill(sourceDir, "docx", "1.1.0", "Docx v1.1");
    await writeSkill(sourceDir, "xlsx", "1.0.0", "Xlsx v1.0");

    // Pre-seed user state:
    // 1. docx disabled in skills-inactive at older version 1.0.0 -> should upgrade in-place inside skills-inactive!
    await writeSkill(targetInactiveDir, "docx", "1.0.0", "Docx v1.0");
    // 2. xlsx active at newer local version 2.0.0 -> should be skipped!
    await writeSkill(targetSkillsDir, "xlsx", "2.0.0", "Custom Xlsx v2.0");
    // 3. sable-coach accidentally placed in skills-inactive -> MUST be restored to active skills/!
    await writeSkill(targetInactiveDir, "sable-coach", "1.0.0", "Coach old");

    const res = await distributeDefaultSkills({
      sourceDir,
      globalTierDir,
      targetSkillsDir,
      targetInactiveDir,
    });

    expect(res.restoredCore).toContain("sable-coach");
    expect(res.upgraded).toContain("docx");
    expect(res.skipped).toContain("xlsx");

    // Verify Tier-1 global mirror was populated.
    expect(await readSkillVersion(join(globalTierDir, "sable-coach"))).toBe("1.2.0");

    // Verify sable-coach is strictly active and removed from skills-inactive.
    expect(existsSync(join(targetSkillsDir, "sable-coach", "SKILL.md"))).toBe(true);
    expect(existsSync(join(targetInactiveDir, "sable-coach"))).toBe(false);
    expect(await readSkillVersion(join(targetSkillsDir, "sable-coach"))).toBe("1.2.0");

    // Verify docx upgraded in place inside skills-inactive (preserving user's disabled choice).
    expect(existsSync(join(targetInactiveDir, "docx", "SKILL.md"))).toBe(true);
    expect(existsSync(join(targetSkillsDir, "docx"))).toBe(false);
    expect(await readSkillVersion(join(targetInactiveDir, "docx"))).toBe("1.1.0");

    // Verify newer local xlsx was not downgraded.
    expect(await readSkillVersion(join(targetSkillsDir, "xlsx"))).toBe("2.0.0");
  });
});
