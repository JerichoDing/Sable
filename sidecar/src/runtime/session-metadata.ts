// Product metadata stays outside Pi JSONL. A serialized, atomic writer keeps
// simultaneous archive operations from replacing each other's changes.
import { createHash, randomUUID } from "node:crypto";
import { lstat, mkdir, readFile, rename, rm, writeFile } from "node:fs/promises";
import { isAbsolute, join, resolve } from "node:path";
import { PILOT_AGENT_ROOT, sessionDirFor } from "./store";

interface Metadata {
  version: 1;
  projectRoot: string;
  archived: Record<string, true>;
}

export function projectKey(root: string): string {
  if (typeof root !== "string" || !isAbsolute(root) || root.includes("\0")) {
    throw new Error("projectRoot must be an absolute path");
  }
  return resolve(root);
}

function missing(error: unknown): boolean {
  return (error as NodeJS.ErrnoException).code === "ENOENT";
}

export class SessionMetadataStore {
  // All instances share the per-file queue. Scoped RPCs and live sessions may
  // instantiate separate stores for the same root; their writes still serialize.
  private static readonly writers = new Map<string, Promise<unknown>>();
  constructor(private readonly root = PILOT_AGENT_ROOT) {}

  private location(project: string) {
    project = projectKey(project);
    // SDK's encoded directory names can collide (a/b and a-b). Keep metadata
    // separate by the exact normalized root, and check the stored root too.
    const key = createHash("sha256").update(project).digest("hex");
    const dir = sessionDirFor(project, this.root);
    return { project, dir, file: join(dir, `.pilot-metadata-${key}.json`) };
  }

  private async checkPath(dir: string, file: string): Promise<void> {
    // Reject redirected session containers and metadata files. The configured
    // home/root may itself be a legitimate canonical user location.
    for (const path of [join(this.root, "sessions"), dir, file]) {
      try {
        const stat = await lstat(path);
        if (stat.isSymbolicLink() || (path === file ? !stat.isFile() : !stat.isDirectory())) {
          throw new Error("会话元数据路径无效");
        }
      } catch (error) { if (!missing(error)) throw error; }
    }
  }

  async read(project: string): Promise<Metadata> {
    const { project: normalized, dir, file } = this.location(project);
    await this.checkPath(dir, file);
    let text: string;
    try { text = await readFile(file, "utf8"); }
    catch (error) {
      if (missing(error)) return { version: 1, projectRoot: normalized, archived: {} };
      throw error;
    }
    const data = JSON.parse(text) as Metadata;
    if (data?.version !== 1 || data.projectRoot !== normalized ||
        !data.archived || typeof data.archived !== "object" || Array.isArray(data.archived) ||
        Object.values(data.archived).some(value => value !== true)) {
      throw new Error("会话元数据损坏，未覆盖原文件");
    }
    return data;
  }

  async setArchived(project: string, sessionId: string, archived: boolean): Promise<void> {
    if (!sessionId || typeof sessionId !== "string" || sessionId.includes("\0") ||
        typeof archived !== "boolean") throw new Error("invalid archive request");
    const { project: normalized, dir, file } = this.location(project);
    const previous = SessionMetadataStore.writers.get(file) ?? Promise.resolve();
    const task = previous.catch(() => {}).then(async () => {
      const data = await this.read(normalized);
      const entries = new Map(Object.entries(data.archived));
      if (archived) entries.set(sessionId, true);
      else entries.delete(sessionId);
      if (JSON.stringify([...entries]) === JSON.stringify(Object.entries(data.archived))) return;
      data.archived = Object.fromEntries(entries);
      await this.checkPath(dir, file);
      await mkdir(dir, { recursive: true });
      await this.checkPath(dir, file);
      const temporary = join(dir, `.pilot-metadata-${randomUUID()}.tmp`);
      try {
        await writeFile(temporary, JSON.stringify(data), { flag: "wx", mode: 0o600 });
        await this.checkPath(dir, file);
        await rename(temporary, file);
      } finally { await rm(temporary, { force: true }); }
    });
    SessionMetadataStore.writers.set(file, task);
    try { await task; }
    finally { if (SessionMetadataStore.writers.get(file) === task) SessionMetadataStore.writers.delete(file); }
  }
}

export const sessionMetadata = new SessionMetadataStore();
