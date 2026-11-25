// Offline acceptance test. With sibling worktrees A (0.85.1) and B (1.6.0),
// each with its own install, run from B/sidecar:
//   bun scripts/history-cross-version.ts ../../A/sidecar
// The only argument is a code/dependency location, never a data location. Every
// run creates a new synthetic project and leaves the sealed fixture + evidence in TMPDIR.
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { chmodSync, copyFileSync, existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, realpathSync, renameSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, relative, resolve } from "node:path";

assert.equal(process.argv.length, 3, "usage: bun scripts/history-cross-version.ts /path/to/0.85.1/sidecar");
const a = realpathSync(resolve(process.argv[2]));
const b = realpathSync(join(import.meta.dir, ".."));
for (const pkg of ["pi-coding-agent", "pi-ai", "pi-agent-core"]) {
  const local = (s: string) => realpathSync(join(s, "node_modules", "@earendil-works", pkg));
  assert.notEqual(local(a), local(b), `shared SDK installation: ${pkg}`);
}
const root = realpathSync(mkdtempSync(join(tmpdir(), "sable-history-")));
const project = join(root, "synthetic project", process.platform === "win32" ? "repo-history" : "repo:history");
const projectData = join(project, ".sable");
const sealed = join(root, "sealed-0.85.1");
const evidence = join(root, "evidence");
for (const dir of [project, sealed, evidence]) mkdirSync(dir, { recursive: true, mode: 0o700 });
writeFileSync(join(root, "fixture.marker"), "sable synthetic history v1\n", { flag: "wx" });
console.log(`Synthetic fixture: ${root}`);

// Do not hardlink the seal to a writer. Fresh directories also avoid inheriting
// read-only parent permissions when restoring from the sealed tree.
function copyTree(src: string, dst: string) {
  assert(!existsSync(dst), `not a fresh copy: ${dst}`);
  mkdirSync(dst, { mode: 0o700 });
  for (const entry of readdirSync(src, { withFileTypes: true })) {
    const from = join(src, entry.name), to = join(dst, entry.name);
    if (entry.isDirectory()) copyTree(from, to);
    else { assert(entry.isFile()); copyFileSync(from, to); chmodSync(to, 0o600); }
  }
}
function fingerprint(dir: string, freeze = false) {
  const files: Record<string, string> = {};
  function visit(path: string) {
    for (const e of readdirSync(path, { withFileTypes: true })) {
      const child = join(path, e.name);
      if (e.isDirectory()) visit(child);
      else {
        assert(e.isFile());
        files[relative(dir, child)] = createHash("sha256").update(readFileSync(child)).digest("hex");
        if (freeze) chmodSync(child, 0o400);
      }
    }
    if (freeze) chmodSync(path, 0o500);
  }
  visit(dir);
  return files;
}
function run(phase: string, sidecar: string, source?: string) {
  const home = join(root, "home-" + phase), data = join(home, ".sable-test");
  mkdirSync(home, { mode: 0o700 });
  for (const name of ["tmp", "secrets"]) mkdirSync(join(home, name), { mode: 0o700 });
  if (source) copyTree(source, data);
  const result = spawnSync(process.execPath, ["--no-install", join(b, "test-fixtures/history-cross-version.ts"), phase, sidecar], {
    cwd: project, stdio: "inherit", env: {
      PATH: process.env.PATH, HOME: home, USERPROFILE: home, LC_ALL: "C",
      TMPDIR: join(home, "tmp"), TMP: join(home, "tmp"), TEMP: join(home, "tmp"),
      SABLE_ENV: "test", MYGO_PILOT_ROOT: data, PILOT_MCP_SECRET_DIR: join(home, "secrets"),
      PI_CODING_AGENT_DIR: join(data, "agent"), SABLE_HISTORY_FIXTURE: root,
    },
  });
  if (result.error) throw result.error;
  assert.equal(result.status, 0, `fixture phase ${phase} failed (signal ${result.signal})`);
  return data;
}

const old = run("seed", a);
copyTree(old, join(sealed, "home-data"));
copyTree(projectData, join(sealed, "project-data"));
copyFileSync(join(evidence, "seed.json"), join(sealed, "seed.json"));
const manifest = fingerprint(sealed, true);
writeFileSync(join(evidence, "sealed-sha256.json"), JSON.stringify(manifest, null, 2) + "\n");
// Keep the identical absolute project cwd for the header and scope hash, but
// never point another writer at the previous generation of project files.
function rotateProject(phase: string, restoreFrom?: string) {
  const previous = join(root, "project-data-after-" + phase);
  renameSync(projectData, previous);
  copyTree(restoreFrom ?? previous, projectData);
  return previous;
}
const oldProject = rotateProject("seed", join(sealed, "project-data"));
const fresh = run("upgrade", b, join(sealed, "home-data"));
const freshHash = fingerprint(fresh);
const freshProject = rotateProject("upgrade");
const continued = run("old-copy", a, fresh);
assert.deepEqual(fingerprint(fresh), freshHash, "old writer touched the new-version original");
assert.deepEqual(fingerprint(freshProject), fingerprint(projectData));
rotateProject("old-copy");
const reopened = run("reconcile", b, continued);
const oldHash = fingerprint(old), continuedHash = fingerprint(continued);
assert.deepEqual(continuedHash, fingerprint(reopened));
const seed = JSON.parse(readFileSync(join(sealed, "seed.json"), "utf8"));
const writable = join("agent", seed.sessions.personal.path);
for (const [path, digest] of Object.entries(oldHash)) {
  if (path !== writable) assert.equal(freshHash[path], digest, `upgrade changed ${path}`);
}
assert.deepEqual({ ...continuedHash, [writable]: freshHash[writable] }, freshHash, "old writer changed more than the continued transcript");
assert.deepEqual(fingerprint(sealed), manifest, "a participant changed the seal");
// Separately rehearse rollback from the *paired* old HOME and project backup.
rotateProject("reconcile", join(sealed, "project-data"));
const restored = run("restore", a, join(sealed, "home-data"));
assert.deepEqual(fingerprint(old), fingerprint(restored));
assert.deepEqual(fingerprint(oldProject), fingerprint(projectData));
assert.deepEqual(fingerprint(join(sealed, "project-data")), fingerprint(projectData));
assert.deepEqual(fingerprint(sealed), manifest);
console.log(`PASS: ${Object.keys(manifest).length} sealed file digests unchanged. Reject in-place downgrade; restore matched pre-upgrade HOME and project data. Evidence: ${evidence}`);
