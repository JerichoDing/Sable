// Concurrent official CLI integration probe (`gh`, `lark-cli`, `wecom-cli`, `dws`)
// with strict 2-second timeout per probe and per-project enabled/disabled persistence.
import { execFile } from "node:child_process";
import { randomUUID } from "node:crypto";
import { mkdir, readFile, rename, rm, writeFile } from "node:fs/promises";
import { dirname, join } from "node:path";

export type OfficialCliId = "gh" | "lark-cli" | "wecom-cli" | "dws";

export interface CliIntegrationDefinition {
  id: OfficialCliId;
  name: string;
  command: string;
  probeArgs: string[];
  versionArgs: string[];
  docsUrl: string;
}

export interface CliCommandResult {
  exitCode: number | null;
  stdout: string;
  stderr: string;
  timedOut?: boolean;
  notFound?: boolean;
}

export type CliCommandRunner = (
  command: string,
  args: string[],
  timeoutMs: number,
) => Promise<CliCommandResult>;

export interface CliIntegrationStatus {
  id: OfficialCliId;
  name: string;
  command: string;
  installed: boolean;
  authenticated: boolean;
  enabled: boolean;
  /** True when installed, authenticated, AND enabled for the current project. */
  connected: boolean;
  version?: string;
  account?: string;
  detail?: string;
  timedOut?: boolean;
  checkedAt: number;
}

export interface CliProbeOptions {
  /** Timeout per CLI probe in ms (default 2000). */
  timeoutMs?: number;
  /** Injectable command runner for deterministic tests. */
  runner?: CliCommandRunner;
  /** Optional custom list of CLI definitions to probe. */
  definitions?: readonly CliIntegrationDefinition[];
  /** Project root for reading per-project enabled/disabled toggles. */
  projectRoot?: string;
  /** Explicit path to preferences file (overrides `<projectRoot>/.pi/cli-integrations.json`). */
  prefsPath?: string;
  now?: () => number;
}

export const DEFAULT_CLI_PROBE_TIMEOUT_MS = 2_000;

export const OFFICIAL_CLI_INTEGRATIONS: readonly CliIntegrationDefinition[] = [
  {
    id: "gh",
    name: "GitHub CLI",
    command: "gh",
    probeArgs: ["auth", "status"],
    versionArgs: ["--version"],
    docsUrl: "https://cli.github.com/",
  },
  {
    id: "lark-cli",
    name: "飞书 CLI",
    command: "lark-cli",
    probeArgs: ["auth", "status"],
    versionArgs: ["--version"],
    docsUrl: "https://www.feishu.cn/feishu-cli",
  },
  {
    id: "wecom-cli",
    name: "企业微信 CLI",
    command: "wecom-cli",
    probeArgs: ["auth", "status"],
    versionArgs: ["--version"],
    docsUrl: "https://open.work.weixin.qq.com/help2/pc/21676",
  },
  {
    id: "dws",
    name: "钉钉 CLI",
    command: "dws",
    probeArgs: ["auth", "status"],
    versionArgs: ["--version"],
    docsUrl: "https://github.com/DingTalk-Real-AI/dingtalk-workspace-cli",
  },
];

/** Default command runner using child_process.execFile with hard timeout enforcement. */
export function defaultCliRunner(
  command: string,
  args: string[],
  timeoutMs: number,
): Promise<CliCommandResult> {
  return new Promise((resolve) => {
    let settled = false;
    const finish = (res: CliCommandResult) => {
      if (settled) return;
      settled = true;
      resolve(res);
    };

    const child = execFile(
      command,
      args,
      {
        timeout: timeoutMs,
        maxBuffer: 256 * 1024,
        killSignal: "SIGKILL",
      },
      (error, stdout, stderr) => {
        const errObj = error as (NodeJS.ErrnoException & { killed?: boolean; code?: number | string }) | null;
        if (errObj?.code === "ENOENT") {
          finish({ exitCode: null, stdout: "", stderr: errObj.message, notFound: true });
          return;
        }
        if (errObj?.killed) {
          finish({ exitCode: null, stdout: String(stdout ?? ""), stderr: String(stderr ?? ""), timedOut: true });
          return;
        }
        const exitCode = errObj
          ? typeof errObj.code === "number"
            ? errObj.code
            : 1
          : 0;
        finish({
          exitCode,
          stdout: String(stdout ?? ""),
          stderr: String(stderr ?? ""),
        });
      },
    );

    // Belt-and-suspenders timer in case child ignores kill or lingers.
    const guard = setTimeout(() => {
      try {
        child.kill("SIGKILL");
      } catch {
        // ignore
      }
      finish({ exitCode: null, stdout: "", stderr: `Timed out after ${timeoutMs}ms`, timedOut: true });
    }, timeoutMs + 50);
    if (typeof guard === "object" && "unref" in guard) {
      guard.unref();
    }
    child.once("exit", () => clearTimeout(guard));
    child.once("error", () => clearTimeout(guard));
  });
}

function runWithTimeoutGuard(
  runner: CliCommandRunner,
  command: string,
  args: string[],
  timeoutMs: number,
): Promise<CliCommandResult> {
  return new Promise((resolve) => {
    let settled = false;
    const timer = setTimeout(() => {
      if (settled) return;
      settled = true;
      resolve({
        exitCode: null,
        stdout: "",
        stderr: `Probe timed out after ${timeoutMs}ms`,
        timedOut: true,
      });
    }, timeoutMs);
    if (typeof timer === "object" && "unref" in timer) {
      timer.unref();
    }

    runner(command, args, timeoutMs)
      .then((res) => {
        if (settled) return;
        settled = true;
        clearTimeout(timer);
        resolve(res);
      })
      .catch((err) => {
        if (settled) return;
        settled = true;
        clearTimeout(timer);
        const code = (err as NodeJS.ErrnoException | undefined)?.code;
        resolve({
          exitCode: null,
          stdout: "",
          stderr: err instanceof Error ? err.message : String(err),
          notFound: code === "ENOENT",
        });
      });
  });
}

function extractAccountHint(output: string): string | undefined {
  const patterns = [
    /Logged in to [^\s]+ account\s+([^\s(]+)/i,
    /Logged in as\s+([^\s(]+)/i,
    /Account:\s*([^\s]+)/i,
    /User:\s*([^\s]+)/i,
  ];
  for (const re of patterns) {
    const m = re.exec(output);
    if (m?.[1]) return m[1];
  }
  return undefined;
}

function firstLine(text: string): string | undefined {
  const line = text
    .split(/\r?\n/)
    .map((l) => l.trim())
    .find(Boolean);
  return line ? line.slice(0, 200) : undefined;
}

// ---------------------------------------------------------------------------
// Per-project CLI enabled/disabled preference persistence
// ---------------------------------------------------------------------------

interface CliPrefsFile {
  enabled: Record<string, boolean>;
}

export function defaultCliPrefsPath(projectRoot: string): string {
  return join(projectRoot, ".pi", "cli-integrations.json");
}

export async function readCliIntegrationPrefs(prefsPath: string): Promise<Record<string, boolean>> {
  try {
    const raw = await readFile(prefsPath, "utf8");
    const parsed = JSON.parse(raw) as Partial<CliPrefsFile>;
    if (!parsed || typeof parsed !== "object" || !parsed.enabled || typeof parsed.enabled !== "object") {
      return {};
    }
    const out: Record<string, boolean> = {};
    for (const [k, v] of Object.entries(parsed.enabled)) {
      if (typeof v === "boolean") out[k] = v;
    }
    return out;
  } catch (err) {
    if ((err as NodeJS.ErrnoException).code === "ENOENT") return {};
    throw err;
  }
}

export async function setCliIntegrationEnabled(
  options: { projectRoot?: string; prefsPath?: string; id: OfficialCliId; enabled: boolean },
): Promise<Record<string, boolean>> {
  const path = options.prefsPath ?? (options.projectRoot ? defaultCliPrefsPath(options.projectRoot) : "");
  if (!path) throw new Error("projectRoot or prefsPath is required");
  if (!OFFICIAL_CLI_INTEGRATIONS.some((d) => d.id === options.id)) {
    throw new Error(`Unknown CLI integration: ${options.id}`);
  }
  const current = await readCliIntegrationPrefs(path);
  current[options.id] = options.enabled;
  await mkdir(dirname(path), { recursive: true });
  const tmp = `${path}.${randomUUID()}.tmp`;
  try {
    await writeFile(tmp, JSON.stringify({ enabled: current }, null, 2) + "\n", { mode: 0o600, flag: "wx" });
    await rename(tmp, path);
  } finally {
    await rm(tmp, { force: true }).catch(() => undefined);
  }
  return current;
}

/** Probe a single official CLI within `timeoutMs`. */
export async function probeSingleCli(
  def: CliIntegrationDefinition,
  enabled: boolean,
  options: { timeoutMs: number; runner: CliCommandRunner; now: () => number },
): Promise<CliIntegrationStatus> {
  const res = await runWithTimeoutGuard(options.runner, def.command, def.probeArgs, options.timeoutMs);
  const checkedAt = options.now();

  if (res.notFound) {
    return {
      id: def.id,
      name: def.name,
      command: def.command,
      installed: false,
      authenticated: false,
      enabled,
      connected: false,
      detail: `${def.command} is not installed`,
      checkedAt,
    };
  }

  if (res.timedOut) {
    return {
      id: def.id,
      name: def.name,
      command: def.command,
      installed: true,
      authenticated: false,
      enabled,
      connected: false,
      timedOut: true,
      detail: `Probe timed out after ${options.timeoutMs}ms`,
      checkedAt,
    };
  }

  const combined = `${res.stdout}\n${res.stderr}`.trim();
  const authenticated = res.exitCode === 0;
  const account = authenticated ? extractAccountHint(combined) : undefined;

  return {
    id: def.id,
    name: def.name,
    command: def.command,
    installed: true,
    authenticated,
    enabled,
    connected: authenticated && enabled,
    ...(account ? { account } : {}),
    ...(firstLine(combined) ? { detail: firstLine(combined) } : {}),
    checkedAt,
  };
}

/**
 * Concurrently probe all official CLIs (`gh`, `lark-cli`, `wecom-cli`, `dws`) with
 * a 2-second timeout per probe, merged with per-project enabled/disabled preferences.
 */
export async function probeCliIntegrations(options: CliProbeOptions = {}): Promise<CliIntegrationStatus[]> {
  const timeoutMs = Math.max(10, options.timeoutMs ?? DEFAULT_CLI_PROBE_TIMEOUT_MS);
  const runner = options.runner ?? defaultCliRunner;
  const defs = options.definitions ?? OFFICIAL_CLI_INTEGRATIONS;
  const now = options.now ?? (() => Date.now());

  const prefsPath = options.prefsPath ?? (options.projectRoot ? defaultCliPrefsPath(options.projectRoot) : undefined);
  const prefs = prefsPath ? await readCliIntegrationPrefs(prefsPath) : {};

  return Promise.all(
    defs.map((def) => {
      // Default to enabled when not explicitly disabled in project prefs.
      const enabled = prefs[def.id] ?? true;
      return probeSingleCli(def, enabled, { timeoutMs, runner, now });
    }),
  );
}
