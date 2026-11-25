// Safe multi-file CRUD for a skill directory:
// - Max directory tree depth: 8
// - Max file size: 10 MiB
// - First-8KB null-byte `isText` binary detection
// - `resolveSkillChildPath` traversal & symlink guard on every path component
// - Safe in-place write via `open("r+")` + `fstat().isFile()` + `ftruncate` (refuses symlinks)
import { constants as fsConstants } from "node:fs";
import {
  lstat,
  mkdir,
  open,
  readdir,
  readFile,
  realpath,
  rename,
  rm,
  type FileHandle,
} from "node:fs/promises";
import { dirname, isAbsolute, join, relative, sep } from "node:path";

export const MAX_SKILL_TREE_DEPTH = 8;
export const MAX_SKILL_FILE_BYTES = 10 * 1024 * 1024; // 10 MiB
export const BINARY_SNIFF_BYTES = 8 * 1024; // 8 KiB

export interface SkillFileTreeNode {
  name: string;
  /** POSIX-style relative path from skill root. */
  path: string;
  kind: "file" | "directory";
  size?: number;
  mtimeMs?: number;
  children?: SkillFileTreeNode[];
}

export interface ReadSkillFileResult {
  path: string;
  size: number;
  isText: boolean;
  content?: string;
  mtimeMs: number;
}

/** Return true if the first 8 KiB contain no NUL (0x00) bytes. */
export function isTextBuffer(buffer: Uint8Array): boolean {
  const limit = Math.min(buffer.byteLength, BINARY_SNIFF_BYTES);
  for (let i = 0; i < limit; i++) {
    if (buffer[i] === 0x00) return false;
  }
  return true;
}

function normalizeRelativeSkillPath(relativePath: string): string[] {
  if (typeof relativePath !== "string") {
    throw new Error("Invalid skill file path");
  }
  if (relativePath.includes("\0")) {
    throw new Error("Skill file path must not contain NUL bytes");
  }
  const trimmed = relativePath.trim().replace(/\\/g, "/");
  if (!trimmed || trimmed === "." || trimmed === "/") {
    throw new Error("Skill file path is required");
  }
  if (trimmed.startsWith("/") || /^[A-Za-z]:/.test(trimmed) || isAbsolute(trimmed)) {
    throw new Error("Skill file path must be relative");
  }
  const segments = trimmed.split("/").filter((s) => s.length > 0);
  if (segments.length === 0) {
    throw new Error("Skill file path is required");
  }
  if (segments.length > MAX_SKILL_TREE_DEPTH) {
    throw new Error(`Skill file path exceeds maximum depth of ${MAX_SKILL_TREE_DEPTH}`);
  }
  for (const seg of segments) {
    if (seg === "." || seg === "..") {
      throw new Error("Skill file path traversal is not allowed");
    }
    if (/[\x00-\x1f]/.test(seg)) {
      throw new Error("Skill file path contains control characters");
    }
  }
  return segments;
}

/**
 * Safely resolve a child path inside `skillDir`:
 * - Rejects absolute paths, `..` traversal, NUL bytes, and depth > 8.
 * - Verifies `skillDir` itself is a real non-symlink directory.
 * - Walks every existing path component checking `lstat` and rejecting symlinks.
 * - Confirms the resolved path remains strictly inside `realpath(skillDir)`.
 */
export async function resolveSkillChildPath(
  skillDir: string,
  relativePath: string,
): Promise<{ rootRealPath: string; fullPath: string; relativePath: string; segments: string[] }> {
  const rootStat = await lstat(skillDir);
  if (rootStat.isSymbolicLink() || !rootStat.isDirectory()) {
    throw new Error("Skill directory must be a real directory, not a symbolic link");
  }
  const rootRealPath = await realpath(skillDir);
  const segments = normalizeRelativeSkillPath(relativePath);

  let cursor = rootRealPath;
  for (const seg of segments) {
    cursor = join(cursor, seg);
    const st = await lstat(cursor).catch((err: NodeJS.ErrnoException) => {
      if (err.code === "ENOENT") return null;
      throw err;
    });
    if (st) {
      if (st.isSymbolicLink()) {
        throw new Error(`Symbolic links are not allowed inside skill directory: ${segments.join("/")}`);
      }
      const realCursor = await realpath(cursor);
      const rel = relative(rootRealPath, realCursor);
      if (rel === ".." || rel.startsWith(`..${sep}`) || isAbsolute(rel)) {
        throw new Error("Resolved path escapes skill directory");
      }
    }
  }

  const relFinal = relative(rootRealPath, cursor);
  if (!relFinal || relFinal === ".." || relFinal.startsWith(`..${sep}`) || isAbsolute(relFinal)) {
    throw new Error("Resolved path escapes skill directory");
  }

  return {
    rootRealPath,
    fullPath: cursor,
    relativePath: segments.join("/"),
    segments,
  };
}

/** List all regular files and subdirectories in a skill directory up to depth 8. */
export async function listSkillFiles(skillDir: string): Promise<SkillFileTreeNode[]> {
  const rootStat = await lstat(skillDir);
  if (rootStat.isSymbolicLink() || !rootStat.isDirectory()) {
    throw new Error("Skill directory must be a real directory");
  }
  const rootReal = await realpath(skillDir);

  async function walk(currentDir: string, prefix: string, depth: number): Promise<SkillFileTreeNode[]> {
    if (depth > MAX_SKILL_TREE_DEPTH) return [];
    const dirents = await readdir(currentDir, { withFileTypes: true });
    const nodes: SkillFileTreeNode[] = [];

    for (const ent of dirents) {
      if (ent.name === ".source.json") continue;
      if (ent.isSymbolicLink()) continue;
      const full = join(currentDir, ent.name);
      const st = await lstat(full).catch(() => null);
      if (!st || st.isSymbolicLink()) continue;
      const relPath = prefix ? `${prefix}/${ent.name}` : ent.name;

      if (st.isDirectory()) {
        const children = depth < MAX_SKILL_TREE_DEPTH ? await walk(full, relPath, depth + 1) : [];
        nodes.push({
          name: ent.name,
          path: relPath,
          kind: "directory",
          mtimeMs: st.mtimeMs,
          children,
        });
      } else if (st.isFile()) {
        nodes.push({
          name: ent.name,
          path: relPath,
          kind: "file",
          size: st.size,
          mtimeMs: st.mtimeMs,
        });
      }
    }

    // Sort: at root put SKILL.md first; otherwise directories before files, alphabetical.
    nodes.sort((a, b) => {
      if (depth === 1) {
        if (a.name === "SKILL.md" && b.name !== "SKILL.md") return -1;
        if (b.name === "SKILL.md" && a.name !== "SKILL.md") return 1;
      }
      if (a.kind !== b.kind) return a.kind === "directory" ? -1 : 1;
      return a.name.localeCompare(b.name);
    });

    return nodes;
  }

  return walk(rootReal, "", 1);
}

/** Read a single file inside a skill directory with 10 MiB limit and 8 KiB binary detection. */
export async function readSkillFile(skillDir: string, relativePath: string): Promise<ReadSkillFileResult> {
  const resolved = await resolveSkillChildPath(skillDir, relativePath);
  const st = await lstat(resolved.fullPath);
  if (st.isSymbolicLink() || !st.isFile()) {
    throw new Error("Target must be a regular file");
  }
  if (st.size > MAX_SKILL_FILE_BYTES) {
    throw new Error(`File exceeds maximum size of ${MAX_SKILL_FILE_BYTES} bytes`);
  }

  const raw = await readFile(resolved.fullPath);
  if (raw.byteLength > MAX_SKILL_FILE_BYTES) {
    throw new Error(`File exceeds maximum size of ${MAX_SKILL_FILE_BYTES} bytes`);
  }
  const text = isTextBuffer(raw);
  return {
    path: resolved.relativePath,
    size: raw.byteLength,
    isText: text,
    ...(text ? { content: raw.toString("utf8") } : {}),
    mtimeMs: st.mtimeMs,
  };
}

/**
 * Safely write a skill file in-place:
 * - Enforces 10 MiB max size and `resolveSkillChildPath` symlink/traversal guards.
 * - For existing files, uses `open(path, O_RDWR | O_NOFOLLOW)` (equivalent to `r+` without following symlinks),
 *   verifies `fstat().isFile()`, writes from offset 0, and calls `ftruncate` (`fh.truncate`).
 * - For new files, creates parent dirs safely and opens with exclusive create (`wx` + `O_NOFOLLOW`).
 */
export async function writeSkillFile(
  skillDir: string,
  relativePath: string,
  content: string,
): Promise<{ path: string; size: number; mtimeMs: number }> {
  const buf = Buffer.from(content, "utf8");
  if (buf.byteLength > MAX_SKILL_FILE_BYTES) {
    throw new Error(`Content exceeds maximum file size of ${MAX_SKILL_FILE_BYTES} bytes`);
  }

  const resolved = await resolveSkillChildPath(skillDir, relativePath);
  const existing = await lstat(resolved.fullPath).catch((err: NodeJS.ErrnoException) => {
    if (err.code === "ENOENT") return null;
    throw err;
  });

  const noFollow = fsConstants.O_NOFOLLOW ?? 0;

  if (existing) {
    if (existing.isSymbolicLink() || !existing.isFile()) {
      throw new Error("Refusing to write to a symbolic link or non-regular file");
    }
    let fh: FileHandle | undefined;
    try {
      // Open in-place ("r+" / O_RDWR) with O_NOFOLLOW so a symlink swap cannot be followed.
      fh = await open(resolved.fullPath, fsConstants.O_RDWR | noFollow);
      const st = await fh.stat();
      if (!st.isFile()) {
        throw new Error("Refusing to write to non-regular file");
      }
      await fh.truncate(0);
      if (buf.byteLength > 0) {
        await fh.write(buf, 0, buf.byteLength, 0);
      }
      await fh.truncate(buf.byteLength);
      const updated = await fh.stat();
      return { path: resolved.relativePath, size: updated.size, mtimeMs: updated.mtimeMs };
    } finally {
      await fh?.close().catch(() => undefined);
    }
  }

  // Creating a brand-new file: ensure parent directory exists and stays inside root.
  await mkdir(dirname(resolved.fullPath), { recursive: true });
  // Re-verify no symlink was introduced in newly created/raced parent dirs.
  await resolveSkillChildPath(skillDir, relativePath);

  let fh: FileHandle | undefined;
  try {
    fh = await open(resolved.fullPath, fsConstants.O_WRONLY | fsConstants.O_CREAT | fsConstants.O_EXCL | noFollow, 0o600);
    if (buf.byteLength > 0) {
      await fh.write(buf, 0, buf.byteLength, 0);
    }
    const created = await fh.stat();
    return { path: resolved.relativePath, size: created.size, mtimeMs: created.mtimeMs };
  } finally {
    await fh?.close().catch(() => undefined);
  }
}

/** Create a new file or directory inside a skill directory (fails if target already exists). */
export async function createSkillEntry(
  skillDir: string,
  relativePath: string,
  kind: "file" | "directory",
  content = "",
): Promise<{ path: string; kind: "file" | "directory" }> {
  const resolved = await resolveSkillChildPath(skillDir, relativePath);
  const exists = await lstat(resolved.fullPath).catch((err: NodeJS.ErrnoException) => {
    if (err.code === "ENOENT") return null;
    throw err;
  });
  if (exists) {
    throw new Error(`Entry already exists: ${resolved.relativePath}`);
  }

  if (kind === "directory") {
    await mkdir(resolved.fullPath, { recursive: true });
    return { path: resolved.relativePath, kind: "directory" };
  }

  await writeSkillFile(skillDir, resolved.relativePath, content);
  return { path: resolved.relativePath, kind: "file" };
}

/** Delete a file or subdirectory inside a skill directory (refuses deleting root `SKILL.md`). */
export async function deleteSkillEntry(skillDir: string, relativePath: string): Promise<{ path: string }> {
  const resolved = await resolveSkillChildPath(skillDir, relativePath);
  if (resolved.relativePath === "SKILL.md") {
    throw new Error("Cannot delete SKILL.md via file delete; delete the skill instead");
  }
  const st = await lstat(resolved.fullPath);
  if (st.isSymbolicLink()) {
    throw new Error("Refusing to operate on symbolic link");
  }
  await rm(resolved.fullPath, { recursive: st.isDirectory(), force: false });
  return { path: resolved.relativePath };
}

/** Rename or move a file/directory within a skill directory (refuses moving `SKILL.md` or overwriting existing). */
export async function renameSkillEntry(
  skillDir: string,
  fromPath: string,
  toPath: string,
): Promise<{ from: string; to: string }> {
  const src = await resolveSkillChildPath(skillDir, fromPath);
  const dst = await resolveSkillChildPath(skillDir, toPath);
  if (src.relativePath === "SKILL.md") {
    throw new Error("Cannot rename SKILL.md");
  }
  if (dst.relativePath === "SKILL.md") {
    throw new Error("Cannot overwrite SKILL.md via rename");
  }
  if (src.relativePath === dst.relativePath) {
    return { from: src.relativePath, to: dst.relativePath };
  }
  const srcStat = await lstat(src.fullPath);
  if (srcStat.isSymbolicLink()) {
    throw new Error("Refusing to rename symbolic link");
  }
  const dstExists = await lstat(dst.fullPath).catch((err: NodeJS.ErrnoException) => {
    if (err.code === "ENOENT") return null;
    throw err;
  });
  if (dstExists) {
    throw new Error(`Destination already exists: ${dst.relativePath}`);
  }
  await mkdir(dirname(dst.fullPath), { recursive: true });
  await resolveSkillChildPath(skillDir, toPath);
  await rename(src.fullPath, dst.fullPath);
  return { from: src.relativePath, to: dst.relativePath };
}
