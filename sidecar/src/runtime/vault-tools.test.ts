import { beforeEach, expect, test } from "bun:test";
import { mkdir, symlink, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { tmpdir } from "node:os";
import { vaultToolsFor } from "./vault-tools";

let root = "";
let list: any;
let read: any;

beforeEach(async () => {
  root = join(tmpdir(), `pp13-vault-${crypto.randomUUID()}`);
  await mkdir(join(root, "notes"), { recursive: true });
  await writeFile(join(root, "notes", "welcome.md"), "# Welcome\n\nVault note");
  await writeFile(join(root, "secret.txt"), "not markdown");
  list = vaultToolsFor(root).find((t) => t.name === "vault_list");
  read = vaultToolsFor(root).find((t) => t.name === "vault_read");
});

test("vault_list and vault_read stay inside configured root", async () => {
  const listed = await list.execute("1", { query: "welcome" });
  expect(listed.isError).toBeUndefined();
  expect(listed.content[0].text).toContain("notes/welcome.md");

  const note = await read.execute("2", { path: "notes/welcome.md" });
  expect(note.isError).toBeUndefined();
  expect(note.content[0].text).toContain("Vault note");

  const outside = await read.execute("3", { path: "../secret.txt" });
  expect(outside.isError).toBe(true);
  const badExt = await read.execute("4", { path: "secret.txt" });
  expect(badExt.isError).toBe(true);
});

test("symlink escape is rejected", async () => {
  const outside = join(tmpdir(), `pp13-outside-${crypto.randomUUID()}.md`);
  await writeFile(outside, "outside");
  await symlink(outside, join(root, "notes", "escape.md"));
  const result = await read.execute("5", { path: "notes/escape.md" });
  expect(result.isError).toBe(true);
});
