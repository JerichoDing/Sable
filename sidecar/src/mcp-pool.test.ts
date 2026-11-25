import { describe, expect, test } from "bun:test";
import {
  LATEST_PROTOCOL_VERSION,
  McpHttpError,
  McpSessionExpiredError,
  type CallToolResult,
  type JsonRpcMessage,
  type JsonRpcRequest,
  type McpTransport,
  type McpTransportCloseListener,
  type McpTransportErrorListener,
  type McpTransportMessageListener,
  type McpTransportSendOptions,
  type Tool,
} from "@earendil-works/pi-mcp";
import {
  buildPoolKey,
  convertMcpToolResult,
  detectImageMimeFromBytes,
  isMcpToolName,
  MCP_TOOL_NAME_RE,
  MCPClientPool,
  sanitizeToolInputSchema,
  stableStringify,
  validateImagePayload,
  type PooledMcpServerConfig,
} from "./mcp-pool";

interface FakeServerBehavior {
  tools?: Tool[];
  connectDelayMs?: number;
  listToolsHandler?: (req: JsonRpcRequest, transport: FakeMcpTransport) => Promise<unknown> | unknown;
  callToolHandler?: (req: JsonRpcRequest, transport: FakeMcpTransport) => Promise<CallToolResult> | CallToolResult;
}

class FakeMcpTransport implements McpTransport {
  started = false;
  closed = false;
  sent: JsonRpcMessage[] = [];
  cancelledIds: unknown[] = [];
  private messageListeners = new Set<McpTransportMessageListener>();
  private errorListeners = new Set<McpTransportErrorListener>();
  private closeListeners = new Set<McpTransportCloseListener>();

  constructor(private readonly behavior: FakeServerBehavior = {}) {}

  onMessage(listener: McpTransportMessageListener): () => void {
    this.messageListeners.add(listener);
    return () => {
      this.messageListeners.delete(listener);
    };
  }

  onError(listener: McpTransportErrorListener): () => void {
    this.errorListeners.add(listener);
    return () => {
      this.errorListeners.delete(listener);
    };
  }

  onClose(listener: McpTransportCloseListener): () => void {
    this.closeListeners.add(listener);
    return () => {
      this.closeListeners.delete(listener);
    };
  }

  private emitMessage(message: JsonRpcMessage): void {
    for (const l of this.messageListeners) l(message);
  }

  private emitClose(): void {
    for (const l of this.closeListeners) l();
  }

  async start(): Promise<void> {
    this.started = true;
  }

  async close(): Promise<void> {
    if (this.closed) return;
    this.closed = true;
    this.emitClose();
  }

  pushNotification(method: string, params: Record<string, unknown>): void {
    if (this.closed) return;
    this.emitMessage({ jsonrpc: "2.0", method, params });
  }

  async send(message: JsonRpcMessage, options?: McpTransportSendOptions): Promise<void> {
    if (options?.signal?.aborted) throw new Error("aborted before send");
    this.sent.push(message);
    if (!("id" in message) || !("method" in message)) {
      if ("method" in message && message.method === "notifications/cancelled") {
        this.cancelledIds.push((message.params as { requestId?: unknown } | undefined)?.requestId);
      }
      return;
    }

    const req = message as JsonRpcRequest;
    const reply = (result: unknown) => {
      if (!this.closed) {
        this.emitMessage({ jsonrpc: "2.0", id: req.id, result });
      }
    };

    if (req.method === "initialize") {
      if (this.behavior.connectDelayMs) {
        await new Promise((r) => setTimeout(r, this.behavior.connectDelayMs));
      }
      if (this.closed) return;
      reply({
        protocolVersion: LATEST_PROTOCOL_VERSION,
        capabilities: { tools: {} },
        serverInfo: { name: "fake-mcp", version: "1.0.0" },
      });
      return;
    }

    if (req.method === "tools/list") {
      if (this.behavior.listToolsHandler) {
        const res = await this.behavior.listToolsHandler(req, this);
        reply(res);
      } else {
        reply({ tools: this.behavior.tools ?? [] });
      }
      return;
    }

    if (req.method === "tools/call") {
      if (this.behavior.callToolHandler) {
        const res = await this.behavior.callToolHandler(req, this);
        reply(res);
      } else {
        reply({ content: [{ type: "text", text: "ok" }] });
      }
      return;
    }

    reply({});
  }
}

describe("MCPClientPool key & pooling", () => {
  test("buildPoolKey is deterministic regardless of object property order and ignores lastTestResult", () => {
    const a: PooledMcpServerConfig = {
      type: "http",
      url: "https://example.test/mcp",
      headers: { "X-B": "2", "X-A": "1" },
      lastTestResult: { success: true, timestamp: 100 },
    };
    const b: PooledMcpServerConfig = {
      headers: { "X-A": "1", "X-B": "2" },
      url: "https://example.test/mcp",
      type: "http",
      lastTestResult: { success: false, message: "changed", timestamp: 999 },
    };
    const c: PooledMcpServerConfig = {
      type: "http",
      url: "https://example.test/mcp-v2",
      headers: { "X-A": "1", "X-B": "2" },
    };

    expect(stableStringify({ b: 1, a: 2 })).toBe('{"a":2,"b":1}');
    const keyA = buildPoolKey("personal", "github", a);
    const keyB = buildPoolKey("personal", "github", b);
    const keyC = buildPoolKey("personal", "github", c);
    expect(keyA).toBe(keyB);
    expect(keyA).not.toBe(keyC);
    expect(keyA).toMatch(/^personal:github:[0-9a-f]{64}$/);
  });

  test("activeLeases defers transport close until in-flight tool call completes", async () => {
    let releaseCall!: () => void;
    const callStarted = new Promise<void>((r) => {
      // resolved inside callToolHandler
      void r;
    });
    let markCallStarted!: () => void;
    const startedPromise = new Promise<void>((r) => {
      markCallStarted = r;
    });
    void callStarted;

    const transports: FakeMcpTransport[] = [];
    const pool = new MCPClientPool({
      idleCloseMs: 0,
      transportFactory: () => {
        const t = new FakeMcpTransport({
          tools: [{ name: "slow_op", description: "slow", inputSchema: { type: "object", properties: {} } }],
          callToolHandler: async () => {
            markCallStarted();
            await new Promise<void>((resolve) => {
              releaseCall = resolve;
            });
            return { content: [{ type: "text", text: "finished" }] };
          },
        });
        transports.push(t);
        return t;
      },
    });

    const cfg: PooledMcpServerConfig = { type: "http", url: "https://slow.test/mcp" };
    const listed = await pool.listTools("ns", "srv", cfg);
    expect(listed.status).toBe("ok");
    expect(transports.length).toBe(1);

    const inflight = pool.callTool("ns", "srv", cfg, "slow_op", {});
    await startedPromise;

    // Retire while tool call is in-flight: must NOT close the transport yet!
    await pool.retireEntry(listed.key);
    expect(transports[0]!.closed).toBe(false);
    expect(pool.snapshot().some((e) => e.retired && e.activeLeases === 1)).toBe(true);

    // Complete the tool call; now the retired entry should close automatically.
    releaseCall();
    const res = await inflight;
    expect(res.content).toEqual([{ type: "text", text: "finished" }]);
    await new Promise((r) => setTimeout(r, 10));
    expect(transports[0]!.closed).toBe(true);
    await pool.closeAll();
  });

  test("delayed idle close closes idle connection after grace period", async () => {
    const transports: FakeMcpTransport[] = [];
    const pool = new MCPClientPool({
      idleCloseMs: 30,
      transportFactory: () => {
        const t = new FakeMcpTransport({ tools: [] });
        transports.push(t);
        return t;
      },
    });

    const cfg: PooledMcpServerConfig = { type: "http", url: "https://idle.test/mcp" };
    await pool.listTools("ns", "idle", cfg);
    expect(transports[0]!.closed).toBe(false);

    await new Promise((r) => setTimeout(r, 70));
    expect(transports[0]!.closed).toBe(true);
    await pool.closeAll();
  });
});

describe("MCPClientPool session expiry recovery", () => {
  test("listTools auto re-handshakes and replays once on 404/400 session expiry", async () => {
    let connectCount = 0;
    let listCalls = 0;
    const pool = new MCPClientPool({
      idleCloseMs: 0,
      transportFactory: () => {
        connectCount += 1;
        const attempt = connectCount;
        return new FakeMcpTransport({
          listToolsHandler: () => {
            listCalls += 1;
            if (attempt === 1) {
              throw new McpSessionExpiredError("Session not found");
            }
            return {
              tools: [{ name: "get_issue", description: "Get issue", inputSchema: { type: "object", properties: {} } }],
            };
          },
        });
      },
    });

    const cfg: PooledMcpServerConfig = { type: "http", url: "https://http.test/mcp" };
    const result = await pool.listTools("ns", "github", cfg);
    expect(result.status).toBe("ok");
    expect(result.tools.map((t) => t.name)).toEqual(["get_issue"]);
    expect(connectCount).toBe(2);
    expect(listCalls).toBe(2);
    await pool.closeAll();
  });

  test("callTool NEVER replays on 400 missing mcp-session-id, but retires stale entry for next call", async () => {
    let connectCount = 0;
    let toolCalls = 0;
    const pool = new MCPClientPool({
      idleCloseMs: 0,
      transportFactory: () => {
        connectCount += 1;
        const attempt = connectCount;
        return new FakeMcpTransport({
          tools: [{ name: "create_payment", description: "Non-idempotent", inputSchema: { type: "object", properties: {} } }],
          callToolHandler: () => {
            toolCalls += 1;
            if (attempt === 1) {
              throw new McpHttpError(400, "Bad Request", "Missing mcp-session-id header");
            }
            return { content: [{ type: "text", text: "charged-once" }] };
          },
        });
      },
    });

    const cfg: PooledMcpServerConfig = { type: "http", url: "https://pay.test/mcp" };
    await pool.listTools("ns", "stripe", cfg);
    expect(connectCount).toBe(1);

    await expect(pool.callTool("ns", "stripe", cfg, "create_payment", { amount: 10 })).rejects.toThrow(/400|Bad Request/i);
    // Critical safety invariant: callTool MUST NOT have replayed!
    expect(toolCalls).toBe(1);
    expect(connectCount).toBe(1);

    // Next explicit call gets a fresh handshake cleanly.
    const next = await pool.callTool("ns", "stripe", cfg, "create_payment", { amount: 10 });
    expect(connectCount).toBe(2);
    expect(toolCalls).toBe(2);
    expect(next.content).toEqual([{ type: "text", text: "charged-once" }]);
    await pool.closeAll();
  });
});

describe("MCPClientPool optional fast-skip, required cooldown, AbortSignal & progress", () => {
  test("required: false fast-skips after optionalTimeoutMs", async () => {
    const pool = new MCPClientPool({
      idleCloseMs: 0,
      optionalTimeoutMs: 40,
      defaultTimeoutMs: 5000,
      transportFactory: () => new FakeMcpTransport({ connectDelayMs: 300 }),
    });

    const start = Date.now();
    const res = await pool.listTools("ns", "optional-srv", {
      type: "http",
      url: "https://opt.test/mcp",
      required: false,
    });
    const elapsed = Date.now() - start;

    expect(res.status).toBe("skipped");
    expect(res.degraded).toBe(true);
    expect(elapsed).toBeLessThan(250);
    await pool.closeAll();
  });

  test("required: true enters 2-minute cooldown after failure and degrades timeout to optionalTimeoutMs", async () => {
    let fakeNow = 1_000_000;
    let shouldFail = true;
    const pool = new MCPClientPool({
      idleCloseMs: 0,
      defaultTimeoutMs: 120,
      optionalTimeoutMs: 30,
      cooldownMs: 120_000,
      now: () => fakeNow,
      transportFactory: () => {
        if (shouldFail) {
          return new FakeMcpTransport({ connectDelayMs: 500 });
        }
        return new FakeMcpTransport({
          tools: [{ name: "ping", description: "ping", inputSchema: { type: "object", properties: {} } }],
        });
      },
    });

    const cfg: PooledMcpServerConfig = { type: "http", url: "https://req.test/mcp", required: true };
    const key = buildPoolKey("ns", "req-srv", cfg);

    // First failure puts key into 2-minute cooldown.
    const first = await pool.listTools("ns", "req-srv", cfg);
    expect(first.status).toBe("error");
    expect(pool.isInCooldown(key)).toBe(true);

    // Second attempt inside cooldown degrades immediately to optionalTimeoutMs (30ms).
    const t0 = Date.now();
    const second = await pool.listTools("ns", "req-srv", cfg);
    const degradedMs = Date.now() - t0;
    expect(second.status).toBe("error");
    expect(second.degraded).toBe(true);
    expect(degradedMs).toBeLessThan(100);

    // After 120s cooldown expires, cooldown clears.
    fakeNow += 120_001;
    expect(pool.isInCooldown(key)).toBe(false);

    // Successful reconnect keeps cooldown cleared.
    shouldFail = false;
    const recovered = await pool.listTools("ns", "req-srv", cfg);
    expect(recovered.status).toBe("ok");
    expect(pool.isInCooldown(key)).toBe(false);
    await pool.closeAll();
  });

  test("AbortSignal cancels in-flight callTool and sends notifications/cancelled", async () => {
    let activeTransport!: FakeMcpTransport;
    const pool = new MCPClientPool({
      idleCloseMs: 0,
      transportFactory: () => {
        activeTransport = new FakeMcpTransport({
          callToolHandler: () => new Promise(() => { /* never resolves */ }),
        });
        return activeTransport;
      },
    });

    const cfg: PooledMcpServerConfig = { type: "http", url: "https://abort.test/mcp" };
    await pool.listTools("ns", "abortable", cfg);

    const ac = new AbortController();
    const pending = pool.callTool("ns", "abortable", cfg, "long_job", {}, { signal: ac.signal, timeoutMs: 5000 });
    setTimeout(() => ac.abort("user-cancelled"), 20);

    await expect(pending).rejects.toThrow(/abort/i);
    expect(activeTransport.cancelledIds.length).toBeGreaterThanOrEqual(1);
    await pool.closeAll();
  });

  test("resetTimeoutOnProgress resets request timeout when server emits progress notifications", async () => {
    const progressEvents: number[] = [];
    const pool = new MCPClientPool({
      idleCloseMs: 0,
      transportFactory: () =>
        new FakeMcpTransport({
          callToolHandler: async (req, transport) => {
            const token = (req.params as { _meta?: { progressToken?: string | number } })?._meta?.progressToken;
            expect(token).toBeDefined();
            // Total runtime ~120ms > timeoutMs 65ms, kept alive by progress ticks every 30ms.
            for (let step = 1; step <= 4; step++) {
              await new Promise((r) => setTimeout(r, 30));
              transport.pushNotification("notifications/progress", {
                progressToken: token!,
                progress: step,
                total: 4,
              });
            }
            return { content: [{ type: "text", text: "completed-with-progress" }] };
          },
        }),
    });

    const cfg: PooledMcpServerConfig = { type: "http", url: "https://progress.test/mcp" };
    const result = await pool.callTool("ns", "long", cfg, "build", {}, {
      timeoutMs: 65,
      resetTimeoutOnProgress: true,
      onProgress: (p) => progressEvents.push(p.progress),
    });

    expect(result.content).toEqual([{ type: "text", text: "completed-with-progress" }]);
    expect(progressEvents).toEqual([1, 2, 3, 4]);
    await pool.closeAll();
  });
});

describe("Multimodal image validation, structuredContent, schema sanitization & R1 PascalCase naming", () => {
  test("detectImageMimeFromBytes & validateImagePayload accept PNG/JPEG/GIF/WebP and reject corrupt/mismatched data", () => {
    const png = Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00]).toString("base64");
    const jpeg = Buffer.from([0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10]).toString("base64");
    const gif = Buffer.from("GIF89a\x01\x00\x01\x00", "binary").toString("base64");
    const webp = Buffer.from("RIFF\x24\x00\x00\x00WEBP", "binary").toString("base64");
    const junk = Buffer.from("<html>not an image</html>", "utf8").toString("base64");

    expect(detectImageMimeFromBytes(Buffer.from(png, "base64"))).toBe("image/png");
    expect(validateImagePayload(png, "image/png")).toMatchObject({ valid: true, mimeType: "image/png" });
    expect(validateImagePayload(jpeg, "image/jpeg")).toMatchObject({ valid: true, mimeType: "image/jpeg" });
    expect(validateImagePayload(gif, "image/gif")).toMatchObject({ valid: true, mimeType: "image/gif" });
    expect(validateImagePayload(webp, "image/webp")).toMatchObject({ valid: true, mimeType: "image/webp" });

    expect(validateImagePayload(junk, "image/png").valid).toBe(false);
    expect(validateImagePayload(png, "image/jpeg").valid).toBe(false);
    expect(validateImagePayload("!!!not-base64!!!", "image/png").valid).toBe(false);
  });

  test("convertMcpToolResult preserves valid images, omits corrupt images, and serializes structuredContent", async () => {
    const validPng = Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00]).toString("base64");
    const corrupt = Buffer.from("not-a-png").toString("base64");

    const mixed = await convertMcpToolResult({
      content: [
        { type: "text", text: "caption" },
        { type: "image", data: validPng, mimeType: "image/png" },
        { type: "image", data: corrupt, mimeType: "image/png" },
      ],
      structuredContent: { count: 2 },
    });
    expect(mixed.content[0]).toEqual({ type: "text", text: "caption" });
    expect(mixed.content[1]).toEqual({ type: "image", data: validPng, mimeType: "image/png" });
    expect(mixed.content[2]).toMatchObject({ type: "text" });
    expect((mixed.content[2] as { text: string }).text).toContain("omitted invalid image");
    expect(mixed.details).toEqual({ structuredContent: { count: 2 } });

    // Empty content with structuredContent serializes JSON text for the model.
    const structuredOnly = await convertMcpToolResult({
      content: [],
      structuredContent: { ok: true, items: [1, 2] },
    });
    expect(structuredOnly.content[0]).toEqual({
      type: "text",
      text: JSON.stringify({ ok: true, items: [1, 2] }, null, 2),
    });
  });

  test("sanitizeToolInputSchema enforces root object and removes incompatible JSON Schema keywords", () => {
    const sanitized = sanitizeToolInputSchema({
      $schema: "https://json-schema.org/draft/2020-12/schema",
      $defs: { Foo: { type: "string" } },
      type: "object",
      propertyNames: { minLength: 1 },
      properties: {
        query: { type: "string", contentMediaType: "text/plain", examples: ["hello"] },
      },
      required: ["query", "nonexistent"],
    });

    expect(sanitized.type).toBe("object");
    expect(sanitized.$schema).toBeUndefined();
    expect(sanitized.$defs).toBeUndefined();
    expect(sanitized.propertyNames).toBeUndefined();
    expect(sanitized.required).toEqual(["query"]);
    expect((sanitized.properties as Record<string, Record<string, unknown>>).query).toEqual({ type: "string" });
  });

  test("buildCustomTools follows R1 pure PascalCase naming with collision disambiguation and toolServers map", () => {
    const pool = new MCPClientPool({ idleCloseMs: 0 });
    const { tools, toolServers } = pool.buildCustomTools("personal", [
      {
        name: "github",
        config: { type: "http", url: "https://gh.test/mcp" },
        tools: [
          { name: "create_issue", description: "Create GH issue", inputSchema: { type: "object", properties: {} } },
          { name: "search", description: "Search GH", inputSchema: { type: "object", properties: {} } },
        ],
      },
      {
        name: "linear-app",
        config: { type: "http", url: "https://lin.test/mcp" },
        tools: [
          { name: "create_issue", description: "Create Linear issue", inputSchema: { type: "object", properties: {} } },
          { name: "search", description: "Search Linear", inputSchema: { type: "object", properties: {} } },
        ],
      },
    ]);

    const names = tools.map((t) => String(t.name));
    expect(names).toEqual(["CreateIssue", "Search", "LinearAppCreateIssue", "LinearAppSearch"]);
    for (const name of names) {
      expect(isMcpToolName(name)).toBe(true);
      expect(MCP_TOOL_NAME_RE.test(name)).toBe(true);
      expect(name.startsWith("mcp__")).toBe(false);
      expect(name.startsWith("mcp_")).toBe(false);
    }
    expect(toolServers).toEqual({
      CreateIssue: "github",
      Search: "github",
      LinearAppCreateIssue: "linear-app",
      LinearAppSearch: "linear-app",
    });
  });
});
