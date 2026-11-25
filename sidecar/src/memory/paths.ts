// Memory scopes are fixed directories, not general filesystem grants. The
// trusted anchor may be an alias (e.g. /tmp or a configured project symlink),
// but the memory container beneath it must not redirect the scope elsewhere.
// Descendant symlinks are allowed only when their real target stays in scope.
// This is a tool boundary, not an atomic defense against external fs mutation.
import { lstatSync, realpathSync, statSync } from "node:fs";
import { basename, dirname, isAbsolute, join, relative, resolve, sep } from "node:path";

export class MemoryPathError extends Error {
  constructor() {
    super("记忆路径越界或无法安全解析，已拒绝访问");
    this.name = "MemoryPathError";
  }
}

export function isMissing(error: unknown): boolean {
  return (error as NodeJS.ErrnoException | undefined)?.code === "ENOENT";
}

/** Resolve existing entries, or the nearest existing parent for a new entry.
 * lstat distinguishes a missing entry from a dangling link. Only ENOENT may
 * ascend; loops, access errors and non-directory parents fail closed. */
function canonical(path: string): string {
  if (!path || /[\x00-\x1f\x7f]/.test(path)) throw new MemoryPathError();
  let candidate = resolve(path);
  const missing: string[] = [];
  for (;;) {
    try { lstatSync(candidate); }
    catch (error) {
      if (!isMissing(error)) throw error;
      const parent = dirname(candidate);
      if (parent === candidate) throw error;
      missing.unshift(basename(candidate)); candidate = parent; continue;
    }
    const real = realpathSync(candidate);
    if (missing.length && !statSync(real).isDirectory()) throw new MemoryPathError();
    return resolve(real, ...missing);
  }
}

function directory(path: string): void {
  try { if (!statSync(path).isDirectory()) throw new MemoryPathError(); }
  catch (error) { if (!isMissing(error)) throw error; }
}

export class MemoryBoundary {
  private readonly anchor: string;
  private pinnedRoot?: string;

  /** No I/O or mkdir during construction (including the RPC singleton). */
  constructor(anchor: string, private readonly containers: string[]) {
    this.anchor = resolve(anchor);
  }

  /** rename operates on the directory entry, not a symlink's final target.
   * Validate that target first, but preserve the leaf for rename semantics. */
  entryPath(...parts: string[]): string {
    this.path(...parts);
    const entry = join(...parts);
    return join(this.path(dirname(entry)), basename(entry));
  }

  path(...parts: string[]): string {
    try {
      let root = canonical(this.anchor);
      directory(root);
      for (const container of this.containers) {
        const next = join(root, container);
        // Do not authorize a malicious .mygo-pilot/memory symlink merely by
        // realpath-ing it. Case-only filesystem spellings remain supported.
        try { if (lstatSync(next).isSymbolicLink()) throw new MemoryPathError(); }
        catch (error) { if (!isMissing(error)) throw error; }
        root = canonical(next); directory(root);
      }
      if (this.pinnedRoot && this.pinnedRoot !== root) throw new MemoryPathError();
      this.pinnedRoot = root;
      const target = canonical(join(root, ...parts));
      const rel = relative(root, target);
      if (isAbsolute(rel) || rel === ".." || rel.startsWith(`..${sep}`)) throw new MemoryPathError();
      return target;
    } catch {
      // Never echo the target or underlying filesystem error (may expose a
      // private path). Boundary errors must not be treated as missing files.
      throw new MemoryPathError();
    }
  }
}
