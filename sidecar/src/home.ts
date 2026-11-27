import { basename, isAbsolute, join } from "node:path";

/** Resolve before joining any persistent data path. Never fall back to cwd. */
export function pilotHome(): string {
  const path = process.platform === "win32" ? process.env.USERPROFILE : process.env.HOME;
  if (!path || !isAbsolute(path)) throw new Error("Sable requires an absolute home directory");
  return path;
}

const SABLE_CONTAINERS = new Set([".sable", ".sable-dev", ".sable-test"]);

/**
 * Returns the home data container directory name. Go passes the environment's
 * data root via SABLE_ROOT (~/.sable-dev in dev, ~/.sable-test in test,
 * ~/.sable in production). Standalone fixtures without the variable default to
 * ".sable".
 */
export function pilotDataContainer(): string {
  const root = process.env.SABLE_ROOT;
  if (root && isAbsolute(root)) {
    const base = basename(root);
    if (SABLE_CONTAINERS.has(base)) return base;
  }
  return ".sable";
}

export function sableAgentDir(): string {
  return join(pilotHome(), pilotDataContainer(), "agent");
}

export function pilotAppSubdir(): string {
  return "sable";
}

/**
 * Project-scoped data lives in `<project>/.sable` regardless of environment, so
 * a repository never accumulates per-environment folders.
 */
export function projectDataContainer(_projectRoot: string): string {
  return ".sable";
}
