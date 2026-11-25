// MCP OAuth tests on @earendil-works/pi-mcp/oauth:
// 401 -> discovery -> dynamic client registration -> loopback sign-in -> Keychain -> reconnect.
import { afterEach, beforeEach, expect, test } from "bun:test";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { McpClient, StreamableHttpTransport } from "@earendil-works/pi-mcp";
import { McpOAuthAuthorizationRequiredError, OAuthCallbackServer } from "@earendil-works/pi-mcp/oauth";
import { createSecretStore } from "./keychain";
import { createPilotMcpAuth } from "./mcp-oauth";

let secretDir: string;

beforeEach(() => {
  secretDir = mkdtempSync(join(tmpdir(), "oauth-"));
});

afterEach(() => rmSync(secretDir, { recursive: true, force: true }));

function startAuthServer() {
  const issuedTokens: string[] = [];
  const server: ReturnType<typeof Bun.serve> = Bun.serve({
    hostname: "127.0.0.1",
    port: 0,
    fetch: async (req: Request): Promise<Response> => {
      const url = new URL(req.url);
      const base = `http://127.0.0.1:${server.port}`;
      if (url.pathname === "/.well-known/oauth-authorization-server") {
        return Response.json({
          issuer: base,
          authorization_endpoint: `${base}/authorize`,
          token_endpoint: `${base}/token`,
          registration_endpoint: `${base}/register`,
          response_types_supported: ["code"],
          grant_types_supported: ["authorization_code", "refresh_token"],
          code_challenge_methods_supported: ["S256"],
          token_endpoint_auth_methods_supported: ["none"],
        });
      }
      if (url.pathname === "/register" && req.method === "POST") {
        const body = (await req.json()) as { redirect_uris?: string[] };
        return Response.json({
          client_id: "fake-client",
          client_name: "sable",
          redirect_uris: body.redirect_uris ?? [],
          token_endpoint_auth_method: "none",
        });
      }
      if (url.pathname === "/authorize") {
        const redirect = url.searchParams.get("redirect_uri")!;
        const code = `code-${Math.random().toString(36).slice(2, 8)}`;
        const state = url.searchParams.get("state") ?? "";
        return Response.redirect(`${redirect}?code=${code}&state=${state}`, 302);
      }
      if (url.pathname === "/token" && req.method === "POST") {
        const form = new URLSearchParams(await req.text());
        const code = form.get("code") ?? "?";
        issuedTokens.push(code);
        return Response.json({
          access_token: `at-${code}`,
          refresh_token: `rt-${code}`,
          token_type: "Bearer",
          expires_in: 3600,
        });
      }
      return new Response("not found", { status: 404 });
    },
  });
  return {
    url: `http://127.0.0.1:${server.port}`,
    close: () => server.stop(true),
    issuedTokens,
  };
}

function startProtectedMcp(authServerUrl: string) {
  const tokensSeen: string[] = [];
  const server: ReturnType<typeof Bun.serve> = Bun.serve({
    hostname: "127.0.0.1",
    port: 0,
    fetch: async (req: Request): Promise<Response> => {
      const url = new URL(req.url);
      if (url.pathname === "/.well-known/oauth-protected-resource") {
        return Response.json({
          resource: `http://127.0.0.1:${server.port}/mcp`,
          authorization_servers: [authServerUrl],
        });
      }
      const auth = req.headers.get("authorization");
      if (!auth) {
        return new Response("unauthorized", {
          status: 401,
          headers: {
            "www-authenticate": `Bearer resource_metadata="http://127.0.0.1:${server.port}/.well-known/oauth-protected-resource"`,
          },
        });
      }
      tokensSeen.push(auth.replace(/^Bearer\s+/i, ""));
      if (req.method !== "POST") return new Response(null, { status: 405 });
      const body = (await req.json()) as { id?: number | string; method: string };
      if (body.id === undefined) return new Response(null, { status: 202 });
      if (body.method === "initialize") {
        return Response.json({
          jsonrpc: "2.0",
          id: body.id,
          result: { protocolVersion: "2025-11-25", capabilities: { tools: {} }, serverInfo: { name: "protected", version: "1.0" } },
        });
      }
      if (body.method === "tools/list") {
        return Response.json({
          jsonrpc: "2.0",
          id: body.id,
          result: { tools: [{ name: "secret_tool", description: "protected", inputSchema: { type: "object" } }] },
        });
      }
      return Response.json({ jsonrpc: "2.0", id: body.id, error: { code: -32601, message: "not found" } });
    },
  });
  return {
    url: `http://127.0.0.1:${server.port}/mcp`,
    close: () => server.stop(true),
    tokensSeen,
  };
}

test("OAuth 全流程：401 → discovery → signIn → Keychain → 重连", async () => {
  const auth = startAuthServer();
  const mcpSrv = startProtectedMcp(auth.url);
  const secretStore = createSecretStore({ secretDir });
  const handle = await createPilotMcpAuth("protected-srv", "protected-srv", mcpSrv.url, {}, {
    secretStore,
    openBrowser: async (url) => {
      await fetch(url);
    },
  });
  const firstClient = new McpClient({ name: "sable-c", version: "1.0" });
  const secondClient = new McpClient({ name: "sable-c", version: "1.0" });
  try {
    // 1. Background connect never pops a browser; fails with McpOAuthAuthorizationRequiredError.
    await expect(
      firstClient.connect(new StreamableHttpTransport({ url: mcpSrv.url, authProvider: handle.authProvider })),
    ).rejects.toThrow(McpOAuthAuthorizationRequiredError);
    await firstClient.close();

    // 2. Explicit interactive sign-in completes discovery, DCR, loopback callback, token exchange.
    await handle.signIn();

    // 3. Reconnect uses persisted token from Keychain store.
    await secondClient.connect(new StreamableHttpTransport({ url: mcpSrv.url, authProvider: handle.authProvider }));
    const tools = await secondClient.listTools();
    expect(tools.map((t) => t.name)).toContain("secret_tool");

    const saved = await secretStore.getSecret("oauth/protected-srv/oauth-state");
    expect(saved).toBeTruthy();
    const parsed = JSON.parse(saved!) as { tokens?: { access_token?: string } };
    expect(parsed.tokens?.access_token).toMatch(/^at-/);
    expect(mcpSrv.tokensSeen.some((t) => t.startsWith("at-"))).toBe(true);
  } finally {
    await firstClient.close().catch(() => undefined);
    await secondClient.close().catch(() => undefined);
    await handle.authProvider.settled();
    auth.close();
    mcpSrv.close();
  }
}, 30_000);

test("loopback callback rejects wrong state without consuming pending authorization and supports IPv6 ::1", async () => {
  const callback = await OAuthCallbackServer.listen({ host: "::1", path: "/oauth-callback", timeoutMs: 2000 });
  const waiting = callback.waitForCallback("expected-state", "/oauth-callback");
  waiting.catch(() => undefined);
  try {
    const bad = new URL(callback.redirectUrl);
    bad.searchParams.set("state", "wrong");
    bad.searchParams.set("code", "bad");
    expect((await fetch(bad)).status).toBe(400);

    const good = new URL(callback.redirectUrl);
    good.searchParams.set("state", "expected-state");
    good.searchParams.set("code", "fixture-code");
    expect((await fetch(good)).status).toBe(200);
    expect((await waiting).code).toBe("fixture-code");
  } finally {
    await callback.close();
  }
});

test("callback host rejects non-loopback addresses", async () => {
  await expect(
    createPilotMcpAuth("bad-host", "bad-host", "http://127.0.0.1/mcp", {}, { callbackHost: "0.0.0.0" }),
  ).rejects.toThrow("loopback");
});

test("explicit callback close cancels pending wait immediately", async () => {
  const callback = await OAuthCallbackServer.listen({ path: "/oauth-callback", timeoutMs: 30_000 });
  const waiting = callback.waitForCallback("pending-state", "/oauth-callback");
  const caught = waiting.then(
    () => null,
    (err: unknown) => err,
  );
  await callback.close();
  const err = await caught;
  expect(err).toBeInstanceOf(Error);
  expect((err as Error).message).toContain("closed");
});
