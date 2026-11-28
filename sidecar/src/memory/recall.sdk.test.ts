import { expect, test } from "bun:test";
import { mkdtemp, mkdir, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { createAgentSession, DefaultResourceLoader, ModelRuntime, SessionManager, SettingsManager } from "@earendil-works/pi-coding-agent";
import { fauxProvider, fauxAssistantMessage, InMemoryCredentialStore } from "@earendil-works/pi-ai";
import { MemoryStore } from "./store";
import { buildMemoryExtension, MEMORY_CONTEXT_TYPE } from "./recall";
import { DEFAULT_MEMORY_PREFERENCES } from "./preferences";

test("real SDK delivers memory to the provider and reads changed recall prefs on the next turn", async () => {
  const root = await mkdtemp(join(tmpdir(), "recall-sdk-"));
  const agentDir = join(root, "agent"); await mkdir(agentDir);
  const store = new MemoryStore({ globalRoot: join(root, "memory") });
  await store.write({ name: "user_profile.md", content: "- PROFILE_ONLY_MARKER" });
  await store.write({ projectRoot: root, name: "build.md", content: "- deployment TOPIC_ONLY_MARKER" });
  const settingsManager = SettingsManager.inMemory({ compaction: { enabled: false }, retry: { enabled: false } });
  const loader = new DefaultResourceLoader({ cwd: root, agentDir, settingsManager, noExtensions: true,
    extensionFactories: [buildMemoryExtension(root, store).factory] });
  await loader.reload();
  const captured: string[] = [];
  const faux = fauxProvider({ provider: "offline-memory", models: [{ id: "fixture" }] });
  faux.setResponses(Array.from({ length: 7 }, () => (context) => {
    captured.push(JSON.stringify(context.messages));
    return fauxAssistantMessage("ok");
  }));
  const credentials = new InMemoryCredentialStore();
  await credentials.modify(faux.provider.id, async () => ({ type: "api_key", key: "offline-test-only" }));
  const runtime = await ModelRuntime.create({ credentials, modelsPath: join(agentDir, "models.json"), modelsStorePath: join(agentDir, "catalog"), refreshOnCreate: false, allowModelNetwork: false });
  runtime.registerNativeProvider(faux.provider);
  const { session } = await createAgentSession({ cwd: root, agentDir, settingsManager, resourceLoader: loader,
    sessionManager: SessionManager.inMemory(root), modelRuntime: runtime, model: faux.getModel(), tools: [] });
  const memories = () => session.messages.filter(m => m.role === "custom" && m.customType === MEMORY_CONTEXT_TYPE);
  try {
    await session.prompt("deployment procedure");
    expect(captured[0]).toContain("PROFILE_ONLY_MARKER");
    expect(captured[0]).toContain("TOPIC_ONLY_MARKER");
    expect(memories()).toHaveLength(1);
    await store.write({ projectRoot: root, name: "build.md", content: "- deployment UPDATED_TOPIC_MARKER" });
    await store.preferences.save({ ...DEFAULT_MEMORY_PREFERENCES, autoRecall: false });
    await session.prompt("deployment procedure again");
    expect(captured[1]).not.toContain("UPDATED_TOPIC_MARKER");
    expect(memories()).toHaveLength(1);
    await store.preferences.save(DEFAULT_MEMORY_PREFERENCES);
    // Extension-triggered turns have no user prompt and must not inject new memory.
    await session.sendCustomMessage({ customType: "fixture", content: "deployment", display: false }, { triggerTurn: true });
    expect(captured[2]).not.toContain("UPDATED_TOPIC_MARKER");
    expect(memories()).toHaveLength(1);
    await session.prompt("deployment procedure latest");
    expect(captured[3]).toContain("UPDATED_TOPIC_MARKER");
    expect(memories()).toHaveLength(2);
    const notes = { projectRoot: root, name: "project-notes.md" };
    await store.write({ ...notes, content: "- original decision" });
    await session.prompt("continue");
    expect(JSON.stringify(memories().at(-1))).toContain("original decision");
    await store.archive(notes);
    await session.prompt("continue");
    expect(JSON.stringify(memories().at(-1))).toContain("当前文件为空或已移除");
    // A restored revision previously seen in history must supersede the removal.
    await store.write({ ...notes, content: "- original decision" });
    await session.prompt("continue");
    expect(JSON.stringify(memories().at(-1))).toContain("original decision");
  } finally {
    session.dispose();
    await rm(root, { recursive: true, force: true });
  }
});
