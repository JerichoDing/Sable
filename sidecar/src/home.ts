import { lstatSync } from "node:fs";
import { basename, isAbsolute, join } from "node:path";

/** Resolve before joining any persistent data path. Never fall back to cwd. */
export function pilotHome(): string {
  const path = process.platform === "win32" ? process.env.USERPROFILE : process.env.HOME;
  if (!path || !isAbsolute(path)) throw new Error("Pilot requires an absolute home directory");
  return path;
}

const SABLE_CONTAINERS = new Set([".sable", ".sable-dev", ".sable-test"]);

/**
 * Returns the home data container directory name. Go passes the environment's
 * data root via MYGO_PILOT_ROOT (~/.sable-dev in dev, ~/.sable-test in test,
 * ~/.sable in production; legacy ~/.mygo-pilot when unmigrated). Standalone
 * fixtures without the variable keep the legacy ".mygo-pilot".
 */
export function pilotDataContainer(): string {
  const root = process.env.MYGO_PILOT_ROOT;
  if (root && isAbsolute(root)) {
    const base = basename(root);
    if (SABLE_CONTAINERS.has(base) || base === ".mygo-pilot") return base;
  }
  return ".mygo-pilot";
}

export function pilotAppSubdir(): string {
  return SABLE_CONTAINERS.has(pilotDataContainer()) ? "sable" : "mygopilot";
}

/**
 * Project-scoped data lives in `<project>/.sable` regardless of environment, so
 * a repository never accumulates per-environment folders. Projects that only
 * have the pre-rename `<project>/.mygo-pilot` keep using it so existing project
 * memory stays visible. Uses lstat: a symlinked container is still selected and
 * then rejected by the path boundary instead of silently falling through.
 */
export function projectDataContainer(projectRoot: string): string {
  const exists = (name: string) => {
    try { lstatSync(join(projectRoot, name)); return true; } catch { return false; }
  };
  if (!exists(".sable") && exists(".mygo-pilot")) return ".mygo-pilot";
  return ".sable";
}
