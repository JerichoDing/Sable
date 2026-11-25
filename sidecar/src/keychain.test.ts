// Exercise only injected stores: never touch the user's Keychain or global env.
import { afterEach, beforeEach, expect, test } from "bun:test";
import { mkdtempSync, rmSync } from "node:fs";
import { readFile, readdir, stat } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { createSecretStore, type SecretStore } from "./keychain";

let dir: string;
let store: SecretStore;
beforeEach(() => { dir = mkdtempSync(join(tmpdir(), "kc-")); store = createSecretStore({ secretDir: dir }); });
afterEach(() => rmSync(dir, { recursive: true, force: true }));

test("set/get/delete round trip with isolated names and idempotent deletion", async () => {
  await store.setSecret("oauth/github/tokens", "tok-abc");
  expect(await store.getSecret("oauth/github/tokens")).toBe("tok-abc");
  await store.setSecret("oauth/github/tokens", "tok-xyz");
  await store.setSecret("oauth/github/code-verifier", "verifier-1");
  expect(await store.getSecret("oauth/github/tokens")).toBe("tok-xyz");
  expect(await store.getSecret("oauth/github/code-verifier")).toBe("verifier-1");
  await store.deleteSecret("oauth/github/tokens");
  expect(await store.getSecret("oauth/github/tokens")).toBeNull();
  await store.deleteSecret("oauth/github/tokens");
});

test("missing secret returns null", async () => { expect(await store.getSecret("none")).toBeNull(); });

test("fallback hashes untrusted names and creates private directory/files", async () => {
  const nested = join(dir, "deeper");
  store = createSecretStore({ secretDir: nested });
  await store.setSecret("../../escape", "value\n");
  const files = await readdir(nested);
  expect(files).toHaveLength(1);
  expect(files[0]).toMatch(/^[a-f0-9]{64}\.secret$/);
  expect(await readFile(join(nested, files[0]), "utf8")).toBe("value\n");
  if (process.platform !== "win32") {
    expect((await stat(nested)).mode & 0o777).toBe(0o700);
    expect((await stat(join(nested, files[0]))).mode & 0o777).toBe(0o600);
  }
});

test("credential service errors reach the caller", async () => {
  const native = {set: async () => {throw new Error("credential store unavailable")}} as unknown as typeof Bun.secrets;
  store = createSecretStore({native, secretDir: ""}); // Exercise the injected native store even with an isolated file-store env.
  await expect(store.setSecret("server","fixture-value")).rejects.toThrow("unavailable");
  expect(await readdir(dir)).toEqual([]);
});
