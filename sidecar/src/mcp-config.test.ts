import { describe, expect, test } from "bun:test";
import { mkdtemp, readFile, writeFile, readdir } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { oauthIdentity, saveMCPConfig, validateMCPConfig } from "./mcp-config";

describe("MCP configuration persistence", () => {
  test("duplicate and malformed servers leave the previous config intact", async () => {
    const path = join(await mkdtemp(join(tmpdir(), "mcp-save-")), "mcp.json");
    const original = '{"servers":{"keep":{"command":"do-not-run"}}}';
    await writeFile(path, original);
    for (const bad of [
      [{ name: "same", command: "one" }, { name: "same", command: "two" }],
      [{ name: "url", type: "http", url: "file:///etc/test" }],
      [{ name: "args", command: "node", args: [1] }],
      [{ name: "auth", type: "http", url: "https://example.test", oauth: { authorizeUrl: "https://example.test/auth" } }],
      [{ name: "legacy", type: "sse", url: "https://example.test/sse" }],
      [{ name: "blank", command: "" }],
    ]) {
      await expect(saveMCPConfig(path, bad)).rejects.toThrow();
      expect(await readFile(path, "utf8")).toBe(original);
    }
    expect(() => validateMCPConfig([{ name: "legacy", type: "sse", url: "https://example.test/sse" }])).toThrow("不再支持");
  });
  test("corrupt existing configuration is not overwritten", async () => {
    const path = join(await mkdtemp(join(tmpdir(), "mcp-corrupt-")), "mcp.json");
    await writeFile(path, "{broken");
    await expect(saveMCPConfig(path, [])).rejects.toThrow("not overwritten");
    expect(await readFile(path, "utf8")).toBe("{broken");
  });
  test("successful replacement preserves names, quoted arguments, environment and OAuth discovery", async () => {
    const dir = await mkdtemp(join(tmpdir(), "mcp-exact-"));
    const path = join(dir, "mcp.json");
    await saveMCPConfig(path, [
      { name: "__proto__", command: "node", args: ["/a path/server.js", ""], env: { EXAMPLE: "fixture" }, cwd: "/fixture folder", disabled: true },
      { name: "remote", type: "http", url: "https://example.test/mcp", headers: { Authorization: "Bearer fixture" }, oauth: {} },
    ]);
    const saved = JSON.parse(await readFile(path, "utf8"));
    expect(Object.keys(saved.servers)).toEqual(["__proto__", "remote"]);
    expect(saved.servers["__proto__"].args).toEqual(["/a path/server.js", ""]);
    expect(saved.servers.remote.oauth).toEqual({});
    expect(saved.servers.remote.headers).toEqual({ Authorization: "Bearer fixture" });
    expect(saved.servers["__proto__"].cwd).toBe("/fixture folder");
    expect(await readdir(dir)).toEqual(["mcp.json"]);
  });
  test("validation does not mutate caller data", () => {
    const input = [{ name: " name ", command: " node ", args: ["a b"] }];
    const result = validateMCPConfig(input);
    result[0]!.args!.push("extra");
    expect(input[0]!.name).toBe(" name ");
    expect(input[0]!.args).toEqual(["a b"]);
  });
});

test("capability description survives validation and persistence", async () => {
  const root = await mkdtemp(join(tmpdir(), "mcp-description-"));
  const path = join(root, "mcp.json");
  await saveMCPConfig(path, [{ name: "capability", description: "文档查询", type: "http", url: "https://example.test/mcp", disabled: true }]);
  expect(JSON.parse(await readFile(path, "utf8")).servers.capability.description).toBe("文档查询");
  expect(() => validateMCPConfig([{ name: "invalid", description: 42, command: "node" }])).toThrow("invalid description");
});

test("changing the endpoint path or disabling the connector erases its previous credentials", async () => {
  const path = join(await mkdtemp(join(tmpdir(), "mcp-identity-")), "mcp.json");
  const values = new Map<string, string>();
  const store = {
    async getSecret(key: string) { return values.get(key) ?? null; },
    async setSecret(key: string, value: string) { values.set(key, value); },
    async deleteSecret(key: string) { values.delete(key); },
  };
  const original = { name: "fixture", type: "http" as const, url: "https://local.test/first", oauth: {} };
  const next = { ...original, url: "https://local.test/second" };
  const tokenKey = (cfg: typeof original) => "oauth/" + oauthIdentity(cfg.name, cfg) + "/oauth-state";
  await saveMCPConfig(path, [original], store);
  await store.setSecret(tokenKey(original), "fixture");
  await saveMCPConfig(path, [next], store);
  expect(tokenKey(original)).not.toBe(tokenKey(next));
  expect(await store.getSecret(tokenKey(original))).toBeNull();
  await store.setSecret(tokenKey(next), "fixture");
  await saveMCPConfig(path, [{ ...next, disabled: true }], store);
  expect(await store.getSecret(tokenKey(next))).toBeNull();
});
