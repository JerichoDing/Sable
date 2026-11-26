// MCP 桥接：基于 @earendil-works/pi-mcp 连接 stdio / Streamable HTTP server，
// 包装为 Pi SDK 的 customTools（纯 PascalCase 工具命名、schema 规范化与结果转换），
// 保留 Sable 的 scoped Bot 能力清单隔离与 Keychain OAuth。
import {
  limitMcpContent,
  McpAuthRequiredError,
  McpClient,
  mcpNamespace,
  mcpServerSummary,
  normalizeMcpInputSchema,
  StdioTransport,
  StreamableHttpTransport,
  toLlmContent,
  type AuthProvider,
  type McpTransport,
} from "@earendil-works/pi-mcp";

/** 纯 PascalCase MCP 工具名匹配：外部/托管 MCP 工具统一以大写字母开头且仅含字母数字，与全小写 snake_case 内置工具零冲突。 */
export const MCP_TOOL_NAME_RE = /^[A-Z][A-Za-z0-9]*$/;

export function isMcpToolName(name: string): boolean {
  return MCP_TOOL_NAME_RE.test(name);
}

/** 将任意 MCP 工具名或服务名转为纯 PascalCase（无下划线/连字符前缀）。 */
export function toPascalCase(input: string): string {
  const spaced = input
    .replace(/([a-z0-9])([A-Z])/g, "$1 $2")
    .replace(/([A-Z]+)([A-Z][a-z])/g, "$1 $2");
  const joined = spaced
    .split(/[^a-zA-Z0-9]+/)
    .filter(Boolean)
    .map((part) => part[0]!.toUpperCase() + part.slice(1).toLowerCase())
    .join("");
  if (!joined || !/^[A-Z]/.test(joined)) {
    return `Tool${joined}`;
  }
  return joined;
}

/** 为外部/托管 MCP 工具生成唯一纯 PascalCase 名称；重名时以服务名 PascalCase 前缀消歧。 */
export function createPascalMcpToolName(
  serverName: string,
  toolName: string,
  isTaken: (candidate: string) => boolean,
): string {
  const base = toPascalCase(toolName);
  if (!isTaken(base)) return base;
  const prefixed = `${toPascalCase(serverName)}${base}`;
  if (!isTaken(prefixed)) return prefixed;
  let suffix = 2;
  while (isTaken(`${prefixed}${suffix}`)) suffix++;
  return `${prefixed}${suffix}`;
}
import type { McpAuthProvider } from "@earendil-works/pi-mcp/oauth";
import { existsSync } from "node:fs";
import { readFile } from "node:fs/promises";
import { join } from "node:path";
import { pilotDataContainer, pilotHome } from "./home";
import { oauthIdentity, UNSUPPORTED_SSE_MESSAGE } from "./mcp-config";
import { createPilotMcpAuth, McpOAuthAuthorizationRequiredError, type PilotMcpAuthHandle } from "./mcp-oauth";
import type { McpServerConfig, McpServerInfo } from "./protocol";
import { startSableSpan } from "./runtime/telemetry";

/** server 配置（type 缺省等价 stdio；仅支持 stdio 与 Streamable HTTP）。 */
export type MCPServerConfig = Omit<McpServerConfig, "name">;

interface MCPConfig {
  servers: Record<string, MCPServerConfig>;
}

/** 根据配置选择 MCP 传输。缺省 type 保持 stdio 语义；已废弃的 sse 明确拒绝。 */
export function makeTransport(sc: MCPServerConfig, authProvider?: AuthProvider): McpTransport {
  const type = (sc.type ?? "stdio") as string;
  if (type === "sse") throw new Error(UNSUPPORTED_SSE_MESSAGE);
  if (type === "stdio") {
    if (!sc.command) throw new Error("stdio MCP server requires command");
    return new StdioTransport({
      command: sc.command,
      args: sc.args ?? [],
      cwd: sc.cwd,
      env: sc.env,
    });
  }
  if (type !== "http") throw new Error(`unsupported MCP transport: ${type}`);
  if (!sc.url) throw new Error("http MCP server requires url");
  const url = new URL(sc.url);
  return new StreamableHttpTransport({
    url,
    headers: sc.headers,
    authProvider,
  });
}

/** Total MCP tool count above which MCP tools switch to deferred exposure (tool_search + codemode). */
export const MCP_DEFER_THRESHOLD = 8;

const MAX_DIRECTORY_CHARS = 4096;
const MAX_SERVER_SUMMARY_CHARS = 200;

/** 一个已连接的 MCP server。 */
interface ConnectedServer {
  name: string;
  client?: McpClient;
  authProvider?: McpAuthProvider;
  status: McpServerInfo["status"];
  error?: string;
  needsAuth?: boolean;
  instructions?: string;
  tools: Array<{ name: string; description: string; inputSchema: unknown; outputSchema?: Record<string, unknown> }>;
  // config 保留原始定义（disabled/error 项的读回）。
  config?: MCPServerConfig;
}

function truncateDirectoryText(text: string, max: number): string {
  if (text.length <= max) return text;
  return max <= 1 ? "" : `${text.slice(0, max - 1).trimEnd()}…`;
}

/** Render a bounded directory of connected MCP servers whose tools are deferred. */
export function renderDeferredMcpDirectory(
  servers: ReadonlyArray<{ name: string; toolCount: number; description?: string; instructions?: string }>,
): string | undefined {
  const listed = servers
    .filter((s) => s.toolCount > 0)
    .sort((a, b) => a.name.localeCompare(b.name));
  if (listed.length === 0) return undefined;

  const intro =
    "以下 MCP 连接器的工具未预加载以节省上下文 token。" +
    "单次或少量调用请先使用 `tool_search` 按关键词加载所需工具；" +
    "需要批量并发、多步串联或过滤大结果时，请使用 `codemode`（沙箱内可通过 `searchTools()` / `describeNamespace()` / `describeTool()` 发现并调用 `tools.<name>(args)`）。";
  const heads = listed.map((s) => `- ${mcpNamespace(s.name)}（${s.toolCount} 个工具）`);
  const omitted = (count: number) =>
    count > 0 ? [`- … 另有 ${count} 个连接器，可通过 tool_search 或 codemode 的 searchTools() 发现`] : [];
  const size = (kept: number) => [intro, ...heads.slice(0, kept), ...omitted(listed.length - kept)].join("\n").length;

  let kept = listed.length;
  while (kept > 0 && size(kept) > MAX_DIRECTORY_CHARS) kept--;
  const perServer =
    kept === 0 ? 0 : Math.min(MAX_SERVER_SUMMARY_CHARS, Math.floor((MAX_DIRECTORY_CHARS - size(kept)) / kept) - 2);

  const lines = listed.slice(0, kept).map((s, idx) => {
    const rawSummary = mcpServerSummary(s.description, s.instructions);
    const summary = perServer > 0 && rawSummary ? truncateDirectoryText(rawSummary, perServer) : "";
    return summary ? `${heads[idx]}：${summary}` : heads[idx]!;
  });
  return [intro, ...lines, ...omitted(listed.length - kept)].join("\n");
}

function isAuthRequiredError(error: unknown): boolean {
  return error instanceof McpOAuthAuthorizationRequiredError || error instanceof McpAuthRequiredError;
}

/** MCPBridge 管理一组 MCP 连接（进程级全局桥接，或 scoped Bot 会话独立实例）。 */
export class MCPBridge {
  private closed = false;
  constructor(private readonly configured?: McpServerConfig[], private readonly namespace = "") {}
  private servers = new Map<string, ConnectedServer>();
  private toolServerLookup: Record<string, string> = {};
  private loading?: Promise<void>;
  private updating = Promise.resolve();

  configPath(): string {
    return join(pilotHome(), pilotDataContainer(), "agent", "mcp.json");
  }

  /** ensure 懒加载（首个 createSession 前调用；幂等）。 */
  async ensure(): Promise<void> {
    if (this.closed) throw new Error("MCP bridge closed");
    this.loading ??= this.load().catch(async (error) => {
      await this.closeClients();
      throw error;
    });
    await this.loading;
  }

  private async load(): Promise<void> {
    if (this.configured !== undefined) {
      // Independent connections, no global file read. Concurrent bounded
      // handshakes keep N servers from multiplying the session startup timeout.
      await Promise.all(this.configured.map(({ name, ...config }) => this.connect(name, config)));
      const failed = [...this.servers.values()].filter((s) => s.status !== "ok");
      if (failed.length) throw new Error(`Assigned MCP unavailable: ${failed.map((s) => s.name).join(", ")}`);
      return;
    }
    const path = this.configPath();
    if (!existsSync(path)) return; // 无配置=无 MCP（常态）
    let cfg: MCPConfig;
    try {
      cfg = JSON.parse(await readFile(path, "utf-8"));
    } catch (err) {
      console.error("[mcp] config parse failed:", err);
      return;
    }
    for (const [name, sc] of Object.entries(cfg.servers ?? {})) {
      if (sc.disabled) {
        this.servers.set(name, { name, status: "disabled", tools: [], config: sc });
        continue;
      }
      await this.connect(name, sc);
    }
  }

  private async connect(name: string, sc: MCPServerConfig, interactive = false): Promise<void> {
    const rawType = (sc.type ?? "stdio") as string;
    if (rawType === "sse") {
      this.servers.set(name, {
        name,
        status: "error",
        error: UNSUPPORTED_SSE_MESSAGE,
        needsAuth: false,
        tools: [],
        config: sc,
      });
      return;
    }
    const transportKind: "stdio" | "http" = rawType === "http" ? "http" : "stdio";
    await startSableSpan()(
      "sable.mcp.connect",
      { server: name, transport: transportKind, scoped: this.configured !== undefined },
      async (span) => {
        const allowAuthorization = interactive && this.configured === undefined;
        let authHandle: PilotMcpAuthHandle | undefined;
        let client: McpClient | undefined;
        // The Host allows 30s for creation. Bound the complete assigned handshake
        // (initialize + listTools) so consecutive per-operation waits cannot exceed it.
        const deadline = this.configured === undefined ? Infinity : Date.now() + 20_000;
        const remainingMs = () => Math.max(1, Math.min(15_000, deadline - Date.now()));
        const runWithTimeout = async <T>(operation: (signal: AbortSignal) => Promise<T>): Promise<T> => {
          const controller = new AbortController();
          let timer: ReturnType<typeof setTimeout> | undefined;
          const timeout = new Promise<never>((_, reject) => {
            timer = setTimeout(() => {
              controller.abort();
              reject(new Error(`MCP connect timeout: ${name}`));
            }, remainingMs());
          });
          try {
            return await Promise.race([operation(controller.signal), timeout]);
          } finally {
            if (timer) clearTimeout(timer);
          }
        };

        const openAndList = async () => {
          const nextClient = new McpClient({
            name: `sable-${name}`,
            version: "0.1.0",
            requestTimeoutMs: remainingMs(),
          });
          client = nextClient;
          const transport = makeTransport(sc, authHandle?.authProvider);
          await runWithTimeout(async () => {
            await nextClient.connect(transport);
          });
          const tools = await runWithTimeout((signal) => nextClient.listTools({ signal }));
          return { nextClient, tools };
        };

        try {
          if (transportKind === "http" && sc.oauth && sc.url) {
            const identity = oauthIdentity(name, sc, this.namespace);
            authHandle = await createPilotMcpAuth(name, identity, sc.url, sc.oauth);
          }
          let result: { nextClient: McpClient; tools: Awaited<ReturnType<McpClient["listTools"]>> };
          try {
            result = await openAndList();
          } catch (error) {
            if (!allowAuthorization || !authHandle || !isAuthRequiredError(error)) {
              throw error;
            }
            await client?.close().catch(() => undefined);
            client = undefined;
            await authHandle.signIn();
            result = await openAndList();
          }
          if (this.closed) {
            await result.nextClient.close().catch(() => undefined);
            await authHandle?.authProvider.settled().catch(() => undefined);
            return;
          }
          const connectedServer: ConnectedServer = {
            name,
            client: result.nextClient,
            authProvider: authHandle?.authProvider,
            status: "ok",
            needsAuth: false,
            instructions: result.nextClient.instructions,
            config: sc,
            tools: result.tools.map((t) => ({
              name: t.name,
              description: t.description ?? "",
              inputSchema: t.inputSchema,
              ...(t.outputSchema && typeof t.outputSchema === "object" && !Array.isArray(t.outputSchema)
                ? { outputSchema: t.outputSchema as Record<string, unknown> }
                : {}),
            })),
          };
          this.servers.set(name, connectedServer);
          span.setAttributes({ tool_count: connectedServer.tools.length, needs_auth: false });
          console.error(`[mcp] ${name}: connected, ${connectedServer.tools.length} tools`);
        } catch (err) {
          await client?.close().catch(() => undefined);
          await authHandle?.authProvider.settled().catch(() => undefined);
          const waitingForAuthorization = isAuthRequiredError(err);
          this.servers.set(name, {
            name,
            status: "error",
            error: waitingForAuthorization ? undefined : err instanceof Error ? err.message : String(err),
            needsAuth: waitingForAuthorization,
            tools: [],
            config: sc,
          });
          span.setAttributes({ tool_count: 0, needs_auth: waitingForAuthorization });
          span.setStatus({
            status: "error",
            error: {
              name: waitingForAuthorization ? "auth_required" : "mcp_connect_error",
              message: waitingForAuthorization ? "authorization required" : (err instanceof Error ? err.message : String(err)).slice(0, 300),
            },
          });
          if (!waitingForAuthorization) {
            console.error(`[mcp] ${name}: connect failed:`, this.configured === undefined ? err : "assigned connection unavailable");
          }
        }
      },
    );
  }

  private async closeClients(): Promise<void> {
    for (const s of this.servers.values()) {
      try {
        await s.authProvider?.settled();
      } catch {
        // Ignore refresh settlement errors during shutdown.
      }
      try {
        await s.client?.close();
      } catch {
        // 关闭失败忽略（进程可能已退）。
      }
    }
    this.servers.clear();
  }

  async close(): Promise<void> {
    this.closed = true;
    await this.loading?.catch(() => undefined);
    await this.closeClients();
  }

  /** Refresh from disk in the background. Concurrent readers share the handshake. */
  reload(): Promise<void> {
    return this.update(async () => {
      if (this.closed) throw new Error("MCP bridge closed");
      const previous = this.loading;
      this.loading = (async () => {
        await previous?.catch(() => undefined);
        await this.closeClients();
        await this.load();
      })();
      await this.loading;
    });
  }

  /** Reconnect or remove only the specified servers (or all configured servers) without disturbing healthy siblings. */
  syncServers(names?: string[]): Promise<void> {
    return this.update(async () => {
      if (this.closed) throw new Error("MCP bridge closed");
      await this.ensure();
      if (this.configured !== undefined) {
        return;
      }
      const path = this.configPath();
      let cfg: MCPConfig = { servers: {} };
      if (existsSync(path)) {
        try {
          cfg = JSON.parse(await readFile(path, "utf-8"));
        } catch (err) {
          console.error("[mcp] config parse failed:", err);
          return;
        }
      }
      const configured = cfg.servers ?? {};
      const targets = names && names.length > 0
        ? [...new Set(names)]
        : [...new Set([...this.servers.keys(), ...Object.keys(configured)])];
      for (const name of targets) {
        const prev = this.servers.get(name);
        if (prev) {
          await prev.authProvider?.settled().catch(() => undefined);
          await prev.client?.close().catch(() => undefined);
        }
        const nextCfg = configured[name];
        if (!nextCfg) {
          this.servers.delete(name);
          continue;
        }
        if (nextCfg.disabled) {
          this.servers.set(name, { name, status: "disabled", tools: [], config: nextCfg });
          continue;
        }
        await this.connect(name, nextCfg);
      }
    });
  }

  /** Only the selected connector can initiate browser authorization. */
  connectServer(name: string, options?: { force?: boolean }): Promise<void> {
    return this.update(async () => {
      await this.ensure();
      const server = this.servers.get(name);
      if (!server?.config || server.config.disabled) throw new Error("连接器不存在或已停用");
      if (server.status === "ok" && !options?.force) return;
      await server.authProvider?.settled().catch(() => undefined);
      await server.client?.close().catch(() => undefined);
      await this.connect(name, server.config, true);
    });
  }

  private update(operation: () => Promise<void>): Promise<void> {
    const next = this.updating.then(operation);
    this.updating = next.catch(() => undefined);
    return next;
  }

  /** list 状态快照（listMCPServers RPC 用）。 */
  list(): McpServerInfo[] {
    return [...this.servers.values()].map((s) => ({
      name: s.name,
      status: s.status,
      error: s.error,
      needsAuth: s.needsAuth,
      tools: s.tools.map((t) => ({ name: t.name, description: t.description })),
      config: s.config
        ? {
            description: s.config.description,
            type: s.config.type,
            command: s.config.command,
            url: s.config.url,
            args: s.config.args,
            env: s.config.env,
            headers: s.config.headers,
            cwd: s.config.cwd,
            oauth: s.config.oauth,
            disabled: s.config.disabled,
          }
        : undefined,
    }));
  }

  private connectedServers(): ConnectedServer[] {
    return [...this.servers.values()].filter((s) => s.status === "ok" && Boolean(s.client));
  }

  private isDeferred(deferThreshold = MCP_DEFER_THRESHOLD): boolean {
    const totalTools = this.connectedServers().reduce((sum, s) => sum + s.tools.length, 0);
    return totalTools > deferThreshold;
  }

  /** deferredDirectory 返回延迟加载 MCP 连接器的紧凑目录（仅当工具数超过阈值时非空）。 */
  deferredDirectory(options?: { deferThreshold?: number }): string | undefined {
    const threshold = options?.deferThreshold ?? MCP_DEFER_THRESHOLD;
    if (!this.isDeferred(threshold)) return undefined;
    return renderDeferredMcpDirectory(
      this.connectedServers().map((s) => ({
        name: s.name,
        toolCount: s.tools.length,
        description: s.config?.description,
        instructions: s.instructions,
      })),
    );
  }

  /** asCustomTools 把 MCP 工具包装为 Pi SDK ToolDefinition（纯 PascalCase 命名）。 */
  asCustomTools(options?: { deferThreshold?: number }): any[] {
    const out: any[] = [];
    const taken = new Set<string>();
    const lookup: Record<string, string> = {};
    const deferred = this.isDeferred(options?.deferThreshold ?? MCP_DEFER_THRESHOLD);
    for (const s of this.connectedServers()) {
      const nsName = mcpNamespace(s.name);
      const summary = mcpServerSummary(s.config?.description, s.instructions);
      const namespace = {
        name: nsName,
        ...(nsName !== s.name ? { aliases: [s.name] } : {}),
        ...(summary ? { description: summary } : {}),
        ...(s.instructions ? { instructions: s.instructions } : {}),
      };
      for (const t of s.tools) {
        const fullName = createPascalMcpToolName(s.name, t.name, (candidate) => taken.has(candidate));
        taken.add(fullName);
        lookup[fullName] = s.name;
        out.push(buildTool(s, t, fullName, deferred ? "deferred" : "direct", namespace));
      }
    }
    this.toolServerLookup = lookup;
    return out;
  }

  /** toolServers 返回最近一次暴露的 PascalCase MCP 工具名到所属 server 名的映射。 */
  toolServers(): Record<string, string> {
    return { ...this.toolServerLookup };
  }
}

/** buildTool 单工具包装：使用纯 PascalCase 命名、schema 规范化与结果转换。 */
function buildTool(
  server: ConnectedServer,
  tool: { name: string; description: string; inputSchema: unknown; outputSchema?: Record<string, unknown> },
  fullName: string,
  exposure: "direct" | "deferred",
  namespace: { name: string; aliases?: string[]; description?: string; instructions?: string },
): any {
  const rawSchema: Record<string, unknown> =
    tool.inputSchema && typeof tool.inputSchema === "object" && !Array.isArray(tool.inputSchema)
      ? (tool.inputSchema as Record<string, unknown>)
      : { type: "object", properties: {} };
  const parameters = normalizeMcpInputSchema(rawSchema);
  return {
    name: fullName,
    label: `${server.name}/${tool.name}`,
    description: `[MCP:${server.name}] ${tool.description || tool.name}`,
    parameters,
    ...(tool.outputSchema ? { outputSchema: tool.outputSchema } : {}),
    exposure,
    namespace,
    async execute(_toolCallId: string, params: unknown, signal?: AbortSignal) {
      return startSableSpan()(
        "sable.mcp.tool_call",
        { server: server.name, tool: tool.name },
        async (span) => {
          try {
            const res = await server.client!.callTool(tool.name, (params ?? {}) as Record<string, unknown>, { signal });
            const llmContent = toLlmContent(res);
            const limited = await limitMcpContent(llmContent);
            const isError = res.isError === true;
            span.setAttributes({ is_error: isError });
            if (isError) {
              const text = limited.content
                .filter((c): c is { type: "text"; text: string } => c.type === "text")
                .map((c) => c.text)
                .join("\n");
              throw new Error(text || "MCP server reported an error");
            }
            return {
              content: limited.content,
              details: res.structuredContent !== undefined ? { structuredContent: res.structuredContent } : {},
              ...(res.structuredContent !== undefined ? { structuredContent: res.structuredContent } : {}),
            };
          } catch (err) {
            if (isAuthRequiredError(err)) {
              server.status = "error";
              server.needsAuth = true;
              server.tools = [];
            }
            span.setAttributes({ is_error: true });
            span.setStatus({
              status: "error",
              error: {
                name: err instanceof Error ? err.name : "mcp_call_error",
                message: (err instanceof Error ? err.message : String(err)).slice(0, 300),
              },
            });
            throw new Error(`MCP call failed: ${err instanceof Error ? err.message : String(err)}`);
          }
        },
      );
    },
  };
}

/** bridge 是进程单例。 */
export const bridge = new MCPBridge();
