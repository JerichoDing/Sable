// MCP OAuth bridge built on @earendil-works/pi-mcp/oauth backed by Sable's SecretStore (Keychain).
import { execFile } from "node:child_process";
import {
  completeMcpSignIn,
  createMcpAuthProvider,
  listenForLoopbackSignIn,
  McpOAuthAuthorizationRequiredError,
  startMcpSignIn,
  waitForLoopbackSignIn,
  type McpAuthProvider,
  type McpOAuthServerStore,
  type McpOAuthSettings,
  type McpOAuthState,
  type OAuthChallenge,
  type OAuthDiscoveryState,
} from "@earendil-works/pi-mcp/oauth";
import { createSecretStore, type SecretStore } from "./keychain";
import type { OAuthMeta } from "./protocol";

const CALLBACK_PATH = "/oauth-callback";
const DEFAULT_CALLBACK_HOST = "127.0.0.1";
const DEFAULT_TIMEOUT_MS = 5 * 60 * 1000;

export { McpOAuthAuthorizationRequiredError };

type OpenBrowser = (url: URL) => void | Promise<void>;

export type OAuthMetadataInput = OAuthMeta & {
  issuer?: string;
  authorization_endpoint?: string;
  token_endpoint?: string;
  registration_endpoint?: string;
  scopes_supported?: string[];
};

export interface PilotMcpOAuthOptions {
  secretStore?: SecretStore;
  openBrowser?: OpenBrowser;
  callbackHost?: string;
  port?: number;
  timeoutMs?: number;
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

function normalizeMetadata(meta: OAuthMetadataInput) {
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

function configuredDiscoveryState(serverUrl: string, meta: ReturnType<typeof normalizeMetadata>): OAuthDiscoveryState | undefined {
  const { authorizeUrl, tokenUrl, registerUrl, scopes, issuer } = meta;
  if (!authorizeUrl || !tokenUrl) return undefined;
  const authorizationServerUrl = issuer ?? new URL(tokenUrl).origin;
  return {
    authorizationServerUrl,
    resourceMetadata: {
      resource: serverUrl,
      authorization_servers: [authorizationServerUrl],
      ...(scopes?.length ? { scopes_supported: scopes } : {}),
    },
    authorizationServerMetadata: {
      issuer: authorizationServerUrl,
      authorization_endpoint: authorizeUrl,
      token_endpoint: tokenUrl,
      ...(registerUrl ? { registration_endpoint: registerUrl } : {}),
      ...(scopes?.length ? { scopes_supported: scopes } : {}),
      response_types_supported: ["code"],
      grant_types_supported: ["authorization_code"],
      token_endpoint_auth_methods_supported: meta.clientSecretRequired
        ? ["client_secret_post", "client_secret_basic"]
        : ["none"],
      code_challenge_methods_supported: ["S256"],
    },
  };
}

function escapeHtml(text: string): string {
  return text.replace(/[&<>"']/g, (ch) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[ch] ?? ch));
}

function renderCallbackPage(page: { ok: boolean; message?: string; details?: string }): string {
  const text = page.ok
    ? "Authorization complete. You can close this window."
    : page.details
      ? `${page.message ?? "Authorization failed"}: ${page.details}`
      : (page.message ?? "Authorization failed");
  return `<!doctype html><title>MCP authorization</title><p>${escapeHtml(text)}</p>`;
}

const refreshLocks = new Map<string, Promise<void>>();

/** Per-server OAuth state store persisted in Sable's SecretStore (Keychain / fallback file). */
export class KeychainOAuthStore implements McpOAuthServerStore {
  private readonly meta: ReturnType<typeof normalizeMetadata>;

  constructor(
    private readonly identity: string,
    private readonly serverUrl: string,
    oauthMeta: OAuthMetadataInput = {},
    private readonly secretStore: SecretStore = createSecretStore(),
  ) {
    this.meta = normalizeMetadata(oauthMeta);
  }

  private stateKey(): string {
    return `oauth/${this.identity}/oauth-state`;
  }

  async load(): Promise<McpOAuthState | undefined> {
    const raw = await this.secretStore.getSecret(this.stateKey());
    let stored: McpOAuthState | undefined;
    if (raw !== null) {
      try {
        const parsed = JSON.parse(raw) as McpOAuthState;
        if (parsed && typeof parsed === "object" && parsed.serverUrl === this.serverUrl) {
          stored = parsed;
        }
      } catch {
        // Corrupt state must not make every connector unusable; next sign-in replaces it.
        stored = undefined;
      }
    }
    const configured = configuredDiscoveryState(this.serverUrl, this.meta);
    if (configured && !stored?.discovery) {
      return { serverUrl: this.serverUrl, ...stored, discovery: configured };
    }
    return stored;
  }

  async save(state: McpOAuthState): Promise<void> {
    await this.secretStore.setSecret(this.stateKey(), JSON.stringify(state));
  }

  async clear(): Promise<void> {
    await Promise.all([
      this.secretStore.deleteSecret(this.stateKey()),
      this.secretStore.deleteSecret(`oauth/${this.identity}/client-secret`),
    ]);
  }

  async withRefreshLock<T>(fn: () => Promise<T>): Promise<T> {
    const prev = refreshLocks.get(this.identity) ?? Promise.resolve();
    let release!: () => void;
    const next = new Promise<void>((resolve) => { release = resolve; });
    const chain = prev.then(() => next);
    refreshLocks.set(this.identity, chain);
    await prev;
    try {
      return await fn();
    } finally {
      release();
      if (refreshLocks.get(this.identity) === chain) refreshLocks.delete(this.identity);
    }
  }
}

export async function resolveOAuthSettings(
  identity: string,
  oauthMeta: OAuthMetadataInput,
  options: PilotMcpOAuthOptions = {},
): Promise<McpOAuthSettings> {
  const meta = normalizeMetadata(oauthMeta);
  const callbackHost = options.callbackHost ?? DEFAULT_CALLBACK_HOST;
  assertLoopbackHost(callbackHost);
  const port = options.port;
  if (port !== undefined && (!Number.isInteger(port) || port < 0 || port > 65535)) {
    throw new Error(`Invalid OAuth callback port: ${port}`);
  }
  const secretStore = options.secretStore ?? createSecretStore();
  let clientSecret: string | undefined;
  if (meta.clientSecretRequired) {
    clientSecret = (await secretStore.getSecret(`oauth/${identity}/client-secret`)) ?? undefined;
  }
  const hostFormatted = formatCallbackHost(callbackHost);
  const callbackUrl = port && port > 0
    ? `http://${hostFormatted}:${port}${CALLBACK_PATH}`
    : `http://${hostFormatted}${CALLBACK_PATH}`;
  return {
    ...(meta.clientId ? { clientId: meta.clientId } : {}),
    ...(clientSecret ? { clientSecret } : {}),
    ...(meta.scopes?.length ? { scope: meta.scopes.join(" ") } : {}),
    callbackUrl,
    ...(port && port > 0 ? { callbackPort: port } : {}),
  };
}

export interface PilotMcpAuthHandle {
  authProvider: McpAuthProvider;
  store: KeychainOAuthStore;
  lastChallenge(): OAuthChallenge | undefined;
  signIn(signal?: AbortSignal): Promise<void>;
}

/** Build a non-interactive pi-mcp AuthProvider + explicit interactive loopback sign-in helper. */
export async function createPilotMcpAuth(
  serverName: string,
  identity: string,
  serverUrl: string,
  oauthMeta: OAuthMetadataInput,
  options: PilotMcpOAuthOptions = {},
): Promise<PilotMcpAuthHandle> {
  const secretStore = options.secretStore ?? createSecretStore();
  const store = new KeychainOAuthStore(identity, serverUrl, oauthMeta, secretStore);
  const settings = await resolveOAuthSettings(identity, oauthMeta, { ...options, secretStore });
  const clientName = `sable-${serverName}`;
  const openBrowser = options.openBrowser ?? defaultOpenBrowser;
  const timeoutMs = options.timeoutMs ?? DEFAULT_TIMEOUT_MS;
  if (!Number.isFinite(timeoutMs) || timeoutMs <= 0) {
    throw new Error(`Invalid OAuth callback timeout: ${timeoutMs}`);
  }
  let challenge: OAuthChallenge | undefined;
  const authProvider = createMcpAuthProvider({
    serverUrl,
    store,
    clientName,
    settings: () => settings,
    onChallenge: (next) => { challenge = next; },
  });

  const signIn = async (signal?: AbortSignal): Promise<void> => {
    const loopback = await listenForLoopbackSignIn({
      serverUrl,
      store,
      settings,
      renderPage: renderCallbackPage,
    });
    const timeoutController = new AbortController();
    const timer = setTimeout(() => timeoutController.abort(), timeoutMs);
    timer.unref?.();
    const combinedSignal = signal ? AbortSignal.any([signal, timeoutController.signal]) : timeoutController.signal;
    try {
      const signInOptions = {
        serverUrl,
        store,
        settings,
        clientName,
        redirectUrl: loopback.redirectUrl,
        challenge,
        signal: combinedSignal,
      };
      const started = await startMcpSignIn(signInOptions);
      if (started.kind === "authorized") return;
      const wait = waitForLoopbackSignIn({
        callback: loopback.callback,
        authorization: started,
        signal: combinedSignal,
      });
      // Prevent unhandled rejection if openBrowser throws before wait is awaited.
      wait.catch(() => undefined);
      await openBrowser(new URL(started.authorizationUrl));
      const response = await wait;
      await completeMcpSignIn({ ...signInOptions, authorization: started, response });
    } finally {
      clearTimeout(timer);
      await loopback.callback.close().catch(() => undefined);
    }
  };

  return {
    authProvider,
    store,
    lastChallenge: () => challenge,
    signIn,
  };
}
