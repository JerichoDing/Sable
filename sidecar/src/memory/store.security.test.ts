import { afterEach, describe, expect, test } from "bun:test";
import { existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, symlinkSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { MemoryStore } from "./store";

const dirs: string[] = [];
const MARKER = "OUTSIDE_MEMORY_SECURITY_FIXTURE";
afterEach(() => { for (const dir of dirs.splice(0)) rmSync(dir, { recursive: true, force: true }); });
// Bun caches os.homedir(); set HOME before process start rather than mutating
// it in-process and accidentally testing or writing the real user's directory.
async function withHome(home: string, script: string): Promise<any> {
  const child = Bun.spawn([process.execPath, "--eval", `import { MemoryStore } from ${JSON.stringify(new URL("./store.ts", import.meta.url).href)}; ${script}`], {
    env: { ...process.env, HOME: home, PILOT_MEMORY_ROOT: undefined }, stdout: "pipe", stderr: "pipe",
  });
  const [out, error, code] = await Promise.all([new Response(child.stdout).text(), new Response(child.stderr).text(), child.exited]);
  expect(error).toBe(""); expect(code).toBe(0); return JSON.parse(out);
}
function fixture() {
  const dir = mkdtempSync(join(tmpdir(), "memory-boundary-")); dirs.push(dir);
  const projectRoot = join(dir, "project"), globalRoot = join(dir, "global");
  const memoryRoot = join(projectRoot, ".sable", "memory"), outside = join(dir, "outside");
  for (const p of [memoryRoot, globalRoot, outside]) mkdirSync(p, { recursive: true });
  writeFileSync(join(outside, "fixture.md"), MARKER);
  return { dir, projectRoot, globalRoot, memoryRoot, outside, store: new MemoryStore({ globalRoot }) };
}

describe("memory canonical boundary", () => {
  for (const scope of ["project", "global"] as const) {
    for (const location of ["leaf", "root"] as const) {
      test(`${scope} ${location} symlink outside: read/list/write fail closed`, async () => {
        const f = fixture(), root = scope === "project" ? f.memoryRoot : f.globalRoot;
        if (location === "leaf") symlinkSync(join(f.outside, "fixture.md"), join(root, "fixture.md"));
        else { rmSync(root, { recursive: true }); symlinkSync(f.outside, root); }
        const args = { scope, projectRoot: f.projectRoot, name: "fixture.md" };
        await expect(f.store.read(args)).rejects.toThrow(/路径/);
        await expect(f.store.list(f.projectRoot)).rejects.toThrow(/路径/);
        await expect(f.store.write({ ...args, content: "must not replace outside" })).rejects.toThrow(/路径/);
        expect(readFileSync(join(f.outside, "fixture.md"), "utf8")).toBe(MARKER);
      });
    }
  }

  test("project .sable parent is not promoted to an authorized root", async () => {
    const f = fixture();
    mkdirSync(join(f.outside, "memory")); writeFileSync(join(f.outside, "memory", "fixture.md"), MARKER);
    rmSync(join(f.projectRoot, ".sable"), { recursive: true });
    symlinkSync(f.outside, join(f.projectRoot, ".sable"));
    // Also reject a static escape that already exists before first use/new store.
    const store = new MemoryStore({ globalRoot: f.globalRoot });
    await expect(store.read({ scope: "project", projectRoot: f.projectRoot, name: "fixture.md" })).rejects.toThrow(/路径/);
    await expect(store.list(f.projectRoot)).rejects.toThrow(/路径/);
  });

  test("default global .sable parent outside HOME is denied without creating directories", async () => {
    const f = fixture(), home = join(f.dir, "home"); mkdirSync(home);
    mkdirSync(join(f.outside, "memory")); writeFileSync(join(f.outside, "memory", "fixture.md"), MARKER);
    symlinkSync(f.outside, join(home, ".sable"));
    const results = await withHome(home, `
      const store = new MemoryStore(); const errors = [];
      for (const action of [() => store.read({scope:'global',name:'fixture.md'}), () => store.list(${JSON.stringify(f.projectRoot)})]) {
        try { await action(); errors.push('ALLOWED'); } catch(e) { errors.push(e.message); }
      }
      console.log(JSON.stringify(errors));
    `);
    expect(results).toHaveLength(2); for (const message of results) expect(message).toMatch(/路径/);
    expect(readFileSync(join(f.outside, "memory", "fixture.md"), "utf8")).toBe(MARKER);
  });

  for (const kind of ["dangling", "loop", "file-parent"] as const) {
    test(`${kind} cannot fall back to an unchecked path`, async () => {
      const f = fixture();
      rmSync(f.memoryRoot, { recursive: true });
      if (kind === "dangling") symlinkSync(join(f.outside, "missing"), f.memoryRoot);
      if (kind === "loop") symlinkSync("memory", f.memoryRoot);
      if (kind === "file-parent") writeFileSync(f.memoryRoot, "not a directory");
      await expect(f.store.read({ scope: "project", projectRoot: f.projectRoot, name: "fixture.md" })).rejects.toThrow(/路径/);
      await expect(f.store.list(f.projectRoot)).rejects.toThrow(/路径/);
    });
  }

  test("history parent/leaf symlinks cannot leak snapshots or redirect snapshot writes", async () => {
    const f = fixture(), version = "20260101-010101.md";
    writeFileSync(join(f.memoryRoot, "topic.md"), "inside");
    mkdirSync(join(f.outside, "topic")); writeFileSync(join(f.outside, "topic", version), MARKER);
    symlinkSync(f.outside, join(f.memoryRoot, "history"));
    const args = { scope: "project" as const, projectRoot: f.projectRoot, name: "topic.md" };
    await expect(f.store.read({ ...args, version })).rejects.toThrow(/路径/);
    await expect(f.store.listVersions(args)).rejects.toThrow(/路径/);
    await expect(f.store.write({ ...args, content: "new" })).rejects.toThrow(/路径/);
    expect(readFileSync(join(f.memoryRoot, "topic.md"), "utf8")).toBe("inside");
    rmSync(join(f.memoryRoot, "history"));
    mkdirSync(join(f.memoryRoot, "history", "topic"), { recursive: true });
    symlinkSync(join(f.outside, "fixture.md"), join(f.memoryRoot, "history", "topic", version));
    await expect(f.store.read({ ...args, version })).rejects.toThrow(/路径/);
    await expect(f.store.listVersions(args)).rejects.toThrow(/路径/);
  });

  for (const location of ["archive", "index"] as const) {
    test(`archive validates ${location} before moving/writing anything`, async () => {
      const f = fixture(); writeFileSync(join(f.memoryRoot, "topic.md"), "inside");
      if (location === "archive") symlinkSync(f.outside, join(f.memoryRoot, "archive"));
      else symlinkSync(join(f.outside, "fixture.md"), join(f.memoryRoot, "MEMORY.md"));
      await expect(f.store.archive({ projectRoot: f.projectRoot, name: "topic.md" })).rejects.toThrow(/路径/);
      expect(readFileSync(join(f.memoryRoot, "topic.md"), "utf8")).toBe("inside");
      expect(readFileSync(join(f.outside, "fixture.md"), "utf8")).toBe(MARKER);
    });
  }

  test("archiving an allowed in-root symlink preserves both the target and readable archive content", async () => {
    const f = fixture(); writeFileSync(join(f.memoryRoot, "real.md"), "keep target");
    symlinkSync("real.md", join(f.memoryRoot, "alias.md"));
    await f.store.archive({ projectRoot: f.projectRoot, name: "alias.md" });
    expect(readFileSync(join(f.memoryRoot, "real.md"), "utf8")).toBe("keep target");
    const archive = join(f.memoryRoot, "archive");
    const files = readdirSync(archive);
    expect(files).toHaveLength(1);
    expect(readFileSync(join(archive, files[0]), "utf8")).toBe("keep target");
    expect(existsSync(join(f.memoryRoot, "alias.md"))).toBe(false);
  });

  test("missing roots remain absent on constructor/read/list; legitimate write creates them", async () => {
    const f = fixture(), home = join(f.dir, "empty-home"), projectRoot = join(f.dir, "new-project");
    mkdirSync(home); mkdirSync(projectRoot);
    const result = await withHome(home, `
      import { existsSync } from 'node:fs';
      const store = new MemoryStore(); const files = (await store.list(${JSON.stringify(projectRoot)})).files;
      let missing = ''; try { await store.read({scope:'global',name:'user_profile.md'}); } catch(e) { missing = e.message; }
      const beforeWrite = existsSync(${JSON.stringify(join(home, ".sable"))});
      await store.write({scope:'global',name:'user_profile.md',content:'legitimate'});
      console.log(JSON.stringify({files,missing,beforeWrite,content:(await store.read({scope:'global',name:'user_profile.md'})).content}));
    `);
    expect(result.files).toEqual([]); expect(result.missing).toMatch(/不存在/);
    expect(result.beforeWrite).toBe(false); expect(result.content).toBe("legitimate");
    expect(existsSync(join(projectRoot, ".sable"))).toBe(false);
    expect(readFileSync(join(home, ".sable", "memory", "user_profile.md"), "utf8")).toBe("legitimate");
  });

  test("in-root symlinks and a project-root alias retain normal read/write/history behavior", async () => {
    const f = fixture(), alias = join(f.dir, "project-alias"); symlinkSync(f.projectRoot, alias);
    writeFileSync(join(f.memoryRoot, "real.md"), "v1"); symlinkSync("real.md", join(f.memoryRoot, "alias.md"));
    const args = { scope: "project" as const, projectRoot: alias, name: "alias.md" };
    expect((await f.store.read(args)).content).toBe("v1");
    await f.store.write({ ...args, content: "v2" });
    const read = await f.store.read(args); expect(read.content).toBe("v2");
    expect((await f.store.read({ ...args, version: read.versions![0] })).content).toBe("v1");
    expect((await f.store.list(alias)).files.some(f => f.name === "alias.md")).toBe(true);
  });
});
