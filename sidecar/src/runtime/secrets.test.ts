import { expect, test } from "bun:test";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import type { SessionRequest } from "../protocol";
import { sessionRoutes } from "../rpc/sessions";
import { fakeSession, makeCtx, type FakeSession } from "../rpc/testing";
import { normalizeSecretName, redactSecrets, redactSecretsDeep, secretEnvMap } from "./secrets";
import { scopedAgentRoot } from "./store";

test("secrets normalize names, inject PILOT/DSH env, and redact raw/escaped/urlencoded values", () => {
  expect(normalizeSecretName("github-token")).toBe("GITHUB_TOKEN");
  expect(normalizeSecretName("$PILOT_SECRET_github_token")).toBe("GITHUB_TOKEN");
  expect(normalizeSecretName("DSH_SECRET_OPENAI_KEY")).toBe("OPENAI_KEY");
  const secrets = [
    { name: "GITHUB_TOKEN", value: "ghp_superSecretValue12345" },
    { name: "PIN_CODE", value: "abcd12" },
    { name: "TINY", value: "abc" },
    { name: "QUOTE_KEY", value: 'sec"ret/val+1' },
  ];
  const env = secretEnvMap(secrets);
  expect(env.PILOT_SECRET_GITHUB_TOKEN).toBe("ghp_superSecretValue12345");
  expect(env.DSH_SECRET_GITHUB_TOKEN).toBe("ghp_superSecretValue12345");

  expect(redactSecrets("token=ghp_superSecretValue12345 Tiny=abc", secrets)).toBe("token=[secret:GITHUB_TOKEN] Tiny=abc");
  // Short 4-7 char secret respects word boundaries so ordinary words aren't mangled.
  expect(redactSecrets("prefix_abcd12_suffix vs abcd12!", secrets)).toBe("prefix_abcd12_suffix vs [secret:PIN_CODE]!");
  // JSON-escaped and URL-encoded forms are redacted too.
  expect(redactSecrets(JSON.stringify({ k: 'sec"ret/val+1' }), secrets)).toContain("[secret:QUOTE_KEY]");
  expect(redactSecrets(`https://example.com?k=${encodeURIComponent('sec"ret/val+1')}`, secrets)).toContain("[secret:QUOTE_KEY]");

  const event = redactSecretsDeep(
    { id: "ghp_superSecretValue12345", text: "leak ghp_superSecretValue12345" },
    secrets,
  );
  // Structural IDs stay intact; text payloads are scrubbed.
  expect(event.id).toBe("ghp_superSecretValue12345");
  expect(event.text).toBe("leak [secret:GITHUB_TOKEN]");
});

test("idle scoped session refreshes live instance when botSecrets or protectedPaths change", async () => {
  const root = await mkdtemp(join(tmpdir(), "pilot-secret-lifecycle-"));
  const baseReq: SessionRequest = {
    projectRoot: root,
    sessionId: "bot-secret-live",
    scope: { teamId: "t", botId: "b", contextId: "c" },
    reuseLive: true,
    botConfig: { name: "Coder", instructions: "Ship code", revision: 1 },
  };
  const created: FakeSession[] = [];
  const requests: SessionRequest[] = [];
  const { ctx } = makeCtx(async request => {
    requests.push(request);
    const session = fakeSession(request.sessionId!);
    created.push(session);
    return { session };
  });
  try {
    await sessionRoutes.createSession(baseReq, ctx);
    expect(created).toHaveLength(1);

    // Granting a secret without bumping Bot revision replaces the idle live session cleanly.
    const withSecret: SessionRequest = {
      ...baseReq,
      botSecrets: [{ name: "GITHUB_TOKEN", value: "ghp_liveInjected9876" }],
      protectedPaths: [join(root, "private-sibling")],
    };
    await sessionRoutes.createSession(withSecret, ctx);
    expect(created).toHaveLength(2);
    expect(created[0]!.calls).toEqual(["replay", "close"]);
    expect(requests[1]!.botSecrets).toEqual([{ name: "GITHUB_TOKEN", value: "ghp_liveInjected9876" }]);
    expect(requests[1]!.protectedPaths).toEqual([join(root, "private-sibling")]);
  } finally {
    await sessionRoutes.closeSession({ sessionId: baseReq.sessionId! }, ctx);
    await rm(scopedAgentRoot(baseReq), { recursive: true, force: true });
    await rm(root, { recursive: true, force: true });
  }
});
