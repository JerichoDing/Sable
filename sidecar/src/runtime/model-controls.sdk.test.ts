import { expect, test } from "bun:test";
import { mkdtemp, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { InMemoryCredentialStore, type FetchFunction } from "@earendil-works/pi-ai";
import { OPENAI_MODELS } from "@earendil-works/pi-ai/providers/openai.models";
import { OPENAI_CODEX_MODELS } from "@earendil-works/pi-ai/providers/openai-codex.models";
import { createAgentSession, DefaultResourceLoader, ModelRuntime, SessionManager, SettingsManager } from "@earendil-works/pi-coding-agent";
import { PermissionGate } from "../permissions";
import { PiSession } from "../session";
import { QuestionsGate } from "./questions";
import { modelControls } from "./model-controls";

for (const model of [OPENAI_MODELS["gpt-5.4"], OPENAI_CODEX_MODELS["gpt-6.2-astra"]]) {
  for (const privateChat of [false, true]) test(`${model.api} ${privateChat ? "Bot private" : "ordinary"}: real Pi turns change effort and service_tier on the wire`, async () => {
    const root = await mkdtemp(join(tmpdir(), "sable-model-controls-"));
    let pi: PiSession | undefined;
    try {
      const path = join(root, "models.json");
      const token = `x.${btoa(JSON.stringify({ "https://api.openai.com/auth": { chatgpt_account_id: "offline" } }))}.x`;
      await writeFile(path, JSON.stringify({ providers: { fixture: { api: model.api, baseUrl: model.baseUrl, apiKey: token, models: [model] } } }));
      const runtime = await ModelRuntime.create({ credentials: new InMemoryCredentialStore(), modelsPath: path, modelsStorePath: join(root, "catalog"), allowModelNetwork: false });
      const selected = runtime.getModel("fixture", model.id)!;
      const settingsManager = SettingsManager.inMemory({ transport: "sse", retry: { enabled: false } });
      const resourceLoader = new DefaultResourceLoader({ cwd: root, agentDir: root, settingsManager, noExtensions: true });
      await resourceLoader.reload();
      const { session } = await createAgentSession({ cwd: root, agentDir: root, modelRuntime: runtime, model: selected,
        resourceLoader, settingsManager, sessionManager: SessionManager.inMemory(root), tools: [] });
      const emit = () => {};
      pi = Reflect.construct(PiSession, [session.sessionId, session, emit, new PermissionGate("fixture", emit, [root]), new QuestionsGate("fixture", emit), {}, privateChat, privateChat]) as PiSession;
      const initial = session.thinkingLevel;
      const hasFlex = model.api === "openai-responses";
      expect(pi.modelControls().serviceTiers).toEqual(hasFlex ? ["default", "priority", "flex"] : ["default", "priority"]);
      const requests: any[] = [];
      const capture = async (input: RequestInfo | URL, init?: RequestInit) => {
        const request = new Request(input, init);
        expect(request.url.startsWith(model.baseUrl + "/")).toBe(true);
        const bytes = new Uint8Array(await request.arrayBuffer());
        const json = request.headers.get("content-encoding") === "zstd" ? Bun.zstdDecompressSync(bytes) : bytes;
        requests.push(JSON.parse(new TextDecoder().decode(json)));
        const event = { type: "response.completed", response: { id: "fixture", status: "completed", output: [{ type: "message", id: "text", role: "assistant", content: [{ type: "output_text", text: "done" }] }] } };
        return new Response(`event: response.completed\ndata: ${JSON.stringify(event)}\n\n`, { headers: { "content-type": "text/event-stream" } });
      };
      const stream = runtime.streamSimple.bind(runtime);
      runtime.streamSimple = (m, context, options) => stream(m, context, { ...options, fetch: capture as FetchFunction });
      await pi.prompt("first", undefined, undefined, { thinkingLevel: "high", serviceTier: "priority" });
      await pi.prompt("second", undefined, undefined, { thinkingLevel: "low", serviceTier: "default" });
      expect(session.messages.filter(m => m.role === "assistant" && m.stopReason === "error").map(m => "errorMessage" in m && m.errorMessage)).toEqual([]);
      expect(requests.map(r => r.service_tier)).toEqual(["priority", "default"]);
      // Codex may emit the live effort through a configuration update input item.
      for (const [index, level] of ["high", "low"].entries()) {
        const r = requests[index];
        const efforts = r.input.filter((i: any) => i.type === "configuration_update").map((i: any) => i.reasoning?.effort);
        expect(efforts.at(-1) ?? r.reasoning?.effort).toBe(level);
      }
      expect(session.messages.filter(m => m.role === "assistant" && m.stopReason === "stop")).toHaveLength(2);
      await expect(pi.prompt("invalid", undefined, undefined, { serviceTier: "ultrafast" })).rejects.toThrow("服务速度");
      expect(requests).toHaveLength(2);
      if (hasFlex) {
        await pi.prompt("flex", undefined, undefined, { serviceTier: "flex" });
        expect(requests.at(-1)?.service_tier).toBe("flex");
      } else {
        await expect(pi.prompt("flex", undefined, undefined, { serviceTier: "flex" })).rejects.toThrow("服务速度");
      }
      if (privateChat) {
        expect(session.thinkingLevel).toBe(initial);
        await pi.prompt("Host background delivery without manual overrides");
        expect(requests.at(-1)).not.toHaveProperty("service_tier");
        expect(session.sessionManager.getBranch().filter(e => e.type === "thinking_level_change" && e.thinkingLevel !== initial)).toHaveLength(0);
      }
    } finally { try { await pi?.close(); } finally { await rm(root, { recursive: true, force: true }); } }
  });
}

test("speed requires the matching API, model and official endpoint, and equivalent effort levels collapse", () => {
  const model = OPENAI_CODEX_MODELS["gpt-6.2-astra"];
  expect(modelControls(model, "minimal")).toMatchObject({ thinkingLevels: ["low", "medium", "high", "xhigh", "max"], thinkingLevel: "low" });
  expect(modelControls({ ...model, baseUrl: "https://proxy.example/v1" }, "low").serviceTiers).toBeUndefined();
  expect(modelControls({ ...model, id: "unknown" }, "low").serviceTiers).toBeUndefined();
  expect(modelControls(OPENAI_MODELS["gpt-5-pro"], "high").thinkingLevels).toEqual(["high"]);
});
