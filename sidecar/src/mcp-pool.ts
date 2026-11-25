// High-resilience MCPClientPool for personal and Team Scoped sessions:
// - Pooled by `${namespace}:${serverName}:${sha256(stableStringify(config))}`
// - Reference-counted `activeLeases` with delayed idle close so in-flight calls never drop mid-turn
// - StreamableHTTP 404/400 session-expired auto re-handshake (replays listTools once; NEVER replays callTool)
// - `required: false` fast-skip timeout (500ms) + `required: true` 2-minute failure cooldown degradation
// - AbortSignal forwarding + resetTimeoutOnProgress support via McpClient progress tokens
// - Multimodal image magic-byte validation (PNG/JPEG/GIF/WebP), structuredContent serialization,
//   and LLM-provider JSON Schema compatibility sanitization
// - Pure PascalCase tool naming (`^[A-Z][A-Za-z0-9]*$`) with explicit `toolServers` map (R1)
import {
  limitMcpContent,
  McpAuthRequiredError,
  McpClient,
  McpHttpError,
  McpSessionExpiredError,
  normalizeMcpInputSchema,
  type AuthProvider,
  type CallToolResult,
  type LlmContent,
  type McpTransport,
  type ProgressNotification,
  type Tool,
} from "@earendil-works/pi-mcp";
import { createHash } from "node:crypto";
import {
  createPascalMcpToolName,
  isMcpToolName,
  makeTransport,
  MCP_TOOL_NAME_RE,
  toPascalCase,
  type MCPServerConfig,
} from "./mcp";
import { McpOAuthAuthorizationRequiredError } from "./mcp-oauth";

export { createPascalMcpToolName, isMcpToolName, MCP_TOOL_NAME_RE, toPascalCase };

export interface PooledMcpServerConfig extends MCPServerConfig {
  timeoutSec?: number;
  required?: boolean;
  lastTestResult?: {
    success: boolean;
    message?: string;
    timestamp: number;
  };
}

export interface MCPClientPoolOptions {
  /** Idle close grace period after `activeLeases` drops to 0. Set 0 to disable auto idle close. */
  idleCloseMs?: number;
  /** Default RPC timeout for required servers (ms). */
  defaultTimeoutMs?: number;
  /** Fast-skip timeout for `required: false` or cooled-down servers (ms). */
  optionalTimeoutMs?: number;
  /** Failure cooldown window for required servers (ms). */
  cooldownMs?: number;
  /** Max entries tracked in failure cooldown map. */
  maxCooldownEntries?: number;
  /** Injectable transport factory (primarily for tests or custom OAuth wiring). */
  transportFactory?: (
    config: PooledMcpServerConfig,
    authProvider?: AuthProvider,
  ) => McpTransport | Promise<McpTransport>;
  /** Injectable clock for deterministic tests. */
  now?: () => number;
  /** Client implementation identity sent during MCP initialize. */
  clientInfo?: { name: string; version: string };
}

export interface PoolEntryStats {
  key: string;
  namespace: string;
  serverName: string;
  activeLeases: number;
  retired: boolean;
  connected: boolean;
  lastUsedAt: number;
}

export interface PooledToolRecord {
  name: string;
  description: string;
  inputSchema: unknown;
}

export interface ConnectServerResult {
  key: string;
  serverName: string;
  status: "ok" | "error" | "disabled" | "skipped";
  tools: PooledToolRecord[];
  error?: string;
  needsAuth?: boolean;
  degraded?: boolean;
}

export interface CallToolOptions {
  signal?: AbortSignal;
  timeoutMs?: number;
  resetTimeoutOnProgress?: boolean;
  onProgress?: (progress: ProgressNotification) => void;
  authProvider?: AuthProvider;
}

export interface SanitizedToolResult {
  content: LlmContent[];
  details: Record<string, unknown>;
  isError: boolean;
}

interface PoolEntry {
  key: string;
  namespace: string;
  serverName: string;
  config: PooledMcpServerConfig;
  client: McpClient;
  activeLeases: number;
  retired: boolean;
  closing: boolean;
  lastUsedAt: number;
  idleTimer?: ReturnType<typeof setTimeout>;
  closePromise?: Promise<void>;
}

const DEFAULT_IDLE_CLOSE_MS = 5 * 60 * 1000;
const DEFAULT_TIMEOUT_MS = 30_000;
const DEFAULT_OPTIONAL_TIMEOUT_MS = 500;
const DEFAULT_COOLDOWN_MS = 120_000;
const DEFAULT_MAX_COOLDOWN_ENTRIES = 64;

/** Deterministic JSON serialization with recursively sorted object keys. */
export function stableStringify(value: unknown): string {
  if (value === null || typeof value !== "object") {
    return JSON.stringify(value);
  }
  if (Array.isArray(value)) {
    return `[${value.map((item) => (item === undefined ? "null" : stableStringify(item))).join(",")}]`;
  }
  const obj = value as Record<string, unknown>;
  const keys = Object.keys(obj)
    .filter((k) => obj[k] !== undefined)
    .sort();
  return `{${keys.map((k) => `${JSON.stringify(k)}:${stableStringify(obj[k])}`).join(",")}}`;
}

/** Compute config fingerprint hash (SHA-256 hex). */
export function configHash(config: PooledMcpServerConfig): string {
  // Exclude volatile test status metadata from connection identity.
  const { lastTestResult: _ignored, ...identity } = config;
  return createHash("sha256").update(stableStringify(identity)).digest("hex");
}

/** Build deterministic pool key: `${namespace}:${serverName}:${sha256(stableStringify(config))}`. */
export function buildPoolKey(namespace: string, serverName: string, config: PooledMcpServerConfig): string {
  return `${namespace}:${serverName}:${configHash(config)}`;
}

/** Identify StreamableHTTP 404 or missing/invalid mcp-session-id 400 errors. */
export function isSessionExpiredError(error: unknown): boolean {
  if (error instanceof McpSessionExpiredError) return true;
  if (error instanceof McpHttpError) {
    if (error.status === 404) return true;
    if (error.status === 400) {
      const combined = `${error.message} ${error.body}`.toLowerCase();
      return combined.includes("mcp-session-id") || combined.includes("session");
    }
    return false;
  }
  if (error && typeof error === "object") {
    const status = (error as { status?: unknown; statusCode?: unknown }).status
      ?? (error as { statusCode?: unknown }).statusCode;
    const message = String((error as { message?: unknown }).message ?? "");
    const body = String((error as { body?: unknown }).body ?? "");
    if (status === 404) return true;
    if (status === 400 && /mcp-session-id|session/i.test(`${message} ${body}`)) return true;
  }
  const text = error instanceof Error ? error.message : String(error ?? "");
  if (/\b404\b/.test(text) && /session|not found|mcp/i.test(text)) return true;
  if (/\b400\b/.test(text) && /mcp-session-id/i.test(text)) return true;
  return false;
}

export function isAuthRequiredError(error: unknown): boolean {
  return error instanceof McpOAuthAuthorizationRequiredError || error instanceof McpAuthRequiredError;
}

/** Detect PNG, JPEG, GIF, or WebP from decoded magic bytes. */
export function detectImageMimeFromBytes(bytes: Uint8Array): "image/png" | "image/jpeg" | "image/gif" | "image/webp" | null {
  if (bytes.length < 4) return null;
  // PNG: 89 50 4E 47 0D 0A 1A 0A
  if (
    bytes.length >= 8 &&
    bytes[0] === 0x89 &&
    bytes[1] === 0x50 &&
    bytes[2] === 0x4e &&
    bytes[3] === 0x47 &&
    bytes[4] === 0x0d &&
    bytes[5] === 0x0a &&
    bytes[6] === 0x1a &&
    bytes[7] === 0x0a
  ) {
    return "image/png";
  }
  // JPEG: FF D8 FF
  if (bytes[0] === 0xff && bytes[1] === 0xd8 && bytes[2] === 0xff) {
    return "image/jpeg";
  }
  // GIF87a / GIF89a: 47 49 46 38 (37|39) 61
  if (
    bytes.length >= 6 &&
    bytes[0] === 0x47 &&
    bytes[1] === 0x49 &&
    bytes[2] === 0x46 &&
    bytes[3] === 0x38 &&
    (bytes[4] === 0x37 || bytes[4] === 0x39) &&
    bytes[5] === 0x61
  ) {
    return "image/gif";
  }
  // WebP: RIFF....WEBP
  if (
    bytes.length >= 12 &&
    bytes[0] === 0x52 &&
    bytes[1] === 0x49 &&
    bytes[2] === 0x46 &&
    bytes[3] === 0x46 &&
    bytes[8] === 0x57 &&
    bytes[9] === 0x45 &&
    bytes[10] === 0x42 &&
    bytes[11] === 0x50
  ) {
    return "image/webp";
  }
  return null;
}

const SUPPORTED_IMAGE_MIMES = new Set(["image/png", "image/jpeg", "image/gif", "image/webp"]);

/** Validate base64 image payload against magic bytes (PNG/JPEG/GIF/WebP). */
export function validateImagePayload(
  base64Data: string,
  declaredMimeType?: string,
): { valid: true; mimeType: "image/png" | "image/jpeg" | "image/gif" | "image/webp"; data: string } | { valid: false; reason: string } {
  if (typeof base64Data !== "string") return { valid: false, reason: "empty image data" };
  const stripped = base64Data.replace(/\s+/g, "");
  if (!stripped || !/^[A-Za-z0-9+/]*={0,2}$/.test(stripped) || stripped.length % 4 !== 0) {
    return { valid: false, reason: "invalid base64 encoding" };
  }
  const bytes = Buffer.from(stripped, "base64");
  const detected = detectImageMimeFromBytes(bytes);
  if (!detected) {
    return { valid: false, reason: "unsupported or corrupted image magic bytes" };
  }
  const normalizedDeclared = declaredMimeType?.toLowerCase().trim();
  if (normalizedDeclared && SUPPORTED_IMAGE_MIMES.has(normalizedDeclared) && normalizedDeclared !== detected) {
    return { valid: false, reason: `MIME mismatch: declared ${normalizedDeclared}, actual ${detected}` };
  }
  return { valid: true, mimeType: detected, data: stripped };
}

/** Convert CallToolResult to LLM-safe multimodal content with magic-byte filtering & structuredContent. */
export async function convertMcpToolResult(result: CallToolResult): Promise<SanitizedToolResult> {
  const out: LlmContent[] = [];
  for (const block of result.content ?? []) {
    if (block.type === "text") {
      out.push({ type: "text", text: block.text });
    } else if (block.type === "image") {
      const checked = validateImagePayload(block.data, block.mimeType);
      if (checked.valid) {
        out.push({ type: "image", data: checked.data, mimeType: checked.mimeType });
      } else {
        out.push({ type: "text", text: `[omitted invalid image: ${checked.reason}]` });
      }
    } else if (block.type === "resource") {
      if ("text" in block.resource && typeof block.resource.text === "string") {
        out.push({ type: "text", text: block.resource.text });
      } else if ("blob" in block.resource && typeof block.resource.blob === "string") {
        const mime = block.resource.mimeType ?? "";
        if (mime.startsWith("image/")) {
          const checked = validateImagePayload(block.resource.blob, mime);
          if (checked.valid) {
            out.push({ type: "image", data: checked.data, mimeType: checked.mimeType });
          } else {
            out.push({ type: "text", text: `[omitted invalid embedded image: ${checked.reason}]` });
          }
        } else {
          out.push({ type: "text", text: `[binary resource: ${block.resource.uri} (${mime || "application/octet-stream"})]` });
        }
      }
    } else if (block.type === "resource_link") {
      out.push({ type: "text", text: `[resource: ${block.name} (${block.uri})]` });
    } else if (block.type === "audio") {
      out.push({ type: "text", text: `[audio content omitted (${block.mimeType})]` });
    }
  }

  const details: Record<string, unknown> = {};
  if (result.structuredContent !== undefined) {
    details.structuredContent = result.structuredContent;
    if (out.length === 0) {
      out.push({ type: "text", text: JSON.stringify(result.structuredContent, null, 2) });
    }
  }

  const limited = await limitMcpContent(out);
  return {
    content: limited.content,
    details,
    isError: result.isError === true,
  };
}

const UNSUPPORTED_SCHEMA_KEYS = new Set([
  "$schema",
  "$id",
  "$anchor",
  "$comment",
  "$defs",
  "definitions",
  "propertyNames",
  "patternProperties",
  "dependentSchemas",
  "dependentRequired",
  "unevaluatedProperties",
  "unevaluatedItems",
  "minContains",
  "maxContains",
  "contentMediaType",
  "contentEncoding",
  "contentSchema",
  "examples",
]);

function cleanSchemaNode(node: unknown, depth = 0): Record<string, unknown> {
  if (!node || typeof node !== "object" || Array.isArray(node) || depth > 20) {
    return {};
  }
  const src = node as Record<string, unknown>;
  const out: Record<string, unknown> = {};
  for (const [key, value] of Object.entries(src)) {
    if (UNSUPPORTED_SCHEMA_KEYS.has(key) || value === undefined) continue;
    if (key === "properties" && value && typeof value === "object" && !Array.isArray(value)) {
      const cleanedProps: Record<string, unknown> = {};
      for (const [propKey, propVal] of Object.entries(value as Record<string, unknown>)) {
        cleanedProps[propKey] = cleanSchemaNode(propVal, depth + 1);
      }
      out.properties = cleanedProps;
    } else if (key === "items") {
      out.items = Array.isArray(value)
        ? value.map((item) => cleanSchemaNode(item, depth + 1))
        : cleanSchemaNode(value, depth + 1);
    } else if ((key === "anyOf" || key === "oneOf" || key === "allOf") && Array.isArray(value)) {
      out[key] = value.map((branch) => cleanSchemaNode(branch, depth + 1));
    } else if (key === "additionalProperties") {
      if (typeof value === "boolean") out.additionalProperties = value;
      else if (value && typeof value === "object") out.additionalProperties = cleanSchemaNode(value, depth + 1);
    } else if (key === "required" && Array.isArray(value)) {
      out.required = value.filter((v): v is string => typeof v === "string");
    } else {
      out[key] = value;
    }
  }
  return out;
}

/** Sanitize an MCP tool's JSON Schema so LLM providers always receive a compatible root object schema. */
export function sanitizeToolInputSchema(schema: unknown): Record<string, unknown> {
  const base: Record<string, unknown> =
    schema && typeof schema === "object" && !Array.isArray(schema)
      ? (schema as Record<string, unknown>)
      : { type: "object", properties: {} };
  const normalized = normalizeMcpInputSchema(base) as Record<string, unknown>;
  const cleaned = cleanSchemaNode(normalized);
  cleaned.type = "object";
  if (!cleaned.properties || typeof cleaned.properties !== "object" || Array.isArray(cleaned.properties)) {
    cleaned.properties = {};
  }
  if (Array.isArray(cleaned.required)) {
    const propNames = new Set(Object.keys(cleaned.properties as Record<string, unknown>));
    const filtered = (cleaned.required as string[]).filter((name) => propNames.has(name));
    if (filtered.length > 0) cleaned.required = filtered;
    else delete cleaned.required;
  }
  return cleaned;
}

function withTimeout<T>(promise: Promise<T>, timeoutMs: number, label: string, signal?: AbortSignal): Promise<T> {
  if (signal?.aborted) {
    return Promise.reject(new Error(`${label} aborted`));
  }
  if (!Number.isFinite(timeoutMs) || timeoutMs <= 0) {
    return promise;
  }
  return new Promise<T>((resolve, reject) => {
    let settled = false;
    const onAbort = () => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      reject(new Error(`${label} aborted`));
    };
    const timer = setTimeout(() => {
      if (settled) return;
      settled = true;
      signal?.removeEventListener("abort", onAbort);
      reject(new Error(`${label} timed out after ${timeoutMs}ms`));
    }, timeoutMs);
    signal?.addEventListener("abort", onAbort, { once: true });
    promise.then(
      (value) => {
        if (settled) return;
        settled = true;
        clearTimeout(timer);
        signal?.removeEventListener("abort", onAbort);
        resolve(value);
      },
      (err) => {
        if (settled) return;
        settled = true;
        clearTimeout(timer);
        signal?.removeEventListener("abort", onAbort);
        reject(err);
      },
    );
  });
}

export class MCPClientPool {
  private readonly entries = new Map<string, PoolEntry>();
  private readonly connecting = new Map<string, Promise<PoolEntry>>();
  private readonly retiredEntries = new Set<PoolEntry>();
  private readonly cooldowns = new Map<string, number>();

  private readonly idleCloseMs: number;
  private readonly defaultTimeoutMs: number;
  private readonly optionalTimeoutMs: number;
  private readonly cooldownMs: number;
  private readonly maxCooldownEntries: number;
  private readonly transportFactory: NonNullable<MCPClientPoolOptions["transportFactory"]>;
  private readonly now: () => number;
  private readonly clientInfo: { name: string; version: string };

  constructor(options: MCPClientPoolOptions = {}) {
    this.idleCloseMs = options.idleCloseMs ?? DEFAULT_IDLE_CLOSE_MS;
    this.defaultTimeoutMs = options.defaultTimeoutMs ?? DEFAULT_TIMEOUT_MS;
    this.optionalTimeoutMs = options.optionalTimeoutMs ?? DEFAULT_OPTIONAL_TIMEOUT_MS;
    this.cooldownMs = options.cooldownMs ?? DEFAULT_COOLDOWN_MS;
    this.maxCooldownEntries = options.maxCooldownEntries ?? DEFAULT_MAX_COOLDOWN_ENTRIES;
    this.transportFactory = options.transportFactory ?? ((cfg, auth) => makeTransport(cfg, auth));
    this.now = options.now ?? (() => Date.now());
    this.clientInfo = options.clientInfo ?? { name: "sable", version: "1.0.0" };
  }

  /** Whether a required server is currently in its failure cooldown degradation window. */
  isInCooldown(key: string): boolean {
    const failedAt = this.cooldowns.get(key);
    if (failedAt === undefined) return false;
    if (this.now() - failedAt >= this.cooldownMs) {
      this.cooldowns.delete(key);
      return false;
    }
    return true;
  }

  private recordFailure(key: string): void {
    this.cooldowns.delete(key);
    this.cooldowns.set(key, this.now());
    while (this.cooldowns.size > this.maxCooldownEntries) {
      const oldest = this.cooldowns.keys().next().value;
      if (oldest === undefined) break;
      this.cooldowns.delete(oldest);
    }
  }

  private clearCooldown(key: string): void {
    this.cooldowns.delete(key);
  }

  private effectiveTimeoutMs(config: PooledMcpServerConfig, key: string, overrideMs?: number): { timeoutMs: number; degraded: boolean } {
    if (overrideMs !== undefined) return { timeoutMs: overrideMs, degraded: false };
    if (config.required === false) {
      return { timeoutMs: this.optionalTimeoutMs, degraded: true };
    }
    if (this.isInCooldown(key)) {
      return { timeoutMs: this.optionalTimeoutMs, degraded: true };
    }
    const configured = typeof config.timeoutSec === "number" && config.timeoutSec > 0
      ? Math.round(config.timeoutSec * 1000)
      : this.defaultTimeoutMs;
    return { timeoutMs: configured, degraded: false };
  }

  private async createEntry(
    key: string,
    namespace: string,
    serverName: string,
    config: PooledMcpServerConfig,
    timeoutMs: number,
    signal?: AbortSignal,
    authProvider?: AuthProvider,
  ): Promise<PoolEntry> {
    const client = new McpClient({
      name: this.clientInfo.name,
      version: this.clientInfo.version,
      requestTimeoutMs: timeoutMs,
    });
    const transport = await this.transportFactory(config, authProvider);
    try {
      await withTimeout(client.connect(transport), timeoutMs, `MCP connect(${serverName})`, signal);
    } catch (err) {
      await client.close().catch(() => undefined);
      await transport.close().catch(() => undefined);
      throw err;
    }
    const entry: PoolEntry = {
      key,
      namespace,
      serverName,
      config,
      client,
      activeLeases: 0,
      retired: false,
      closing: false,
      lastUsedAt: this.now(),
    };
    client.onClose(() => {
      if (this.entries.get(key) === entry) {
        this.entries.delete(key);
      }
      if (entry.idleTimer) {
        clearTimeout(entry.idleTimer);
        entry.idleTimer = undefined;
      }
    });
    return entry;
  }

  private async getOrCreateEntry(
    namespace: string,
    serverName: string,
    config: PooledMcpServerConfig,
    timeoutMs: number,
    signal?: AbortSignal,
    authProvider?: AuthProvider,
  ): Promise<PoolEntry> {
    const key = buildPoolKey(namespace, serverName, config);
    const existing = this.entries.get(key);
    if (existing && !existing.retired && existing.client.connectionState === "connected") {
      return existing;
    }
    if (existing) {
      this.retireEntryByRef(existing);
    }
    const inflight = this.connecting.get(key);
    if (inflight) {
      return inflight;
    }
    const connectPromise = this.createEntry(key, namespace, serverName, config, timeoutMs, signal, authProvider)
      .then((entry) => {
        this.entries.set(key, entry);
        return entry;
      })
      .finally(() => {
        if (this.connecting.get(key) === connectPromise) {
          this.connecting.delete(key);
        }
      });
    this.connecting.set(key, connectPromise);
    return connectPromise;
  }

  private acquireLease(entry: PoolEntry): void {
    if (entry.idleTimer) {
      clearTimeout(entry.idleTimer);
      entry.idleTimer = undefined;
    }
    entry.activeLeases += 1;
    entry.lastUsedAt = this.now();
  }

  private releaseLease(entry: PoolEntry): void {
    entry.activeLeases = Math.max(0, entry.activeLeases - 1);
    entry.lastUsedAt = this.now();
    if (entry.activeLeases === 0) {
      if (entry.retired) {
        void this.closeEntryNow(entry);
      } else if (this.idleCloseMs > 0) {
        this.armIdleTimer(entry);
      }
    }
  }

  private armIdleTimer(entry: PoolEntry): void {
    if (entry.idleTimer) clearTimeout(entry.idleTimer);
    entry.idleTimer = setTimeout(() => {
      entry.idleTimer = undefined;
      if (entry.activeLeases === 0 && !entry.closing) {
        this.retireEntryByRef(entry);
      }
    }, this.idleCloseMs);
    if (typeof entry.idleTimer === "object" && "unref" in entry.idleTimer) {
      entry.idleTimer.unref();
    }
  }

  private closeEntryNow(entry: PoolEntry): Promise<void> {
    if (entry.closePromise) return entry.closePromise;
    entry.closing = true;
    if (entry.idleTimer) {
      clearTimeout(entry.idleTimer);
      entry.idleTimer = undefined;
    }
    entry.closePromise = entry.client
      .close()
      .catch(() => undefined)
      .finally(() => {
        this.retiredEntries.delete(entry);
      });
    return entry.closePromise;
  }

  private retireEntryByRef(entry: PoolEntry): Promise<void> {
    if (this.entries.get(entry.key) === entry) {
      this.entries.delete(entry.key);
    }
    entry.retired = true;
    this.retiredEntries.add(entry);
    if (entry.idleTimer) {
      clearTimeout(entry.idleTimer);
      entry.idleTimer = undefined;
    }
    if (entry.activeLeases === 0) {
      return this.closeEntryNow(entry);
    }
    // Deferred close: releaseLease() will invoke closeEntryNow() once activeLeases === 0.
    return Promise.resolve();
  }

  /** Retire a pooled connection by key; defers transport close until `activeLeases === 0`. */
  retireEntry(key: string): Promise<void> {
    const entry = this.entries.get(key);
    if (!entry) return Promise.resolve();
    return this.retireEntryByRef(entry);
  }

  /** Execute an operation with lease protection and StreamableHTTP session recovery. */
  private async executeWithSessionRecovery<T>(
    namespace: string,
    serverName: string,
    config: PooledMcpServerConfig,
    options: {
      replayOnSessionExpired: boolean;
      timeoutMs: number;
      signal?: AbortSignal;
      authProvider?: AuthProvider;
    },
    operation: (client: McpClient) => Promise<T>,
  ): Promise<T> {
    const runOnce = async (): Promise<T> => {
      const entry = await this.getOrCreateEntry(
        namespace,
        serverName,
        config,
        options.timeoutMs,
        options.signal,
        options.authProvider,
      );
      this.acquireLease(entry);
      try {
        return await operation(entry.client);
      } catch (err) {
        if (isSessionExpiredError(err)) {
          // Retire stale session entry (will close as soon as this lease releases).
          void this.retireEntryByRef(entry);
        }
        throw err;
      } finally {
        this.releaseLease(entry);
      }
    };

    try {
      return await runOnce();
    } catch (err) {
      if (options.replayOnSessionExpired && isSessionExpiredError(err)) {
        // Re-handshake & replay ONCE (only enabled for idempotent listTools, NEVER callTool).
        return await runOnce();
      }
      throw err;
    }
  }

  /** Connect (or reuse) a pooled server and list its tools with cooldown & session recovery. */
  async listTools(
    namespace: string,
    serverName: string,
    config: PooledMcpServerConfig,
    options: { signal?: AbortSignal; timeoutMs?: number; authProvider?: AuthProvider } = {},
  ): Promise<ConnectServerResult> {
    const key = buildPoolKey(namespace, serverName, config);
    if (config.disabled) {
      return { key, serverName, status: "disabled", tools: [] };
    }
    const { timeoutMs, degraded } = this.effectiveTimeoutMs(config, key, options.timeoutMs);
    try {
      const tools: Tool[] = await this.executeWithSessionRecovery(
        namespace,
        serverName,
        config,
        {
          replayOnSessionExpired: true,
          timeoutMs,
          signal: options.signal,
          authProvider: options.authProvider,
        },
        (client) => client.listTools({ signal: options.signal, timeoutMs }),
      );
      this.clearCooldown(key);
      return {
        key,
        serverName,
        status: "ok",
        degraded: false,
        tools: tools.map((t) => ({
          name: t.name,
          description: t.description ?? "",
          inputSchema: t.inputSchema ?? { type: "object", properties: {} },
        })),
      };
    } catch (err) {
      const message = err instanceof Error ? err.message : String(err);
      const needsAuth = isAuthRequiredError(err);
      if (config.required === false) {
        return {
          key,
          serverName,
          status: "skipped",
          tools: [],
          error: message,
          needsAuth,
          degraded: true,
        };
      }
      this.recordFailure(key);
      return {
        key,
        serverName,
        status: "error",
        tools: [],
        error: message,
        needsAuth,
        degraded,
      };
    }
  }

  /** Call a tool on a pooled server. NEVER replays on session expiry (non-idempotent safety). */
  async callTool(
    namespace: string,
    serverName: string,
    config: PooledMcpServerConfig,
    toolName: string,
    args: Record<string, unknown> = {},
    options: CallToolOptions = {},
  ): Promise<SanitizedToolResult> {
    const key = buildPoolKey(namespace, serverName, config);
    const { timeoutMs } = this.effectiveTimeoutMs(config, key, options.timeoutMs);
    const resetTimeoutOnProgress = options.resetTimeoutOnProgress ?? true;
    // Passing onProgress to McpClient activates progressToken + armTimeout reset on each progress event.
    const onProgress = resetTimeoutOnProgress
      ? (progress: ProgressNotification) => {
          options.onProgress?.(progress);
        }
      : undefined;

    const rawResult = await this.executeWithSessionRecovery(
      namespace,
      serverName,
      config,
      {
        replayOnSessionExpired: false,
        timeoutMs,
        signal: options.signal,
        authProvider: options.authProvider,
      },
      (client) =>
        client.callTool(toolName, args, {
          signal: options.signal,
          timeoutMs,
          onProgress,
        }),
    );
    return convertMcpToolResult(rawResult);
  }

  /**
   * Build Pi SDK compatible custom tool definitions for a set of connected servers.
   * Uses pure PascalCase naming (`^[A-Z][A-Za-z0-9]*$`) with server-prefix collision disambiguation
   * and returns an explicit `toolServers` map (Wave 0 R1).
   */
  buildCustomTools(
    namespace: string,
    servers: Array<{
      name: string;
      config: PooledMcpServerConfig;
      tools: PooledToolRecord[];
      authProvider?: AuthProvider;
    }>,
  ): { tools: Array<Record<string, unknown>>; toolServers: Record<string, string> } {
    const taken = new Set<string>();
    const toolServers: Record<string, string> = {};
    const out: Array<Record<string, unknown>> = [];

    for (const server of servers) {
      for (const tool of server.tools) {
        const fullName = createPascalMcpToolName(server.name, tool.name, (candidate) => taken.has(candidate));
        taken.add(fullName);
        toolServers[fullName] = server.name;
        const parameters = sanitizeToolInputSchema(tool.inputSchema);
        out.push({
          name: fullName,
          label: `${server.name}/${tool.name}`,
          description: `[MCP:${server.name}] ${tool.description || tool.name}`,
          parameters,
          execute: async (_toolCallId: string, params: unknown, signal?: AbortSignal) => {
            const res = await this.callTool(
              namespace,
              server.name,
              server.config,
              tool.name,
              (params && typeof params === "object" && !Array.isArray(params)
                ? params
                : {}) as Record<string, unknown>,
              {
                signal,
                resetTimeoutOnProgress: true,
                authProvider: server.authProvider,
              },
            );
            if (res.isError) {
              const errText = res.content
                .filter((c): c is { type: "text"; text: string } => c.type === "text")
                .map((c) => c.text)
                .join("\n");
              throw new Error(errText || "MCP server reported an error");
            }
            return {
              content: res.content,
              details: res.details,
            };
          },
        });
      }
    }

    return { tools: out, toolServers };
  }

  /** Snapshot active and retired pool entries (for diagnostics & tests). */
  snapshot(): PoolEntryStats[] {
    const all = [...this.entries.values(), ...this.retiredEntries.values()];
    return all.map((entry) => ({
      key: entry.key,
      namespace: entry.namespace,
      serverName: entry.serverName,
      activeLeases: entry.activeLeases,
      retired: entry.retired,
      connected: entry.client.connectionState === "connected",
      lastUsedAt: entry.lastUsedAt,
    }));
  }

  /** Retire all entries and await closure of all idle connections. */
  async closeAll(): Promise<void> {
    const active = [...this.entries.values()];
    const retired = [...this.retiredEntries.values()];
    const waits: Promise<void>[] = [];
    for (const entry of active) {
      waits.push(this.retireEntryByRef(entry));
    }
    for (const entry of retired) {
      if (entry.activeLeases === 0) {
        waits.push(this.closeEntryNow(entry));
      } else if (entry.closePromise) {
        waits.push(entry.closePromise);
      }
    }
    await Promise.all(waits);
  }
}
