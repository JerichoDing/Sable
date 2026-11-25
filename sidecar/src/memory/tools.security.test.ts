import { afterEach, expect, spyOn, test } from "bun:test";
import { mkdirSync, mkdtempSync, rmSync, symlinkSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { MemoryStore } from "./store";
import { memoryToolsFor } from "./tools";

const dirs: string[] = [];
const MARKER = "OUTSIDE_MEMORY_TOOL_FIXTURE";
afterEach(() => { for (const dir of dirs.splice(0)) rmSync(dir, { recursive: true, force: true }); });
function fixture() {
  const dir = mkdtempSync(join(tmpdir(), "memory-tool-boundary-")); dirs.push(dir);
  const projectRoot = join(dir, "project"), globalRoot = join(dir, "global"), outside = join(dir, "outside");
  const memory = join(projectRoot, ".mygo-pilot", "memory");
  for (const p of [memory, globalRoot, outside]) mkdirSync(p, { recursive: true });
  writeFileSync(join(outside, "MEMORY.md"), MARKER);
  const store = new MemoryStore({ globalRoot });
  const tools = Object.fromEntries(memoryToolsFor({ projectRoot, readOnly: true, store }).map(t => [t.name, t]));
  return { dir, projectRoot, globalRoot, outside, memory, store, tools };
}
for (const location of ["leaf", "root", "parent"] as const) {
  test(`read/index/search fail closed for ${location} symlink; no outside marker`, async () => {
    const f = fixture();
    if (location === "leaf") symlinkSync(join(f.outside, "MEMORY.md"), join(f.memory, "MEMORY.md"));
    if (location === "root") { rmSync(f.memory, { recursive: true }); symlinkSync(f.outside, f.memory); }
    if (location === "parent") {
      mkdirSync(join(f.outside, "memory")); writeFileSync(join(f.outside, "memory", "MEMORY.md"), MARKER);
      rmSync(join(f.projectRoot, ".mygo-pilot"), { recursive: true }); symlinkSync(f.outside, join(f.projectRoot, ".mygo-pilot"));
    }
    for (const params of [{ scope: "project", name: "MEMORY.md" }, { scope: "project" }]) {
      const result = await f.tools.memory_read.execute("read", params);
      expect(JSON.stringify(result)).not.toContain(MARKER); expect(result.isError).toBe(true);
    }
    const result = await f.tools.memory_search.execute("search", { scope: "project", query: "OUTSIDE" });
    expect(JSON.stringify(result)).not.toContain(MARKER); expect(result.isError).toBe(true);
  });
}

test("search reads contents through MemoryStore.read instead of a direct filesystem read", async () => {
  const f = fixture(); writeFileSync(join(f.memory, "safe.md"), "safe searchable content");
  const read = spyOn(f.store, "read");
  try {
    const result = await f.tools.memory_search.execute("search", { scope: "project", query: "searchable" });
    expect(result.isError).toBeFalsy(); expect(JSON.stringify(result)).toContain("safe.md:1");
    expect(read.mock.calls.some(([args]) => args.scope === "project" && args.name === "safe.md")).toBe(true);
  } finally { read.mockRestore(); }
});

test("a missing index remains a normal empty state, not a boundary error", async () => {
  const f = fixture();
  const result = await f.tools.memory_read.execute("read", { scope: "project" });
  expect(result.isError).toBeFalsy(); expect(JSON.stringify(result)).toContain("还没有 MEMORY.md");
});
