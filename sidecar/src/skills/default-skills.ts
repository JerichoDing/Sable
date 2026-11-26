// Two-tier built-in default-skills distributor with semver upgrade semantics.
// Preserves user enablement choice (`skills/` vs `skills-inactive/`) on upgrade,
// while enforcing that core skills (sable-coach) always remain enabled in `skills/`.
import { randomUUID } from "node:crypto";
import { existsSync } from "node:fs";
import { cp, lstat, mkdir, readdir, readFile, rename, rm } from "node:fs/promises";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { parse as parseYaml } from "yaml";
import { isCoreSkill } from "./core-skill-policy";

export interface DefaultSkillManifestEntry {
  slug: string;
  version: string;
  group?: string;
  isCore?: boolean;
  sha256?: string;
  files?: Record<string, string>;
}

export interface DefaultSkillManifest {
  schemaVersion: number;
  skills: DefaultSkillManifestEntry[];
}

export interface DistributeDefaultSkillsOptions {
  /** Directory containing bundled default skills + manifest.json. Injectable for tests. */
  sourceDir?: string;
  /** Target active skills directory (e.g. `<root>/skills`). */
  targetSkillsDir: string;
  /** Target inactive skills directory (defaults to sibling `skills-inactive`). */
  targetInactiveDir?: string;
  /** Optional Tier-1 global mirror directory populated before Tier-2 target sync. */
  globalTierDir?: string;
}

export interface DistributeDefaultSkillsResult {
  installed: string[];
  upgraded: string[];
  skipped: string[];
  restoredCore: string[];
}

export interface ParsedSemver {
  major: number;
  minor: number;
  patch: number;
  prerelease: string[];
}

export function parseSemver(version: string | undefined): ParsedSemver | null {
  if (typeof version !== "string") return null;
  const cleaned = version.trim().replace(/^v/, "");
  const match = /^(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?(?:\+[0-9A-Za-z.-]+)?$/.exec(cleaned);
  if (!match) return null;
  return {
    major: Number(match[1]),
    minor: Number(match[2]),
    patch: Number(match[3]),
    prerelease: match[4] ? match[4].split(".") : [],
  };
}

/** Compare two semver strings: returns >0 if a > b, <0 if a < b, 0 if equal. */
export function compareSemver(a: string | undefined, b: string | undefined): number {
  const pa = parseSemver(a);
  const pb = parseSemver(b);
  if (!pa && !pb) return 0;
  if (pa && !pb) return 1;
  if (!pa && pb) return -1;
  if (pa!.major !== pb!.major) return pa!.major - pb!.major;
  if (pa!.minor !== pb!.minor) return pa!.minor - pb!.minor;
  if (pa!.patch !== pb!.patch) return pa!.patch - pb!.patch;
  if (pa!.prerelease.length === 0 && pb!.prerelease.length === 0) return 0;
  if (pa!.prerelease.length === 0) return 1;
  if (pb!.prerelease.length === 0) return -1;
  const len = Math.max(pa!.prerelease.length, pb!.prerelease.length);
  for (let i = 0; i < len; i++) {
    const sa = pa!.prerelease[i];
    const sb = pb!.prerelease[i];
    if (sa === undefined) return -1;
    if (sb === undefined) return 1;
    if (sa === sb) continue;
    const na = /^\d+$/.test(sa) ? Number(sa) : null;
    const nb = /^\d+$/.test(sb) ? Number(sb) : null;
    if (na !== null && nb !== null) return na - nb;
    if (na !== null) return -1;
    if (nb !== null) return 1;
    return sa < sb ? -1 : 1;
  }
  return 0;
}

/** Extract frontmatter metadata from SKILL.md content. */
export function parseSkillFrontmatter(raw: string): { name?: string; description?: string; version?: string; group?: string } {
  const normalized = raw.replace(/^﻿/, "").replace(/\r\n?/g, "\n");
  const match = /^---\n([\s\S]*?)\n---(?:\n|$)/.exec(normalized);
  if (!match) return {};
  try {
    const parsed = parseYaml(match[1]!) as Record<string, unknown> | null;
    if (!parsed || typeof parsed !== "object") return {};
    return {
      name: typeof parsed.name === "string" ? parsed.name : undefined,
      description: typeof parsed.description === "string" ? parsed.description : undefined,
      version: parsed.version !== undefined ? String(parsed.version) : undefined,
      group: typeof parsed.group === "string" ? parsed.group : undefined,
    };
  } catch {
    return {};
  }
}

export async function readSkillVersion(skillDir: string): Promise<string | undefined> {
  try {
    const raw = await readFile(join(skillDir, "SKILL.md"), "utf8");
    return parseSkillFrontmatter(raw).version;
  } catch {
    return undefined;
  }
}

/** Locate bundled `resources/default-skills` directory. */
export function resolveDefaultSkillsDir(overrideDir?: string): string {
  if (overrideDir) return resolve(overrideDir);
  if (process.env.SABLE_DEFAULT_SKILLS_DIR) {
    return resolve(process.env.SABLE_DEFAULT_SKILLS_DIR);
  }
  const here = dirname(fileURLToPath(import.meta.url));
  const execDir = dirname(process.execPath);
  const candidates = [
    resolve(here, "../../../resources/default-skills"),
    resolve(here, "../../resources/default-skills"),
    resolve(execDir, "../../resources/default-skills"),
    resolve(execDir, "default-skills"),
    resolve(process.cwd(), "resources/default-skills"),
    resolve(process.cwd(), "../resources/default-skills"),
    resolve(process.cwd(), "../../resources/default-skills"),
  ];
  for (const candidate of candidates) {
    if (existsSync(candidate)) return candidate;
  }
  return candidates[0]!;
}

async function readBundledSkillEntries(sourceDir: string): Promise<DefaultSkillManifestEntry[]> {
  try {
    const raw = await readFile(join(sourceDir, "manifest.json"), "utf8");
    const parsed = JSON.parse(raw) as Partial<DefaultSkillManifest>;
    if (Array.isArray(parsed.skills) && parsed.skills.length > 0) {
      return parsed.skills.filter((s): s is DefaultSkillManifestEntry => typeof s?.slug === "string" && s.slug.length > 0);
    }
  } catch {
    // Fall back to scanning subdirectories containing SKILL.md.
  }

  const entries = await readdir(sourceDir, { withFileTypes: true }).catch(() => []);
  const out: DefaultSkillManifestEntry[] = [];
  for (const ent of entries) {
    if (!ent.isDirectory()) continue;
    const skillDir = join(sourceDir, ent.name);
    const version = await readSkillVersion(skillDir);
    if (version !== undefined || existsSync(join(skillDir, "SKILL.md"))) {
      out.push({
        slug: ent.name,
        version: version ?? "1.0.0",
        isCore: isCoreSkill(ent.name),
      });
    }
  }
  return out.sort((a, b) => a.slug.localeCompare(b.slug));
}

async function pathExists(p: string): Promise<boolean> {
  try {
    await lstat(p);
    return true;
  } catch {
    return false;
  }
}

async function atomicInstallOrReplaceDir(srcDir: string, destDir: string): Promise<void> {
  const parent = dirname(destDir);
  await mkdir(parent, { recursive: true });
  const stageDir = join(parent, `.stage-${randomUUID()}`);
  const backupDir = join(parent, `.backup-${randomUUID()}`);
  let movedExisting = false;

  try {
    await cp(srcDir, stageDir, { recursive: true, dereference: false });
    if (await pathExists(destDir)) {
      await rename(destDir, backupDir);
      movedExisting = true;
    }
    await rename(stageDir, destDir);
    if (movedExisting) {
      await rm(backupDir, { recursive: true, force: true }).catch(() => undefined);
    }
  } catch (err) {
    await rm(stageDir, { recursive: true, force: true }).catch(() => undefined);
    if (movedExisting && !(await pathExists(destDir))) {
      await rename(backupDir, destDir).catch(() => undefined);
    }
    throw err;
  }
}

async function syncTier(
  sourceDir: string,
  entries: DefaultSkillManifestEntry[],
  targetSkillsDir: string,
  targetInactiveDir: string,
): Promise<DistributeDefaultSkillsResult> {
  await mkdir(targetSkillsDir, { recursive: true });
  const result: DistributeDefaultSkillsResult = {
    installed: [],
    upgraded: [],
    skipped: [],
    restoredCore: [],
  };

  for (const entry of entries) {
    const slug = entry.slug;
    const srcSkillDir = join(sourceDir, slug);
    if (!(await pathExists(join(srcSkillDir, "SKILL.md")))) {
      continue;
    }

    const activeDir = join(targetSkillsDir, slug);
    const inactiveDir = join(targetInactiveDir, slug);
    const bundledVersion = entry.version || (await readSkillVersion(srcSkillDir)) || "1.0.0";
    const core = isCoreSkill(slug) || entry.isCore === true;

    const hasActive = await pathExists(activeDir);
    const hasInactive = await pathExists(inactiveDir);

    if (core) {
      // Core skills MUST always be enabled in `skills/` and never left in `skills-inactive/`.
      if (hasInactive) {
        await rm(inactiveDir, { recursive: true, force: true });
        if (!hasActive) {
          await atomicInstallOrReplaceDir(srcSkillDir, activeDir);
          result.restoredCore.push(slug);
          continue;
        }
        result.restoredCore.push(slug);
      }
      if (!hasActive) {
        await atomicInstallOrReplaceDir(srcSkillDir, activeDir);
        result.installed.push(slug);
        continue;
      }
      const installedVersion = await readSkillVersion(activeDir);
      if (compareSemver(bundledVersion, installedVersion) > 0) {
        await atomicInstallOrReplaceDir(srcSkillDir, activeDir);
        result.upgraded.push(slug);
      } else {
        result.skipped.push(slug);
      }
      continue;
    }

    // Non-core skill: preserve user's enabled (`skills/`) vs disabled (`skills-inactive/`) slot.
    if (hasInactive && !hasActive) {
      const installedVersion = await readSkillVersion(inactiveDir);
      if (compareSemver(bundledVersion, installedVersion) > 0) {
        await atomicInstallOrReplaceDir(srcSkillDir, inactiveDir);
        result.upgraded.push(slug);
      } else {
        result.skipped.push(slug);
      }
      continue;
    }

    if (hasActive) {
      const installedVersion = await readSkillVersion(activeDir);
      if (compareSemver(bundledVersion, installedVersion) > 0) {
        await atomicInstallOrReplaceDir(srcSkillDir, activeDir);
        result.upgraded.push(slug);
      } else {
        result.skipped.push(slug);
      }
      continue;
    }

    await atomicInstallOrReplaceDir(srcSkillDir, activeDir);
    result.installed.push(slug);
  }

  return result;
}

/**
 * Distribute built-in default skills using a two-tier model:
 * - Tier 1 (optional `globalTierDir`): bundled resources -> global default cache/store
 * - Tier 2 (`targetSkillsDir` / `targetInactiveDir`): syncs from Tier 1 (or bundled source directly)
 *   into the target workspace while respecting semver and user active/inactive placement.
 */
export async function distributeDefaultSkills(
  options: DistributeDefaultSkillsOptions,
): Promise<DistributeDefaultSkillsResult> {
  const sourceDir = resolveDefaultSkillsDir(options.sourceDir);
  const entries = await readBundledSkillEntries(sourceDir);
  const targetInactiveDir =
    options.targetInactiveDir ?? join(dirname(options.targetSkillsDir), "skills-inactive");

  let effectiveSource = sourceDir;
  if (options.globalTierDir) {
    const globalInactive = join(dirname(options.globalTierDir), "skills-inactive");
    await syncTier(sourceDir, entries, options.globalTierDir, globalInactive);
    effectiveSource = options.globalTierDir;
  }

  return syncTier(effectiveSource, entries, options.targetSkillsDir, targetInactiveDir);
}
