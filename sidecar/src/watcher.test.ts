import { afterEach, describe, expect, test } from "bun:test";
import { mkdir, mkdtemp, rename, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { WorkspaceResourceWatcher, type ResourceChangedNotification } from "./watcher";

const tempDirs: string[] = [];
async function makeWorkspace(): Promise<string> {
  const dir = await mkdtemp(join(tmpdir(), "sable-watcher-"));
  tempDirs.push(dir);
  await mkdir(join(dir, "skills", "demo"), { recursive: true });
  await mkdir(join(dir, "skills-inactive"), { recursive: true });
  await writeFile(join(dir, "mcp.json"), '{"servers":{}}\n', "utf8");
  return dir;
}

afterEach(async () => {
  while (tempDirs.length > 0) {
    await rm(tempDirs.pop()!, { recursive: true, force: true });
  }
});

describe("WorkspaceResourceWatcher", () => {
  test("debounces burst edits to mcp.json and skills/ and emits structured resources-changed events", async () => {
    const dir = await makeWorkspace();
    const events: ResourceChangedNotification[] = [];

    const watcher = new WorkspaceResourceWatcher({
      mcpConfigPath: join(dir, "mcp.json"),
      skillsDir: join(dir, "skills"),
      inactiveSkillsDir: join(dir, "skills-inactive"),
      projectRoot: dir,
      resourceScope: "project",
      debounceMs: 80,
      onChange: (evt) => events.push(evt),
    });

    try {
      expect(watcher.activeWatcherCount).toBeGreaterThanOrEqual(3);

      // Rapid burst of writes to skills/ and atomic rename to mcp.json
      await writeFile(join(dir, "skills", "demo", "SKILL.md"), "v1", "utf8");
      await writeFile(join(dir, "skills", "demo", "SKILL.md"), "v2", "utf8");
      await writeFile(join(dir, "skills", "demo", "SKILL.md"), "v3", "utf8");

      // Atomic replace of mcp.json (tmp + rename)
      const tmpFile = join(dir, "mcp.json.abc.tmp");
      await writeFile(tmpFile, '{"servers":{"a":{}}}\n', "utf8");
      await rename(tmpFile, join(dir, "mcp.json"));

      // Wait for debounce window to flush
      await new Promise((r) => setTimeout(r, 250));

      const mcpEvents = events.filter((e) => e.kind === "mcp");
      const skillEvents = events.filter((e) => e.kind === "skills");
      expect(mcpEvents.length).toBeGreaterThanOrEqual(1);
      expect(skillEvents.length).toBeGreaterThanOrEqual(1);
      // Burst should have been coalesced (far fewer events than writes)
      expect(skillEvents.length).toBeLessThanOrEqual(2);
      expect(mcpEvents[0]).toMatchObject({
        type: "resources-changed",
        kind: "mcp",
        origin: "watcher",
        projectRoot: dir,
        resourceScope: "project",
      });
      expect(skillEvents[0]).toMatchObject({
        type: "resources-changed",
        kind: "skills",
        origin: "watcher",
        projectRoot: dir,
        resourceScope: "project",
      });
    } finally {
      watcher.close();
    }

    expect(watcher.isClosed).toBe(true);
    expect(watcher.activeWatcherCount).toBe(0);
  });

  test("close() cancels pending debounce timers and emits nothing after close", async () => {
    const dir = await makeWorkspace();
    const events: ResourceChangedNotification[] = [];

    const watcher = new WorkspaceResourceWatcher({
      mcpConfigPath: join(dir, "mcp.json"),
      skillsDir: join(dir, "skills"),
      inactiveSkillsDir: join(dir, "skills-inactive"),
      debounceMs: 200,
      onChange: (evt) => events.push(evt),
    });

    await writeFile(join(dir, "skills", "demo", "SKILL.md"), "edited", "utf8");
    await new Promise((r) => setTimeout(r, 30));
    watcher.close();

    // Wait longer than debounce window — no late event should fire!
    await new Promise((r) => setTimeout(r, 260));
    expect(events.length).toBe(0);
    expect(watcher.activeWatcherCount).toBe(0);
  });
});
