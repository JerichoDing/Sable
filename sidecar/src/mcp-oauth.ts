import { execFile } from "node:child_process";
import { createServer, type IncomingMessage, type Server, type ServerResponse } from "node:http";
import { randomBytes, timingSafeEqual } from "node:crypto";
import { createSecretStore, type SecretStore } from "./keychain";
import type { OAuthMeta } from "./protocol";
import type {
  OAuthClientInformationMixed,
  OAuthClientMetadata,
  OAuthTokens,
} from "@modelcontextprotocol/sdk/shared/auth.js";
import type { OAuthClientProvider, OAuthDiscoveryState } from "@modelcontextprotocol/sdk/client/auth.js";

const CALLBACK_PATH = "/oauth-callback";
const DEFAULT_CALLBACK_HOST = "127.0.0.1";
const DEFAULT_TIMEOUT_MS = 5 * 60 * 1000;

type OpenBrowser = (url: URL) => void | Promise<void>;

export class OAuthInteractionRequiredError extends Error {
  constructor() { super("需要授权"); }
}

type OAuthMetadataInput = OAuthMeta & {
  issuer?: string;
  authorization_endpoint?: string;
  token_endpoint?: string;
  registration_endpoint?: string;
  scopes_supported?: string[];
};

export interface PilotOAuthProviderOptions {
  /** Secret storage is injectable so tests never need a real Keychain. */
  secretStore?: SecretStore;
  /** Opens the authorization URL in the user's browser. */
  openBrowser?: OpenBrowser;
  /** Checked before starting an interactive authorization flow. */
  allowAuthorization?: () => boolean;
  /** Loopback bind address. Only loopback hosts are accepted. */
  callbackHost?: string;
  /** Loopback port; 0 asks the OS to allocate an ephemeral port. */
  port?: number;
  /** Alias for port, useful for callers that prefer an explicit callback name. */
  callbackPort?: number;
  /** How long to wait for the one-shot authorization callback. */
  timeoutMs?: number;
}

interface CallbackResult {
  resolve: (code: string) => void;
  reject: (error: Error) => void;
}

function assertLoopbackHost(host: string): void {
  if (host !== "127.0.0.1" && host !== "localhost" && host !== "::1") {
    throw new Error(`OAuth callback host must be loopback, got ${host}`);
  }
}

function formatCallbackHost(host: string): string {
  return host.includes(":") ? `[${host}]` : host;
}

function defaultOpenBrowser(url: URL): Promise<void> {
  if (!["http:", "https:"].includes(url.protocol)) throw new Error("unsupported authorization URL");
  const value = url.toString();
  const platform = process.platform;
  if (platform === "darwin") return execFileAsync("open", [value]);
  if (platform === "win32") return execFileAsync("rundll32.exe", ["url.dll,FileProtocolHandler", value]);
  return execFileAsync("xdg-open", [value]);
}

function execFileAsync(command: string, args: string[]): Promise<void> {
  return new Promise((resolve, reject) => {
    execFile(command, args, (error) => (error ? reject(error) : resolve()));
  });
}

function normalizeMetadata(meta: OAuthMetadataInput): {
  clientId?: string;
  authorizeUrl?: string;
  tokenUrl?: string;
  registerUrl?: string;
  scopes?: string[];
  clientSecretRequired: boolean;
  issuer?: string;
} {
  return {
    clientId: meta.clientId,
    authorizeUrl: meta.authorizeUrl ?? meta.authorization_endpoint,
    tokenUrl: meta.tokenUrl ?? meta.token_endpoint,
    registerUrl: meta.registerUrl ?? meta.registration_endpoint,
    scopes: meta.scopes ?? meta.scopes_supported,
    clientSecretRequired: meta.clientSecretRequired ?? false,
    issuer: meta.issuer,
  };
}

function jsonValue<T>(value: T): string {
  return JSON.stringify(value);
}

function parseSecret<T>(value: string | null): T | undefined {
  if (value === null) return undefined;
  try {
    return JSON.parse(value) as T;
  } catch {
    // A corrupt value should not make every MCP server unusable. The next auth
    // flow will replace it with a fresh value.
    return undefined;
  }
}

function safeEqual(a: string, b: string): boolean {
  const left = Buffer.from(a);
  const right = Buffer.from(b);
  return left.length === right.length && timingSafeEqual(left, right);
}

function html(message: string): string {
  const escaped = message.replace(/[&<>"']/g, (character) => {
    const entities: Record<string, string> = { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" };
    return entities[character] ?? character;
  });
  return `<!doctype html><title>MCP authorization</title><p>${escaped}</p>`;
}

/**
 * Persistent OAuth provider used by remote MCP transports.
 *
 * The callback listener is deliberately bound to a loopback address only. It
 * is started once when the provider is created, and is closed after each
 * callback/timeout. A later authorization can reopen the same allocated port.
 */
export class PilotOAuthProvider implements OAuthClientProvider {
  private readonly serverName: string;
  private readonly serverUrl: string;
  private readonly metadataInput: ReturnType<typeof normalizeMetadata>;
  private readonly secretStore: SecretStore;
  private readonly openBrowser: OpenBrowser;
  private readonly allowAuthorization?: () => boolean;
  private readonly callbackHost: string;
  private callbackPort: number;
  private readonly timeoutMs: number;
  private server?: Server;
  private serverStart?: Promise<void>;
  private callbackTimer?: ReturnType<typeof setTimeout>;
  private callbackActive = false;
  private callbackResult?: Promise<string>;
  private callbackDeferred?: CallbackResult;
  private initialReady: Promise<void>;

  constructor(serverName: string, serverUrl: string, oauthMeta: OAuthMetadataInput, options: PilotOAuthProviderOptions = {}) {
    this.serverName = serverName;
    this.serverUrl = serverUrl;
    this.metadataInput = normalizeMetadata(oauthMeta);
    this.secretStore = options.secretStore ?? createSecretStore();
    this.openBrowser = options.openBrowser ?? defaultOpenBrowser;
    this.allowAuthorization = options.allowAuthorization;
    this.callbackHost = options.callbackHost ?? DEFAULT_CALLBACK_HOST;
    assertLoopbackHost(this.callbackHost);
    this.callbackPort = options.port ?? options.callbackPort ?? 0;
    if (!Number.isInteger(this.callbackPort) || this.callbackPort < 0 || this.callbackPort > 65535) {
      throw new Error(`Invalid OAuth callback port: ${this.callbackPort}`);
    }
    this.timeoutMs = options.timeoutMs ?? DEFAULT_TIMEOUT_MS;
    if (!Number.isFinite(this.timeoutMs) || this.timeoutMs <= 0) {
      throw new Error(`Invalid OAuth callback timeout: ${this.timeoutMs}`);
    }
    this.initialReady = this.startCallbackServer();
    // The listener may be intentionally unused when a stored token is present,
    // but startup errors must still be visible to the MCP connection attempt.
    this.initialReady.catch(() => undefined);
  }

  /** Resolves once the initial loopback port has been allocated. */
  get ready(): Promise<void> {
    return this.initialReady;
  }

  /** The currently allocated loopback callback URL. Await ready before use. */
  get redirectUrl(): string {
    return `http://${formatCallbackHost(this.callbackHost)}:${this.callbackPort}${CALLBACK_PATH}`;
  }

  get clientMetadata(): OAuthClientMetadata {
    const clientMetadata: OAuthClientMetadata = {
      redirect_uris: [this.redirectUrl],
      client_name: `mygo-pilot-${this.serverName}`,
      response_types: ["code"],
      grant_types: ["authorization_code"],
      token_endpoint_auth_method: this.metadataInput.clientSecretRequired ? "client_secret_post" : "none",
    };
    if (this.metadataInput.scopes?.length) clientMetadata.scope = this.metadataInput.scopes.join(" ");
    return clientMetadata;
  }

  async clientInformation(): Promise<OAuthClientInformationMixed | undefined> {
    const stored = await this.readJsonAsync<OAuthClientInformationMixed>("client-information");
    if (stored) {
      // An earlier attempt may have registered a different loopback port.
      // Keep its client ID for token refresh, but register the current callback
      // when the user starts a new authorization without a refresh token.
      const needsRegistration = this.allowAuthorization?.() === true &&
        "redirect_uris" in stored && !stored.redirect_uris.includes(this.redirectUrl) &&
        !(await this.tokens())?.refresh_token;
      if (!needsRegistration) return stored;
    }
    if (this.metadataInput.clientId) {
      const configured: OAuthClientInformationMixed = { client_id: this.metadataInput.clientId };
      if (this.metadataInput.clientSecretRequired) {
        const clientSecret = await this.secretStore.getSecret(this.secretName("client-secret"));
        if (clientSecret) configured.client_secret = clientSecret;
      }
      await this.writeJson("client-information", configured);
      return configured;
    }
    if (this.allowAuthorization?.() === false) throw new OAuthInteractionRequiredError();
    return undefined;
  }

  async saveClientInformation(clientInformation: OAuthClientInformationMixed): Promise<void> {
    await this.writeJson("client-information", clientInformation);
  }

  async tokens(): Promise<OAuthTokens | undefined> {
    return this.readJsonAsync<OAuthTokens>("tokens");
  }

  async saveTokens(tokens: OAuthTokens): Promise<void> {
    await this.writeJson("tokens", tokens);
  }

  async saveCodeVerifier(codeVerifier: string): Promise<void> {
    await this.writeJson("code-verifier", codeVerifier);
  }

  async codeVerifier(): Promise<string> {
    const verifier = await this.readJsonAsync<string>("code-verifier");
    if (!verifier) throw new Error("No OAuth code verifier saved");
    return verifier;
  }

  /** SDK auth() uses this cached state to avoid rediscovering configured endpoints. */
  async saveDiscoveryState(state: OAuthDiscoveryState): Promise<void> {
    await this.writeJson("discovery", state);
  }

  async discoveryState(): Promise<OAuthDiscoveryState | undefined> {
    const stored = await this.readJsonAsync<OAuthDiscoveryState>("discovery");
    if (stored) return stored;
    const configured = this.configuredDiscoveryState();
    if (configured) await this.writeJson("discovery", configured);
    return configured;
  }

  /** Persist a fresh state for every authorization attempt. */
  async state(): Promise<string> {
    const state = randomBytes(32).toString("hex");
    await this.writeJson("state", state);
    return state;
  }

  /**
   * Starts the one-shot callback wait and opens the system browser. The SDK
   * expects this method to return after the redirect has been initiated; the
   * caller waits for the actual code through waitForCallback().
   */
  async redirectToAuthorization(authorizationUrl: URL): Promise<void> {
    if (this.allowAuthorization?.() === false) throw new OAuthInteractionRequiredError();
    await this.ensureCallbackServer();
    this.beginCallbackWait();
    try {
      await this.openBrowser(authorizationUrl);
    } catch (error) {
      this.failCallback(error instanceof Error ? error : new Error(String(error)));
      throw error;
    }
  }

  /** Wait for the code/error delivered to the active local callback. */
  async waitForCallback(): Promise<string> {
    if (!this.callbackResult) throw new Error("No OAuth authorization callback is pending");
    return this.callbackResult;
  }

  /** Close the idle listener after a successful non-interactive connection. */
  async closeCallbackServer(): Promise<void> {
    // Explicit teardown must settle a pending authorization immediately, not
    // leave its caller waiting until the five-minute callback timeout.
    if (this.callbackActive) {
      this.callbackActive = false;
      if (this.callbackTimer) clearTimeout(this.callbackTimer);
      this.callbackTimer = undefined;
      this.callbackDeferred?.reject(new Error("OAuth authorization closed"));
      this.callbackDeferred = undefined;
    }
    // Teardown may race initial listen(); do not leak a late-starting server.
    await this.serverStart?.catch(() => undefined);
    if (!this.server || !this.server.listening) return;
    const server = this.server;
    this.server = undefined;
    this.serverStart = undefined;
    await new Promise<void>((resolve) => server.close(() => resolve()));
  }

  async invalidateCredentials(scope: "all" | "client" | "tokens" | "verifier" | "discovery"): Promise<void> {
    const names = scope === "all"
      ? ["client-information", "tokens", "code-verifier", "state", "discovery"]
      : scope === "client"
        ? ["client-information"]
        : scope === "tokens"
          ? ["tokens"]
          : scope === "verifier"
            ? ["code-verifier"]
            : ["discovery"];
    await Promise.all(names.map((name) => this.secretStore.deleteSecret(this.secretName(name))));
  }

  private secretName(part: string): string {
    return `oauth/${this.serverName}/${part}`;
  }

  private async writeJson(part: string, value: unknown): Promise<void> {
    await this.secretStore.setSecret(this.secretName(part), jsonValue(value));
  }

  private async readJsonAsync<T>(part: string): Promise<T | undefined> {
    return parseSecret<T>(await this.secretStore.getSecret(this.secretName(part)));
  }

  private configuredDiscoveryState(): OAuthDiscoveryState | undefined {
    const { authorizeUrl, tokenUrl, registerUrl, scopes, issuer } = this.metadataInput;
    if (!authorizeUrl || !tokenUrl) return undefined;
    const authorizationServerUrl = issuer ?? new URL(tokenUrl).origin;
    const authorizationServerMetadata = {
      issuer: authorizationServerUrl,
      authorization_endpoint: authorizeUrl,
      token_endpoint: tokenUrl,
      ...(registerUrl ? { registration_endpoint: registerUrl } : {}),
      ...(scopes?.length ? { scopes_supported: scopes } : {}),
      response_types_supported: ["code"],
      grant_types_supported: ["authorization_code"],
      token_endpoint_auth_methods_supported: this.metadataInput.clientSecretRequired
        ? ["client_secret_post", "client_secret_basic"]
        : ["none"],
      code_challenge_methods_supported: ["S256"],
    };
    const resourceMetadata = {
      resource: this.serverUrl,
      authorization_servers: [authorizationServerUrl],
      ...(scopes?.length ? { scopes_supported: scopes } : {}),
    };
    return {
      authorizationServerUrl,
      resourceMetadataUrl: undefined,
      resourceMetadata,
      authorizationServerMetadata,
    };
  }

  private startCallbackServer(): Promise<void> {
    const server = createServer((request, response) => {
      void this.handleCallback(request, response).catch(() => {
        // Storage/parse errors must not become an unhandled rejection or leave
        // the HTTP request and authorization promise hanging. Never expose
        // secret-store error details to the browser.
        if (!response.headersSent) response.writeHead(500, { "content-type": "text/html; charset=utf-8" });
        if (!response.writableEnded) response.end(html("Authorization callback failed"));
        this.failCallback(new Error("OAuth callback could not be processed"));
      });
    });
    this.server = server;
    const start = new Promise<void>((resolve, reject) => {
      const onError = (error: Error) => {
        server.off("listening", onListening);
        reject(error);
      };
      const onListening = () => {
        server.off("error", onError);
        const address = server.address();
        if (address && typeof address !== "string") this.callbackPort = address.port;
        resolve();
      };
      server.once("error", onError);
      server.once("listening", onListening);
      server.listen(this.callbackPort, this.callbackHost);
    });
    this.serverStart = start;
    return start;
  }

  private async ensureCallbackServer(): Promise<void> {
    if (this.server?.listening) return;
    if (this.serverStart) {
      await this.serverStart;
      return;
    }
    await this.startCallbackServer();
  }

  private beginCallbackWait(): void {
    if (this.callbackActive) return;
    this.callbackActive = true;
    this.callbackResult = new Promise<string>((resolve, reject) => {
      this.callbackDeferred = { resolve, reject };
    });
    // Avoid an unhandled rejection if a caller abandons the connection after
    // starting the browser. waitForCallback still receives the same promise.
    this.callbackResult.catch(() => undefined);
    this.callbackTimer = setTimeout(() => {
      this.failCallback(new Error(`OAuth callback timed out after ${this.timeoutMs}ms`));
    }, this.timeoutMs);
    this.callbackTimer.unref?.();
  }

  private async handleCallback(request: IncomingMessage, response: ServerResponse): Promise<void> {
    if (request.url === undefined) {
      response.writeHead(404, { "content-type": "text/html; charset=utf-8" });
      response.end(html("Not found"));
      return;
    }
    const parsed = new URL(request.url, `http://${formatCallbackHost(this.callbackHost)}`);
    if (parsed.pathname !== CALLBACK_PATH || request.method !== "GET") {
      response.writeHead(404, { "content-type": "text/html; charset=utf-8" });
      response.end(html("Not found"));
      return;
    }
    if (!this.callbackActive) {
      response.writeHead(409, { "content-type": "text/html; charset=utf-8" });
      response.end(html("No authorization request is pending"));
      return;
    }
    const expectedState = await this.readJsonAsync<string>("state");
    const receivedState = parsed.searchParams.get("state");
    if (!expectedState || !receivedState || !safeEqual(expectedState, receivedState)) {
      response.writeHead(400, { "content-type": "text/html; charset=utf-8" });
      response.end(html("Authorization state mismatch"));
      return;
    }
    const error = parsed.searchParams.get("error");
    if (error) {
      const description = parsed.searchParams.get("error_description") ?? error;
      response.writeHead(400, { "content-type": "text/html; charset=utf-8" });
      response.end(html(`Authorization failed: ${description}`));
      this.failCallback(new Error(`OAuth authorization failed: ${error}${description !== error ? `: ${description}` : ""}`));
      return;
    }
    const code = parsed.searchParams.get("code");
    if (!code) {
      response.writeHead(400, { "content-type": "text/html; charset=utf-8" });
      response.end(html("Authorization callback did not include a code"));
      this.failCallback(new Error("OAuth callback did not include a code"));
      return;
    }
    response.writeHead(200, { "content-type": "text/html; charset=utf-8" });
    response.end(html("Authorization complete. You can close this window."));
    await this.secretStore.deleteSecret(this.secretName("state")).catch(() => undefined);
    this.completeCallback(code);
  }

  private completeCallback(code: string): void {
    if (!this.callbackActive) return;
    this.callbackActive = false;
    if (this.callbackTimer) clearTimeout(this.callbackTimer);
    this.callbackTimer = undefined;
    const deferred = this.callbackDeferred;
    this.callbackDeferred = undefined;
    void this.closeCallbackServer();
    deferred?.resolve(code);
  }

  private failCallback(error: Error): void {
    if (!this.callbackActive) return;
    this.callbackActive = false;
    if (this.callbackTimer) clearTimeout(this.callbackTimer);
    this.callbackTimer = undefined;
    const deferred = this.callbackDeferred;
    this.callbackDeferred = undefined;
    void this.closeCallbackServer();
    deferred?.reject(error);
  }
}

export function createPilotOAuthProvider(
  serverName: string,
  serverUrl: string,
  oauthMeta: OAuthMetadataInput,
  options: PilotOAuthProviderOptions = {},
): PilotOAuthProvider {
  return new PilotOAuthProvider(serverName, serverUrl, oauthMeta, options);
}
