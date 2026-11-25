import { randomUUID } from "node:crypto";
import { createAssistantMessageEventStream, type AssistantMessage, type AssistantMessageEvent } from "@earendil-works/pi-ai";
import type { StreamFn } from "@earendil-works/pi-agent-core";
import type { TelemetryContext, TelemetrySpan } from "@earendil-works/pi-telemetry";
import { activeSessionSpan, appTelemetry, startSableSpan } from "../runtime/telemetry";
import { MaskingSession, transformText } from "./masking";
import { PluginHost, callLogPlugin, type CallHooks } from "./host";
import { privacyPlugin } from "./privacy";

export const transportPlugins = new PluginHost();
transportPlugins.register(privacyPlugin);
transportPlugins.register(callLogPlugin);

function isTelemetrySpan(ctx: TelemetryContext): ctx is TelemetrySpan {
  return "addEvent" in ctx && "setStatus" in ctx;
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
    const started = performance.now();
    let firstChunk = true;
    const run = async (telemetrySpan?: TelemetrySpan): Promise<string> => {
      let hooks: CallHooks[] = [];
      let finished = false;
      let finalStatus = "error";
      const finish = (status: string) => {
        if (!finished) {
          finished = true;
          finalStatus = status;
          telemetrySpan?.setAttributes({ stop: status });
          telemetrySpan?.metrics
            ?.histogram("pi.ai.request.duration", { unit: "ms" })
            .record(performance.now() - started, { provider: model.provider, model: model.id, stop: status }, telemetrySpan);
          if (status === "error") telemetrySpan?.setStatus({ status: "error" });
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
          ...options,
          ...(telemetrySpan ? { telemetry: telemetrySpan } : {}),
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
            telemetrySpan?.addEvent("pi.ai.first_chunk");
            telemetrySpan?.metrics
              ?.histogram("pi.ai.first_chunk.duration", { unit: "ms" })
              .record(performance.now() - started, { provider: model.provider, model: model.id }, telemetrySpan);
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
          if (event.type === "done" || event.type === "error") { terminal = true; finish(event.type === "done" ? "success" : event.reason); }
        }
        if (!terminal) throw new Error("模型响应流提前结束");
      } catch (error) {
        observe("error", { message: error instanceof Error ? error.message : String(error) });
        // Do not leak payloads from arbitrary plugin exceptions into local
        // error telemetry. The sanitized log has diagnostic details.
        const message: AssistantMessage = { role: "assistant", content: [], api: model.api, provider: model.provider, model: model.id,
          usage: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, totalTokens: 0, cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 } },
          stopReason: options?.signal?.aborted ? "aborted" : "error", errorMessage: "模型调用或传输插件失败，请查看调用日志与插件设置", timestamp: Date.now() };
        output.push({ type: "error", reason: options?.signal?.aborted ? "aborted" : "error", error: message });
        finish(message.stopReason);
      }
      return finalStatus;
    };
    const parent = options?.telemetry ?? telemetryParent ?? activeSessionSpan(sessionId) ?? appTelemetry;
    if (isTelemetrySpan(parent)) {
      void parent.startSpan(
        { name: "pi.ai.request", attributes: { provider: model.provider, api: model.api, model: model.id } },
        async (span) => {
          await run(span);
        },
      );
    } else {
      void startSableSpan(parent)(
        "sable.model.stream",
        { provider: model.provider, model: model.id },
        async (span) => {
          const status = await run(span);
          span.setAttributes({ stop: status });
          if (status === "error") span.setStatus({ status: "error" });
        },
      );
    }
    return output;
  };
  return { stream, dispose: () => { session.clear(); } };
}
