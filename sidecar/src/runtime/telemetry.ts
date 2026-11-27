// Bounded, privacy-preserving telemetry adapter built on @earendil-works/pi-telemetry.
//
// Invariants:
// - Strictly diagnostic metadata (latency, TTFT, counts, stop/error status, server/tool names).
// - Never records prompts, replies, tool arguments, tool output, secrets, or raw file paths.
// - Fixed ring-buffer caps prevent unbounded memory growth in a long-lived desktop sidecar.
import {
  NOOP_TELEMETRY_CONTEXT,
  createTypedSpanStarter,
  defineTelemetrySchema,
  telemetryNow,
  type AttributeValue,
  type HistogramOptions,
  type InstrumentOptions,
  type MetricQuery,
  type RecordedTelemetryMeasurement,
  type RecordedTelemetrySpan,
  type SpanAttributes,
  type SpanLink,
  type SpanOptions,
  type SpanStatus,
  type StoredMetric,
  type StoredSpan,
  type StoredTrace,
  type TelemetryCarrier,
  type TelemetryContext,
  type TelemetryCounter,
  type TelemetryHistogram,
  type TelemetryMetrics,
  type TelemetryPropagation,
  type TelemetrySpan,
  type TelemetryStore,
  type TelemetryUpDownCounter,
  type TraceQuery,
} from "@earendil-works/pi-telemetry";
import { renderTrace } from "@earendil-works/pi-telemetry/render";
import type { TelemetryDiagnosticsResponse, TelemetryMetricSummary } from "../protocol";

export const SABLE_TELEMETRY_SCHEMA = defineTelemetrySchema({
  version: 1,
  spans: {
    "sable.session.prompt": {
      description: "One Sable user/team prompt run inside sidecar.",
      parents: { kind: "any" },
      startAttributes: {
        scoped: { type: "boolean", description: "Whether the session belongs to a team scope.", required: true },
        read_only: { type: "boolean", description: "Whether the session is in plan/read-only mode.", required: true },
      },
      endAttributes: {
        outcome: {
          type: "string",
          description: "Terminal run outcome.",
          values: ["succeeded", "failed", "cancelled", "interrupted", "needs_attention"],
        },
      },
      status: { default: "ok", errorWhen: "Run failed or was interrupted." },
    },
    "sable.side_question": {
      description: "Zero-tool side question execution.",
      parents: { kind: "any" },
      startAttributes: {
        live: { type: "boolean", description: "Whether snapshot came from a live session.", required: true },
      },
      endAttributes: {
        state: { type: "string", description: "Side question outcome.", values: ["done", "failed", "cancelled"] },
        attempts: { type: "number", description: "Number of model attempts." },
      },
      status: { default: "ok", errorWhen: "Side question failed." },
    },
    "sable.mcp.connect": {
      description: "MCP server handshake and tool discovery.",
      parents: { kind: "any" },
      startAttributes: {
        server: { type: "string", description: "Configured MCP server name.", required: true },
        transport: { type: "string", description: "MCP transport kind.", values: ["stdio", "http"], required: true },
        scoped: { type: "boolean", description: "Whether connection is scoped to a Bot session.", required: true },
      },
      endAttributes: {
        tool_count: { type: "number", description: "Discovered tool count." },
        needs_auth: { type: "boolean", description: "Whether interactive OAuth sign-in is required." },
      },
      status: { default: "ok", errorWhen: "Connection or tool discovery failed." },
    },
    "sable.mcp.tool_call": {
      description: "One MCP tool invocation (arguments and payloads are never recorded).",
      parents: { kind: "any" },
      startAttributes: {
        server: { type: "string", description: "MCP server name.", required: true },
        tool: { type: "string", description: "MCP tool name.", required: true },
      },
      endAttributes: {
        is_error: { type: "boolean", description: "Whether the MCP server flagged isError." },
      },
      status: { default: "ok", errorWhen: "Tool invocation failed or returned isError." },
    },
    "sable.codemode.execute": {
      description: "One QuickJS codemode script execution (script source and outputs are never recorded).",
      parents: { kind: "any" },
      startAttributes: {},
      endAttributes: {
        call_count: { type: "number", description: "Nested tool calls issued by the script." },
        error_kind: { type: "string", description: "Failure kind if execution failed." },
      },
      status: { default: "ok", errorWhen: "Script or sandbox execution failed." },
    },
  },
} as const);

const DEFAULT_MAX_TRACES = 64;
const DEFAULT_MAX_SPANS = 512;
const DEFAULT_MAX_MEASUREMENTS = 1024;
const MAX_REPORT_BYTES = 32 * 1024;

interface InternalLink {
  context: TelemetryCarrier;
  attributes: SpanAttributes;
}

interface InternalEvent {
  name: string;
  timeMs: number;
  attributes: SpanAttributes;
}

interface InternalSpan {
  startedMs: number;
  endedMs?: number;
  clock: number;
  id: number;
  parentId: number | null;
  context: TelemetryCarrier;
  parentContext: TelemetryCarrier | null;
  links: InternalLink[];
  name: string;
  attributes: SpanAttributes;
  events: InternalEvent[];
  status: SpanStatus;
  explicitStatus: boolean;
  settled: boolean;
  endSequence?: number;
}

interface InternalMeasurement {
  intervalMs: number;
  measurement: RecordedTelemetryMeasurement;
}

interface RecorderState {
  metrics: TelemetryMetrics;
  propagation: TelemetryPropagation;
  scope: string;
  maxTraces: number;
  maxSpans: number;
  maxMeasurements: number;
  spans: InternalSpan[];
  measurements: InternalMeasurement[];
  nextSpanId: number;
  nextEndSequence: number;
}

const contextCarriers = new WeakMap<TelemetryContext, TelemetryCarrier>();

function carrierId(carrier: TelemetryCarrier): string {
  return `${carrier["pi-sable-scope"]}:${carrier["pi-sable-span"]}`;
}

function microseconds(ms: number): number {
  return Math.round(ms * 1000) / 1000;
}

function copyAttributes(attributes?: SpanAttributes): SpanAttributes {
  return Object.fromEntries(
    Object.entries(attributes ?? {})
      .filter(([, value]) => value !== undefined)
      .map(([name, value]) => [name, (Array.isArray(value) ? [...value] : value) as AttributeValue]),
  );
}

function copyLink(link: SpanLink): InternalLink | undefined {
  const context = contextCarriers.get(link.context);
  return context ? { context: { ...context }, attributes: copyAttributes(link.attributes) } : undefined;
}

function copyStatus(status: SpanStatus): SpanStatus {
  if (status.status === "ok") return { status: "ok" };
  return status.error
    ? { status: "error", error: { name: status.error.name, message: status.error.message } }
    : { status: "error" };
}

function evictSettled(state: RecorderState): void {
  let remainingSpans = state.spans.length;
  // Each trace has at least one span, so this also bounds the trace count.
  if (remainingSpans <= state.maxSpans && remainingSpans <= state.maxTraces) return;

  const traces = new Map<string, { earliest: number; active: boolean; count: number }>();
  for (const span of state.spans) {
    const traceId = span.context["pi-sable-trace"]!;
    const current = traces.get(traceId);
    if (!current) {
      traces.set(traceId, { earliest: span.startedMs, active: !span.settled, count: 1 });
    } else {
      current.count++;
      if (span.startedMs < current.earliest) current.earliest = span.startedMs;
      if (!span.settled) current.active = true;
    }
  }
  let remainingTraces = traces.size;
  if (remainingTraces <= state.maxTraces && remainingSpans <= state.maxSpans) return;

  const evictable = [...traces.entries()]
    .filter(([, info]) => !info.active)
    .sort((a, b) => a[1].earliest - b[1].earliest);

  const dropTraces = new Set<string>();
  for (const [traceId, trace] of evictable) {
    if (remainingTraces <= state.maxTraces && remainingSpans <= state.maxSpans) break;
    dropTraces.add(traceId);
    remainingTraces--;
    remainingSpans -= trace.count;
  }
  if (dropTraces.size > 0) {
    state.spans = state.spans.filter((s) => !dropTraces.has(s.context["pi-sable-trace"]!));
  }
}

function startInertSpan<T>(
  state: RecorderState,
  options: SpanOptions,
  callback: (span: TelemetrySpan) => T | Promise<T>,
): Promise<T> {
  return NOOP_TELEMETRY_CONTEXT.startSpan(options, (noop) =>
    callback({
      ...noop,
      metrics: state.metrics,
      propagation: state.propagation,
      startSpan: (childOptions, childCallback) => startInertSpan(state, childOptions, childCallback),
    }),
  );
}

interface ParentIdentity {
  context: TelemetryCarrier;
  localId: number | null;
  span?: InternalSpan;
}

async function startBoundedSpan<T>(
  state: RecorderState,
  parent: ParentIdentity | undefined,
  options: SpanOptions,
  callback: (span: TelemetrySpan) => T | Promise<T>,
): Promise<T> {
  if (parent?.span?.settled) return startInertSpan(state, options, callback);
  const links: InternalLink[] = [];
  for (const link of options.links ?? []) {
    const copy = copyLink(link);
    if (copy) links.push(copy);
  }
  const id = state.nextSpanId++;
  const recorded: InternalSpan = {
    startedMs: telemetryNow(),
    clock: performance.now(),
    id,
    parentId: parent?.localId ?? null,
    context: {
      "pi-sable-scope": state.scope,
      "pi-sable-span": String(id),
      "pi-sable-trace": parent?.context["pi-sable-trace"] ?? `${state.scope}:${id}`,
    },
    parentContext: parent ? { ...parent.context } : null,
    links,
    name: options.name,
    attributes: copyAttributes(options.attributes),
    events: [],
    status: { status: "ok" },
    explicitStatus: false,
    settled: false,
  };
  state.spans.push(recorded);
  const span: TelemetrySpan = {
    metrics: state.metrics,
    propagation: state.propagation,
    startSpan: (childOptions, childCallback) =>
      startBoundedSpan(state, { context: recorded.context, localId: recorded.id, span: recorded }, childOptions, childCallback),
    addLink(link) {
      if (recorded.settled) return;
      const copy = copyLink(link);
      if (copy) recorded.links.push(copy);
    },
    addEvent(name, attributes) {
      if (recorded.settled) return;
      recorded.events.push({
        name,
        timeMs: microseconds(performance.now() - recorded.clock),
        attributes: copyAttributes(attributes),
      });
    },
    setAttributes(attributes) {
      if (recorded.settled) return;
      recorded.attributes = { ...recorded.attributes, ...copyAttributes(attributes) };
    },
    setStatus(status) {
      if (recorded.settled) return;
      recorded.status = copyStatus(status);
      recorded.explicitStatus = true;
    },
  };
  contextCarriers.set(span, recorded.context);
  try {
    return await callback(span);
  } catch (error) {
    if (!recorded.explicitStatus) {
      recorded.status =
        error instanceof Error
          ? { status: "error", error: { name: error.name, message: error.message.slice(0, 500) } }
          : { status: "error" };
    }
    throw error;
  } finally {
    recorded.settled = true;
    recorded.endedMs = microseconds(recorded.startedMs + performance.now() - recorded.clock);
    recorded.endSequence = state.nextEndSequence++;
    evictSettled(state);
  }
}

export interface BoundedTelemetryOptions {
  maxTraces?: number;
  maxSpans?: number;
  maxMeasurements?: number;
}

export class BoundedTelemetryContext
  implements TelemetryContext, TelemetryMetrics, TelemetryPropagation, TelemetryStore
{
  readonly metrics: TelemetryMetrics = this;
  readonly propagation: TelemetryPropagation = this;
  private readonly state: RecorderState;

  constructor(options: BoundedTelemetryOptions = {}) {
    this.state = {
      metrics: this,
      propagation: this,
      scope: crypto.randomUUID(),
      maxTraces: Math.max(1, options.maxTraces ?? DEFAULT_MAX_TRACES),
      maxSpans: Math.max(1, options.maxSpans ?? DEFAULT_MAX_SPANS),
      maxMeasurements: Math.max(1, options.maxMeasurements ?? DEFAULT_MAX_MEASUREMENTS),
      spans: [],
      measurements: [],
      nextSpanId: 1,
      nextEndSequence: 1,
    };
  }

  startSpan<T>(options: SpanOptions, callback: (span: TelemetrySpan) => T | Promise<T>): Promise<T> {
    return startBoundedSpan(this.state, undefined, options, callback);
  }

  inject(context: TelemetryContext): TelemetryCarrier | undefined {
    const carrier = contextCarriers.get(context);
    return carrier ? { ...carrier } : undefined;
  }

  extract(carrier: TelemetryCarrier | undefined): TelemetryContext {
    const scope = carrier?.["pi-sable-scope"];
    const span = carrier?.["pi-sable-span"];
    const traceId = carrier?.["pi-sable-trace"];
    if (typeof scope !== "string" || typeof span !== "string" || typeof traceId !== "string") return this;
    const context: TelemetryCarrier = { "pi-sable-scope": scope, "pi-sable-span": span, "pi-sable-trace": traceId };
    const localId = scope === this.state.scope ? Number(span) : null;
    const parent: TelemetryContext = {
      metrics: this,
      propagation: this,
      startSpan: (options, callback) => startBoundedSpan(this.state, { context, localId }, options, callback),
    };
    contextCarriers.set(parent, context);
    return parent;
  }

  private createRecorder(kind: "counter" | "upDownCounter" | "histogram", name: string, options?: InstrumentOptions | HistogramOptions) {
    const description = options?.description;
    const unit = options?.unit;
    const boundaries =
      kind === "histogram" && options && "boundaries" in options && options.boundaries !== undefined
        ? [...options.boundaries]
        : undefined;
    const metadata = {
      kind,
      name,
      ...(description === undefined ? {} : { description }),
      ...(unit === undefined ? {} : { unit }),
      ...(boundaries === undefined ? {} : { boundaries }),
    };
    return (value: number, attributes?: SpanAttributes, context?: TelemetryContext) => {
      const carrier = context === undefined ? undefined : contextCarriers.get(context);
      this.state.measurements.push({
        intervalMs: Math.floor(Date.now() / 10_000) * 10_000,
        measurement: {
          ...metadata,
          value,
          attributes: copyAttributes(attributes),
          context: carrier ? { ...carrier } : null,
        },
      });
      if (this.state.measurements.length > this.state.maxMeasurements) {
        this.state.measurements.splice(0, this.state.measurements.length - this.state.maxMeasurements);
      }
    };
  }

  counter(name: string, options?: InstrumentOptions): TelemetryCounter {
    return { add: this.createRecorder("counter", name, options) };
  }

  upDownCounter(name: string, options?: InstrumentOptions): TelemetryUpDownCounter {
    return { add: this.createRecorder("upDownCounter", name, options) };
  }

  histogram(name: string, options?: HistogramOptions): TelemetryHistogram {
    return { record: this.createRecorder("histogram", name, options) };
  }

  clear(): void {
    this.state.spans = this.state.spans.filter((s) => !s.settled);
    this.state.measurements = [];
  }

  private storedSpans(): StoredSpan[] {
    return this.state.spans
      .filter((span) => span.settled)
      .map((span) => ({
        id: carrierId(span.context),
        traceId: span.context["pi-sable-trace"]!,
        ...(span.parentContext ? { parentId: carrierId(span.parentContext) } : {}),
        name: span.name,
        startedMs: span.startedMs,
        endedMs: span.endedMs!,
        attributes: copyAttributes(span.attributes),
        events: span.events.map((event) => ({
          name: event.name,
          timeMs: event.timeMs,
          attributes: copyAttributes(event.attributes),
        })),
        links: span.links.map((link) => ({
          traceId: link.context["pi-sable-trace"]!,
          spanId: carrierId(link.context),
          attributes: copyAttributes(link.attributes),
        })),
        status: copyStatus(span.status),
      }))
      .sort((a, b) => a.startedMs - b.startedMs || (a.id < b.id ? -1 : a.id > b.id ? 1 : 0));
  }

  async getTrace(traceId: string): Promise<StoredTrace | undefined> {
    const spans = this.storedSpans().filter((span) => span.traceId === traceId);
    return spans.length ? { traceId, spans } : undefined;
  }

  async findTraces(query: TraceQuery = {}): Promise<{ traces: readonly StoredTrace[]; cursor?: string }> {
    const limit = query.limit ?? 20;
    const after = query.cursor === undefined ? undefined : (JSON.parse(query.cursor) as [number, string]);
    const grouped = new Map<string, { traceId: string; spans: StoredSpan[] }>();
    for (const span of this.storedSpans()) {
      let trace = grouped.get(span.traceId);
      if (!trace) {
        trace = { traceId: span.traceId, spans: [] };
        grouped.set(span.traceId, trace);
      }
      trace.spans.push(span);
    }
    const matches = [...grouped.values()]
      .filter((trace) => {
        const first = trace.spans[0]!;
        return (
          (query.name === undefined || first.name === query.name) &&
          (query.startMin === undefined || first.startedMs >= query.startMin) &&
          (query.startMax === undefined || first.startedMs <= query.startMax) &&
          (!after || first.startedMs < after[0] || (first.startedMs === after[0] && trace.traceId > after[1])) &&
          (!query.errors || trace.spans.some((span) => span.status.status === "error")) &&
          (!query.attributes ||
            trace.spans.some((span) =>
              Object.entries(query.attributes!).every(([key, value]) => span.attributes[key] === value),
            ))
        );
      })
      .sort(
        (a, b) =>
          b.spans[0]!.startedMs - a.spans[0]!.startedMs ||
          (a.traceId < b.traceId ? -1 : a.traceId > b.traceId ? 1 : 0),
      );
    const traces = matches.slice(0, limit);
    const last = traces.at(-1);
    return {
      traces,
      ...(matches.length > limit && last ? { cursor: JSON.stringify([last.spans[0]!.startedMs, last.traceId]) } : {}),
    };
  }

  async findMetrics(query: MetricQuery): Promise<readonly StoredMetric[]> {
    return this.state.measurements
      .filter(
        ({ intervalMs, measurement }) =>
          measurement.name === query.name &&
          (query.startMin === undefined || intervalMs >= query.startMin) &&
          (query.startMax === undefined || intervalMs <= query.startMax) &&
          Object.entries(query.attributes ?? {}).every(([key, value]) => measurement.attributes[key] === value),
      )
      .map(({ intervalMs, measurement }) => ({
        intervalMs,
        name: measurement.name,
        kind: measurement.kind,
        ...(measurement.unit === undefined ? {} : { unit: measurement.unit }),
        attributes: copyAttributes(measurement.attributes),
        count: 1,
        sum: measurement.value,
        min: measurement.value,
        max: measurement.value,
      }));
  }

  getMetrics(): RecordedTelemetryMeasurement[] {
    return this.state.measurements.map(({ measurement }) => ({
      ...measurement,
      ...(measurement.boundaries === undefined ? {} : { boundaries: [...measurement.boundaries] }),
      attributes: copyAttributes(measurement.attributes),
      context: measurement.context ? { ...measurement.context } : null,
    }));
  }

  getSpans(): RecordedTelemetrySpan[] {
    return this.state.spans.map((span) => ({
      id: span.id,
      parentId: span.parentId,
      context: { ...span.context },
      parentContext: span.parentContext ? { ...span.parentContext } : null,
      links: span.links.map((link) => ({
        context: { ...link.context },
        attributes: copyAttributes(link.attributes),
      })),
      name: span.name,
      attributes: copyAttributes(span.attributes),
      events: span.events.map((event) => ({
        name: event.name,
        attributes: copyAttributes(event.attributes),
      })),
      status: copyStatus(span.status),
      settled: span.settled,
      ...(span.endSequence === undefined ? {} : { endSequence: span.endSequence }),
    }));
  }
}

/** Shared bounded telemetry recorder for the sidecar process. */
export const appTelemetry = new BoundedTelemetryContext();

export function startSableSpan(context: TelemetryContext = appTelemetry) {
  return createTypedSpanStarter(context, [SABLE_TELEMETRY_SCHEMA]);
}

// Track active prompt run span per session so pi-ai requests inside pluginStream
// attach as child spans without altering Pi SDK's AgentSession interface.
const sessionSpans = new Map<string, TelemetrySpan>();

export function setActiveSessionSpan(sessionId: string, span: TelemetrySpan | undefined): void {
  if (span) sessionSpans.set(sessionId, span);
  else sessionSpans.delete(sessionId);
}

export function activeSessionSpan(sessionId: string): TelemetrySpan | undefined {
  return sessionSpans.get(sessionId);
}

function summarizeDuration(rows: readonly StoredMetric[]): TelemetryMetricSummary | undefined {
  if (rows.length === 0) return undefined;
  let count = 0;
  let sum = 0;
  let maxMs = 0;
  for (const row of rows) {
    count += row.count;
    sum += row.sum;
    if (row.max > maxMs) maxMs = row.max;
  }
  if (count === 0) return undefined;
  return {
    count,
    avgMs: Math.round((sum / count) * 100) / 100,
    maxMs: Math.round(maxMs * 100) / 100,
  };
}

/** Build a bounded, privacy-redacted diagnostics snapshot of recent traces & metrics. */
export async function buildTelemetryDiagnostics(
  store: TelemetryStore = appTelemetry,
  options: { limit?: number; maxBytes?: number } = {},
): Promise<TelemetryDiagnosticsResponse> {
  const limit = Math.max(1, Math.min(20, Math.floor(options.limit ?? 10)));
  const maxBytes = Math.max(512, options.maxBytes ?? MAX_REPORT_BYTES);
  const [allPage, reqRows, ttftRows] = await Promise.all([
    store.findTraces({ limit: 64 }),
    store.findMetrics({ name: "pi.ai.request.duration" }),
    store.findMetrics({ name: "pi.ai.first_chunk.duration" }),
  ]);

  const errorTraceCount = allPage.traces.filter((t) =>
    t.spans.some((s) => s.status.status === "error"),
  ).length;

  const selected = allPage.traces.slice(0, limit);
  const blocks: string[] = [];
  let usedBytes = 0;
  let truncated = allPage.traces.length > selected.length;

  for (const trace of selected) {
    const rendered = renderTrace(trace.spans).trimEnd();
    if (!rendered) continue;
    const separator = blocks.length > 0 ? "\n\n" : "";
    const candidateBytes = Buffer.byteLength(separator + rendered, "utf8");
    if (usedBytes + candidateBytes > maxBytes) {
      truncated = true;
      break;
    }
    blocks.push(rendered);
    usedBytes += candidateBytes;
  }

  const requestDuration = summarizeDuration(reqRows);
  const firstChunkDuration = summarizeDuration(ttftRows);

  return {
    traceCount: allPage.traces.length,
    errorTraceCount,
    ...(requestDuration ? { requestDuration } : {}),
    ...(firstChunkDuration ? { firstChunkDuration } : {}),
    renderedTraces: blocks.join("\n\n"),
    ...(truncated ? { truncated: true } : {}),
  };
}
