import { afterEach, describe, expect, test } from "bun:test";
import {
  LATEST_PROTOCOL_VERSION,
  type JsonRpcMessage,
  type JsonRpcRequest,
  type McpTransport,
  type McpTransportCloseListener,
  type McpTransportErrorListener,
  type McpTransportMessageListener,
} from "@earendil-works/pi-mcp";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import {
  buildMinimalStdioEnv,
  readMcpServersFile,
  refreshMCPServers,
  setMCPEnabled,
  upsertMCPServer,
  validateMCPServer,
  writeMcpServersFile,
  type McpServerValidationOutcome,
} from "./mcp-validator";

class StubTransport implements McpTransport {
  closed = false;
  private messageListeners = new Set<McpTransportMessageListener>();
  private errorListeners = new Set<McpTransportErrorListener>();
  private closeListeners = new Set<McpTransportCloseListener>();
  constructor(private readonly failList = false) {}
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
  async start(): Promise<void> {}
  async close(): Promise<void> {
    this.closed = true;
    this.emitClose();
  }
  async send(message: JsonRpcMessage): Promise<void> {
    if (!("id" in message) || !("method" in message)) return;
    const req = message as JsonRpcRequest;
    if (req.method === "initialize") {
      this.emitMessage({
        jsonrpc: "2.0",
        id: req.id,
        result: {
          protocolVersion: LATEST_PROTOCOL_VERSION,
          capabilities: { tools: {} },
          serverInfo: { name: "stub", version: "1.0.0" },
        },
      });
      return;
    }
    if (req.method === "tools/list") {
      if (this.failList) {
        this.emitMessage({
          jsonrpc: "2.0",
          id: req.id,
          error: { code: -32000, message: "list failed" },
        });
      } else {
        this.emitMessage({
          jsonrpc: "2.0",
          id: req.id,
          result: {
            tools: [{ name: "echo", description: "Echo input", inputSchema: { type: "object", properties: {} } }],
          },
        });
      }
    }
  }
}

const tempDirs: string[] = [];
async function makeTempConfigPath(): Promise<string> {
  const dir = await mkdtemp(join(tmpdir(), "sable-mcp-validator-"));
  tempDirs.push(dir);
  return join(dir, "mcp.json");
}

afterEach(async () => {
  while (tempDirs.length > 0) {
    await rm(tempDirs.pop()!, { recursive: true, force: true });
  }
});

describe("validateMCPServer", () => {
  test("buildMinimalStdioEnv strips unrelated parent secrets and keeps PATH, proxies, and server env", () => {
    const env = buildMinimalStdioEnv(
      { API_TOKEN: "scoped" },
      {
        PATH: "/usr/bin",
        HTTPS_PROXY: "http://127.0.0.1:7890",
        AWS_SECRET_ACCESS_KEY: "should-not-leak",
        ANTHROPIC_API_KEY: "should-not-leak",
      },
    );
    expect(env.PATH).toBe("/usr/bin");
    expect(env.HTTPS_PROXY).toBe("http://127.0.0.1:7890");
    expect(env.API_TOKEN).toBe("scoped");
    expect(env.AWS_SECRET_ACCESS_KEY).toBeUndefined();
    expect(env.ANTHROPIC_API_KEY).toBeUndefined();
  });

  test("rejects missing stdio executable before launching transport", async () => {
    const res = await validateMCPServer(
      { name: "missing", type: "stdio", command: "nonexistent-mcp-bin-xyz" },
      { resolveExecutable: async () => null },
    );
    expect(res.success).toBe(false);
    expect(res.message).toContain("executable not found");
  });

  test("connects, lists tools, and always closes transport on both success and failure", async () => {
    const okTransport = new StubTransport(false);
    const ok = await validateMCPServer(
      { name: "good", type: "http", url: "https://good.test/mcp" },
      { transportFactory: () => okTransport },
    );
    expect(ok.success).toBe(true);
    expect(ok.tools).toEqual([{ name: "echo", description: "Echo input" }]);
    expect(okTransport.closed).toBe(true);

    const failTransport = new StubTransport(true);
    const bad = await validateMCPServer(
      { name: "bad", type: "http", url: "https://bad.test/mcp" },
      { transportFactory: () => failTransport },
    );
    expect(bad.success).toBe(false);
    expect(bad.message).toContain("list failed");
    expect(failTransport.closed).toBe(true);
  });
});

describe("Fail-closed upsertMCPServer, setMCPEnabled & generation/fingerprint race protection", () => {
  test("upsertMCPServer writes disabled first, stays disabled on failure, enables on success", async () => {
    const cfgPath = await makeTempConfigPath();
    let observedDiskDisabledDuringValidate: boolean | undefined;

    const failed = await upsertMCPServer(
      cfgPath,
      { name: "alpha", type: "http", url: "https://alpha.test/mcp" },
      {
        wantEnabled: true,
        validator: async () => {
          const onDisk = await readMcpServersFile(cfgPath);
          observedDiskDisabledDuringValidate = onDisk.alpha?.disabled;
          return { success: false, message: "connection refused", timestamp: 1000, tools: [] };
        },
      },
    );

    expect(observedDiskDisabledDuringValidate).toBe(true);
    expect(failed.enabled).toBe(false);
    expect(failed.stale).toBe(false);
    const afterFail = await readMcpServersFile(cfgPath);
    expect(afterFail.alpha?.disabled).toBe(true);
    expect(afterFail.alpha?.lastTestResult?.success).toBe(false);
    expect(afterFail.alpha?.lastTestResult?.message).toBe("connection refused");

    // Now fix URL and upsert with passing validator -> enables cleanly.
    const ok = await upsertMCPServer(
      cfgPath,
      { name: "alpha", type: "http", url: "https://alpha-fixed.test/mcp" },
      {
        wantEnabled: true,
        validator: async () => ({
          success: true,
          message: "Connected (1 tool)",
          timestamp: 2000,
          tools: [{ name: "ping", description: "Ping" }],
        }),
      },
    );
    expect(ok.enabled).toBe(true);
    expect(ok.stale).toBe(false);
    const afterOk = await readMcpServersFile(cfgPath);
    expect(afterOk.alpha?.disabled).toBeUndefined();
    expect(afterOk.alpha?.url).toBe("https://alpha-fixed.test/mcp");
    expect(afterOk.alpha?.lastTestResult?.success).toBe(true);
  });

  test("stale async validation cannot overwrite a newer config edit (generation guard)", async () => {
    const cfgPath = await makeTempConfigPath();
    let releaseSlow!: () => void;
    let slowStarted!: () => void;
    const slowStartedP = new Promise<void>((r) => {
      slowStarted = r;
    });

    const firstUpsert = upsertMCPServer(
      cfgPath,
      { name: "race", type: "http", url: "https://v1.test/mcp" },
      {
        wantEnabled: true,
        validator: async () => {
          slowStarted();
          await new Promise<void>((r) => {
            releaseSlow = r;
          });
          return { success: true, message: "v1 ok", timestamp: 100, tools: [] };
        },
      },
    );

    await slowStartedP;

    // Newer edit arrives while v1 validation is still in-flight (explicitly saved disabled).
    const secondUpsert = await upsertMCPServer(
      cfgPath,
      { name: "race", type: "http", url: "https://v2.test/mcp" },
      { wantEnabled: false },
    );
    expect(secondUpsert.enabled).toBe(false);
    expect(secondUpsert.stale).toBe(false);

    // Now v1 validation finishes late -> MUST be marked stale and discarded!
    releaseSlow();
    const firstResult = await firstUpsert;
    expect(firstResult.stale).toBe(true);

    const onDisk = await readMcpServersFile(cfgPath);
    expect(onDisk.race?.url).toBe("https://v2.test/mcp");
    expect(onDisk.race?.disabled).toBe(true);
  });

  test("external config edit invalidates in-flight validation via SHA-256 fingerprint guard", async () => {
    const cfgPath = await makeTempConfigPath();
    const result = await upsertMCPServer(
      cfgPath,
      { name: "ext", type: "http", url: "https://original.test/mcp" },
      {
        wantEnabled: true,
        validator: async () => {
          // Simulate external editor modifying mcp.json directly (without bumping in-memory generation).
          const servers = await readMcpServersFile(cfgPath);
          servers.ext = { ...servers.ext!, url: "https://externally-edited.test/mcp" };
          await writeMcpServersFile(cfgPath, servers);
          return { success: true, message: "ok", timestamp: 300, tools: [] };
        },
      },
    );

    expect(result.stale).toBe(true);
    const onDisk = await readMcpServersFile(cfgPath);
    expect(onDisk.ext?.url).toBe("https://externally-edited.test/mcp");
    expect(onDisk.ext?.disabled).toBe(true);
  });

  test("setMCPEnabled validates before enabling and disabling cancels in-flight enable", async () => {
    const cfgPath = await makeTempConfigPath();
    await upsertMCPServer(
      cfgPath,
      { name: "svc", type: "http", url: "https://svc.test/mcp" },
      { wantEnabled: false },
    );

    // Failed enable keeps server disabled.
    const failedEnable = await setMCPEnabled(cfgPath, "svc", true, {
      validator: async () => ({ success: false, message: "auth needed", needsAuth: true, timestamp: 50, tools: [] }),
    });
    expect(failedEnable.enabled).toBe(false);
    expect((await readMcpServersFile(cfgPath)).svc?.disabled).toBe(true);

    // Concurrent disable invalidates an in-flight enable.
    let finishEnable!: () => void;
    let enableStarted!: () => void;
    const enableStartedP = new Promise<void>((r) => {
      enableStarted = r;
    });

    const slowEnable = setMCPEnabled(cfgPath, "svc", true, {
      validator: async () => {
        enableStarted();
        await new Promise<void>((r) => {
          finishEnable = r;
        });
        return { success: true, message: "ok", timestamp: 60, tools: [] };
      },
    });

    await enableStartedP;
    const disabledNow = await setMCPEnabled(cfgPath, "svc", false);
    expect(disabledNow.enabled).toBe(false);

    finishEnable();
    const slowRes = await slowEnable;
    expect(slowRes.stale).toBe(true);
    expect((await readMcpServersFile(cfgPath)).svc?.disabled).toBe(true);
  });

  test("refreshMCPServers enforces concurrency limit 4 and skips stale entries", async () => {
    const cfgPath = await makeTempConfigPath();
    const initial: Record<string, { type: "http"; url: string; disabled?: boolean }> = {};
    for (let i = 1; i <= 10; i++) {
      initial[`srv-${i}`] = { type: "http", url: `https://srv-${i}.test/mcp` };
    }
    initial["disabled-srv"] = { type: "http", url: "https://off.test/mcp", disabled: true };
    await writeMcpServersFile(cfgPath, initial);

    let active = 0;
    let maxActive = 0;

    const refreshed = await refreshMCPServers(cfgPath, {
      validator: async (srv): Promise<McpServerValidationOutcome> => {
        active += 1;
        maxActive = Math.max(maxActive, active);
        await new Promise((r) => setTimeout(r, 15));
        if (srv.name === "srv-5") {
          // Mutate srv-5 mid-refresh to verify race guard.
          await upsertMCPServer(
            cfgPath,
            { name: "srv-5", type: "http", url: "https://srv-5-edited.test/mcp" },
            { wantEnabled: false },
          );
        }
        active -= 1;
        return { success: true, message: "ok", timestamp: 999, tools: [{ name: "t", description: "" }] };
      },
    });

    expect(maxActive).toBe(4);
    expect(refreshed.results["disabled-srv"]).toBeUndefined();
    expect(refreshed.results["srv-1"]?.stale).toBe(false);
    expect(refreshed.results["srv-5"]?.stale).toBe(true);

    const onDisk = await readMcpServersFile(cfgPath);
    expect(onDisk["srv-1"]?.lastTestResult?.success).toBe(true);
    expect(onDisk["srv-5"]?.url).toBe("https://srv-5-edited.test/mcp");
    expect(onDisk["srv-5"]?.disabled).toBe(true);
  });
});
