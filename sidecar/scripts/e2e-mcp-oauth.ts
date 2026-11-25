// PP-10 OAuth 验收：真实 sidecar + 本地 OAuth 授权服务 + 受保护 MCP HTTP
// server。通过临时 PATH 模拟浏览器，验证静默启动、单项授权、真实回调、
// PKCE token 交换和重载后的 token 复用。运行：bun scripts/e2e-mcp-oauth.ts [绝对二进制路径]。
// 参数优先于 MYGO_PI_SIDECAR；非精确验版时默认 sidecar/dist/pi-sidecar。
// MYGO_PI_EXPECT_SDK_VERSION 与 Go 门禁一致；MYGO_PI_OAUTH_ARTIFACT 可分开保存各版本的结果。
import { accessSync, chmodSync, constants, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, statSync, writeFileSync } from "node:fs";
import { createServer, type IncomingMessage, type Server, type ServerResponse } from "node:http";
import { spawn } from "node:child_process";
import { createHash, randomBytes } from "node:crypto";
import { tmpdir } from "node:os";
import { delimiter, dirname, isAbsolute, join } from "node:path";
import WebSocket from "ws";

type RpcResult = {
  servers?: Array<{
    name: string;
    status: string;
    error?: string;
    needsAuth?: boolean;
    tools: Array<{ name: string }>;
    config?: { type?: string; url?: string; oauth?: { clientId?: string } };
  }>;
};

const artifactPath = process.env.MYGO_PI_OAUTH_ARTIFACT ?? join(import.meta.dir, "..", "..", "artifacts", "pp10-mcp-oauth-e2e.json");
const expectedSDKVersion = process.env.MYGO_PI_EXPECT_SDK_VERSION;

function sidecarBinary(): string {
  const [argument, ...extra] = process.argv.slice(2);
  if (extra.length) throw new Error("usage: bun scripts/e2e-mcp-oauth.ts [absolute-sidecar-binary]");
  const explicit = argument ?? process.env.MYGO_PI_SIDECAR;
  if (expectedSDKVersion && !explicit) throw new Error("MYGO_PI_EXPECT_SDK_VERSION requires an explicit sidecar binary");
  const bin = explicit ?? join(import.meta.dir, "..", "dist", "pi-sidecar");
  if (!isAbsolute(bin)) throw new Error(`sidecar binary must be an absolute path: ${bin}`);
  if (!statSync(bin).isFile()) throw new Error(`sidecar binary is not a regular file: ${bin}`);
  accessSync(bin, constants.X_OK);
  return bin;
}

const home = mkdtempSync(join(tmpdir(), "mygo-pp10-oauth-home-"));
const root = join(home, ".sable-test");
const agentDir = join(root, "agent");
const secretDir = join(root, "secrets");
const binDir = join(home, "bin");
const sidecarToken = randomBytes(32).toString("hex");
mkdirSync(agentDir, { recursive: true });
mkdirSync(binDir, { recursive: true });

let authorizeCount = 0;
let tokenCount = 0;
let codeChallenge: string | null = null;
const registeredRedirects = new Map<string, string>();
let mcpRequestCount = 0;
let mcpAuthorizedCount = 0;
let authServer: Server | undefined;
let sidecar: ReturnType<typeof spawn> | undefined;
let ws: WebSocket | undefined;
let result: Record<string, unknown> = {
  scenario: "silent MCP startup, targeted OAuth PKCE, and stored token reuse",
  home,
  root,
  secretDir,
  pass: false,
};

function json(response: ServerResponse, status: number, body: unknown): void {
  response.writeHead(status, { "content-type": "application/json" });
  response.end(JSON.stringify(body));
}

async function body(request: IncomingMessage): Promise<string> {
  let value = "";
  for await (const chunk of request) value += String(chunk);
  return value;
}

async function startAuthAndMcpServer(): Promise<{ base: string; close: () => Promise<void> }> {
  authServer = createServer(async (request, response) => {
    const url = new URL(request.url ?? "/", "http://127.0.0.1");

    if (url.pathname === "/register" && request.method === "POST") {
      const metadata = JSON.parse(await body(request)) as { redirect_uris: string[] };
      const clientID = `pilot-test-${registeredRedirects.size}`;
      registeredRedirects.set(clientID, metadata.redirect_uris[0]);
      json(response, 201, { ...metadata, client_id: clientID });
      return;
    }

    if (url.pathname === "/authorize" && request.method === "GET") {
      authorizeCount++;
      const clientID = url.searchParams.get("client_id") ?? "";
      if (registeredRedirects.get(clientID) !== url.searchParams.get("redirect_uri")) {
        json(response, 400, { error: "invalid_redirect_uri" });
        return;
      }
      codeChallenge = url.searchParams.get("code_challenge");
      if (!codeChallenge || url.searchParams.get("code_challenge_method") !== "S256") {
        json(response, 400, { error: "invalid_code_challenge" });
        return;
      }
      const redirect = new URL(url.searchParams.get("redirect_uri") ?? "");
      redirect.searchParams.set("code", "oauth-e2e-code");
      redirect.searchParams.set("state", url.searchParams.get("state") ?? "");
      response.writeHead(302, { location: redirect.toString() });
      response.end();
      return;
    }

    if (url.pathname === "/token" && request.method === "POST") {
      const params = new URLSearchParams(await body(request));
      const verifier = params.get("code_verifier");
      if (params.get("code") !== "oauth-e2e-code" || !verifier ||
          createHash("sha256").update(verifier).digest("base64url") !== codeChallenge) {
        json(response, 400, { error: "invalid_grant" });
        return;
      }
      tokenCount++;
      json(response, 200, {
        access_token: "oauth-e2e-access-token",
        token_type: "Bearer",
        refresh_token: "oauth-e2e-refresh-token",
        expires_in: 3600,
      });
      return;
    }

    if (url.pathname === "/mcp" && request.method === "GET") {
      response.writeHead(405);
      response.end();
      return;
    }

    if (url.pathname === "/mcp" && request.method === "POST") {
      mcpRequestCount++;
      if (request.headers.authorization !== "Bearer oauth-e2e-access-token") {
        response.writeHead(401, {
          "www-authenticate": `Bearer resource_metadata="http://127.0.0.1:${addressPort}/resource-metadata"`,
        });
        response.end();
        return;
      }
      mcpAuthorizedCount++;
      const message = JSON.parse(await body(request)) as { id?: number; method?: string };
      if (message.method === "notifications/initialized") {
        response.writeHead(202);
        response.end();
        return;
      }
      const result = message.method === "initialize"
        ? {
            protocolVersion: "2025-06-18",
            capabilities: { tools: {} },
            serverInfo: { name: "oauth-e2e", version: "1.0.0" },
          }
        : {
            tools: [{
              name: "protected_echo",
              description: "returns a protected marker",
              inputSchema: { type: "object", properties: {} },
            }],
          };
      json(response, 200, { jsonrpc: "2.0", id: message.id, result });
      return;
    }

    json(response, 404, { error: "not found" });
  });

  const address = await new Promise<{ port: number }>((resolve, reject) => {
    authServer!.once("error", reject);
    authServer!.listen(0, "127.0.0.1", () => {
      const value = authServer!.address();
      if (!value || typeof value === "string") {
        reject(new Error("OAuth/MCP test server did not expose a TCP address"));
        return;
      }
      resolve(value);
    });
  });
  addressPort = address.port;
  const base = `http://127.0.0.1:${address.port}`;
  return {
    base,
    close: () => new Promise<void>((resolve) => authServer!.close(() => resolve())),
  };
}

let addressPort = 0;

function writeFakeBrowser(): void {
  if (process.platform === "win32") throw new Error("OAuth fixture requires a POSIX browser shim; refusing to open the system browser");
  const browser = join(binDir, process.platform === "darwin" ? "open" : "xdg-open");
  writeFileSync(
    browser,
    `#!/usr/bin/env bun
const response = await fetch(process.argv[2]);
await response.arrayBuffer();
`,
    "utf8",
  );
  chmodSync(browser, 0o755);
}

async function startSidecar(binary: string): Promise<{ port: number }> {
  sidecar = spawn(binary, [], {
    cwd: home,
    stdio: ["ignore", "pipe", "inherit"],
    // Do not inherit provider credentials or persistent directory overrides.
    env: {
      HOME: home,
      USERPROFILE: home,
      TMPDIR: home,
      SABLE_ENV: "test",
      MYGO_PILOT_ROOT: root,
      PI_CODING_AGENT_DIR: agentDir,
      MYGO_PI_AUTH_TOKEN: sidecarToken,
      PILOT_MCP_SECRET_DIR: secretDir,
      PATH: [binDir, dirname(process.execPath), process.env.PATH].filter(Boolean).join(delimiter),
    },
  });
  return new Promise<{ port: number }>((resolve, reject) => {
    let output = "";
    const timer = setTimeout(() => reject(new Error("sidecar ready timeout")), 30_000);
    sidecar!.stdout!.on("data", (chunk) => {
      output += String(chunk);
      const lines = output.split("\n");
      output = lines.pop()!; // A ready line can span multiple stdout chunks.
      const line = lines.find((value) => value.includes('"event":"ready"'));
      if (!line) return;
      clearTimeout(timer);
      try { resolve(JSON.parse(line)); } catch (error) { reject(error); }
    });
    sidecar!.once("error", (error) => { clearTimeout(timer); reject(error); });
    sidecar!.once("exit", (code) => { clearTimeout(timer); reject(new Error(`sidecar exited before ready: ${code}`)); });
  });
}

async function run(): Promise<void> {
  const binary = sidecarBinary();
  result.sidecarBinary = binary;
  writeFakeBrowser();
  const server = await startAuthAndMcpServer();
  const remote = {
    type: "http",
    url: `${server.base}/mcp`,
    oauth: {
      authorizeUrl: `${server.base}/authorize`,
      tokenUrl: `${server.base}/token`,
      registerUrl: `${server.base}/register`,
      scopes: ["tools"],
    },
  };
  const configPath = join(agentDir, "mcp.json");
  writeFileSync(configPath, JSON.stringify({ servers: { "oauth-http": remote, "other-oauth": remote } }));
  const child = await startSidecar(binary);
  ws = new WebSocket(`ws://127.0.0.1:${child.port}/`, { headers: { Authorization: `Bearer ${sidecarToken}` } });
  await new Promise<void>((resolve, reject) => {
    ws!.once("open", () => resolve());
    ws!.once("error", reject);
  });

  let id = 0;
  const pending = new Map<number, (message: any) => void>();
  ws.on("message", (raw) => {
    const message = JSON.parse(String(raw));
    const resolve = pending.get(message.id);
    if (!resolve) return;
    pending.delete(message.id);
    resolve(message);
  });
  const call = (method: string, params: unknown): Promise<any> =>
    new Promise((resolve, reject) => {
      const requestID = ++id;
      const timer = setTimeout(() => {
        pending.delete(requestID);
        reject(new Error(`RPC timed out: ${method}`));
      }, 15_000);
      pending.set(requestID, (message) => {
        clearTimeout(timer);
        if (message.error) reject(new Error(message.error.message));
        else resolve(message.result);
      });
      ws!.send(JSON.stringify({ jsonrpc: "2.0", id: requestID, method, params }));
    });

  const hello = await call("hello", {});
  result.piSdkVersion = hello.piSdkVersion;
  if (expectedSDKVersion && hello.piSdkVersion !== expectedSDKVersion) {
    throw new Error(`hello.piSdkVersion = ${hello.piSdkVersion}, want exactly ${expectedSDKVersion}`);
  }

  const pendingCount = (status: RpcResult) =>
    status.servers?.filter((item) => item.needsAuth && !item.error && item.tools.length === 0).length;
  const startup: RpcResult = await call("listMCPServers", {});
  const startupPass = pendingCount(startup) === 2 && authorizeCount === 0 && registeredRedirects.size === 0;
  const refreshed: RpcResult = await call("reloadMCP", {});
  const refreshPass = pendingCount(refreshed) === 2 && authorizeCount === 0 && registeredRedirects.size === 0;
  const saved: RpcResult = await call("setMCPConfig", {
    servers: [{ name: "oauth-http", ...remote }, { name: "other-oauth", ...remote }],
  });
  const savePass = pendingCount(saved) === 2 && authorizeCount === 0 && registeredRedirects.size === 0;

  const connected: RpcResult = await call("connectMCPServer", { name: "oauth-http" });
  const first = connected.servers?.find((item) => item.name === "oauth-http");
  const firstPass = first?.status === "ok" &&
    first.tools.length === 1 &&
    first.tools[0]?.name === "protected_echo" &&
    first.config?.type === "http" &&
    first.config.url === `${server.base}/mcp` &&
    first.needsAuth !== true &&
    pendingCount(connected) === 1 &&
    connected.servers?.find((item) => item.name === "other-oauth")?.needsAuth === true;

  const rawConfig = readFileSync(configPath, "utf8");
  const secretFiles = readdirSync(secretDir);
  const secretValues = secretFiles.map((name) => readFileSync(join(secretDir, name), "utf8")).join("\n");

  const authorizedBeforeReload = mcpAuthorizedCount;
  const reloaded: RpcResult = await call("reloadMCP", {});
  const second = reloaded.servers?.find((item) => item.name === "oauth-http");
  const secondPass = second?.status === "ok" && mcpAuthorizedCount > authorizedBeforeReload &&
    second.tools[0]?.name === "protected_echo" &&
    authorizeCount === 1 &&
    tokenCount === 1 && registeredRedirects.size === 1 && pendingCount(reloaded) === 1;
  const persistencePass = secretValues.includes("oauth-e2e-access-token") &&
    !rawConfig.includes("oauth-e2e-access-token") &&
    secretFiles.length > 0;

  result = {
    ...result,
    baseURL: server.base,
    silentStartup: startupPass,
    silentRefresh: refreshPass,
    silentSave: savePass,
    selectedConnection: firstPass,
    reloadWithStoredToken: secondPass,
    secretFallbackPersistence: persistencePass,
    authorizeCount,
    tokenCount,
    mcpRequestCount,
    mcpAuthorizedCount,
    mcpConfigContainsAccessToken: rawConfig.includes("oauth-e2e-access-token"),
    secretFileCount: secretFiles.length,
    pass: Boolean(startupPass && refreshPass && savePass && firstPass && secondPass && persistencePass),
  };
  console.log(JSON.stringify(result, null, 2));
}

try {
  await run();
} catch (error) {
  result = {
    ...result,
    pass: false,
    error: error instanceof Error ? error.message : String(error),
  };
  console.error(JSON.stringify(result, null, 2));
} finally {
  ws?.close();
  if (authServer?.listening) authServer.close();
  if (sidecar?.pid && sidecar.exitCode === null && sidecar.signalCode === null) {
    const exited = new Promise<void>((resolve) => sidecar!.once("exit", () => resolve()));
    sidecar.kill("SIGTERM");
    const timer = setTimeout(() => sidecar!.kill("SIGKILL"), 2_000);
    await exited;
    clearTimeout(timer);
  }
  rmSync(home, { recursive: true, force: true });
  mkdirSync(dirname(artifactPath), { recursive: true });
  writeFileSync(artifactPath, JSON.stringify(result, null, 2) + "\n", "utf8");
}

console.log(`ARTIFACT: ${artifactPath}`);
process.exit(result.pass ? 0 : 1);
