// Incremental skill usage scanner:
// Scans up to 400 most recent session JSONL files with concurrency 8 and a `(mtimeMs, size)`
// incremental cache, aggregating `{ count, lastUsedAt }` per skill slug from
// `sable-skill-activation` custom session entries.
import { readdir, readFile, stat } from "node:fs/promises";
import { join } from "node:path";
import { SKILL_ACTIVATION_ENTRY_TYPE } from "./skill-activation-tracker";

export interface SkillUsageStat {
  count: number;
  lastUsedAt: number;
}

export interface SkillUsageScannerOptions {
  /** Max number of most-recent session JSONL files to inspect (default 400). */
  maxFiles?: number;
  /** Max concurrent file reads (default 8). */
  concurrency?: number;
}

interface CachedFileUsage {
  mtimeMs: number;
  size: number;
  usage: Record<string, SkillUsageStat>;
}

interface SessionFileEntry {
  path: string;
  mtimeMs: number;
  size: number;
}

const DEFAULT_MAX_FILES = 400;
const DEFAULT_CONCURRENCY = 8;

/** Parse `sable-skill-activation` records from a session JSONL payload. */
export function parseSkillUsageFromJsonl(raw: string): Record<string, SkillUsageStat> {
  const usage: Record<string, SkillUsageStat> = {};
  const lines = raw.split("\n");

  for (const line of lines) {
    if (!line || !line.includes(SKILL_ACTIVATION_ENTRY_TYPE)) continue;
    let parsed: Record<string, unknown>;
    try {
      parsed = JSON.parse(line) as Record<string, unknown>;
    } catch {
      continue;
    }

    let activations: unknown;
    let fallbackTs = 0;

    if (typeof parsed.timestamp === "number") {
      fallbackTs = parsed.timestamp;
    } else if (typeof parsed.timestamp === "string") {
      const ms = Date.parse(parsed.timestamp);
      if (Number.isFinite(ms)) fallbackTs = ms;
    }

    // Standard Pi SDK custom entry shape: { type: "custom", customType: "sable-skill-activation", data: { activations: [...] } }
    if (parsed.type === "custom" && parsed.customType === SKILL_ACTIVATION_ENTRY_TYPE) {
      const data = parsed.data as Record<string, unknown> | undefined;
      activations = data?.activations;
    } else if (parsed.type === SKILL_ACTIVATION_ENTRY_TYPE) {
      // Flat custom entry fallback
      activations = parsed.activations ?? (parsed.data as Record<string, unknown> | undefined)?.activations;
    } else {
      continue;
    }

    if (!Array.isArray(activations)) continue;
    for (const item of activations) {
      if (!item || typeof item !== "object") continue;
      const slug = (item as { slug?: unknown }).slug;
      if (typeof slug !== "string" || !slug.trim()) continue;
      const tsRaw = (item as { timestamp?: unknown }).timestamp;
      const ts = typeof tsRaw === "number" && Number.isFinite(tsRaw) ? tsRaw : fallbackTs;
      const existing = usage[slug];
      if (!existing) {
        usage[slug] = { count: 1, lastUsedAt: ts };
      } else {
        existing.count += 1;
        if (ts > existing.lastUsedAt) existing.lastUsedAt = ts;
      }
    }
  }

  return usage;
}

async function collectSessionJsonlFiles(roots: string[]): Promise<SessionFileEntry[]> {
  const collected: SessionFileEntry[] = [];

  async function walk(dir: string, depth: number): Promise<void> {
    if (depth > 8) return;
    const entries = await readdir(dir, { withFileTypes: true }).catch(() => []);
    for (const ent of entries) {
      if (ent.isSymbolicLink()) continue;
      const full = join(dir, ent.name);
      if (ent.isDirectory()) {
        await walk(full, depth + 1);
      } else if (ent.isFile() && ent.name.endsWith(".jsonl")) {
        const st = await stat(full).catch(() => null);
        if (st) {
          collected.push({ path: full, mtimeMs: st.mtimeMs, size: st.size });
        }
      }
    }
  }

  for (const root of roots) {
    await walk(root, 0);
  }

  // Most recently modified first.
  collected.sort((a, b) => b.mtimeMs - a.mtimeMs);
  return collected;
}

export class SkillUsageScanner {
  private readonly cache = new Map<string, CachedFileUsage>();
  private readonly maxFiles: number;
  private readonly concurrency: number;
  private lastScanReads = 0;
  private lastScanCacheHits = 0;

  constructor(options: SkillUsageScannerOptions = {}) {
    this.maxFiles = Math.max(1, options.maxFiles ?? DEFAULT_MAX_FILES);
    this.concurrency = Math.max(1, options.concurrency ?? DEFAULT_CONCURRENCY);
  }

  /** Inspect read vs cache-hit counters from the most recent `scan()` call. */
  lastScanStats(): { filesRead: number; cacheHits: number; cacheSize: number } {
    return {
      filesRead: this.lastScanReads,
      cacheHits: this.lastScanCacheHits,
      cacheSize: this.cache.size,
    };
  }

  clearCache(): void {
    this.cache.clear();
  }

  /** Scan session roots and return aggregated `{ count, lastUsedAt }` per skill slug. */
  async scan(sessionRoots: string | string[]): Promise<Record<string, SkillUsageStat>> {
    const roots = Array.isArray(sessionRoots) ? sessionRoots : [sessionRoots];
    const allFiles = await collectSessionJsonlFiles(roots);
    const recent = allFiles.slice(0, this.maxFiles);
    const recentPaths = new Set(recent.map((f) => f.path));

    // Prune stale cache entries no longer in the recent set.
    for (const key of this.cache.keys()) {
      if (!recentPaths.has(key)) {
        this.cache.delete(key);
      }
    }

    let filesRead = 0;
    let cacheHits = 0;
    const perFileResults: Array<Record<string, SkillUsageStat>> = new Array(recent.length);
    let cursor = 0;

    const worker = async () => {
      while (cursor < recent.length) {
        const idx = cursor++;
        const file = recent[idx]!;
        const cached = this.cache.get(file.path);
        if (cached && cached.mtimeMs === file.mtimeMs && cached.size === file.size) {
          cacheHits += 1;
          perFileResults[idx] = cached.usage;
          continue;
        }
        filesRead += 1;
        try {
          const raw = await readFile(file.path, "utf8");
          const usage = parseSkillUsageFromJsonl(raw);
          this.cache.set(file.path, { mtimeMs: file.mtimeMs, size: file.size, usage });
          perFileResults[idx] = usage;
        } catch {
          perFileResults[idx] = {};
        }
      }
    };

    const workerCount = Math.min(this.concurrency, recent.length);
    await Promise.all(Array.from({ length: workerCount }, () => worker()));

    this.lastScanReads = filesRead;
    this.lastScanCacheHits = cacheHits;

    const aggregated: Record<string, SkillUsageStat> = {};
    for (const partial of perFileResults) {
      if (!partial) continue;
      for (const [slug, statEntry] of Object.entries(partial)) {
        const current = aggregated[slug];
        if (!current) {
          aggregated[slug] = { count: statEntry.count, lastUsedAt: statEntry.lastUsedAt };
        } else {
          current.count += statEntry.count;
          if (statEntry.lastUsedAt > current.lastUsedAt) {
            current.lastUsedAt = statEntry.lastUsedAt;
          }
        }
      }
    }

    return aggregated;
  }
}
