// MCP OAuth 全流程测试（PP-10 Task 4）：fake 授权 server + 受保护
// StreamableHTTP MCP server → connect 走 401→auth→token→重连。
import { afterEach, beforeEach, expect, test } from "bun:test";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { z } from "zod";
import { Client } from "@modelcontextprotocol/sdk/client/index.js";
import { StreamableHTTPClientTransport } from "@modelcontextprotocol/sdk/client/streamableHttp.js";
import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import { WebStandardStreamableHTTPServerTransport } from "@modelcontextprotocol/sdk/server/webStandardStreamableHttp.js";
import { createPilotOAuthProvider, type PilotOAuthProvider } from "./mcp-oauth";
import { createSecretStore } from "./keychain";
import type { OAuthClientProvider } from "@modelcontextprotocol/sdk/client/auth.js";

let secretDir: string;

beforeEach(() => {
  secretDir = mkdtempSync(join(tmpdir(), "oauth-"));

});

afterEach(() => rmSync(secretDir, { recursive: true, force: true }));

/** fake 授权服务器：authorize 端点发 code；token 端点换 access_token。 */
function startAuthServer(): {
  url: string;
  close: () => void;
  issuedTokens: string[];
} {
  const issuedTokens: string[] = [];
  let authCode = "code-1";
  const server: ReturnType<typeof Bun.serve> = Bun.serve({
    port: 0,
    fetch: async (req: Request): Promise<Response> => {
      const url = new URL(req.url);
      // 授权服务器元数据（discovery）。
      if (url.pathname === "/.well-known/oauth-authorization-server") {
        return Response.json({
          issuer: `http://${server.hostname}:${server.port}`,
          authorization_endpoint: `http://${server.hostname}:${server.port}/authorize`,
          token_endpoint: `http://${server.hostname}:${server.port}/token`,
          registration_endpoint: `http://${server.hostname}:${server.port}/register`,
          response_types_supported: ["code"],
          grant_types_supported: ["authorization_code", "refresh_token"],
          code_challenge_methods_supported: ["S256"],
        });
      }
      // 动态注册（响应需满足 OAuthClientInformationFullSchema——
      // redirect_uris 必填，回显请求里的）。
      if (url.pathname === "/register" && req.method === "POST") {
        const body = (await req.json()) as { redirect_uris?: string[] };
        return Response.json({
          client_id: "fake-client",
          client_name: "pilot",
          redirect_uris: body.redirect_uris ?? [],
        });
      }
      // authorize：直接 302 回 redirect_uri 带 code。
      if (url.pathname === "/authorize") {
        const redirect = url.searchParams.get("redirect_uri")!;
        authCode = `code-${Math.random().toString(36).slice(2, 8)}`;
        const state = url.searchParams.get("state") ?? "";
        return Response.redirect(`${redirect}?code=${authCode}&state=${state}`, 302);
      }
      // token：code → access_token。
      if (url.pathname === "/token" && req.method === "POST") {
        const form = new URLSearchParams(await req.text());
        issuedTokens.push(form.get("code") ?? "?");
        return Response.json({
          access_token: `at-${form.get("code")}`,
          token_type: "Bearer",
          expires_in: 3600,
        });
      }
      return new Response("not found", { status: 404 });
    },
  });
  return {
    url: `http://${server.hostname}:${server.port}`,
    close: () => server.stop(true),
    issuedTokens,
  };
}

/** 受保护 MCP server：无 Bearer 401 + WWW-Authenticate 指向授权服务器。 */
function startProtectedMcp(authServerUrl: string): {
  url: string;
  close: () => void;
  tokensSeen: string[];
} {
  const tokensSeen: string[] = [];
  const newMcp = () => {
    const mcp = new McpServer({ name: "protected", version: "1.0" });
    mcp.tool("secret_tool", {}, async () => ({ content: [{ type: "text", text: "ok" }] }));
    return mcp;
  };
  const server: ReturnType<typeof Bun.serve> = Bun.serve({
    port: 0,
    fetch: async (req: Request): Promise<Response> => {
      const auth = req.headers.get("authorization");
      if (auth !== `Bearer expected-token`) {
        // 401 + 资源元数据（RFC 9728）让 SDK 走 discovery。
        if (url_path(req.url) === "/.well-known/oauth-protected-resource") {
          return Response.json({
            resource: `http://${server.hostname}:${server.port}/mcp`,
            authorization_servers: [authServerUrl],
          });
        }
        if (!auth) {
          return new Response("unauthorized", {
            status: 401,
            headers: {
              "www-authenticate": `Bearer resource_metadata="http://${server.hostname}:${server.port}/.well-known/oauth-protected-resource"`,
            },
          });
        }
        // 有 token 但不对：接受任意 Bearer（fake 语义——记录之）。
        tokensSeen.push(auth.replace("Bearer ", ""));
        const mcp = newMcp();
        const t = new WebStandardStreamableHTTPServerTransport({ sessionIdGenerator: undefined });
        await mcp.connect(t);
        return t.handleRequest(req);
      }
      tokensSeen.push(auth.replace("Bearer ", ""));
      const mcp = newMcp();
      const t = new WebStandardStreamableHTTPServerTransport({ sessionIdGenerator: undefined });
      await mcp.connect(t);
      return t.handleRequest(req);
    },
  });
  return {
    url: `http://${server.hostname}:${server.port}/mcp`,
    close: () => server.stop(true),
    tokensSeen,
  };
}

function url_path(u: string): string {
  return new URL(u).pathname;
}

test("OAuth 全流程：401 → discovery → authorize → token → Keychain → 重连", async () => {
  const auth = startAuthServer();
  const mcpSrv = startProtectedMcp(auth.url);
  const secretStore = createSecretStore({ secretDir });
  const provider = createPilotOAuthProvider("protected-srv", mcpSrv.url, {}, {
    secretStore,
    openBrowser: async url => { await fetch(url); },
  });
  const client = new Client({ name: "pilot-c", version: "1.0" }, {});
  try {
    await provider.ready;
    // 客户端连接（带 provider）：SDK 走完整 401→auth 流。
    const transport = new StreamableHTTPClientTransport(new URL(mcpSrv.url), {
      requestInit: {},
      authProvider: provider as OAuthClientProvider,
    });
    await expect(client.connect(transport)).rejects.toThrow();
    await transport.finishAuth(await provider.waitForCallback());
    await transport.close();
    // 重连（provider.tokens() 已有 access_token）。
    const transport2 = new StreamableHTTPClientTransport(new URL(mcpSrv.url), {
      requestInit: {},
      authProvider: provider as OAuthClientProvider,
    });
    await client.connect(transport2);
    const tools = await client.listTools();
    expect(tools.tools.map((t) => t.name)).toContain("secret_tool");

    // token 已存 Keychain（fallback 文件）。
    const saved = await secretStore.getSecret("oauth/protected-srv/tokens");
    expect(saved).toBeTruthy();
    const parsed = JSON.parse(saved!) as { access_token: string };
    expect(parsed.access_token).toMatch(/^at-/);

    // server 侧见过我们的 token。
    expect(mcpSrv.tokensSeen.some((t) => t.startsWith("at-"))).toBe(true);
  } finally {
    await client.close();
    await provider.closeCallbackServer();
    auth.close();
    mcpSrv.close();
  }
}, 30_000);

function callbackProvider(options: Parameters<typeof createPilotOAuthProvider>[3] = {}) {
  return createPilotOAuthProvider("callback-fixture", "http://127.0.0.1/mcp", {}, {
    secretStore: createSecretStore({ secretDir }), openBrowser: () => {}, timeoutMs: 2000, ...options,
  });
}

async function beginCallback(provider: PilotOAuthProvider): Promise<URL> {
  await provider.ready;
  const state = await provider.state();
  await provider.redirectToAuthorization(new URL("http://127.0.0.1/authorize"));
  const url = new URL(provider.redirectUrl);
  url.searchParams.set("state", state);
  url.searchParams.set("code", "fixture-code");
  return url;
}

test("callback rejects wrong state without consuming the pending authorization", async () => {
  const provider = callbackProvider();
  try {
    const url = await beginCallback(provider);
    const bad = new URL(url); bad.searchParams.set("state", "wrong");
    expect((await fetch(bad)).status).toBe(400);
    expect((await fetch(url)).status).toBe(200);
    expect(await provider.waitForCallback()).toBe("fixture-code");
  } finally { await provider.closeCallbackServer(); }
});

test("IPv6 loopback callback handles the supported ::1 host", async () => {
  const provider = callbackProvider({ callbackHost: "::1" });
  try {
    const url = await beginCallback(provider);
    expect((await fetch(url)).status).toBe(200);
    expect(await provider.waitForCallback()).toBe("fixture-code");
  } finally { await provider.closeCallbackServer(); }
});

test("callback storage failure terminates authorization and returns a redacted HTTP error", async () => {
  const provider = callbackProvider({ secretStore: {
    setSecret: async () => {}, deleteSecret: async () => {},
    getSecret: async () => { throw new Error("sensitive-store-detail"); },
  }});
  try {
    const url = await beginCallback(provider);
    const response = await fetch(url);
    expect(response.status).toBe(500);
    expect(await response.text()).not.toContain("sensitive-store-detail");
    await expect(provider.waitForCallback()).rejects.toThrow("OAuth callback could not be processed");
  } finally { await provider.closeCallbackServer(); }
});

test("explicit callback teardown cancels pending authorization immediately", async () => {
  const provider = callbackProvider();
  try {
    await beginCallback(provider);
    await provider.closeCallbackServer();
    await expect(provider.waitForCallback()).rejects.toThrow("OAuth authorization closed");
  } finally { await provider.closeCallbackServer(); }
});

test("teardown before ready does not leak the callback listener", async () => {
  const provider = callbackProvider();
  await provider.closeCallbackServer();
  await provider.ready;
  await expect(fetch(provider.redirectUrl)).rejects.toThrow();
});
