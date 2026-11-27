import { describe, expect, test } from "bun:test";
import { createAssistantMessageEventStream, normalizeContext, type AssistantMessage, type Model } from "@earendil-works/pi-ai";
import { createTelemetryAdapterConformance } from "@earendil-works/pi-telemetry/testing";
import {
  BoundedTelemetryContext,
  activeSessionSpan,
  buildTelemetryDiagnostics,
  setActiveSessionSpan,
  startSableSpan,
} from "./telemetry";
import { pluginStream } from "../plugins/runtime";
import { PluginHost } from "../plugins/host";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

describe("BoundedTelemetryContext official pi-telemetry conformance", () => {
  const cases = createTelemetryAdapterConformance(async () => {
    const adapter = new BoundedTelemetryContext();
    return {
      context: adapter,
      metrics: adapter,
      propagation: adapter,
      getSpans: async () => adapter.getSpans(),
      getMetrics: async () => adapter.getMetrics(),
      [Symbol.asyncDispose]: async () => {
        adapter.clear();
      },
    };
  });

  for (const c of cases) {
    test(`[${c.group}] ${c.name}`, async () => {
      await c.run();
    });
  }
});

describe("BoundedTelemetryContext eviction and diagnostics export", () => {
  test("evicts oldest settled traces and measurements while preserving active spans", async () => {
    const telemetry = new BoundedTelemetryContext({ maxTraces: 2, maxSpans: 4, maxMeasurements: 3 });
    const hist = telemetry.histogram("pi.ai.request.duration", { unit: "ms" });

    let releaseActive!: () => void;
    const activeDone = new Promise<void>((resolve) => {
      releaseActive = resolve;
    });
    const activePromise = telemetry.startSpan({ name: "active.root" }, async () => {
      await activeDone;
    });

    for (let i = 1; i <= 4; i++) {
      await telemetry.startSpan({ name: `settled.${i}` }, async () => {
        hist.record(i * 10, { provider: "openai", model: "gpt-4o", stop: "stop" });
      });
    }

    const spansWhileActive = telemetry.getSpans();
    expect(spansWhileActive.some((s) => s.name === "active.root" && !s.settled)).toBe(true);
    const settledNames = spansWhileActive.filter((s) => s.settled).map((s) => s.name);
    expect(settledNames).toEqual(["settled.4"]);

    expect(telemetry.getMetrics().map((m) => m.value)).toEqual([20, 30, 40]);

    releaseActive();
    await activePromise;

    const after = await telemetry.findTraces({ limit: 10 });
    expect(after.traces.length).toBeLessThanOrEqual(2);
  });

  test("span capacity evicts a whole settled trace and retains newer traces that still fit", async () => {
    const telemetry = new BoundedTelemetryContext({ maxTraces: 8, maxSpans: 4 });
    await telemetry.startSpan({ name: "old" }, (span) =>
      span.startSpan({ name: "old.child" }, () => {}));
    await telemetry.startSpan({ name: "middle" }, () => {});
    await telemetry.startSpan({ name: "recent" }, async (span) => {
      expect(telemetry.getSpans().map(s => s.name)).toEqual(["old", "old.child", "middle", "recent"]);
      await span.startSpan({ name: "recent.child" }, (child) =>
        child.startSpan({ name: "recent.grandchild" }, () => {}));
      expect(telemetry.getSpans().map(s => s.name)).toEqual(["middle", "recent", "recent.child", "recent.grandchild"]);
    });
  });

  test("renders traces, computes request & TTFT summaries, and respects byte budget", async () => {
    const telemetry = new BoundedTelemetryContext();
    const reqHist = telemetry.histogram("pi.ai.request.duration", { unit: "ms" });
    const ttftHist = telemetry.histogram("pi.ai.first_chunk.duration", { unit: "ms" });

    await startSableSpan(telemetry)("sable.session.prompt", { scoped: false, read_only: false }, async (span) => {
      await span.startSpan(
        { name: "pi.ai.request", attributes: { provider: "openai", model: "gpt-4o", api: "openai-completions" } },
        async (reqSpan) => {
          reqSpan.addEvent("pi.ai.first_chunk");
          ttftHist.record(42.5, { provider: "openai", model: "gpt-4o" }, reqSpan);
          reqHist.record(180.25, { provider: "openai", model: "gpt-4o", stop: "stop" }, reqSpan);
        },
      );
      span.setAttributes({ outcome: "succeeded" });
    });

    await startSableSpan(telemetry)("sable.mcp.connect", { server: "docs", transport: "http", scoped: false }, async (span) => {
      span.setStatus({ status: "error", error: { name: "Error", message: "connection refused" } });
    });

    const diag = await buildTelemetryDiagnostics(telemetry, { limit: 10 });
    expect(diag.traceCount).toBe(2);
    expect(diag.errorTraceCount).toBe(1);
    expect(diag.requestDuration).toEqual({ count: 1, avgMs: 180.25, maxMs: 180.25 });
    expect(diag.firstChunkDuration).toEqual({ count: 1, avgMs: 42.5, maxMs: 42.5 });
    expect(diag.renderedTraces).toContain("sable.session.prompt");
    expect(diag.renderedTraces).toContain("pi.ai.request");
    expect(diag.renderedTraces).toContain("sable.mcp.connect");

    const tight = await buildTelemetryDiagnostics(telemetry, { limit: 10, maxBytes: 512 });
    expect(Buffer.byteLength(tight.renderedTraces, "utf8")).toBeLessThanOrEqual(512);
    expect(tight.traceCount).toBe(2);
  });

  test("pluginStream links telemetry span to active session prompt without leaking prompt text", async () => {
    const dir = mkdtempSync(join(tmpdir(), "sable-telemetry-plugin-"));
    try {
      const host = new PluginHost(join(dir, "plugins.json"));
      const telemetry = new BoundedTelemetryContext();
      const model: Model<"openai-completions"> = {
        id: "echo",
        name: "echo",
        provider: "test",
        api: "openai-completions",
        baseUrl: "http://127.0.0.1",
        reasoning: false,
        input: ["text"],
        contextWindow: 32000,
        maxTokens: 1000,
        cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 },
      };
      const secretPrompt = "TOP_SECRET_USER_PROMPT_BODY";
      const secretReply = "TOP_SECRET_ASSISTANT_REPLY";

      const pipeline = pluginStream(
        () => {
          const stream = createAssistantMessageEventStream();
          const msg: AssistantMessage = {
            role: "assistant",
            content: [{ type: "text", text: secretReply }],
            api: model.api,
            model: model.id,
            provider: model.provider,
            timestamp: 1,
            stopReason: "stop",
            usage: { input: 10, output: 5, cacheRead: 0, cacheWrite: 0, totalTokens: 15, cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 } },
          };
          stream.push({ type: "text_end", contentIndex: 0, content: secretReply, partial: msg });
          stream.push({ type: "done", reason: "stop", message: msg });
          return stream;
        },
        "sess-telemetry",
        host,
      );

      await startSableSpan(telemetry)("sable.session.prompt", { scoped: false, read_only: true }, async (span) => {
        setActiveSessionSpan("sess-telemetry", span);
        try {
          expect(activeSessionSpan("sess-telemetry")).toBe(span);
          const out = await pipeline.stream(
            model,
            normalizeContext({ messages: [{ role: "user", content: secretPrompt, timestamp: 1 }] }),
          );
          await out.result();
          span.setAttributes({ outcome: "succeeded" });
        } finally {
          setActiveSessionSpan("sess-telemetry", undefined);
        }
      });
      pipeline.dispose();

      const diag = await buildTelemetryDiagnostics(telemetry);
      expect(diag.traceCount).toBe(1);
      expect(diag.requestDuration?.count).toBe(1);
      expect(diag.firstChunkDuration?.count).toBe(1);
      expect(diag.renderedTraces).toContain("sable.session.prompt");
      expect(diag.renderedTraces).toContain("pi.ai.request");
      expect(diag.renderedTraces).toContain("pi.ai.first_chunk");
      expect(diag.renderedTraces).not.toContain(secretPrompt);
      expect(diag.renderedTraces).not.toContain(secretReply);
    } finally {
      rmSync(dir, { recursive: true, force: true });
    }
  });
});
