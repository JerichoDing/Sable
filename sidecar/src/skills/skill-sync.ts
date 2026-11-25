// Cross-workspace serialized skill import, `.source.json` provenance & semver update checks,
// `.updating` atomic upgrades, and `skills/` <-> `skills-inactive/` enablement toggles.
import { randomUUID } from "node:crypto";
import { lstat, mkdir, readdir, readFile, rename, rm, writeFile } from "node:fs/promises";
import { dirname, join } from "node:path";
import { assertCanDeleteSkill, assertCanDisableSkill, assertCanOverwriteSkill } from "./core-skill-policy";
import { compareSemver, readSkillVersion } from "./default-skills";

export const SOURCE_META_FILENAME = ".source.json";

export interface SkillSourceMeta {
  sourceWorkspace: string;
  sourcePath: string;
  sourceSlug: string;
  importedAt: number;
  version?: string;
}

export interface ImportSkillOptions {
  sourceSkillsDir: string;
  targetSkillsDir: string;
  slug: string;
  sourceWorkspace: string;
  overwrite?: boolean;
  now?: () => number;
}

export interface ImportSkillResult {
  slug: string;
  targetPath: string;
  sourceMeta: SkillSourceMeta;
}

export interface SkillUpdateCheckResult {
  hasUpdate: boolean;
  sourceAvailable: boolean;
  localVersion?: string;
  sourceVersion?: string;
  sourceMeta?: SkillSourceMeta;
}

export interface UpdateSkillFromSourceResult {
  updated: boolean;
  slug: string;
  previousVersion?: string;
  newVersion?: string;
  sourceMeta: SkillSourceMeta;
}

export interface ToggleSkillEnabledOptions {
  skillsDir: string;
  inactiveDir?: string;
  slug: string;
  enabled: boolean;
}

export interface ToggleSkillEnabledResult {
  slug: string;
  enabled: boolean;
  path: string;
}

const importLocks = new Map<string, Promise<unknown>>();

function withSerializedLock<T>(lockKey: string, action: () => Promise<T>): Promise<T> {
  const prev = importLocks.get(lockKey) ?? Promise.resolve();
  const next = prev.catch(() => undefined).then(action);
  importLocks.set(lockKey, next);
  void next
    .finally(() => {
      if (importLocks.get(lockKey) === next) importLocks.delete(lockKey);
    })
    .catch(() => undefined);
  return next;
}

function assertSafeSlug(slug: string): string {
  const trimmed = slug.trim();
  if (!/^[a-z0-9][a-z0-9._-]{0,79}$/i.test(trimmed) || trimmed === "." || trimmed === "..") {
    throw new Error(`Invalid skill slug: ${slug}`);
  }
  return trimmed;
}

async function exists(path: string): Promise<boolean> {
  try {
    await lstat(path);
    return true;
  } catch {
    return false;
  }
}

/** Recursively copy a skill directory while strictly skipping/rejecting symlinks and `.source.json`. */
async function copySkillTreeSafely(srcDir: string, dstDir: string): Promise<void> {
  const srcStat = await lstat(srcDir);
  if (srcStat.isSymbolicLink() || !srcStat.isDirectory()) {
    throw new Error("Source skill directory must be a regular directory");
  }
  await mkdir(dstDir, { recursive: true });
  const entries = await readdir(srcDir, { withFileTypes: true });
  for (const ent of entries) {
    if (ent.name === SOURCE_META_FILENAME) continue;
    const srcPath = join(srcDir, ent.name);
    const dstPath = join(dstDir, ent.name);
    const st = await lstat(srcPath);
    if (st.isSymbolicLink()) {
      throw new Error(`Refusing to copy symbolic link in skill: ${ent.name}`);
    }
    if (st.isDirectory()) {
      await copySkillTreeSafely(srcPath, dstPath);
    } else if (st.isFile()) {
      const content = await readFile(srcPath);
      await writeFile(dstPath, content, { mode: st.mode & 0o777 });
    }
  }
}

export async function readSkillSourceMeta(skillDir: string): Promise<SkillSourceMeta | null> {
  try {
    const raw = await readFile(join(skillDir, SOURCE_META_FILENAME), "utf8");
    const parsed = JSON.parse(raw) as Partial<SkillSourceMeta>;
    if (
      typeof parsed.sourceWorkspace === "string" &&
      typeof parsed.sourcePath === "string" &&
      typeof parsed.sourceSlug === "string" &&
      typeof parsed.importedAt === "number"
    ) {
      return parsed as SkillSourceMeta;
    }
    return null;
  } catch {
    return null;
  }
}

/**
 * Cross-workspace serialized skill import:
 * - Serializes concurrent imports targeting the same `(targetSkillsDir, slug)`.
 * - Copies files into a staging directory, writes `.source.json`, and atomically renames into place.
 */
export async function importSkillFromWorkspace(options: ImportSkillOptions): Promise<ImportSkillResult> {
  const slug = assertSafeSlug(options.slug);
  assertCanOverwriteSkill(slug);

  const lockKey = `${options.targetSkillsDir}\0${slug}`;
  return withSerializedLock(lockKey, async () => {
    const srcDir = join(options.sourceSkillsDir, slug);
    const targetDir = join(options.targetSkillsDir, slug);
    if (!(await exists(join(srcDir, "SKILL.md")))) {
      throw new Error(`Source skill not found: ${slug}`);
    }

    const alreadyExists = await exists(targetDir);
    if (alreadyExists && !options.overwrite) {
      throw new Error(`Skill already exists in target workspace: ${slug}`);
    }

    await mkdir(options.targetSkillsDir, { recursive: true });
    const stageDir = join(options.targetSkillsDir, `.import-${slug}-${randomUUID()}`);
    const backupDir = join(options.targetSkillsDir, `.backup-${slug}-${randomUUID()}`);
    const now = options.now ?? (() => Date.now());
    const version = await readSkillVersion(srcDir);

    const sourceMeta: SkillSourceMeta = {
      sourceWorkspace: options.sourceWorkspace,
      sourcePath: srcDir,
      sourceSlug: slug,
      importedAt: now(),
      ...(version ? { version } : {}),
    };

    let movedExisting = false;
    try {
      await copySkillTreeSafely(srcDir, stageDir);
      await writeFile(
        join(stageDir, SOURCE_META_FILENAME),
        JSON.stringify(sourceMeta, null, 2) + "\n",
        { mode: 0o600 },
      );

      if (alreadyExists) {
        await rename(targetDir, backupDir);
        movedExisting = true;
      }
      await rename(stageDir, targetDir);
      if (movedExisting) {
        await rm(backupDir, { recursive: true, force: true }).catch(() => undefined);
      }
      return { slug, targetPath: targetDir, sourceMeta };
    } catch (err) {
      await rm(stageDir, { recursive: true, force: true }).catch(() => undefined);
      if (movedExisting && !(await exists(targetDir))) {
        await rename(backupDir, targetDir).catch(() => undefined);
      }
      throw err;
    }
  });
}

/** Compare local imported skill semver against its `.source.json` source directory. */
export async function checkSkillUpdate(skillDir: string): Promise<SkillUpdateCheckResult> {
  const sourceMeta = await readSkillSourceMeta(skillDir);
  const localVersion = await readSkillVersion(skillDir);
  if (!sourceMeta) {
    return { hasUpdate: false, sourceAvailable: false, localVersion };
  }
  const sourceHasSkill = await exists(join(sourceMeta.sourcePath, "SKILL.md"));
  if (!sourceHasSkill) {
    return { hasUpdate: false, sourceAvailable: false, localVersion, sourceMeta };
  }
  const sourceVersion = await readSkillVersion(sourceMeta.sourcePath);
  const hasUpdate = compareSemver(sourceVersion, localVersion) > 0;
  return {
    hasUpdate,
    sourceAvailable: true,
    localVersion,
    sourceVersion,
    sourceMeta,
  };
}

/**
 * Upgrade an imported skill from its `.source.json` source using `.updating` atomic swap.
 * Rolls back cleanly if rename fails.
 */
export async function updateSkillFromSource(
  skillDir: string,
  options: { now?: () => number } = {},
): Promise<UpdateSkillFromSourceResult> {
  const meta = await readSkillSourceMeta(skillDir);
  if (!meta) {
    throw new Error("Skill has no .source.json provenance metadata");
  }
  const slug = assertSafeSlug(meta.sourceSlug);
  assertCanOverwriteSkill(slug);

  const lockKey = `${dirname(skillDir)}\0${slug}`;
  return withSerializedLock(lockKey, async () => {
    const check = await checkSkillUpdate(skillDir);
    if (!check.sourceAvailable) {
      throw new Error(`Source skill is no longer available at ${meta.sourcePath}`);
    }

    const now = options.now ?? (() => Date.now());
    const updatingDir = `${skillDir}.updating`;
    const backupDir = `${skillDir}.backup-${randomUUID()}`;
    const updatedMeta: SkillSourceMeta = {
      ...meta,
      importedAt: now(),
      ...(check.sourceVersion ? { version: check.sourceVersion } : {}),
    };

    // Clean any leftover `.updating` directory from an interrupted previous run.
    await rm(updatingDir, { recursive: true, force: true }).catch(() => undefined);

    let movedOriginal = false;
    try {
      await copySkillTreeSafely(meta.sourcePath, updatingDir);
      await writeFile(
        join(updatingDir, SOURCE_META_FILENAME),
        JSON.stringify(updatedMeta, null, 2) + "\n",
        { mode: 0o600 },
      );

      await rename(skillDir, backupDir);
      movedOriginal = true;
      await rename(updatingDir, skillDir);
      await rm(backupDir, { recursive: true, force: true }).catch(() => undefined);

      return {
        updated: true,
        slug,
        previousVersion: check.localVersion,
        newVersion: check.sourceVersion,
        sourceMeta: updatedMeta,
      };
    } catch (err) {
      await rm(updatingDir, { recursive: true, force: true }).catch(() => undefined);
      if (movedOriginal && !(await exists(skillDir))) {
        await rename(backupDir, skillDir).catch(() => undefined);
      }
      throw err;
    }
  });
}

/**
 * Toggle skill enablement by moving between `skills/<slug>` and `skills-inactive/<slug>`
 * (replaces legacy `SKILL.md.disabled`). Enforces core-skill protection.
 */
export async function toggleSkillEnabled(options: ToggleSkillEnabledOptions): Promise<ToggleSkillEnabledResult> {
  const slug = assertSafeSlug(options.slug);
  if (!options.enabled) {
    assertCanDisableSkill(slug);
  }

  const inactiveDir = options.inactiveDir ?? join(dirname(options.skillsDir), "skills-inactive");
  const activePath = join(options.skillsDir, slug);
  const inactivePath = join(inactiveDir, slug);
  const lockKey = `${options.skillsDir}\0${slug}`;

  return withSerializedLock(lockKey, async () => {
    const hasActive = await exists(activePath);
    const hasInactive = await exists(inactivePath);

    if (options.enabled) {
      if (hasActive) {
        // Migrate legacy SKILL.md.disabled inside active directory if present.
        const legacyDisabled = join(activePath, "SKILL.md.disabled");
        const activeMd = join(activePath, "SKILL.md");
        if ((await exists(legacyDisabled)) && !(await exists(activeMd))) {
          await rename(legacyDisabled, activeMd);
        }
        return { slug, enabled: true, path: activePath };
      }
      if (!hasInactive) {
        throw new Error(`Skill not found: ${slug}`);
      }
      await mkdir(options.skillsDir, { recursive: true });
      await rename(inactivePath, activePath);
      const legacyDisabled = join(activePath, "SKILL.md.disabled");
      const activeMd = join(activePath, "SKILL.md");
      if ((await exists(legacyDisabled)) && !(await exists(activeMd))) {
        await rename(legacyDisabled, activeMd);
      }
      return { slug, enabled: true, path: activePath };
    }

    // Disabling: move from `skills/<slug>` -> `skills-inactive/<slug>`
    if (hasInactive && !hasActive) {
      return { slug, enabled: false, path: inactivePath };
    }
    if (!hasActive) {
      throw new Error(`Skill not found: ${slug}`);
    }
    if (hasInactive) {
      await rm(inactivePath, { recursive: true, force: true });
    }
    await mkdir(inactiveDir, { recursive: true });
    await rename(activePath, inactivePath);
    return { slug, enabled: false, path: inactivePath };
  });
}

/** Delete a non-core skill from either `skills/` or `skills-inactive/`. */
export async function deleteSkill(options: {
  skillsDir: string;
  inactiveDir?: string;
  slug: string;
}): Promise<{ slug: string; deleted: boolean }> {
  const slug = assertSafeSlug(options.slug);
  assertCanDeleteSkill(slug);

  const inactiveDir = options.inactiveDir ?? join(dirname(options.skillsDir), "skills-inactive");
  const activePath = join(options.skillsDir, slug);
  const inactivePath = join(inactiveDir, slug);
  const lockKey = `${options.skillsDir}\0${slug}`;

  return withSerializedLock(lockKey, async () => {
    let deleted = false;
    for (const candidate of [activePath, inactivePath]) {
      const st = await lstat(candidate).catch(() => null);
      if (st) {
        await rm(candidate, { recursive: true, force: true });
        deleted = true;
      }
    }
    return { slug, deleted };
  });
}
