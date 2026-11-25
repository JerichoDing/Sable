import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";
import type { BotSecretEnv } from "../protocol";

const SECRET_NAME_RE = /^[A-Z][A-Z0-9_]{0,63}$/;

export function normalizeSecretName(raw: string): string {
  return String(raw || "")
    .trim()
    .toUpperCase()
    .replace(/^\$+/, "")
    .replace(/^(?:PILOT_SECRET_|DSH_SECRET_)+/, "")
    .replace(/[^A-Z0-9]+/g, "_")
    .replace(/^_+|_+$/g, "")
    .slice(0, 64)
    .replace(/_+$/g, "");
}

export function validSecretName(name: string): boolean {
  return SECRET_NAME_RE.test(name);
}

export function secretEnvMap(secrets: BotSecretEnv[] = []): Record<string, string> {
  const env: Record<string, string> = {};
  for (const s of secrets) {
    const name = normalizeSecretName(s.name);
    if (!validSecretName(name) || Array.from(s.value ?? "").length < 4) continue;
    env[`PILOT_SECRET_${name}`] = s.value;
    env[`DSH_SECRET_${name}`] = s.value;
  }
  return env;
}

function escapeRegExp(s: string): string {
  return s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

function wordChar(ch: string | undefined): boolean {
  return !!ch && /[A-Za-z0-9_]/.test(ch);
}

/**
 * Redacts authorized secret values from tool outputs, logs and outbound prompts,
 * matching DS-Bot's longest-first raw / JSON-escaped / URL-encoded scrubbing.
 */
export function redactSecrets(text: string, secrets: BotSecretEnv[] = []): string {
  if (!text || !secrets.length) return text;
  const pairs: Array<{ variant: string; name: string; boundary: boolean }> = [];
  for (const s of secrets) {
    const name = normalizeSecretName(s.name);
    const val = s.value ?? "";
    if (!validSecretName(name) || val.length < 4) continue;
    const seen = new Set<string>();
    const add = (variant: string, boundary: boolean) => {
      if (!variant || variant.length < 4 || seen.has(variant)) return;
      seen.add(variant);
      pairs.push({ variant, name, boundary });
    };
    const shortRaw = val.length < 8 && wordChar(val[0]) && wordChar(val[val.length - 1]);
    add(val, shortRaw);
    add(JSON.stringify(val).slice(1, -1), false);
    try {
      add(encodeURIComponent(val), false);
    } catch {
      // Malformed surrogate sequences cannot be URI-encoded; raw match still runs.
    }
  }
  if (!pairs.length) return text;
  pairs.sort((a, b) => b.variant.length - a.variant.length);
  let out = text;
  for (const { variant, name, boundary } of pairs) {
    if (!out.includes(variant)) continue;
    const tag = `[secret:${name}]`;
    if (boundary) {
      out = out.replace(new RegExp(`(?<![A-Za-z0-9_])${escapeRegExp(variant)}(?![A-Za-z0-9_])`, "g"), tag);
    } else {
      out = out.split(variant).join(tag);
    }
  }
  return out;
}

const SEALED_KEYS = new Set(["signature", "thinkingSignature", "textSignature", "encrypted_content", "data", "mimeType"]);
const STRUCTURAL_KEYS = new Set(["id", "model", "provider", "api", "role", "type", "name", "toolName", "toolCallId", "tool_call_id", "call_id", "stopReason", "sessionId", "runId", "entryId"]);

export function redactSecretsDeep<T>(value: T, secrets: BotSecretEnv[] = []): T {
  if (!secrets.length || value === null || value === undefined) return value;
  if (typeof value === "string") {
    return (/^data:[^,]+;base64,/.test(value) ? value : redactSecrets(value, secrets)) as T;
  }
  if (Array.isArray(value)) {
    return value.map(item => redactSecretsDeep(item, secrets)) as T;
  }
  if (typeof value !== "object") return value;
  const obj = value as Record<string, unknown>;
  if (obj.thinkingSignature || (obj.type === "thinking" && obj.signature)) {
    return value;
  }
  const copy: Record<string, unknown> = { ...obj };
  for (const [k, v] of Object.entries(obj)) {
    if (SEALED_KEYS.has(k) || STRUCTURAL_KEYS.has(k)) continue;
    copy[k] = redactSecretsDeep(v, secrets);
  }
  return copy as T;
}

export function buildSecretsExtension(secrets: BotSecretEnv[] = []): { name: string; factory: (api: ExtensionAPI) => void } {
  return {
    name: "sable-secrets",
    factory: api => {
      if (!secrets.length) return;
      api.on("message_end", event => ({ message: redactSecretsDeep(event.message, secrets) }));
      api.on("tool_result", event => ({
        content: event.content.map(part =>
          part.type === "text" ? { ...part, text: redactSecrets(part.text, secrets) } : part,
        ),
        details: redactSecretsDeep(event.details, secrets),
        ...(event.structuredContent !== undefined
          ? { structuredContent: redactSecretsDeep(event.structuredContent, secrets) }
          : {}),
      }));
      api.on("context", event => ({
        messages: redactSecretsDeep(event.messages, secrets),
      }));
    },
  };
}
