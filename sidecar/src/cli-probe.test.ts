import { afterEach, describe, expect, test } from "bun:test";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import {
  OFFICIAL_CLI_INTEGRATIONS,
  probeCliIntegrations,
  readCliIntegrationPrefs,
  setCliIntegrationEnabled,
  type CliCommandRunner,
} from "./cli-probe";

const tempDirs: string[] = [];
async function makeProjectDir(): Promise<string> {
  const dir = await mkdtemp(join(tmpdir(), "sable-cli-probe-"));
  tempDirs.push(dir);
  return dir;
}

afterEach(async () => {
  while (tempDirs.length > 0) {
    await rm(tempDirs.pop()!, { recursive: true, force: true });
  }
});

describe("cli-probe concurrent official CLI detection & project toggles", () => {
  test("probes gh, lark-cli, wecom-cli, dws concurrently and handles auth/notFound/timeout states", async () => {
    const projectRoot = await makeProjectDir();
    let inFlight = 0;
    let maxInFlight = 0;

    const fakeRunner: CliCommandRunner = async (command, _args, _timeoutMs) => {
      inFlight += 1;
      maxInFlight = Math.max(maxInFlight, inFlight);
      try {
        if (command === "gh") {
          await new Promise((r) => setTimeout(r, 20));
          return {
            exitCode: 0,
            stdout: "github.com\n  ✓ Logged in to github.com account octocat (keyring)",
            stderr: "",
          };
        }
        if (command === "lark-cli") {
          await new Promise((r) => setTimeout(r, 20));
          return { exitCode: 1, stdout: "", stderr: "Not logged in" };
        }
        if (command === "wecom-cli") {
          return { exitCode: null, stdout: "", stderr: "spawn ENOENT", notFound: true };
        }
        if (command === "dws") {
          // Hang longer than probe timeout to verify hard cutoff.
          await new Promise((r) => setTimeout(r, 500));
          return { exitCode: 0, stdout: "ok", stderr: "" };
        }
        return { exitCode: 1, stdout: "", stderr: "unknown" };
      } finally {
        inFlight -= 1;
      }
    };

    const start = Date.now();
    const statuses = await probeCliIntegrations({
      projectRoot,
      timeoutMs: 80,
      runner: fakeRunner,
      now: () => 1700000000000,
    });
    const elapsed = Date.now() - start;

    expect(statuses.map((s) => s.id)).toEqual(OFFICIAL_CLI_INTEGRATIONS.map((d) => d.id));
    // All 4 ran concurrently and timed out cleanly within ~80ms, not 500ms+
    expect(maxInFlight).toBeGreaterThanOrEqual(3);
    expect(elapsed).toBeLessThan(300);

    const byId = Object.fromEntries(statuses.map((s) => [s.id, s]));
    expect(byId.gh).toMatchObject({
      installed: true,
      authenticated: true,
      enabled: true,
      connected: true,
      account: "octocat",
    });
    expect(byId["lark-cli"]).toMatchObject({
      installed: true,
      authenticated: false,
      enabled: true,
      connected: false,
    });
    expect(byId["wecom-cli"]).toMatchObject({
      installed: false,
      authenticated: false,
      connected: false,
    });
    expect(byId.dws).toMatchObject({
      installed: true,
      authenticated: false,
      timedOut: true,
      connected: false,
    });
  });

  test("persists per-project enabled/disabled toggles and reflects them in connected state", async () => {
    const projectRoot = await makeProjectDir();

    await setCliIntegrationEnabled({ projectRoot, id: "gh", enabled: false });
    await setCliIntegrationEnabled({ projectRoot, id: "lark-cli", enabled: true });

    const prefs = await readCliIntegrationPrefs(join(projectRoot, ".pi", "cli-integrations.json"));
    expect(prefs).toEqual({ gh: false, "lark-cli": true });

    const allAuthedRunner: CliCommandRunner = async () => ({
      exitCode: 0,
      stdout: "Logged in as tester",
      stderr: "",
    });

    const statuses = await probeCliIntegrations({
      projectRoot,
      runner: allAuthedRunner,
      timeoutMs: 500,
    });

    const gh = statuses.find((s) => s.id === "gh")!;
    const lark = statuses.find((s) => s.id === "lark-cli")!;
    expect(gh.authenticated).toBe(true);
    expect(gh.enabled).toBe(false);
    expect(gh.connected).toBe(false);

    expect(lark.authenticated).toBe(true);
    expect(lark.enabled).toBe(true);
    expect(lark.connected).toBe(true);
  });
});
