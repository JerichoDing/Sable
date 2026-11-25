import { randomBytes, createHmac } from "node:crypto";

const tokenPattern = /\{\{PILOT_[A-Z]+_[a-f0-9]{24}\}\}/g;
const secretField = String.raw`(?:api[_-]?key|(?:access|refresh|auth|api)[_-]?token|token|(?:client[_-]?)?secret(?:[_-]?key)?|private[_-]?key|password|passwd|authorization)`;
const secretFieldName = new RegExp(`^${secretField}$`, "i");
const rules: [string, RegExp, number?][] = [
  ["KEY", /-----BEGIN (?:RSA |EC |OPENSSH )?PRIVATE KEY-----[\s\S]*?-----END (?:RSA |EC |OPENSSH )?PRIVATE KEY-----/g],
  ["KEY", /\b(?:sk-[a-zA-Z0-9_-]{12,}|gh[pousr]_[a-zA-Z0-9]{20,}|github_pat_[a-zA-Z0-9_]{20,}|AKIA[A-Z0-9]{16})\b/g],
  ["SECRET", new RegExp(String.raw`\b${secretField}["']?\s*[=:]\s*"((?:\\.|[^"\\])+)"`, "gi"), 1],
  ["SECRET", new RegExp(String.raw`\b${secretField}["']?\s*[=:]\s*'((?:\\.|[^'\\])+)'`, "gi"), 1],
  ["SECRET", new RegExp(String.raw`\b${secretField}["']?\s*[=:]\s*([^\s"',;}]+)`, "gi"), 1],
  ["SECRET", /\bBearer\s+([a-zA-Z0-9._~+/-]+=*)/gi, 1],
  ["SECRET", /\b[a-z][a-z0-9+.-]*:\/\/[^\s/:@]+:([^\s/@]+)@/gi, 1],
  ["EMAIL", /\b[A-Z0-9._%+-]+@[A-Z0-9.-]+\.[A-Z]{2,}\b/gi],
  ["PHONE", /(?<!\d)(?:\+?86[ -]?)?1[3-9]\d{9}(?!\d)/g],
];

/** Per-session, memory-only, exact-match reversible tokens. Never exported. */
export class MaskingSession {
  private salt = randomBytes(32);
  private originals = new Map<string, string>();
  private tokens = new Map<string, string>();
  private replacement?: RegExp;
  mask(text: string, words: string[] = []): string {
    // Discover first, then replace longest-first. Once known, a value is also
    // hidden in later turns without its original "password=" context.
    const discover = (s: string) => {
      for (const word of words) if (word && s.includes(word)) this.token(word, "WORD");
      for (const [kind, pattern, group] of rules) {
        for (const hit of s.matchAll(pattern)) this.token(hit[group ?? 0]!, kind);
      }
    };
    const parts = text.split(/(\{\{PILOT_[A-Z]+_[a-f0-9]{24}\}\})/g);
    for (let i = 0; i < parts.length; i += 2) discover(parts[i]!);
    if (!this.tokens.size) return text;
    const pattern = this.replacement ??= new RegExp([...this.tokens.keys()].sort((a, b) => b.length - a.length).map(escapeRegex).join("|"), "g");
    for (let i = 0; i < parts.length; i += 2) parts[i] = parts[i]!.replace(pattern, v => this.tokens.get(v)!);
    return parts.join("");
  }
  private token(value: string, kind: string): string {
    if (this.tokens.has(value)) return this.tokens.get(value)!;
    if (this.tokens.size >= 10000) throw new Error("脱敏映射已达上限，请新建会话后重试");
    const token = `{{PILOT_${kind}_${createHmac("sha256", this.salt).update(value).digest("hex").slice(0, 24)}}}`;
    if (this.originals.has(token) && this.originals.get(token) !== value) throw new Error("脱敏占位符冲突");
    this.tokens.set(value, token); this.originals.set(token, value); this.replacement = undefined;
    return token;
  }
  restore(text: string, jsonFragment = false): string {
    return text.replace(tokenPattern, token => {
      const value = this.originals.get(token);
      return value === undefined ? token : jsonFragment ? JSON.stringify(value).slice(1, -1) : value;
    });
  }
  /** Hold only a possible token suffix; each content index owns its buffer. */
  stable(text: string): string {
    const at = text.lastIndexOf("{{PILOT_");
    if (at >= 0 && !text.slice(at).includes("}}") && text.length - at < 80) return text.slice(0, at);
    for (let n = Math.min(text.length, 8); n > 0; n--) {
      if ("{{PILOT_".startsWith(text.slice(-n))) return text.slice(0, -n);
    }
    return text;
  }
  clear() { this.originals.clear(); this.tokens.clear(); this.salt.fill(0); this.replacement = undefined; }
}
function escapeRegex(s: string) { return s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"); }

const sealed = new Set(["signature", "thinkingSignature", "textSignature", "encrypted_content", "data", "mimeType"]);
const structural = new Set(["id", "model", "provider", "api", "role", "type", "name", "toolName", "toolCallId", "tool_call_id", "call_id", "stopReason"]);
/** Walk string VALUES, never schema keys, opaque IDs, signatures or image bytes.
 * Tool arguments are user data even when named name/type/id. JSON argument
 * strings are decoded first, so replacement of quotes/backslashes stays valid. */
export function transformText<T>(value: T, fn: (s: string) => string, userData = false): T {
  if (typeof value === "string") return (!userData && /^data:[^,]+;base64,/.test(value) ? value : fn(value)) as T;
  if (Array.isArray(value)) return value.map(v => transformText(v, fn, userData)) as T;
  if (!value || typeof value !== "object") return value;
  // Signed reasoning is opaque protocol data; rewriting it invalidates replay.
  if (!userData && ((value as any).thinkingSignature || ((value as any).type === "thinking" && (value as any).signature))) return structuredClone(value);
  return { ...value, ...Object.fromEntries(Object.entries(value).map(([key, v]) => {
    if (!userData && (sealed.has(key) || structural.has(key))) return [key, v];
    const args = userData || key === "arguments" || (key === "input" && (value as any).type === "tool_use");
    if (key === "arguments" && typeof v === "string") {
      try { return [key, JSON.stringify(transformText(JSON.parse(v), fn, true))]; }
      catch { return [key, fn(v)]; }
    }
    return [key, transformText(v, fn, args)];
  })) } as T;
}

/** Discover secret-valued fields even when the surrounding key is omitted in
 * a later occurrence. Skip opaque media/signatures during discovery. */
export function discoverFields(value: unknown, session: MaskingSession, words: string[]) {
  if (!value || typeof value !== "object") return;
  for (const [key, child] of Object.entries(value)) {
    if (sealed.has(key)) continue;
    if (secretFieldName.test(key) && typeof child === "string" && child) session.mask(child, [...words, child]);
    if (key === "arguments" && typeof child === "string") {
      try { discoverFields(JSON.parse(child), session, words); } catch { /* incomplete JSON */ }
    } else discoverFields(child, session, words);
  }
}
export function scrubLog(value: unknown, session: MaskingSession, words: string[]) {
  discoverFields(value, session, words);
  logSafe(value, session, words); // discover before replacement across fields
  return logSafe(value, session, words);
}

/** Logs never export binary blobs, sealed reasoning or authentication headers. */
export function logSafe(value: unknown, masker: MaskingSession, words: string[]): unknown {
  if (typeof value === "string") return value.startsWith("data:") ? "[BINARY OMITTED]" : masker.mask(value, words);
  if (Array.isArray(value)) return value.map(v => logSafe(v, masker, words));
  if (!value || typeof value !== "object") return value;
  return Object.fromEntries(Object.entries(value).map(([key, v]) => [key,
    key === "headers" && v && typeof v === "object" ? Object.fromEntries(Object.entries(v).filter(([k]) => /^(?:content-type|request-id|x-request-id|retry-after|x-ratelimit-[a-z-]+)$/i.test(k)).map(([k, val]) => [k, logSafe(val, masker, words)])) :
    /^(?:authorization|proxy-authorization|cookie|set-cookie|x-api-key|apiKey|access_token|refresh_token|password|secret|headers)$/i.test(key)
      ? "[REDACTED]" : sealed.has(key) ? "[OMITTED]" : logSafe(v, masker, words),
  ]));
}
