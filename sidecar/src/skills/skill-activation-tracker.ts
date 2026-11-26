// Dual-channel real-time skill activation tracking:
// 1. Explicit channel (`PendingPromptSkillActivationTracker`): expands `/skill:<slug>`
//    and `skillMentions` into `<skill name="..." location="...">` prompt blocks and emits
//    `skill-activated` (source: "explicit") on `message_start`.
// 2. Implicit channel (`ImplicitReadSkillTracker`): watches `tool_execution_start` for
//    `read` calls targeting `skills/<slug>/SKILL.md` and emits `skill-activated`
//    (source: "read") on successful `tool_execution_end(!isError)`.
// Both produce structured records ready for `sable-skill-activation` session JSONL persistence.
import { readFile } from "node:fs/promises";
import { isAbsolute, normalize, sep } from "node:path";

export const SKILL_ACTIVATION_ENTRY_TYPE = "sable-skill-activation";

export type SkillActivationSource = "explicit" | "read";

export interface SkillActivation {
  slug: string;
  name?: string;
  location?: string;
  source: SkillActivationSource;
  timestamp: number;
}

export interface SkillActivatedEvent {
  type: "skill-activated";
  sessionId: string;
  messageId?: string;
  activations: SkillActivation[];
}

export interface SkillActivationCustomEntry {
  customType: typeof SKILL_ACTIVATION_ENTRY_TYPE;
  data: {
    messageId?: string;
    activations: SkillActivation[];
  };
}

export interface ActiveSkillDescriptor {
  slug: string;
  name?: string;
  /** Absolute path to SKILL.md */
  location: string;
  /** Optional preloaded SKILL.md content (if omitted, read from `location`). */
  content?: string;
}

export interface ExpandedSkillPromptResult {
  expandedPrompt: string;
  activations: SkillActivation[];
}

const SLASH_SKILL_RE = /(?:^|[\s([{"'`])\/skill:([a-z0-9][a-z0-9._-]{0,79})(?=$|[\s.,;:!?)\]}"'`])/gi;

/** Extract unique explicit skill slugs from `/skill:<slug>` directives and `skillMentions`. */
export function extractExplicitSkillSlugs(promptText: string, skillMentions?: readonly string[]): string[] {
  const seen = new Set<string>();
  const ordered: string[] = [];

  const add = (raw: string) => {
    const slug = raw.trim().toLowerCase();
    if (!slug || seen.has(slug)) return;
    seen.add(slug);
    ordered.push(slug);
  };

  if (Array.isArray(skillMentions)) {
    for (const mention of skillMentions) {
      if (typeof mention === "string") add(mention);
    }
  }

  SLASH_SKILL_RE.lastIndex = 0;
  let match: RegExpExecArray | null;
  while ((match = SLASH_SKILL_RE.exec(promptText)) !== null) {
    if (match[1]) add(match[1]);
  }

  return ordered;
}

function escapeXmlAttr(value: string): string {
  return value
    .replace(/&/g, "&amp;")
    .replace(/"/g, "&quot;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;");
}

/** Expand matched skills into `<skill name="..." location="...">` blocks prepended to the prompt. */
export async function expandSkillPrompt(
  promptText: string,
  availableSkills: readonly ActiveSkillDescriptor[],
  skillMentions?: readonly string[],
  options: { now?: () => number; readSkillContent?: (location: string) => Promise<string> } = {},
): Promise<ExpandedSkillPromptResult> {
  const now = options.now ?? (() => Date.now());
  const readContent = options.readSkillContent ?? ((loc: string) => readFile(loc, "utf8"));
  const requested = extractExplicitSkillSlugs(promptText, skillMentions);
  if (requested.length === 0) {
    return { expandedPrompt: promptText, activations: [] };
  }

  const bySlug = new Map<string, ActiveSkillDescriptor>();
  for (const skill of availableSkills) {
    bySlug.set(skill.slug.toLowerCase(), skill);
  }

  const blocks: string[] = [];
  const activations: SkillActivation[] = [];
  const ts = now();

  for (const slug of requested) {
    const descriptor = bySlug.get(slug);
    if (!descriptor) continue;
    const body = descriptor.content ?? (await readContent(descriptor.location));
    const displayName = descriptor.name ?? descriptor.slug;
    blocks.push(
      `<skill name="${escapeXmlAttr(displayName)}" location="${escapeXmlAttr(descriptor.location)}">\n${body.trimEnd()}\n</skill>`,
    );
    activations.push({
      slug: descriptor.slug,
      name: displayName,
      location: descriptor.location,
      source: "explicit",
      timestamp: ts,
    });
  }

  if (blocks.length === 0) {
    return { expandedPrompt: promptText, activations: [] };
  }

  return {
    expandedPrompt: `${blocks.join("\n\n")}\n\n${promptText}`,
    activations,
  };
}

/**
 * Tracks explicit prompt skill activations queued before `prompt()` and flushes them
 * upon `message_start` so the UI badge and session custom entry align with the exact messageId.
 */
export class PendingPromptSkillActivationTracker {
  private pending: SkillActivation[] = [];
  private readonly now: () => number;
  private readonly onActivated?: (event: SkillActivatedEvent, entry: SkillActivationCustomEntry) => void;

  constructor(options: {
    now?: () => number;
    onActivated?: (event: SkillActivatedEvent, entry: SkillActivationCustomEntry) => void;
  } = {}) {
    this.now = options.now ?? (() => Date.now());
    this.onActivated = options.onActivated;
  }

  async preparePrompt(
    promptText: string,
    availableSkills: readonly ActiveSkillDescriptor[],
    skillMentions?: readonly string[],
    readSkillContent?: (location: string) => Promise<string>,
  ): Promise<ExpandedSkillPromptResult> {
    const result = await expandSkillPrompt(promptText, availableSkills, skillMentions, {
      now: this.now,
      readSkillContent,
    });
    this.pending = [...result.activations];
    return result;
  }

  enqueue(activations: readonly SkillActivation[]): void {
    this.pending.push(...activations);
  }

  hasPending(): boolean {
    return this.pending.length > 0;
  }

  /** Consume queued explicit activations when the user/turn message starts. */
  consumeOnMessageStart(
    sessionId: string,
    messageId?: string,
  ): { event: SkillActivatedEvent; entry: SkillActivationCustomEntry } | null {
    if (this.pending.length === 0) return null;
    const activations = this.pending;
    this.pending = [];
    const event: SkillActivatedEvent = {
      type: "skill-activated",
      sessionId,
      ...(messageId ? { messageId } : {}),
      activations,
    };
    const entry: SkillActivationCustomEntry = {
      customType: SKILL_ACTIVATION_ENTRY_TYPE,
      data: {
        ...(messageId ? { messageId } : {}),
        activations,
      },
    };
    this.onActivated?.(event, entry);
    return { event, entry };
  }

  clear(): void {
    this.pending = [];
  }
}

/**
 * Match a read path against active `skills/<slug>/SKILL.md` (explicitly excluding `skills-inactive/`).
 * Returns `{ slug, location }` or `null`.
 */
export function matchSkillReadPath(rawPath: string): { slug: string; location: string } | null {
  if (typeof rawPath !== "string" || !rawPath.trim()) return null;
  const normalized = normalize(rawPath.trim()).split(sep).join("/");
  const segments = normalized.split("/").filter(Boolean);
  if (segments.length < 3) return null;
  const fileName = segments[segments.length - 1];
  const slug = segments[segments.length - 2];
  const parentDir = segments[segments.length - 3];
  if (fileName !== "SKILL.md") return null;
  if (parentDir !== "skills" && parentDir !== "default-skills") return null;
  if (!slug || !/^[a-z0-9][a-z0-9._-]{0,79}$/i.test(slug)) return null;
  // Also reject any ancestor named `skills-inactive`
  if (segments.includes("skills-inactive")) return null;
  return {
    slug,
    location: isAbsolute(rawPath.trim()) ? normalized : rawPath.trim(),
  };
}

function extractReadPathFromInput(input: unknown): string | null {
  if (!input) return null;
  if (typeof input === "string") {
    try {
      return extractReadPathFromInput(JSON.parse(input));
    } catch {
      return null;
    }
  }
  if (typeof input !== "object" || Array.isArray(input)) return null;
  const obj = input as Record<string, unknown>;
  for (const key of ["path", "file_path", "filePath"]) {
    if (typeof obj[key] === "string" && obj[key].trim()) {
      return obj[key] as string;
    }
  }
  return null;
}

export interface ToolStartEventLike {
  toolCallId: string;
  toolName: string;
  input: unknown;
}

export interface ToolEndEventLike {
  toolCallId: string;
  isError?: boolean;
  sessionId: string;
  messageId?: string;
}

/**
 * Watches `read` tool executions targeting `skills/<slug>/SKILL.md`.
 * Emits `skill-activated` (`source: "read"`) only when `tool_execution_end` succeeds (`!isError`).
 */
export class ImplicitReadSkillTracker {
  private readonly pendingReads = new Map<string, { slug: string; location: string }>();
  private readonly now: () => number;
  private readonly onActivated?: (event: SkillActivatedEvent, entry: SkillActivationCustomEntry) => void;

  constructor(options: {
    now?: () => number;
    onActivated?: (event: SkillActivatedEvent, entry: SkillActivationCustomEntry) => void;
  } = {}) {
    this.now = options.now ?? (() => Date.now());
    this.onActivated = options.onActivated;
  }

  onToolExecutionStart(evt: ToolStartEventLike): void {
    if (!evt.toolCallId || evt.toolName.toLowerCase() !== "read") return;
    const rawPath = extractReadPathFromInput(evt.input);
    if (!rawPath) return;
    const matched = matchSkillReadPath(rawPath);
    if (!matched) return;
    this.pendingReads.set(evt.toolCallId, matched);
  }

  onToolExecutionEnd(
    evt: ToolEndEventLike,
  ): { event: SkillActivatedEvent; entry: SkillActivationCustomEntry } | null {
    const matched = this.pendingReads.get(evt.toolCallId);
    if (!matched) return null;
    this.pendingReads.delete(evt.toolCallId);
    if (evt.isError) return null;

    const activation: SkillActivation = {
      slug: matched.slug,
      location: matched.location,
      source: "read",
      timestamp: this.now(),
    };
    const event: SkillActivatedEvent = {
      type: "skill-activated",
      sessionId: evt.sessionId,
      ...(evt.messageId ? { messageId: evt.messageId } : {}),
      activations: [activation],
    };
    const entry: SkillActivationCustomEntry = {
      customType: SKILL_ACTIVATION_ENTRY_TYPE,
      data: {
        ...(evt.messageId ? { messageId: evt.messageId } : {}),
        activations: [activation],
      },
    };
    this.onActivated?.(event, entry);
    return { event, entry };
  }

  clear(): void {
    this.pendingReads.clear();
  }
}
