// MCP 桥接（R-M3.2）：读 <数据目录>/agent/mcp.json（~/.sable 等，见 pilotDataContainer） 的 stdio server 配置，
// 经 @modelcontextprotocol/sdk 连接，把 server 工具包装为 Pi SDK 的
// customTools（defineTool 语义）。失败降级（server 标 error，不阻塞
// 会话创建）。
import { Client } from "@modelcontextprotocol/sdk/client/index.js";
import { UnauthorizedError, type OAuthClientProvider } from "@modelcontextprotocol/sdk/client/auth.js";
import { SSEClientTransport } from "@modelcontextprotocol/sdk/client/sse.js";
import { StreamableHTTPClientTransport } from "@modelcontextprotocol/sdk/client/streamableHttp.js";
import { StdioClientTransport } from "@modelcontextprotocol/sdk/client/stdio.js";
import type { Transport } from "@modelcontextprotocol/sdk/shared/transport.js";
import { readFile } from "node:fs/promises";
import { oauthIdentity } from "./mcp-config";
import { existsSync } from "node:fs";
import { pilotDataContainer, pilotHome } from "./home";
import { join } from "node:path";
// TypeBox 经 pi-ai 重导出（SDK 的 parameters 用它）。
import { Type } from "typebox";
import { createPilotOAuthProvider, OAuthInteractionRequiredError, type PilotOAuthProvider } from "./mcp-oauth";
import type { McpServerConfig, McpServerInfo } from "./protocol";

/** server 配置（type 缺省等价 stdio；PP-10 增加 http/sse/OAuth 元数据）。 */
export type MCPServerConfig = Omit<McpServerConfig, "name">;

interface MCPConfig {
  servers: Record<string, MCPServerConfig>;
}

/** 根据配置选择 MCP 传输。缺省 type 保持旧 stdio 语义。 */
export function makeTransport(sc: MCPServerConfig, authProvider?: OAuthClientProvider): Transport {
  const type = sc.type ?? "stdio";
  if (type === "stdio") {
    if (!sc.command) throw new Error("stdio MCP server requires command");
    return new StdioClientTransport({
      command: sc.command,
      args: sc.args ?? [],
      cwd: sc.cwd,
      // The transport inherits the SDK platform allowlist (HOME/PATH/etc.).
      env: sc.env,
    });
  }
  if (type !== "http" && type !== "sse") throw new Error(`unsupported MCP transport: ${type}`);
  if (!sc.url) throw new Error(`${type} MCP server requires url`);
  const url = new URL(sc.url);
  if (type === "http") {
    return new StreamableHTTPClientTransport(url, { authProvider, requestInit: sc.headers ? { headers: sc.headers } : undefined });
  }
  return new SSEClientTransport(url, { authProvider, requestInit: sc.headers ? { headers: sc.headers } : undefined });
}

/** 一个已连接的 MCP server。 */
interface ConnectedServer {
  name: string;
  client?: Client;
  status: McpServerInfo["status"];
  error?: string;
  needsAuth?: boolean;
  tools: Array<{ name: string; description: string; inputSchema: unknown }>;
  // config 保留原始定义（disabled 项的读回，R-M3.4）。
  config?: MCPServerConfig;
}

/** mcpState 是 sidecar 进程内的单例桥接状态。 */
export class MCPBridge {
  private closed = false;
  constructor(private readonly configured?: McpServerConfig[], private readonly namespace = "") {}
  private servers = new Map<string, ConnectedServer>();
  private loading?: Promise<void>;
  private updating = Promise.resolve();

  configPath(): string {
    return join(pilotHome(), pilotDataContainer(), "agent", "mcp.json");
  }

  /** ensure 懒加载（首个 createSession 前调用；幂等）。 */
  async ensure(): Promise<void> {
    if (this.closed) throw new Error("MCP bridge closed");
    this.loading ??= this.load().catch(async error => {
      await this.closeClients();
      throw error;
    });
    await this.loading;
  }

  private async load(): Promise<void> {
    if (this.configured !== undefined) {
      // Independent connections, no global file read. Concurrent bounded
      // handshakes keep N servers from multiplying the session startup timeout.
      await Promise.all(this.configured.map(({name, ...config}) => this.connect(name, config)));
      const failed = [...this.servers.values()].filter(s => s.status !== "ok");
      if (failed.length) throw new Error(`Assigned MCP unavailable: ${failed.map(s => s.name).join(", ")}`);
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
        // disabled 项不连接但入表（配置读回/启停切换用）。
        this.servers.set(name, { name, status: "disabled", tools: [], config: sc });
        continue;
      }
      await this.connect(name, sc);
    }
  }

  private async connect(name: string, sc: MCPServerConfig, interactive = false): Promise<void> {
    const type = sc.type ?? "stdio";
    let oauthProvider: PilotOAuthProvider | undefined;
    let needsAuth = false;
    let allowAuthorization = interactive && this.configured === undefined;
    let client = new Client({ name: `sable-${name}`, version: "0.1.0" }, {});
    let transport: Transport | undefined;
    // The Host allows 30s for creation. Bound the complete assigned handshake
    // (initialize + listTools) so consecutive per-operation waits cannot exceed it.
    const deadline = this.configured === undefined ? Infinity : Date.now() + 20_000;
    // 连接超时：命令不存在、URL 不可达或 server 挂死不能拖垮会话创建。
    const runWithTimeout = async <T>(operation: Promise<T>): Promise<T> => {
      let timer: ReturnType<typeof setTimeout> | undefined;
      const timeout = new Promise<never>((_, reject) => {
        timer = setTimeout(() => reject(new Error(`MCP connect timeout: ${name}`)), Math.max(1, Math.min(15_000, deadline - Date.now())));
      });
      try {
        return await Promise.race([operation, timeout]);
      } finally {
        if (timer) clearTimeout(timer);
      }
    };
    try {
      if (type !== "stdio" && sc.oauth && sc.url) {
        const identity = oauthIdentity(name, sc, this.namespace);
        oauthProvider = createPilotOAuthProvider(identity, sc.url, sc.oauth, {
          allowAuthorization: () => allowAuthorization,
        });
        // Port 0 is allocated asynchronously by node. Wait before the SDK reads
        // redirectUrl, otherwise the authorization server would redirect to port 0.
        await oauthProvider.ready;
      }
      transport = makeTransport(sc, oauthProvider);
      const reconnectAfterOAuth = async (error: unknown): Promise<void> => {
        const authTransport = transport as Transport & { finishAuth?: (code: string) => Promise<void> };
        if (!allowAuthorization || !(error instanceof UnauthorizedError) || !oauthProvider || !transport || typeof authTransport.finishAuth !== "function") {
          throw error;
        }
        needsAuth = true;
        // SDK auth() has opened the browser and returned UnauthorizedError.
        // Wait for the one-shot local callback, exchange the code, then use a
        // fresh transport/client as required by the MCP OAuth flow.
        const code = await oauthProvider.waitForCallback();
        await authTransport.finishAuth(code);
        await client.close().catch(() => undefined);
        client = new Client({ name: `sable-${name}`, version: "0.1.0" }, {});
        transport = makeTransport(sc, oauthProvider);
        await runWithTimeout(client.connect(transport));
      };
      try {
        await runWithTimeout(client.connect(transport));
      } catch (error) {
        await reconnectAfterOAuth(error);
      }
      let res;
      try {
        res = await runWithTimeout(client.listTools());
      } catch (error) {
        await reconnectAfterOAuth(error);
        res = await runWithTimeout(client.listTools());
      }
      allowAuthorization = false;
      await oauthProvider?.closeCallbackServer();
      const connectedServer: ConnectedServer = {
        name,
        client,
        status: "ok",
        needsAuth: false,
        config: sc,
        tools: (res.tools ?? []).map((t) => ({
          name: t.name,
          description: t.description ?? "",
          inputSchema: t.inputSchema,
        })),
      };
      if (this.closed) { await client.close(); return; }
      this.servers.set(name, connectedServer);
      console.error(`[mcp] ${name}: connected, ${res.tools?.length ?? 0} tools`);
    } catch (err) {
      allowAuthorization = false;
      await oauthProvider?.closeCallbackServer().catch(() => undefined);
      await client.close().catch(() => undefined);
      const waitingForAuthorization = err instanceof OAuthInteractionRequiredError;
      this.servers.set(name, {
        name,
        client,
        status: "error",
        error: waitingForAuthorization ? undefined : err instanceof Error ? err.message : String(err),
        needsAuth: needsAuth || waitingForAuthorization,
        tools: [],
        config: sc,
      });
      if (!waitingForAuthorization) {
        console.error(`[mcp] ${name}: connect failed:`, this.configured === undefined ? err : "assigned connection unavailable");
      }
    }
  }

  private async closeClients(): Promise<void> {
    for (const s of this.servers.values()) {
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

  /** Only the selected connector can initiate browser authorization. */
  connectServer(name: string): Promise<void> {
    return this.update(async () => {
      await this.ensure();
      const server = this.servers.get(name);
      if (!server?.config || server.config.disabled) throw new Error("连接器不存在或已停用");
      if (server.status === "ok") return;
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

  /** asCustomTools 把 MCP 工具包装为 Pi SDK ToolDefinition。 */
  asCustomTools(): any[] {
    const out: any[] = [];
    for (const s of this.servers.values()) {
      if (s.status !== "ok" || !s.client) continue;
      for (const t of s.tools) {
        out.push(buildTool(s, t));
      }
    }
    return out;
  }
}

/** buildTool 单工具包装：mcp_<server>_<tool> 命名，JSON Schema 经
 * Type.Unsafe 透传，execute 转发 callTool。 */
function buildTool(server: ConnectedServer, tool: { name: string; description: string; inputSchema: unknown }): any {
  const fullName = `mcp_${server.name}_${tool.name}`;
  // MCP inputSchema 是 JSON Schema 对象（type: object 形）；Type.Unsafe
  // 原样包入（SDK 侧按 schema 校验/透传）。
  const schema =
    tool.inputSchema && typeof tool.inputSchema === "object"
      ? Type.Unsafe(tool.inputSchema)
      : Type.Unsafe({ type: "object", properties: {} });
  return {
    name: fullName,
    label: `${server.name}/${tool.name}`,
    description: `[MCP:${server.name}] ${tool.description || tool.name}`,
    parameters: schema,
    async execute(_toolCallId: string, params: unknown) {
      try {
        const res = await server.client!.callTool({ name: tool.name, arguments: params as Record<string, unknown> });
        // AgentToolResult 的文本内容从 MCP result 提取。
        const content = (res.content as Array<{ type: string; text?: string }> | undefined)
          ?.filter((c) => c.type === "text")
          .map((c) => c.text ?? "")
          .join("\n");
        // Keep MCP failures on the error path so the SDK transcript and the
        // desktop tool card both record isError=true.
        if (res.isError) throw new Error(content || "MCP server reported an error");
        return { content: content ? [{ type: "text", text: content }] : [] };
      } catch (err) {
        if (err instanceof OAuthInteractionRequiredError) {
          server.status = "error";
          server.needsAuth = true;
          server.tools = [];
        }
        throw new Error(`MCP call failed: ${err instanceof Error ? err.message : String(err)}`);
      }
    },
  };
}

/** bridge 是进程单例。 */
export const bridge = new MCPBridge();
