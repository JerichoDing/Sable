import { createHash } from "node:crypto";
import { createSecretStore, type SecretStore } from "./keychain";
import { mkdir, readFile, rename, rm, writeFile } from "node:fs/promises";
import { dirname } from "node:path";
import type { McpServerConfig, OAuthMeta } from "./protocol";

export function oauthIdentity(name: string, config: Omit<McpServerConfig, "name">, namespace = "") {
  return "mcp-" + createHash("sha256").update(JSON.stringify([namespace, name, config.type, config.url, config.oauth, config.headers])).digest("hex");
}

function record(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}
function endpoint(value: unknown): value is string {
  if (typeof value !== "string") return false;
  try {
    const url = new URL(value);
    return ["http:", "https:"].includes(url.protocol) && !!url.hostname && !url.username && !url.password && !url.hash;
  } catch { return false; }
}
function strings(value: unknown): value is string[] {
  return Array.isArray(value) && value.every((item) => typeof item === "string");
}

export const UNSUPPORTED_SSE_MESSAGE = "不再支持已废弃的 SSE 传输协议，请改用 Streamable HTTP（http）";

/** Reject ambiguous configuration before writing or starting any server. */
export function validateMCPConfig(value: unknown): McpServerConfig[] {
  if (!Array.isArray(value)) throw new Error("servers must be an array");
  const names = new Set<string>();
  return value.map((entry) => {
    if (!record(entry) || typeof entry.name !== "string" || !entry.name.trim() || /[\x00-\x1f]/.test(entry.name)) throw new Error("connector name is required");
    const name = entry.name.trim();
    if (names.has(name)) throw new Error(`duplicate connector: ${name}`);
    names.add(name);
    if (entry.description !== undefined && typeof entry.description !== "string") throw new Error(`invalid description: ${name}`);
    const type = entry.type ?? "stdio";
    if (String(type) === "sse") throw new Error(`${name}: ${UNSUPPORTED_SSE_MESSAGE}`);
    if (!["stdio", "http"].includes(String(type))) throw new Error(`invalid transport: ${name}`);
    if (type === "stdio" && (typeof entry.command !== "string" || !entry.command.trim())) throw new Error(`command is required: ${name}`);
    if (type !== "stdio" && !endpoint(entry.url)) throw new Error(`invalid server URL: ${name}`);
    if (entry.args !== undefined && !strings(entry.args)) throw new Error(`arguments must be strings: ${name}`);
    if (entry.env !== undefined && (!record(entry.env) || Object.values(entry.env).some((item) => typeof item !== "string"))) throw new Error(`environment values must be strings: ${name}`);
    if (entry.cwd !== undefined && (typeof entry.cwd !== "string" || entry.cwd.includes("\0"))) throw new Error(`invalid working directory: ${name}`);
    if (entry.headers !== undefined) {
      if (!record(entry.headers) || Object.entries(entry.headers).some(([key, value]) => !/^[!#$%&'*+.^_`|~0-9A-Za-z-]+$/.test(key) || typeof value !== "string" || /[\r\n\0]/.test(value))) throw new Error(`invalid HTTP headers: ${name}`);
    }
    if (entry.disabled !== undefined && typeof entry.disabled !== "boolean") throw new Error(`invalid disabled flag: ${name}`);
    if (entry.oauth !== undefined) {
      if (!record(entry.oauth)) throw new Error(`invalid OAuth settings: ${name}`);
      const meta = entry.oauth;
      for (const field of ["authorizeUrl", "tokenUrl", "registerUrl"]) {
        if (meta[field] !== undefined && meta[field] !== "" && !endpoint(meta[field])) throw new Error(`invalid OAuth URL: ${name}`);
      }
      if (!!meta.authorizeUrl !== !!meta.tokenUrl) throw new Error(`OAuth authorization and token URLs must be provided together: ${name}`);
      if (meta.clientId !== undefined && typeof meta.clientId !== "string") throw new Error(`invalid OAuth client: ${name}`);
      if (meta.scopes !== undefined && !strings(meta.scopes)) throw new Error(`OAuth scopes must be strings: ${name}`);
      if (meta.clientSecretRequired !== undefined && typeof meta.clientSecretRequired !== "boolean") throw new Error(`invalid OAuth client-secret flag: ${name}`);
    }
    const out: McpServerConfig = { name };
    if (entry.description) out.description = entry.description as string;
    if (entry.type) out.type = type as McpServerConfig["type"];
    if (type === "stdio") {
      out.command = (entry.command as string).trim();
      if (entry.cwd) out.cwd = entry.cwd as string;
      if (entry.args && (entry.args as string[]).length) out.args = [...entry.args as string[]];
    } else {
      out.url = (entry.url as string).trim();
      if (entry.headers && Object.keys(entry.headers).length) out.headers = { ...entry.headers as Record<string, string> };
    }
    if (entry.env && Object.keys(entry.env).length) out.env = { ...entry.env as Record<string, string> };
    if (entry.oauth && type !== "stdio") out.oauth = { ...entry.oauth as OAuthMeta };
    if (entry.disabled) out.disabled = true;
    return out;
  });
}

/** A failed validation/write must leave the previous config readable. */
export async function saveMCPConfig(path: string, input: unknown, secrets: SecretStore = createSecretStore()): Promise<void> {
  const servers = validateMCPConfig(input);
  let previous: McpServerConfig[] = [];
  try {
    const current: unknown = JSON.parse(await readFile(path, "utf8"));
    if (!record(current) || (current.servers !== undefined && !record(current.servers))) throw new Error("invalid existing MCP configuration");
    previous = Object.entries(current.servers ?? {}).flatMap(([name, entry]) =>
      record(entry) && entry.oauth ? [{ ...entry, name } as McpServerConfig] : []);
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code !== "ENOENT") throw new Error("Cannot read existing MCP configuration; it was not overwritten", { cause: error });
  }
  const entries = servers.map(({ name, ...config }) => [name, config]);
  const data = JSON.stringify({ servers: Object.fromEntries(entries) }, null, 2) + "\n";
  await mkdir(dirname(path), { recursive: true });
  const temporary = `${path}.${crypto.randomUUID()}.tmp`;
  try {
    await writeFile(temporary, data, { mode: 0o600, flag: "wx" });
    const retained = new Set(servers.filter(server => server.oauth && !server.disabled)
      .map(server => oauthIdentity(server.name, server)));
    for (const server of previous) {
      const identity = oauthIdentity(server.name, server);
      if (!server.disabled && !retained.has(identity)) {
        const parts = ["oauth-state", "client-secret"];
        await Promise.all(parts.map(part => secrets.deleteSecret(`oauth/${identity}/${part}`)));
      }
    }
    await rename(temporary, path);
  } finally {
    await rm(temporary, { force: true }).catch(() => undefined);
  }
}
