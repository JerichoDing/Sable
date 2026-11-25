import { randomUUID } from "node:crypto";
import { AI_TELEMETRY_SCHEMA, createAssistantMessageEventStream, type AssistantMessage, type AssistantMessageEvent } from "@earendil-works/pi-ai";
import type { StreamFn } from "@earendil-works/pi-agent-core";
import {
  NOOP_TELEMETRY_METRICS,
  createTypedMetrics,
  createTypedSpanStarter,
  type TelemetryContext,
  type TelemetryMetrics,
} from "@earendil-works/pi-telemetry";
import { activeSessionSpan, appTelemetry } from "../runtime/telemetry";
import { MaskingSession, transformText } from "./masking";
import { PluginHost, callLogPlugin, type CallHooks } from "./host";
import { privacyPlugin } from "./privacy";

export const transportPlugins = new PluginHost();
transportPlugins.register(privacyPlugin);
transportPlugins.register(callLogPlugin);

function createAiInstruments(metricsAdapter: TelemetryMetrics) {
  const metrics = createTypedMetrics(metricsAdapter, [AI_TELEMETRY_SCHEMA]);
  return {
    requestDuration: metrics.histogram("pi.ai.request.duration"),
    firstChunkDuration: metrics.histogram("pi.ai.first_chunk.duration"),
    tokens: metrics.counter("pi.ai.tokens"),
    cost: metrics.counter("pi.ai.cost"),
  };
}

const aiInstrumentCache = new WeakMap<TelemetryMetrics, ReturnType<typeof createAiInstruments>>();

function aiInstrumentsFor(context: TelemetryContext) {
  const adapter = context.metrics ?? NOOP_TELEMETRY_METRICS;
  let cached = aiInstrumentCache.get(adapter);
  if (!cached) {
    cached = createAiInstruments(adapter);
    aiInstrumentCache.set(adapter, cached);
  }
  return cached;
}

/** Wrap the Pi stream function, also used by compaction/branch summaries.
 * No global fetch patch, no Agent loop duplicated in Go or here. */
export function pluginStream(
  next: StreamFn,
  sessionId: string,
  host = transportPlugins,
  telemetryParent?: TelemetryContext,
) {
  const session = new MaskingSession();
  const stream: StreamFn = (model, context, options) => {
    const output = createAssistantMessageEventStream();
    const parent = options?.telemetry ?? telemetryParent ?? activeSessionSpan(sessionId) ?? appTelemetry;
    const { telemetry: _forwardedTelemetry, ...downstreamOptions } = options ?? {};
    const metricAttrs = { provider: model.provider, model: model.id };
    const startAttrs = {
      ...metricAttrs,
      api: model.api,
      ...(typeof options?.reasoning === "string" ? { reasoning: options.reasoning } : {}),
    };
    const instruments = aiInstrumentsFor(parent);
    const startedAt = performance.now();

    void createTypedSpanStarter(parent, [AI_TELEMETRY_SCHEMA])("pi.ai.request", startAttrs, async (span) => {
      let hooks: CallHooks[] = [];
      let finished = false;
      let firstChunk = true;
      let finalMessage: AssistantMessage | undefined;
      const toolChars = new Map<number, number>();
      const finish = (status: string) => {
        if (!finished) {
          finished = true;
          for (const h of hooks) {
            try { h.finish?.(status); } catch { /* observers must not hang the stream */ }
          }
        }
      };
      const observe = (stage: string, value: unknown) => { for (const h of hooks) { try { h.observe?.(stage, value); } catch { /* diagnostic failure is isolated */ } } };
      try {
        const config = host.config();
        hooks = host.start({ id: randomUUID(), sessionId, model: model.id, provider: model.provider }, config, session);
        const request = (v: unknown) => hooks.reduce((value, h) => h.request ? h.request(value) : value, v);
        // External tool schemas may carry callable helpers or symbol metadata.
        // A JSON value copy preserves them; structuredClone rejects those contexts.
        const ctx = transformText(context, value => value);
        const masked = request(ctx) as typeof context;
        let endpoint = "[provider-managed]";
        try { const url = new URL(model.baseUrl); url.username = ""; url.password = ""; url.search = ""; url.hash = ""; endpoint = url.toString(); } catch { /* e.g. Bedrock has no HTTP baseUrl */ }
        observe("transport", { api: model.api, endpoint, transport: options?.transport, maxTokens: options?.maxTokens });
        observe("context", masked);
        const source = await next(model, masked, {
          ...downstreamOptions,
          onPayload: async (payload, m) => {
            const transformed = await options?.onPayload?.(payload, m) ?? payload;
            const wire = request(transformed);
            observe("request", wire);
            return wire;
          },
          onResponse: async (response, m) => {
            observe("response", { status: response.status, headers: response.headers });
            await options?.onResponse?.(response, m);
          },
        });
        let terminal = false;
        for await (const event of source) {
          if (firstChunk) {
            firstChunk = false;
            span.addEvent("pi.ai.first_chunk");
            instruments.firstChunkDuration.record(performance.now() - startedAt, metricAttrs, span);
          }
          if (event.type === "toolcall_delta") {
            toolChars.set(event.contentIndex, (toolChars.get(event.contentIndex) ?? 0) + event.delta.length);
          } else if (event.type === "text_end" || event.type === "thinking_end") {
            span.addEvent("pi.ai.block", {
              type: event.type === "text_end" ? "text" : "thinking",
              index: event.contentIndex,
              chars: event.content.length,
            });
          } else if (event.type === "toolcall_end") {
            const chars = toolChars.get(event.contentIndex) ?? 0;
            toolChars.delete(event.contentIndex);
            span.addEvent("pi.ai.block", {
              type: "tool_call",
              index: event.contentIndex,
              chars,
              tool: event.toolCall.name,
            });
          }
          const raw = transformText(event, value => value);
          // Capture upstream before restoration. Deltas omit repeated partial
          // snapshots so long responses do not consume the log budget twice.
          const { partial, ...small } = raw as any;
          // Do not export raw fragments: a secret can span arbitrary chunks.
          // Full block/end messages are scrubbed as a whole; delta metadata
          // preserves event ordering and size without leaking split secrets.
          observe("event", "delta" in small ? { type: small.type, contentIndex: small.contentIndex, characters: small.delta.length } : small);
          const restored = [...hooks].reverse().reduce<unknown[]>((values, h) => h.event ? values.flatMap(v => h.event!(v)) : values, [raw]);
          const isTerminal = event.type === "done" || event.type === "error";
          const terminals = restored.filter((value: any) => value?.type === "done" || value?.type === "error");
          if ((isTerminal && terminals.length !== 1) || (!isTerminal && terminals.length)) throw new Error("插件修改了响应流终态");
          for (const value of restored) output.push(value as AssistantMessageEvent);
          if (event.type === "done") {
            terminal = true;
            finalMessage = event.message;
            finish("success");
          } else if (event.type === "error") {
            terminal = true;
            finalMessage = event.error;
            finish(event.reason);
          }
        }
        if (!terminal) throw new Error("模型响应流提前结束");
      } catch (error) {
        observe("error", { message: error instanceof Error ? error.message : String(error) });
        // Do not leak payloads from arbitrary plugin exceptions into local
        // error telemetry. The sanitized log has diagnostic details.
        const message: AssistantMessage = { role: "assistant", content: [], api: model.api, provider: model.provider, model: model.id,
          usage: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, totalTokens: 0, cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 } },
          stopReason: options?.signal?.aborted ? "aborted" : "error", errorMessage: "模型调用或传输插件失败，请查看调用日志与插件设置", timestamp: Date.now() };
        finalMessage = message;
        output.push({ type: "error", reason: options?.signal?.aborted ? "aborted" : "error", error: message });
        finish(message.stopReason);
      } finally {
        if (finalMessage) {
          span.setAttributes({
            stop: finalMessage.stopReason,
            "usage.input": finalMessage.usage.input,
            "usage.output": finalMessage.usage.output,
            "usage.cache_read": finalMessage.usage.cacheRead,
            "usage.cache_write": finalMessage.usage.cacheWrite,
            "cost.total": finalMessage.usage.cost.total,
            ...(finalMessage.responseId ? { "response.id": finalMessage.responseId } : {}),
          });
          if (finalMessage.stopReason === "error") {
            span.setStatus({
              status: "error",
              error: { name: "provider_error", message: (finalMessage.errorMessage ?? "").slice(0, 500) },
            });
          }
          instruments.requestDuration.record(
            performance.now() - startedAt,
            { ...metricAttrs, stop: finalMessage.stopReason },
            span,
          );
          instruments.tokens.add(finalMessage.usage.input, { ...metricAttrs, kind: "input" });
          instruments.tokens.add(finalMessage.usage.output, { ...metricAttrs, kind: "output" });
          instruments.tokens.add(finalMessage.usage.cacheRead, { ...metricAttrs, kind: "cache_read" });
          instruments.tokens.add(finalMessage.usage.cacheWrite, { ...metricAttrs, kind: "cache_write" });
          instruments.cost.add(finalMessage.usage.cost.total, metricAttrs);
        }
      }
    }).catch(() => {});
    return output;
  };
  return { stream, dispose: () => { session.clear(); } };
}
