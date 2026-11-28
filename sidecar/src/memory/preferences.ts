import { mkdir, readFile, rename, rm, writeFile } from "node:fs/promises";
import { dirname } from "node:path";
import type { MemoryPreferences } from "../protocol";
import { isMissing } from "./paths";

export const MEMORY_LIMIT_MIN = 1000;
export const MEMORY_LIMIT_MAX = 200000;
export const DEFAULT_MEMORY_PREFERENCES: Readonly<MemoryPreferences> = {
  autoUpdateProject: true, autoRecall: true, globalLimit: 5000, projectLimit: 3500,
};

function validated(value: unknown): MemoryPreferences {
  const p = value as MemoryPreferences | null;
  const autoUpdateProject = p?.autoUpdateProject === undefined ? DEFAULT_MEMORY_PREFERENCES.autoUpdateProject : p.autoUpdateProject;
  if (!p || typeof p.autoRecall !== "boolean" || typeof autoUpdateProject !== "boolean" ||
    ![p.globalLimit, p.projectLimit].every(n => Number.isInteger(n) && n >= MEMORY_LIMIT_MIN && n <= MEMORY_LIMIT_MAX)) {
    throw new Error("记忆设置无效：容量必须为 1000–200000 的整数");
  }
  return { autoUpdateProject, autoRecall: p.autoRecall, globalLimit: p.globalLimit, projectLimit: p.projectLimit };
}

export class MemoryPreferencesStore {
  private pending: Promise<unknown> = Promise.resolve();
  // Resolve through MemoryBoundary on every access, including rename targets.
  constructor(private readonly path: (name: string) => string) {}

  async load(): Promise<MemoryPreferences> {
    let data: string;
    try { data = await readFile(this.path("preferences.json"), "utf8"); }
    catch (error) {
      if (isMissing(error)) return { ...DEFAULT_MEMORY_PREFERENCES };
      throw error;
    }
    return validated(JSON.parse(data));
  }

  save(value: unknown): Promise<MemoryPreferences> {
    const next = validated(value);
    const operation = this.pending.then(async () => {
      await this.load(); // Never overwrite malformed existing settings.
      const temporary = `.preferences-${crypto.randomUUID()}.tmp`;
      await mkdir(dirname(this.path(temporary)), { recursive: true });
      try {
        await writeFile(this.path(temporary), JSON.stringify(next, null, 2), { mode: 0o600, flag: "wx" });
        await rename(this.path(temporary), this.path("preferences.json"));
      } finally {
        await rm(this.path(temporary), { force: true });
      }
      return next;
    });
    this.pending = operation.catch(() => {});
    return operation;
  }
}
