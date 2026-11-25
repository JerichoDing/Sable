// Fail-closed ("先关后验") MCP server validator and atomic config upsert/enable/refresh engine.
// Prevents broken servers from entering active sessions and guards against stale async
// validation results overwriting newer edits via generation counters + SHA-256 config fingerprints.
import {
  McpClient,
  StdioTransport,
  StreamableHttpTransport,
  type AuthProvider,
  type McpTransport,
} from "@earendil-works/pi-mcp";
import { randomUUID } from "node:crypto";
import { access, mkdir, readFile, rename, rm, writeFile } from "node:fs/promises";
import { constants as fsConstants } from "node:fs";
import { delimiter, dirname, isAbsolute, join } from "node:path";
import { UNSUPPORTED_SSE_MESSAGE, validateMCPConfig } from "./mcp-config";
import { configHash, isAuthRequiredError, type PooledMcpServerConfig } from "./mcp-pool";
import type { McpServerConfig } from "./protocol";

export interface McpTestResult {
  success: boolean;
  message?: string;
  timestamp: number;
  needsAuth?: boolean;
  toolCount?: number;
}

export interface StoredMcpServerConfig extends PooledMcpServerConfig {
  lastTestResult?: McpTestResult;
}

export interface McpServerValidationOutcome {
  success: boolean;
  message: string;
  timestamp: number;
  needsAuth?: boolean;
  tools: Array<{ name: string; description: string }>;
}

export interface ValidateMcpServerOptions {
  timeoutMs?: number;
  signal?: AbortSignal;
  authProvider?: AuthProvider;
  /** Injectable transport factory for deterministic unit tests. */
  transportFactory?: (config: PooledMcpServerConfig, authProvider?: AuthProvider) => McpTransport | Promise<McpTransport>;
  /** Injectable executable lookup for stdio pre-flight checks. */
  resolveExecutable?: (command: string) => Promise<string | null>;
  now?: () => number;
}

export interface UpsertMcpServerOptions extends ValidateMcpServerOptions {
  /** Desired active state after validation succeeds. Defaults to `!server.disabled`. */
  wantEnabled?: boolean;
  /** Injectable validator override (defaults to `validateMCPServer`). */
  validator?: (server: McpServerConfig & PooledMcpServerConfig, opts?: ValidateMcpServerOptions) => Promise<McpServerValidationOutcome>;
}

export interface MutateMcpResult {
  name: string;
  enabled: boolean;
  stale: boolean;
  config?: StoredMcpServerConfig;
  validation?: McpServerValidationOutcome;
}

export interface RefreshMcpServersOptions extends ValidateMcpServerOptions {
  /** Max concurrent validations (default 4). */
  concurrency?: number;
  /** Optional subset of server names to refresh (default: all non-disabled servers). */
  names?: string[];
  /** Also refresh disabled servers if true (default false). */
  includeDisabled?: boolean;
  validator?: (server: McpServerConfig & PooledMcpServerConfig, opts?: ValidateMcpServerOptions) => Promise<McpServerValidationOutcome>;
}

export interface RefreshMcpServersResult {
  results: Record<string, MutateMcpResult>;
}

const DEFAULT_VALIDATE_TIMEOUT_MS = 15_000;
const DEFAULT_REFRESH_CONCURRENCY = 4;

const ALLOWED_BASE_ENV_KEYS = [
  "PATH",
  "HOME",
  "USER",
  "TMPDIR",
  "TEMP",
  "TMP",
  "LANG",
  "LC_ALL",
  "LC_CTYPE",
  "SYSTEMROOT",
  "COMSPEC",
  "HTTP_PROXY",
  "HTTPS_PROXY",
  "ALL_PROXY",
  "NO_PROXY",
  "http_proxy",
  "https_proxy",
  "all_proxy",
  "no_proxy",
];

/** Build a minimal sanitized environment for stdio MCP validation. */
export function buildMinimalStdioEnv(
  extraEnv?: Record<string, string>,
  baseEnv: NodeJS.ProcessEnv = process.env,
): Record<string, string> {
  const out: Record<string, string> = {};
  for (const key of ALLOWED_BASE_ENV_KEYS) {
    const val = baseEnv[key];
    if (typeof val === "string") out[key] = val;
  }
  if (extraEnv) {
    for (const [key, val] of Object.entries(extraEnv)) {
      out[key] = val;
    }
  }
  return out;
}

/** Verify a stdio command exists and is executable (absolute path or PATH lookup). */
export async function defaultResolveExecutable(command: string): Promise<string | null> {
  const trimmed = command.trim();
  if (!trimmed) return null;

  const isExecutable = async (candidate: string): Promise<boolean> => {
    try {
      await access(candidate, fsConstants.X_OK);
      return true;
    } catch {
      return false;
    }
  };

  if (isAbsolute(trimmed) || trimmed.includes("/") || trimmed.includes("\\")) {
    return (await isExecutable(trimmed)) ? trimmed : null;
  }

  const pathEnv = process.env.PATH ?? "";
  for (const dir of pathEnv.split(delimiter)) {
    if (!dir) continue;
    const candidate = join(dir, trimmed);
    if (await isExecutable(candidate)) return candidate;
  }
  return null;
}

function createValidationTransport(
  config: PooledMcpServerConfig,
  authProvider?: AuthProvider,
): McpTransport {
  const type = (config.type ?? "stdio") as string;
  if (type === "sse") throw new Error(UNSUPPORTED_SSE_MESSAGE);
  if (type === "stdio") {
    if (!config.command) throw new Error("stdio MCP server requires command");
    return new StdioTransport({
      command: config.command,
      args: config.args ?? [],
      cwd: config.cwd,
      env: buildMinimalStdioEnv(config.env),
    });
  }
  if (type !== "http") throw new Error(`unsupported MCP transport: ${type}`);
  if (!config.url) throw new Error("http MCP server requires url");
  return new StreamableHttpTransport({
    url: new URL(config.url),
    headers: config.headers,
    authProvider,
  });
}

function withTimeout<T>(promise: Promise<T>, timeoutMs: number, label: string, signal?: AbortSignal): Promise<T> {
  if (signal?.aborted) return Promise.reject(new Error(`${label} aborted`));
  return new Promise<T>((resolve, reject) => {
    let done = false;
    const onAbort = () => {
      if (done) return;
      done = true;
      clearTimeout(timer);
      reject(new Error(`${label} aborted`));
    };
    const timer = setTimeout(() => {
      if (done) return;
      done = true;
      signal?.removeEventListener("abort", onAbort);
      reject(new Error(`${label} timed out after ${timeoutMs}ms`));
    }, timeoutMs);
    signal?.addEventListener("abort", onAbort, { once: true });
    promise.then(
      (v) => {
        if (done) return;
        done = true;
        clearTimeout(timer);
        signal?.removeEventListener("abort", onAbort);
        resolve(v);
      },
      (err) => {
        if (done) return;
        done = true;
        clearTimeout(timer);
        signal?.removeEventListener("abort", onAbort);
        reject(err);
      },
    );
  });
}

/**
 * Validate a single MCP server configuration end-to-end:
 * 1. Schema validation (rejects invalid URLs/headers/deprecated SSE)
 * 2. Executable existence check for stdio
 * 3. Real MCP `connect()` + `listTools()` with guaranteed transport cleanup
 */
export async function validateMCPServer(
  server: McpServerConfig & PooledMcpServerConfig,
  options: ValidateMcpServerOptions = {},
): Promise<McpServerValidationOutcome> {
  const now = options.now ?? (() => Date.now());
  const timeoutMs =
    options.timeoutMs ??
    (typeof server.timeoutSec === "number" && server.timeoutSec > 0
      ? Math.round(server.timeoutSec * 1000)
      : DEFAULT_VALIDATE_TIMEOUT_MS);

  try {
    validateMCPConfig([server]);
  } catch (err) {
    return {
      success: false,
      message: err instanceof Error ? err.message : String(err),
      timestamp: now(),
      tools: [],
    };
  }

  const type = server.type ?? "stdio";
  if (type === "stdio" && !options.transportFactory) {
    const resolveExec = options.resolveExecutable ?? defaultResolveExecutable;
    const resolved = await resolveExec(server.command ?? "");
    if (!resolved) {
      return {
        success: false,
        message: `executable not found: ${server.command}`,
        timestamp: now(),
        tools: [],
      };
    }
  }

  const client = new McpClient({
    name: "sable-validator",
    version: "1.0.0",
    requestTimeoutMs: timeoutMs,
  });

  let transport: McpTransport | undefined;
  try {
    transport = options.transportFactory
      ? await options.transportFactory(server, options.authProvider)
      : createValidationTransport(server, options.authProvider);
    await withTimeout(client.connect(transport), timeoutMs, `MCP connect(${server.name})`, options.signal);
    const tools = await client.listTools({ signal: options.signal, timeoutMs });
    return {
      success: true,
      message: `Connected (${tools.length} tool${tools.length === 1 ? "" : "s"})`,
      timestamp: now(),
      tools: tools.map((t) => ({ name: t.name, description: t.description ?? "" })),
    };
  } catch (err) {
    const needsAuth = isAuthRequiredError(err);
    return {
      success: false,
      message: err instanceof Error ? err.message : String(err),
      timestamp: now(),
      needsAuth,
      tools: [],
    };
  } finally {
    await client.close().catch(() => undefined);
    await transport?.close().catch(() => undefined);
  }
}

// ---------------------------------------------------------------------------
// Atomic mcp.json storage with per-file serialization + generation/fingerprint guard
// ---------------------------------------------------------------------------

interface McpFileShape {
  servers: Record<string, StoredMcpServerConfig>;
}

const fileLocks = new Map<string, Promise<unknown>>();
const generations = new Map<string, number>();

function generationKey(configPath: string, serverName: string): string {
  return `${configPath}\0${serverName}`;
}

function bumpGeneration(configPath: string, serverName: string): number {
  const key = generationKey(configPath, serverName);
  const next = (generations.get(key) ?? 0) + 1;
  generations.set(key, next);
  return next;
}

function currentGeneration(configPath: string, serverName: string): number {
  return generations.get(generationKey(configPath, serverName)) ?? 0;
}

function withFileLock<T>(configPath: string, fn: () => Promise<T>): Promise<T> {
  const prev = fileLocks.get(configPath) ?? Promise.resolve();
  const next = prev.catch(() => undefined).then(fn);
  fileLocks.set(configPath, next);
  void next
    .finally(() => {
      if (fileLocks.get(configPath) === next) fileLocks.delete(configPath);
    })
    .catch(() => undefined);
  return next;
}

/** Fingerprint ignoring volatile fields (`disabled`, `lastTestResult`) so enable/disable doesn't mask real config drift. */
function serverIdentityFingerprint(config: StoredMcpServerConfig): string {
  const { disabled: _d, lastTestResult: _t, ...rest } = config;
  return configHash(rest);
}

export async function readMcpServersFile(configPath: string): Promise<Record<string, StoredMcpServerConfig>> {
  try {
    const raw = await readFile(configPath, "utf8");
    const parsed = JSON.parse(raw) as Partial<McpFileShape>;
    if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
      throw new Error("invalid MCP configuration file");
    }
    if (parsed.servers === undefined) return {};
    if (!parsed.servers || typeof parsed.servers !== "object" || Array.isArray(parsed.servers)) {
      throw new Error("invalid servers map in MCP configuration");
    }
    return parsed.servers;
  } catch (err) {
    if ((err as NodeJS.ErrnoException).code === "ENOENT") return {};
    throw err;
  }
}

export async function writeMcpServersFile(
  configPath: string,
  servers: Record<string, StoredMcpServerConfig>,
): Promise<void> {
  await mkdir(dirname(configPath), { recursive: true });
  const tmp = `${configPath}.${randomUUID()}.tmp`;
  const payload = JSON.stringify({ servers }, null, 2) + "\n";
  try {
    await writeFile(tmp, payload, { mode: 0o600, flag: "wx" });
    await rename(tmp, configPath);
  } finally {
    await rm(tmp, { force: true }).catch(() => undefined);
  }
}

function stripName(server: McpServerConfig & PooledMcpServerConfig): StoredMcpServerConfig {
  const { name: _name, ...rest } = server;
  return { ...rest };
}

/**
 * Fail-closed ("先关后验") atomic upsert:
 * 1. Validates config schema and saves the server with `disabled: true` first.
 * 2. Bumps generation counter and records config SHA-256 fingerprint.
 * 3. If `wantEnabled` is true, validates the server asynchronously.
 * 4. Before committing `disabled: false` + `lastTestResult`, verifies BOTH generation
 *    and config fingerprint still match disk — preventing stale async validation from
 *    overwriting a newer edit!
 */
export async function upsertMCPServer(
  configPath: string,
  server: McpServerConfig & PooledMcpServerConfig,
  options: UpsertMcpServerOptions = {},
): Promise<MutateMcpResult> {
  // Validate schema synchronously before touching disk.
  const [validatedBase] = validateMCPConfig([server]);
  const name = validatedBase!.name;
  const wantEnabled = options.wantEnabled ?? !server.disabled;

  const normalizedConfig: StoredMcpServerConfig = {
    ...stripName(server),
    ...stripName(validatedBase!),
    ...(server.timeoutSec !== undefined ? { timeoutSec: server.timeoutSec } : {}),
    ...(server.required !== undefined ? { required: server.required } : {}),
    disabled: true, // Always fail-closed first!
  };

  let expectedGen = 0;
  const expectedFingerprint = serverIdentityFingerprint(normalizedConfig);

  await withFileLock(configPath, async () => {
    const servers = await readMcpServersFile(configPath);
    servers[name] = normalizedConfig;
    expectedGen = bumpGeneration(configPath, name);
    await writeMcpServersFile(configPath, servers);
  });

  if (!wantEnabled) {
    return { name, enabled: false, stale: false, config: normalizedConfig };
  }

  const runValidate = options.validator ?? validateMCPServer;
  const validation = await runValidate({ ...normalizedConfig, name, disabled: false }, options);

  return withFileLock(configPath, async () => {
    if (currentGeneration(configPath, name) !== expectedGen) {
      return { name, enabled: false, stale: true, validation };
    }
    const servers = await readMcpServersFile(configPath);
    const current = servers[name];
    if (!current || serverIdentityFingerprint(current) !== expectedFingerprint) {
      return { name, enabled: false, stale: true, validation };
    }
    const updated: StoredMcpServerConfig = {
      ...current,
      disabled: !validation.success,
      lastTestResult: {
        success: validation.success,
        message: validation.message,
        timestamp: validation.timestamp,
        ...(validation.needsAuth ? { needsAuth: true } : {}),
        toolCount: validation.tools.length,
      },
    };
    if (!updated.disabled) {
      delete updated.disabled;
    }
    servers[name] = updated;
    await writeMcpServersFile(configPath, servers);
    return {
      name,
      enabled: validation.success,
      stale: false,
      config: updated,
      validation,
    };
  });
}

/**
 * Toggle a server's enabled state fail-closed:
 * - Disabling writes `disabled: true` immediately and bumps generation (invalidating in-flight validations).
 * - Enabling validates FIRST while keeping `disabled: true`, and only flips to enabled if validation
 *   succeeds AND neither generation nor config fingerprint changed while validating.
 */
export async function setMCPEnabled(
  configPath: string,
  name: string,
  enabled: boolean,
  options: Omit<UpsertMcpServerOptions, "wantEnabled"> = {},
): Promise<MutateMcpResult> {
  if (!enabled) {
    return withFileLock(configPath, async () => {
      const servers = await readMcpServersFile(configPath);
      const current = servers[name];
      if (!current) throw new Error(`MCP server not found: ${name}`);
      const updated: StoredMcpServerConfig = { ...current, disabled: true };
      servers[name] = updated;
      bumpGeneration(configPath, name);
      await writeMcpServersFile(configPath, servers);
      return { name, enabled: false, stale: false, config: updated };
    });
  }

  let snapshot: StoredMcpServerConfig | undefined;
  let expectedGen = 0;
  let expectedFingerprint = "";

  await withFileLock(configPath, async () => {
    const servers = await readMcpServersFile(configPath);
    const current = servers[name];
    if (!current) throw new Error(`MCP server not found: ${name}`);
    snapshot = { ...current };
    expectedGen = bumpGeneration(configPath, name);
    expectedFingerprint = serverIdentityFingerprint(current);
  });

  const runValidate = options.validator ?? validateMCPServer;
  const validation = await runValidate({ ...snapshot!, name, disabled: false }, options);

  return withFileLock(configPath, async () => {
    if (currentGeneration(configPath, name) !== expectedGen) {
      return { name, enabled: false, stale: true, validation };
    }
    const servers = await readMcpServersFile(configPath);
    const current = servers[name];
    if (!current || serverIdentityFingerprint(current) !== expectedFingerprint) {
      return { name, enabled: false, stale: true, validation };
    }
    const updated: StoredMcpServerConfig = {
      ...current,
      disabled: !validation.success,
      lastTestResult: {
        success: validation.success,
        message: validation.message,
        timestamp: validation.timestamp,
        ...(validation.needsAuth ? { needsAuth: true } : {}),
        toolCount: validation.tools.length,
      },
    };
    if (!updated.disabled) {
      delete updated.disabled;
    }
    servers[name] = updated;
    await writeMcpServersFile(configPath, servers);
    return {
      name,
      enabled: validation.success,
      stale: false,
      config: updated,
      validation,
    };
  });
}

/**
 * Refresh MCP servers concurrently (default concurrency limit = 4) with per-server
 * generation and config fingerprint race protection.
 */
export async function refreshMCPServers(
  configPath: string,
  options: RefreshMcpServersOptions = {},
): Promise<RefreshMcpServersResult> {
  const concurrency = Math.max(1, options.concurrency ?? DEFAULT_REFRESH_CONCURRENCY);
  const runValidate = options.validator ?? validateMCPServer;

  const targets = await withFileLock(configPath, async () => {
    const servers = await readMcpServersFile(configPath);
    const selected = options.names ? new Set(options.names) : null;
    const list: Array<{ name: string; config: StoredMcpServerConfig; gen: number; fingerprint: string }> = [];
    for (const [name, cfg] of Object.entries(servers)) {
      if (selected && !selected.has(name)) continue;
      if (!options.includeDisabled && cfg.disabled) continue;
      list.push({
        name,
        config: { ...cfg },
        gen: currentGeneration(configPath, name),
        fingerprint: serverIdentityFingerprint(cfg),
      });
    }
    return list;
  });

  const results: Record<string, MutateMcpResult> = {};
  let cursor = 0;

  const worker = async () => {
    while (cursor < targets.length) {
      const idx = cursor++;
      const target = targets[idx]!;
      const validation = await runValidate({ ...target.config, name: target.name }, options);

      const outcome = await withFileLock(configPath, async (): Promise<MutateMcpResult> => {
        if (currentGeneration(configPath, target.name) !== target.gen) {
          return { name: target.name, enabled: false, stale: true, validation };
        }
        const servers = await readMcpServersFile(configPath);
        const current = servers[target.name];
        if (!current || serverIdentityFingerprint(current) !== target.fingerprint) {
          return { name: target.name, enabled: false, stale: true, validation };
        }
        const updated: StoredMcpServerConfig = {
          ...current,
          lastTestResult: {
            success: validation.success,
            message: validation.message,
            timestamp: validation.timestamp,
            ...(validation.needsAuth ? { needsAuth: true } : {}),
            toolCount: validation.tools.length,
          },
        };
        servers[target.name] = updated;
        await writeMcpServersFile(configPath, servers);
        return {
          name: target.name,
          enabled: !updated.disabled,
          stale: false,
          config: updated,
          validation,
        };
      });

      results[target.name] = outcome;
    }
  };

  const workers = Array.from({ length: Math.min(concurrency, targets.length) }, () => worker());
  await Promise.all(workers);

  return { results };
}
