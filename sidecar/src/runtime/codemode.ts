// Sandboxed JavaScript orchestration (`codemode`) & on-demand tool discovery (`tool_search`).
//
// Built directly on @earendil-works/pi-codemode (QuickJS WASI in a worker thread) and
// @earendil-works/pi-coding-agent's createToolSearchExtension:
// - Single-binary safe: embeds quickjs.wasm via Bun file import and bundles codemode-worker.ts.
// - Security boundary: scripts have no FS/network/Node access and `models.*` is disabled; every
//   nested `tools.<name>(args)` call executes through AgentSession's `ctx.executeTool()`, so
//   PermissionGate, BotCapabilityManifest, secret redaction, and UI tool events apply verbatim.
import {
  CodemodeSandbox,
  CODEMODE_SOURCE_GRAMMAR,
  loadQuickJSWasm,
  parseCodemodeSource,
  renderToolOutputType,
  renderToolSample,
  resolveSchemaRef,
  toCodemodeIdentifier,
  type CodemodeJsonSchema,
  type CodemodeOutputItem,
  type CodemodeResult,
  type CodemodeTool,
} from "@earendil-works/pi-codemode";
import {
  createToolSearchExtension,
  type ExtensionAPI,
  type ToolDefinition,
} from "@earendil-works/pi-coding-agent";
import { obj, str } from "@earendil-works/pi-schema";
import embeddedQuickJSWasmPath from "quickjs-wasi/quickjs.wasm" with { type: "file" };
import { startSableSpan } from "./telemetry";

export const CODEMODE_TOOL_NAME = "codemode";
export const CODEMODE_STORE_ENTRY_TYPE = "codemode-store";

const CHARS_PER_TOKEN = 4;
const DEFAULT_MAX_OUTPUT_TOKENS = 10_000;
const DEFAULT_TIMEOUT_MS = 60_000;
const MAX_TIMEOUT_MS = 300_000;
const CODEMODE_MEMORY_LIMIT_BYTES = 256 * 1024 * 1024;
const MAX_CODEMODE_WORKERS = 2;
const WORKER_WAIT_MS = 60_000;
const DEFAULT_SEARCH_LIMIT = 8;
const ARGS_PREVIEW_CHARS = 200;
const ERROR_PREVIEW_CHARS = 500;
const TEXT_OUTPUT_SCHEMA: CodemodeJsonSchema = { type: "string" };

const isBunBinary =
  import.meta.url.includes("$bunfs") ||
  import.meta.url.includes("~BUN") ||
  import.meta.url.includes("%7EBUN");

function codemodeWorkerSpecifier(): string | URL {
  // Bun strips the shared `src/` root across `src/main.ts` and `src/runtime/codemode-worker.ts`.
  if (isBunBinary) return "./runtime/codemode-worker.ts";
  return new URL("./codemode-worker.ts", import.meta.url);
}

// Shared across sessions in one sidecar process so runaway scripts cannot exhaust threads.
let activeWorkers = 0;
const workerWaiters: Array<() => void> = [];

function admitWorkers(): void {
  while (workerWaiters.length > 0 && activeWorkers < MAX_CODEMODE_WORKERS) {
    activeWorkers++;
    workerWaiters.shift()?.();
  }
}

function releaseWorker(): void {
  activeWorkers = Math.max(0, activeWorkers - 1);
  admitWorkers();
}

function reserveWorker(signal: AbortSignal | undefined, timeoutMs: number): Promise<"reserved" | "aborted" | "timeout"> {
  if (signal?.aborted) return Promise.resolve("aborted");
  return new Promise((resolve) => {
    const settle = (outcome: "reserved" | "aborted" | "timeout") => {
      clearTimeout(timer);
      signal?.removeEventListener("abort", onAbort);
      const index = workerWaiters.indexOf(grant);
      if (index >= 0) workerWaiters.splice(index, 1);
      resolve(outcome);
    };
    const grant = () => settle("reserved");
    const onAbort = () => settle("aborted");
    const timer = setTimeout(() => settle("timeout"), timeoutMs);
    timer.unref?.();
    workerWaiters.push(grant);
    signal?.addEventListener("abort", onAbort, { once: true });
    admitWorkers();
  });
}

// ---------------------------------------------------------------------------
// BM25 tool discovery inside codemode scripts (Unicode/Chinese aware)
// ---------------------------------------------------------------------------

const wordSegmenter = new Intl.Segmenter(undefined, { granularity: "word" });
const STOP_WORDS = new Set([
  "a", "an", "and", "are", "as", "at", "be", "by", "for", "from",
  "in", "is", "it", "of", "on", "or", "that", "the", "this", "to", "with",
]);

function stem(term: string): string {
  if (term.length > 4 && term.endsWith("ies")) return `${term.slice(0, -3)}y`;
  if (term.length > 4 && /(ches|shes|sses|xes|zes)$/.test(term)) return term.slice(0, -2);
  if (term.length > 3 && term.endsWith("s") && !term.endsWith("ss")) return term.slice(0, -1);
  return term;
}

function tokenize(text: string): string[] {
  const normalized = text
    .normalize("NFC")
    .replace(/([a-z0-9])([A-Z])/g, "$1 $2")
    .replace(/([A-Z]+)([A-Z][a-z])/g, "$1 $2")
    .toLowerCase()
    .replace(/[^\p{L}\p{M}\p{N}]+/gu, " ");
  const words = /^[a-z0-9 ]*$/.test(normalized)
    ? normalized.split(" ")
    : Array.from(wordSegmenter.segment(normalized), (s) => (s.isWordLike ? s.segment : ""));
  return words
    .filter((w) => w.length > 0 && !STOP_WORDS.has(w))
    .map((w) => (/^[a-z0-9]+$/.test(w) ? stem(w) : w));
}

function collectSchemaText(schema: unknown, root: unknown, parts: string[], seen: Set<unknown>): void {
  if (!schema || typeof schema !== "object" || Array.isArray(schema)) return;
  const objSchema = schema as Record<string, unknown>;
  if (typeof objSchema.$ref === "string") {
    const target = resolveSchemaRef(objSchema.$ref, root as CodemodeJsonSchema);
    if (target && typeof target === "object" && !seen.has(target)) {
      seen.add(target);
      collectSchemaText(target, root, parts, seen);
    }
  }
  if (typeof objSchema.description === "string") parts.push(objSchema.description);
  if (objSchema.properties && typeof objSchema.properties === "object" && !Array.isArray(objSchema.properties)) {
    for (const [name, prop] of Object.entries(objSchema.properties as Record<string, unknown>)) {
      parts.push(name);
      collectSchemaText(prop, root, parts, seen);
    }
  }
  collectSchemaText(objSchema.items, root, parts, seen);
  for (const key of ["anyOf", "oneOf", "allOf"]) {
    const variants = objSchema[key];
    if (Array.isArray(variants)) {
      for (const variant of variants) collectSchemaText(variant, root, parts, seen);
    }
  }
}

interface ToolNamespaceInfo {
  name: string;
  aliases?: readonly string[];
  description?: string;
  instructions?: string;
}

interface CallableTool {
  name: string;
  description: string;
  parameters: unknown;
  outputSchema?: unknown;
}

function normalizeName(name: string): string {
  return name.trim().toLowerCase().replace(/[^a-z0-9_$]/g, "_");
}

function isExactNameQuery(query: string, name: string): boolean {
  const normalized = normalizeName(name);
  return normalized === query || normalized.endsWith(`__${query}`);
}

function isNamespaceMatch(ns: ToolNamespaceInfo, query: string): boolean {
  const queryId = toCodemodeIdentifier(query);
  return [ns.name, ...(ns.aliases ?? [])].some((n) => n === query || toCodemodeIdentifier(n) === queryId);
}

function rankTools(
  query: string,
  tools: readonly CallableTool[],
  getNamespace: (name: string) => ToolNamespaceInfo | undefined,
  limit: number,
  namespaceFilter?: string,
): string[] {
  const queryTerms = new Set(tokenize(query));
  if (queryTerms.size === 0 || tools.length === 0 || limit <= 0) return [];

  const docs = tools.flatMap((tool) => {
    const ns = getNamespace(tool.name);
    if (namespaceFilter && (!ns || !isNamespaceMatch(ns, namespaceFilter))) return [];
    const parts = [tool.description];
    collectSchemaText(tool.parameters, tool.parameters, parts, new Set([tool.parameters]));
    const textCounts = new Map<string, number>();
    for (const term of tokenize(parts.filter((p) => p.trim()).join(" "))) {
      textCounts.set(term, (textCounts.get(term) ?? 0) + 1);
    }
    const nsText = ns ? [ns.name, ns.description ?? "", ns.instructions ?? ""].join(" ") : "";
    const segments = tool.name.split("__");
    return [{
      name: tool.name,
      nameTerms: new Set(tokenize(tool.name)),
      localNameTerms: [...new Set(tokenize(segments[segments.length - 1] ?? ""))],
      textCounts,
      textLength: [...textCounts.values()].reduce((a, b) => a + b, 0),
      namespaceTerms: new Set(tokenize(nsText)),
    }];
  });
  if (docs.length === 0) return [];

  const k1 = 1.2;
  const b = 0.75;
  const avgLen = docs.reduce((sum, d) => sum + d.textLength, 0) / docs.length || 1;
  const idf = new Map(
    [...queryTerms].map((term) => {
      const freq = docs.filter((d) => d.nameTerms.has(term) || d.textCounts.has(term) || d.namespaceTerms.has(term)).length;
      return [term, Math.log(1 + (docs.length - freq + 0.5) / (freq + 0.5))];
    }),
  );
  const fullNameBonus = [...idf.values()].reduce((sum, v) => sum + v, 0);
  const exactQuery = normalizeName(query);

  const scored: Array<{ name: string; score: number; covered: number; exact: boolean }> = [];
  for (const doc of docs) {
    const norm = k1 * (1 - b + (b * doc.textLength) / avgLen);
    let score = 0;
    let covered = 0;
    for (const term of queryTerms) {
      const count = doc.textCounts.get(term) ?? 0;
      const weight =
        (doc.nameTerms.has(term) ? 3 : 0) +
        (doc.namespaceTerms.has(term) ? 0.5 : 0) +
        (count * (k1 + 1)) / (count + norm);
      if (weight > 0) covered++;
      score += (idf.get(term) ?? 0) * weight;
    }
    if (score === 0) continue;
    if (doc.localNameTerms.length > 0 && doc.localNameTerms.every((t) => queryTerms.has(t))) {
      score += fullNameBonus;
    }
    scored.push({ name: doc.name, score, covered, exact: isExactNameQuery(exactQuery, doc.name) });
  }
  return scored
    .sort((x, y) => Number(y.exact) - Number(x.exact) || y.covered - x.covered || y.score - x.score)
    .slice(0, limit)
    .map((m) => m.name);
}

// ---------------------------------------------------------------------------
// Store, declaration rendering & output formatting
// ---------------------------------------------------------------------------

interface StoreEntryData {
  set: Record<string, unknown>;
  delete: string[];
}

function isStoreEntryData(data: unknown): data is StoreEntryData {
  if (!data || typeof data !== "object") return false;
  const d = data as Record<string, unknown>;
  return (
    typeof d.set === "object" &&
    d.set !== null &&
    Array.isArray(d.delete) &&
    d.delete.every((k) => typeof k === "string")
  );
}

function readCodemodeStore(branch: ReadonlyArray<{ type: string; customType?: string; data?: unknown }>): Record<string, unknown> {
  const store = new Map<string, unknown>();
  for (const entry of branch) {
    if (entry.type !== "custom" || entry.customType !== CODEMODE_STORE_ENTRY_TYPE || !isStoreEntryData(entry.data)) {
      continue;
    }
    for (const key of entry.data.delete) store.delete(key);
    for (const [key, value] of Object.entries(entry.data.set)) store.set(key, value);
  }
  return Object.fromEntries(store);
}

function toCodemodeDeclaration(tool: CallableTool, guidelines: readonly string[] = []) {
  const bullets = guidelines.flatMap((g) => (g.trim() ? [`- ${g.trim()}`] : []));
  return {
    name: tool.name,
    description: bullets.length > 0 ? `${tool.description.trim()}\n\n${bullets.join("\n")}` : tool.description,
    inputSchema: tool.parameters as CodemodeJsonSchema,
    outputSchema: (tool.outputSchema ?? TEXT_OUTPUT_SCHEMA) as CodemodeJsonSchema,
  };
}

function describeScriptCall(tool: CallableTool): string {
  const outputType = renderToolOutputType(toCodemodeDeclaration(tool).outputSchema);
  const summary = outputType === "string"
    ? "a string"
    : !outputType.includes("\n")
      ? `\`${outputType}\``
      : `a value; \`await describeTool(${JSON.stringify(tool.name)})\` shows its type`;
  return `${tool.description.trim()}\n\nCodemode: \`tools.${toCodemodeIdentifier(tool.name)}(args)\` resolves to ${summary}.`;
}

const CODEMODE_DESCRIPTION = `Run JavaScript in a QuickJS sandbox that orchestrates other tools. Input is raw JavaScript (not JSON, no code fence) executed as an async function body: top-level \`await\` and \`return\` work. No Node, filesystem, network, or timers.
- Call tools via \`await tools.<name>({ ...args })\`. Every nested tool call runs through Sable's permission checks and returns a string (or structured object if declared).
- Discover deferred tools (such as MCP connectors) inside scripts using \`await searchTools(query, { limit?, namespace? })\`, \`await describeTool(name)\`, \`await describeNamespace(name)\`, and \`ALL_TOOLS\`.
- Output via \`text(value)\`, \`image(block)\`, \`console.log(...)\`, or top-level \`return\`; \`exit()\` stops early. Persist JSON values across calls with \`store(key, value)\` / \`load(key)\`.
- Optional first line: \`// @options: {"max_output_tokens": 10000, "timeout_ms": 60000}\``;

const DISCOVERY_GLOBALS = /\b(searchTools|describeNamespace|describeTool|ALL_TOOLS)\b/;

function truncateText(text: string, maxChars: number): string {
  return text.length > maxChars ? `${text.slice(0, Math.max(0, maxChars - 3))}...` : text;
}

function previewArgs(args: unknown): string {
  if (args === undefined) return "";
  try {
    return truncateText(JSON.stringify(args) ?? "", ARGS_PREVIEW_CHARS);
  } catch {
    return "";
  }
}

function textOf(result: { content?: ReadonlyArray<{ type: string; text?: string }> }): string {
  return (result.content ?? [])
    .filter((b): b is { type: "text"; text: string } => b.type === "text" && typeof b.text === "string")
    .map((b) => b.text)
    .join("\n");
}

function formatOutput(output: readonly CodemodeOutputItem[]): Array<{ type: "text"; text: string } | { type: "image"; data: string; mimeType: string }> {
  const total = output.filter((item) => item.type === "text" && !item.console).length;
  const items: Array<{ type: "text"; text: string } | { type: "image"; data: string; mimeType: string }> = [];
  const consoleLines: string[] = [];
  let index = 0;
  for (const item of output) {
    if (item.type === "image") {
      items.push({ type: "image", data: item.data, mimeType: item.mimeType });
    } else if (item.console) {
      consoleLines.push(item.text);
    } else {
      index++;
      items.push({ type: "text", text: total > 1 ? `==> text ${index}/${total} <==\n${item.text}` : item.text });
    }
  }
  if (consoleLines.length > 0) {
    items.push({ type: "text", text: `<console_output>\n${consoleLines.join("\n")}\n</console_output>` });
  }
  return items;
}

function truncateItems(
  items: Array<{ type: "text"; text: string } | { type: "image"; data: string; mimeType: string }>,
  maxTokens: number,
) {
  const texts = items.filter((i): i is { type: "text"; text: string } => i.type === "text").map((i) => i.text);
  const combined = texts.join("\n");
  const budget = Math.max(256, maxTokens) * CHARS_PER_TOKEN;
  if (texts.length === 0 || combined.length <= budget) return items;
  const headChars = Math.floor(budget / 2);
  const tailChars = budget - headChars;
  const removedTokens = Math.ceil((combined.length - headChars - tailChars) / CHARS_PER_TOKEN);
  const truncatedText =
    `Warning: truncated output (original ~${Math.ceil(combined.length / CHARS_PER_TOKEN)} tokens)\n\n` +
    `${combined.slice(0, headChars)}…${removedTokens} tokens truncated…${combined.slice(combined.length - tailChars)}`;
  return [{ type: "text" as const, text: truncatedText }, ...items.filter((i) => i.type === "image")];
}

function formatError(result: Extract<CodemodeResult, { ok: false }>, calls: ReadonlyArray<{ name: string; status: string }>): string {
  const { error } = result;
  const head =
    error.kind === "script"
      ? (error.stack ?? `${error.name ?? "Error"}: ${error.message}`)
      : error.kind === "timeout"
        ? `Script timed out: ${error.message}`
        : error.kind === "aborted"
          ? `Script aborted: ${error.message}`
          : `Script sandbox failed: ${error.message}`;
  const summary =
    calls.length === 0
      ? "No tool calls were made."
      : `Tool calls made before failure (not undone): ${calls.map((c) => `${c.name} (${c.status})`).join(", ")}`;
  return `${head}\n\n${summary}`;
}

export const codemodeSchema = obj({
  code: str({ description: "Raw JavaScript source." }),
});

/** Build Sable's codemode extension on @earendil-works/pi-codemode (models API disabled). */
export function buildCodemodeExtension(options: { defaultActive?: boolean } = {}): {
  name: string;
  factory: (pi: ExtensionAPI) => void;
} {
  return {
    name: "sable-codemode",
    factory: (pi: ExtensionAPI) => {
      const getNamespace = (name: string): ToolNamespaceInfo | undefined =>
        pi.getAllTools().find((t) => t.name === name)?.namespace as ToolNamespaceInfo | undefined;
      const getGuidelines = () =>
        new Map(pi.getAllTools().map((t) => [t.name, t.promptGuidelines ?? []]));

      const def: ToolDefinition = {
        name: CODEMODE_TOOL_NAME,
        label: CODEMODE_TOOL_NAME,
        description: CODEMODE_DESCRIPTION,
        promptSnippet: "Run sandboxed JavaScript to batch, chain, or filter tool calls (including deferred MCP tools)",
        promptGuidelines: [
          "Use codemode to batch independent tool calls (Promise.allSettled), chain multi-step MCP calls, or filter large output in a single turn.",
        ],
        parameters: codemodeSchema as unknown as ToolDefinition["parameters"],
        exposure: "model-only",
        defaultActive: options.defaultActive ?? true,
        constrainedSampling: { type: "grammar", variants: { openai_lark: CODEMODE_SOURCE_GRAMMAR } },
        reachesTools: (input: { code?: unknown }) => {
          if (typeof input?.code !== "string") return [];
          return DISCOVERY_GLOBALS.test(input.code) ? "all" : (input.code.match(/\w+/g) ?? []);
        },
        prepareLoadout: (loadout) => {
          const callable = loadout.callable.filter((t) => t.name !== CODEMODE_TOOL_NAME);
          const callableNames = new Set(callable.map((t) => t.name));
          const descriptions: Record<string, string> = {};
          for (const tool of loadout.declared) {
            if (callableNames.has(tool.name)) {
              descriptions[tool.name] = describeScriptCall(tool as CallableTool);
            }
          }
          descriptions[CODEMODE_TOOL_NAME] = CODEMODE_DESCRIPTION;
          return { descriptions, hiddenDeclarations: [] };
        },
        execute: async (toolCallId, params, signal, onUpdate, ctx) =>
          startSableSpan()("sable.codemode.execute", {}, async (span) => {
            const startedAt = performance.now();
            const { code, options: sourceOptions } = parseCodemodeSource((params as { code: string }).code);
            const calls: Array<{ id: string; name: string; args: string; status: string; durationMs?: number; error?: string }> = [];
            const snapshot = () => ({ calls: calls.map((c) => ({ ...c })) });
            const publish = () => onUpdate?.({ content: [], details: snapshot() });
            publish();

            const callable = (ctx?.tools ?? []).filter((t) => t.name !== CODEMODE_TOOL_NAME) as CallableTool[];
            const guidelines = getGuidelines();
            const samples = new Map(
              callable.map((t) => [t.name, renderToolSample(toCodemodeDeclaration(t, guidelines.get(t.name)))]),
            );

            const sandboxTools: CodemodeTool[] = callable.map((tool) => ({
              name: tool.name,
              description: samples.get(tool.name),
              execute: async (args, { signal: callSignal }) => {
                const record: (typeof calls)[number] = {
                  id: `${toolCallId}/?`,
                  name: tool.name,
                  args: previewArgs(args),
                  status: "running",
                };
                calls.push(record);
                publish();
                const callStarted = performance.now();
                const outcome = await ctx.executeTool(tool.name, args, { signal: callSignal });
                record.id = outcome.toolCall.id;
                record.durationMs = performance.now() - callStarted;
                if (outcome.isError) {
                  record.status = callSignal.aborted ? "cancelled" : "error";
                  record.error = truncateText(textOf(outcome.result) || `Tool "${tool.name}" failed`, ERROR_PREVIEW_CHARS);
                } else {
                  record.status = "ok";
                }
                publish();
                if (tool.outputSchema && outcome.result.structuredContent !== undefined) {
                  return outcome.result.structuredContent;
                }
                const text = textOf(outcome.result);
                if (outcome.isError) throw new Error(text || `Tool "${tool.name}" failed`);
                return text;
              },
            }));

            const discoveryGlobals: CodemodeTool[] = [
              {
                name: "searchTools",
                spread: true,
                execute: (args) => {
                  const [query, searchOpts] = args as [unknown, { limit?: unknown; namespace?: unknown } | undefined];
                  if (typeof query !== "string") throw new Error("searchTools() expects a query string");
                  const limit = searchOpts?.limit ?? DEFAULT_SEARCH_LIMIT;
                  if (typeof limit !== "number" || !Number.isInteger(limit) || limit <= 0) {
                    throw new Error("searchTools() limit must be a positive integer");
                  }
                  const ns = searchOpts?.namespace;
                  if (ns !== undefined && ns !== null && typeof ns !== "string") {
                    throw new Error("searchTools() namespace must be a string");
                  }
                  return rankTools(query, callable, getNamespace, limit, ns ?? undefined).map((name) => ({
                    name: toCodemodeIdentifier(name),
                    description: samples.get(name) ?? "",
                  }));
                },
              },
              {
                name: "describeTool",
                spread: true,
                execute: (args) => {
                  const [name] = args as [unknown];
                  if (typeof name !== "string") throw new Error("describeTool() expects a tool name");
                  const tool = callable.find((c) => c.name === name || toCodemodeIdentifier(c.name) === name);
                  return tool ? samples.get(tool.name) : undefined;
                },
              },
              {
                name: "describeNamespace",
                spread: true,
                execute: (args) => {
                  const [name] = args as [unknown];
                  if (typeof name !== "string") throw new Error("describeNamespace() expects a namespace name");
                  let matchedNs: ToolNamespaceInfo | undefined;
                  const names: string[] = [];
                  for (const tool of callable) {
                    const ns = getNamespace(tool.name);
                    if (!ns || !isNamespaceMatch(ns, name)) continue;
                    matchedNs ??= ns;
                    names.push(toCodemodeIdentifier(tool.name));
                  }
                  if (!matchedNs) return undefined;
                  return {
                    name: matchedNs.name,
                    ...(matchedNs.description ? { description: matchedNs.description } : {}),
                    ...(matchedNs.instructions ? { instructions: matchedNs.instructions } : {}),
                    tools: names,
                  };
                },
              },
            ];

            const deadline = Math.min(MAX_TIMEOUT_MS, Math.max(100, sourceOptions.timeoutMs ?? DEFAULT_TIMEOUT_MS));
            const waitStart = performance.now();
            const admission = await reserveWorker(signal, Math.min(deadline, WORKER_WAIT_MS));
            const waitedMs = performance.now() - waitStart;
            if (admission !== "reserved") {
              span.setAttributes({ call_count: 0, error_kind: admission });
              span.setStatus({ status: "error" });
              const wall = ((performance.now() - startedAt) / 1000).toFixed(1);
              const errMsg =
                admission === "aborted"
                  ? "Script aborted before starting"
                  : `Script timed out waiting for a free codemode worker (${deadline} ms)`;
              return {
                content: [
                  { type: "text", text: `Script failed\nWall time ${wall} seconds\nOutput:\n` },
                  { type: "text", text: `Script error:\n${errMsg}` },
                ],
                details: snapshot(),
                isError: true,
              };
            }

            let reserved = true;
            let sandbox: CodemodeSandbox | undefined;
            let result: CodemodeResult;
            try {
              sandbox = new CodemodeSandbox({
                tools: sandboxTools,
                globals: discoveryGlobals,
                timeoutMs: Math.max(1, Math.round(deadline - waitedMs)),
                memoryLimitBytes: CODEMODE_MEMORY_LIMIT_BYTES,
                wasm: loadQuickJSWasm(embeddedQuickJSWasmPath),
                workerUrl: codemodeWorkerSpecifier(),
                acquireWorker: () => {
                  if (!reserved) throw new Error("The script already settled");
                  reserved = false;
                  return releaseWorker;
                },
              });
              const initialStore = ctx?.sessionManager
                ? readCodemodeStore(ctx.sessionManager.getBranch() as Array<{ type: string; customType?: string; data?: unknown }>)
                : {};
              result = await sandbox.execute(code, { signal, store: initialStore });
            } finally {
              await sandbox?.close();
              if (reserved) {
                reserved = false;
                releaseWorker();
              }
            }

            for (const call of calls) {
              if (call.status === "running") call.status = "cancelled";
            }

            span.setAttributes({
              call_count: calls.length,
              ...(result.ok ? {} : { error_kind: result.error.kind }),
            });
            if (!result.ok) span.setStatus({ status: "error" });

            const scriptOutput: CodemodeOutputItem[] = [...result.output];
            if (result.ok) {
              const { set, delete: deleted } = result.storeWrites;
              if (Object.keys(set).length > 0 || deleted.length > 0) {
                pi.appendEntry(CODEMODE_STORE_ENTRY_TYPE, { set, delete: deleted });
              }
              if (result.value !== undefined) {
                const valueText = typeof result.value === "string" ? result.value : (JSON.stringify(result.value) ?? String(result.value));
                scriptOutput.push({ type: "text", text: valueText });
              }
            }

            const items = formatOutput(scriptOutput);
            if (!result.ok) {
              items.push({ type: "text", text: `Script error:\n${formatError(result, calls)}` });
            }
            const bounded = truncateItems(items, sourceOptions.maxOutputTokens ?? DEFAULT_MAX_OUTPUT_TOKENS);
            const wallTime = ((performance.now() - startedAt) / 1000).toFixed(1);
            const header = `${result.ok ? "Script completed" : "Script failed"}\nWall time ${wallTime} seconds\nOutput:\n`;
            return {
              content: [{ type: "text", text: header }, ...bounded],
              details: snapshot(),
              ...(result.ok ? {} : { isError: true }),
            };
          }),
      };

      pi.registerTool(def);
    },
  };
}

/** Wrap Pi SDK's built-in createToolSearchExtension with configurable defaultActive. */
export function buildToolSearchExtension(options: { defaultActive?: boolean } = {}): {
  name: string;
  factory: (pi: ExtensionAPI) => void;
} {
  const inner = createToolSearchExtension();
  return {
    name: "sable-tool-search",
    factory: (pi: ExtensionAPI) => {
      if (!options.defaultActive) {
        inner(pi);
        return;
      }
      const activatingApi = Object.assign(Object.create(pi), {
        registerTool(def: ToolDefinition) {
          pi.registerTool({ ...def, defaultActive: true });
        },
      }) as ExtensionAPI;
      inner(activatingApi);
    },
  };
}
