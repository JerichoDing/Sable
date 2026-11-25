import { afterEach, describe, expect, test } from "bun:test";
import { mkdir, mkdtemp, rm, utimes, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { SKILL_ACTIVATION_ENTRY_TYPE } from "./skill-activation-tracker";
import { parseSkillUsageFromJsonl, SkillUsageScanner } from "./skill-usage";

const tempDirs: string[] = [];
async function makeTempDir(): Promise<string> {
  const dir = await mkdtemp(join(tmpdir(), "sable-skill-usage-"));
  tempDirs.push(dir);
  return dir;
}

afterEach(async () => {
  while (tempDirs.length > 0) {
    await rm(tempDirs.pop()!, { recursive: true, force: true });
  }
});

function activationLine(activations: Array<{ slug: string; source: "explicit" | "read"; timestamp: number }>): string {
  return JSON.stringify({
    type: "custom",
    customType: SKILL_ACTIVATION_ENTRY_TYPE,
    data: { activations },
  });
}

describe("skill-usage incremental JSONL scanner", () => {
  test("parseSkillUsageFromJsonl aggregates counts and latest timestamps while skipping malformed lines", () => {
    const raw = [
      JSON.stringify({ type: "message", role: "user", text: "hi" }),
      "not-valid-json",
      activationLine([
        { slug: "docx", source: "explicit", timestamp: 1000 },
        { slug: "pdf", source: "read", timestamp: 2000 },
      ]),
      activationLine([{ slug: "docx", source: "read", timestamp: 5000 }]),
    ].join("\n");

    expect(parseSkillUsageFromJsonl(raw)).toEqual({
      docx: { count: 2, lastUsedAt: 5000 },
      pdf: { count: 1, lastUsedAt: 2000 },
    });
  });

  test("SkillUsageScanner uses (mtimeMs, size) incremental cache and respects maxFiles cap", async () => {
    const root = await makeTempDir();
    const sub = join(root, "proj-a");
    await mkdir(sub, { recursive: true });

    const f1 = join(sub, "s1.jsonl");
    const f2 = join(sub, "s2.jsonl");
    const f3 = join(sub, "s3.jsonl");

    await writeFile(f1, activationLine([{ slug: "docx", source: "explicit", timestamp: 100 }]) + "\n");
    await writeFile(f2, activationLine([{ slug: "docx", source: "read", timestamp: 300 }, { slug: "xlsx", source: "read", timestamp: 250 }]) + "\n");
    await writeFile(f3, activationLine([{ slug: "old-skill", source: "read", timestamp: 50 }]) + "\n");

    // Make f3 oldest, f1 & f2 newer
    await utimes(f3, new Date(1000), new Date(1000));
    await utimes(f1, new Date(5000), new Date(5000));
    await utimes(f2, new Date(9000), new Date(9000));

    // Cap at 2 files: only f2 & f1 should be scanned (f3 excluded).
    const scanner = new SkillUsageScanner({ maxFiles: 2, concurrency: 8 });
    const first = await scanner.scan(root);
    expect(first).toEqual({
      docx: { count: 2, lastUsedAt: 300 },
      xlsx: { count: 1, lastUsedAt: 250 },
    });
    expect(first["old-skill"]).toBeUndefined();
    expect(scanner.lastScanStats()).toMatchObject({ filesRead: 2, cacheHits: 0 });

    // Second scan without file edits: 100% cache hit!
    const second = await scanner.scan(root);
    expect(second).toEqual(first);
    expect(scanner.lastScanStats()).toMatchObject({ filesRead: 0, cacheHits: 2 });

    // Modify f1 -> only f1 re-read, f2 served from cache!
    await writeFile(
      f1,
      activationLine([{ slug: "docx", source: "explicit", timestamp: 100 }]) +
        "\n" +
        activationLine([{ slug: "pdf", source: "explicit", timestamp: 900 }]) +
        "\n",
    );
    const third = await scanner.scan(root);
    expect(third).toEqual({
      docx: { count: 2, lastUsedAt: 300 },
      xlsx: { count: 1, lastUsedAt: 250 },
      pdf: { count: 1, lastUsedAt: 900 },
    });
    expect(scanner.lastScanStats()).toMatchObject({ filesRead: 1, cacheHits: 1 });
  });
});
