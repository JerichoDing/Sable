// Real SDK tool loop with an offline scripted provider. Test-only executable;
// never selected by production session.ts and never imports real credentials.
import { join } from "node:path";
import { mkdir } from "node:fs/promises";
import { createAgentSession, ModelRuntime, SessionManager, SettingsManager } from "@earendil-works/pi-coding-agent";
import { fauxProvider, InMemoryCredentialStore, type AssistantMessage } from "@earendil-works/pi-ai";
import { AssistantMessageEventStream } from "@earendil-works/pi-ai/utils/event-stream";
import { startSidecar } from "../src/main";
import { PiSession } from "../src/session";
import { assembleToolchain } from "../src/runtime/toolchain";
import { computerToolsFor } from "../src/runtime/computer-tools";
import { browserToolsFor } from "../src/runtime/browser-tools";
import { PROTOCOL_VERSION } from "../src/protocol";

const token = process.env.MYGO_PI_AUTH_TOKEN!; delete process.env.MYGO_PI_AUTH_TOKEN;
const server = await startSidecar(async (req, emit, services) => {
  const agentDir = process.env.PI_CODING_AGENT_DIR!; await mkdir(agentDir, { recursive: true });
  const credentials = new InMemoryCredentialStore();
  await credentials.modify("offline", async () => ({ type: "api_key", key: "offline-test-only" }));
  const runtime = await ModelRuntime.create({ credentials, modelsPath: join(agentDir, "models.json"), modelsStorePath: join(agentDir, "models-store"), refreshOnCreate: false, allowModelNetwork: false });
  const faux = fauxProvider({ provider: "offline", models: [{ id: "offline" }] }); runtime.registerNativeProvider(faux.provider);
  const chain = await assembleToolchain(req, emit, { bridge: { ensure: async () => {}, asCustomTools: () => [] } });
  chain.options.customTools = [...(chain.options.customTools ?? []), ...browserToolsFor(services?.native, req.readOnly), ...computerToolsFor(services?.native, req.readOnly)];
  const { session } = await createAgentSession({ cwd: req.projectRoot, agentDir, modelRuntime: runtime, model: faux.getModel(), sessionManager: SessionManager.inMemory(req.projectRoot), settingsManager: SettingsManager.inMemory({ compaction: { enabled: false }, retry: { enabled: false } }), ...chain.options });
  chain.permissions.bind(req.sessionId!); chain.questions.bind(req.sessionId!);
  const pi = Reflect.construct(PiSession, [req.sessionId!, session, emit, chain.permissions, chain.questions]) as PiSession;
  const prompt = pi.prompt.bind(pi); let sequence = 0;
  pi.prompt = async (text, attachments, options) => {
    const request = JSON.parse(text); let streams = 0; const id = `browser-test-${++sequence}`;
    session.agent.streamFunction = (_model, context) => {
      const step = (request.steps ?? [{ action: request.action, args: request.args }])[streams++];
      const stream = new AssistantMessageEventStream(), first = !!step;
      const args = { ...step?.args };
      if (args.captureId === "$latest") {
        const result = [...context.messages].reverse().find(m => m.role === "toolResult");
        const text = result?.content.find(c => c.type === "text");
        args.captureId = text?.type === "text" ? JSON.parse(text.text).captureId : "";
      }
      const message: AssistantMessage = { role: "assistant", api: session.model!.api, provider: "offline", model: "offline", timestamp: Date.now(), stopReason: first ? "toolUse" : "stop",
        content: first ? [{ type: "toolCall", id, name: `${request.capability ?? "browser"}_${step.action}`, arguments: args }] : [{ type: "text", text: "done" }],
        usage: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, totalTokens: 0, cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 } } };
      stream.push({ type: "done", reason: first ? "toolUse" : "stop", message }); return stream;
    };
    await prompt(text, attachments, options);
  };
  return { session: pi };
}, token);
console.log(JSON.stringify({ event: "ready", port: server.port, protocolVersion: PROTOCOL_VERSION }));
const stop = async () => { await server.shutdown(); process.exit(0); };
process.on("SIGINT", stop); process.on("SIGTERM", stop);
