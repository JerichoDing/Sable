// Worker for scripts/history-cross-version.ts. No runtime imports from B here:
// the selected worktree supplies BOTH the actual SDK and the product under test.
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { readFileSync, realpathSync, writeFileSync } from "node:fs";
import { join, relative, sep } from "node:path";
import { pathToFileURL } from "node:url";
import type { AssistantMessage } from "@earendil-works/pi-ai";
import type { SessionManager } from "@earendil-works/pi-coding-agent";
import type { Event, ReadRunResultResponse, ReadSessionResponse, SearchSessionsResponse, SessionRequest } from "../src/protocol";

const [phase, sidecar] = process.argv.slice(2);
assert(["seed", "upgrade", "old-copy", "reconcile", "restore"].includes(phase));
const root = process.env.SABLE_HISTORY_FIXTURE!;
assert.equal(readFileSync(join(root, "fixture.marker"), "utf8"), "sable synthetic history v1\n");
const projectRoot = realpathSync(process.cwd());
const projectParent = join(root, "synthetic project");
assert(["repo:history", "repo-history"].some(name => projectRoot === join(projectParent, name)));
const home = join(root, "home-" + phase);
assert.equal(process.env.HOME, home);
const version = ["seed", "old-copy", "restore"].includes(phase) ? "0.85.1" : "1.6.0";
function sdkPath(name: string) {
  const pkg = `@earendil-works/${name}`;
  const dir = realpathSync(join(sidecar, "node_modules", pkg));
  const path = realpathSync(Bun.resolveSync(pkg, sidecar));
  assert(path.startsWith(dir + sep) && dir.startsWith(sidecar + sep));
  assert.equal(JSON.parse(readFileSync(join(dir, "package.json"), "utf8")).version, version);
  return path;
}
sdkPath("pi-agent-core"); sdkPath("pi-ai");
const sdk: typeof import("@earendil-works/pi-coding-agent") = await import(pathToFileURL(sdkPath("pi-coding-agent")).href);
const source = (path: string) => import(pathToFileURL(join(sidecar, "src", path + ".ts")).href);
const store: typeof import("../src/runtime/store") = await source("runtime/store");
const { buildReplay }: typeof import("../src/runtime/replay") = await source("runtime/replay");
const { historyRoutes }: typeof import("../src/rpc/history") = await source("rpc/history");
const { importRoutes }: typeof import("../src/rpc/import") = await source("rpc/import");
const { SessionMetadataStore }: typeof import("../src/runtime/session-metadata") = await source("runtime/session-metadata");
const { RunReceipts }: typeof import("../src/runtime/run-receipts") = await source("runtime/run-receipts");
const { MemoryStore }: typeof import("../src/memory/store") = await source("memory/store");
const memory = new MemoryStore();
const memoryKey = { scope: "project" as const, name: "fixture", projectRoot };
const scope = { teamId: "fixture-team", botId: "fixture-bot", contextId: "fixture-context" };
const personal = { projectRoot, sessionId: "fixture-personal" };
const team = { projectRoot, sessionId: "fixture-team-session", scope };
const run = { ...team, runId: "fixture-old-run" };
const agent = join(home, ".sable-test", "agent");
assert.equal(store.PILOT_AGENT_ROOT, agent);
assert.equal(process.env.PI_CODING_AGENT_DIR, agent);
const hash = (s: string | Buffer) => createHash("sha256").update(s).digest("hex");
const encoded = `--${projectRoot.replace(/^[/\\]/, "").replace(/[/\\:]/g, "-")}--`;
const teamKey = hash(JSON.stringify([projectRoot, JSON.stringify([scope.teamId, scope.botId, scope.contextId])]));
assert.equal(store.sessionDirFor(projectRoot), join(agent, "sessions", encoded));
assert.equal(store.sessionDirFor(projectRoot, store.scopedAgentRoot(team)), join(agent, "scopes", teamKey, "sessions", encoded));

const original = "original kept user", replacement = "model-only user replacement";
const toolRaw = "original active tool output", toolEdit = "model-only tool replacement";
const omitted = "old final to omit from context", system = "fixture system instruction", note = "state-only usage note";
const usage = { input: 3, output: 2, cacheRead: 1, cacheWrite: 0, totalTokens: 6, cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 } };
let ts = 1_700_000_000_000 + ["seed", "upgrade", "old-copy", "reconcile", "restore"].indexOf(phase) * 10_000;
const user = (sm: SessionManager, content: string) => sm.appendMessage({ role: "user", content, timestamp: ++ts });
function assistant(sm: SessionManager, text: string, withCall = false) {
  const content: AssistantMessage["content"] = [{ type: "text", text }];
  if (withCall) content.push({ type: "toolCall", id: "reused-call", name: "fixture_tool", arguments: { turn: text } });
  return sm.appendMessage({ role: "assistant", api: "openai-completions", provider: "fixture", model: "synthetic", content,
    stopReason: withCall ? "toolUse" : "stop", usage, timestamp: ++ts });
}
const result = (sm: SessionManager, text: string, isError: boolean) => sm.appendMessage({ role: "toolResult", toolCallId: "reused-call",
  toolName: "fixture_tool", content: [{ type: "text", text }], isError, details: { fixture: text }, timestamp: ++ts });
const legacyInput = { projectRoot, sourceId: "fixture-legacy-import", messages: [{ role: "user", text: "old user-only import", ts: 1_600_000_000_000 }] };
const importText = async (p: typeof legacyInput) => (await importRoutes.importSession(p) as { sessionId: string }).sessionId;
async function open(req: Pick<SessionRequest, "projectRoot" | "sessionId" | "scope">, restored = true) {
  const [sm, found] = await store.openSessionManager(req);
  assert(sm instanceof sdk.SessionManager, "sidecar resolved a different SessionManager");
  assert.equal(found, restored); assert.equal(sm.getCwd(), req.projectRoot);
  return sm;
}
const disk = (sm: SessionManager) => readFileSync(sm.getSessionFile()!);
const json = <T>(x: T): T => JSON.parse(JSON.stringify(x)); // compare wire values, not absent optional JS properties
function snapshot(sm: SessionManager) {
  const context = sm.buildSessionContext();
  return json({ path: relative(agent, sm.getSessionFile()!), sha256: hash(disk(sm)), header: sm.getHeader(), entries: sm.getEntries(),
    leaf: sm.getLeafId(), branch: sm.getBranch().map(e => e.id), context, llm: sdk.convertToLlm(context.messages) });
}
type Snapshot = ReturnType<typeof snapshot>;
function assertOldEntries(sm: SessionManager, old: Snapshot) {
  assert.deepEqual(json(sm.getHeader()), old.header);
  for (const e of old.entries) assert.deepEqual(json(sm.getEntry(e.id)), e, `old entry ${e.id}`);
}
const save = (name: string, value: unknown) => writeFileSync(join(root, "evidence", name + ".json"), JSON.stringify(value, null, 2) + "\n", { flag: "wx" });
const load = <T>(name: string): T => JSON.parse(readFileSync(join(root, name + ".json"), "utf8"));
function live(sm: SessionManager) {
  const events: Event[] = [];
  buildReplay(sm.getSessionId(), sm, e => events.push(e))();
  return events;
}

async function seed() {
  const sm = await open(personal, false);
  sm.appendSessionInfo("Synthetic old session");
  sm.appendModelChange("fixture", "synthetic"); sm.appendThinkingLevelChange("low");
  user(sm, "before compaction"); assistant(sm, "old prefix answer");
  const fork = user(sm, "branch point");
  assistant(sm, "abandoned call", true); result(sm, "sibling tool output", false);
  sm.branchWithSummary(fork, "old branch summary");
  const editedUser = user(sm, original);
  assistant(sm, "active call", true);
  const editedTool = result(sm, toolRaw, true);
  sm.appendCompaction("old checkpoint", editedUser, 101, { fixture: "old details" }, false, usage);
  const hidden = assistant(sm, omitted);
  const tm = await open(team, false);
  const tq = user(tm, "old scoped request"), ta = assistant(tm, "old scoped answer");
  const receipts = new RunReceipts(team);
  await receipts.accept(run.runId);
  await receipts.settle({ sessionId: team.sessionId, runId: run.runId, state: "succeeded", messages: [{ entryId: tq, role: "user" }, { entryId: ta, role: "assistant" }] });
  for (const req of [personal, team]) await new SessionMetadataStore(store.scopedAgentRoot(req)).setArchived(projectRoot, req.sessionId, true);
  await memory.write({ ...memoryKey, content: "project data @0.85.1" });
  const importedId = await importText(legacyInput);
  const sessions = { personal: snapshot(await open(personal)), team: snapshot(await open(team)), imported: snapshot(await open({ projectRoot, sessionId: importedId })) };
  assert.equal(sessions.imported.entries.length, 1);
  assert(sessions.personal.context.messages.some(m => m.role === "compactionSummary"));
  assert(!JSON.stringify(sessions.personal.llm).includes("abandoned call"));
  const data = { version, editedUser, editedTool, hidden, ta, importedId, sessions };
  save("seed", data);
  console.log(`${phase} ${version}: wrote ${Object.values(sessions).map(s => s.entries.length).join("/")} personal/team/user-only entries; archived both namespaces, scoped receipt and project data`);
  return data;
}
type Seed = Awaited<ReturnType<typeof seed>>;

async function oldChecks(old: Seed) {
  const p = await open(personal), t = await open(team), i = await open({ projectRoot, sessionId: old.importedId });
  for (const [sm, expected] of [[p, old.sessions.personal], [t, old.sessions.team], [i, old.sessions.imported]] as const) {
    assertOldEntries(sm, expected);
    assert.deepEqual(snapshot(sm), expected, "file bytes/layout, entry IDs/parents/content, leaf, branch and model input");
  }
  for (const req of [personal, team]) {
    const scoped = "scope" in req ? req.scope : undefined;
    const archived = await historyRoutes.searchSessions({ projectRoots: [projectRoot], scope: scoped, archive: "archived" }) as SearchSessionsResponse;
    assert.deepEqual(archived.sessions.map(s => s.id), [req.sessionId]);
  }
  const rr = await historyRoutes.readRunResult(run) as ReadRunResultResponse;
  assert.deepEqual(rr.messages, [{ entryId: old.ta, text: "old scoped answer" }]);
  const imported = await historyRoutes.readSession({ projectRoot, sessionId: old.importedId }) as ReadSessionResponse;
  assert.deepEqual(imported.events.map(e => [e.role, e.text]), [["user", legacyInput.messages[0].text]]);
  assert.equal((await memory.read(memoryKey)).content, "project data @0.85.1");
  return p;
}
async function checkCandidateUI(sm: SessionManager, hiddenText: string[]) {
  const events = live(sm);
  // Move through single-row RPC pages; their concatenation must be the same
  // raw audit as the live replay, including results outside a page boundary.
  let offset = 0, revision: string | undefined;
  const pages: Event[] = [];
  const total = events.filter(e => e.type === "message-end").length;
  do {
    const page: ReadSessionResponse = await historyRoutes.readSession({ ...personal, offset, limit: 1, revision }) as ReadSessionResponse;
    assert.equal(page.total, total);
    assert(page.events.every(e => e.replay));
    pages.push(...page.events.map(({ replay, ...e }) => e));
    assert.equal(page.nextOffset, offset + 1 < total ? offset + 1 : -1);
    offset = page.nextOffset; revision = page.revision;
  } while (offset !== -1);
  // Paged and live message IDs were already distinct in 0.85.1. SDK entry IDs
  // are verified separately; compare the actual transcript and paired cards.
  const payloads = (es: Event[]) => es.map(({ messageId, ...e }) => e);
  assert.deepEqual(payloads(pages), payloads(events));
  const cards = events.filter(e => e.type === "tool-end").map(e => [e.toolCallId, JSON.parse(e.toolResult!).content[0].text, !!e.toolIsError]);
  assert.deepEqual(cards, [["reused-call", "sibling tool output", false], ["reused-call", toolRaw, true]]);
  for (const marker of ["before compaction", "abandoned call", original, omitted]) assert(events.some(e => e.type === "message-end" && e.text === marker));
  for (const marker of hiddenText) {
    assert(!JSON.stringify(events).includes(marker));
    const search = await historyRoutes.searchSessions({ projectRoots: [projectRoot], archive: "all", query: marker }) as SearchSessionsResponse;
    assert.equal(search.total, 0);
  }
}
async function upgrade(old: Seed) {
  const sm = await oldChecks(old);
  const collidingCwd = join(projectParent, "repo", "history");
  assert.equal(store.sessionDirFor(collidingCwd), store.sessionDirFor(projectRoot));
  for (const req of [{ ...team, scope: undefined }, { ...team, scope: { ...scope, contextId: "other-context" } },
    { ...personal, projectRoot: collidingCwd }]) {
    const empty = await open(req, false); assert.equal(empty.getEntries().length, 0);
    await assert.rejects(historyRoutes.readSession(req), /not found/);
  }
  await assert.rejects(importText({ ...legacyInput, projectRoot: collidingCwd }), /destination conflict/);
  assert.equal(await importText(legacyInput), old.importedId);
  assert.deepEqual(snapshot(await open({ projectRoot, sessionId: old.importedId })), old.sessions.imported);
  const freshInput = { ...legacyInput, sourceId: "fixture-new-user-only", messages: [{ role: "user", text: "new user-only import", ts: 1_600_001_000_000 }] };
  const freshId = await importText(freshInput);
  const fresh = snapshot(await open({ projectRoot, sessionId: freshId }));
  assert.deepEqual(fresh.context.messages, [{ role: "user", content: [{ type: "text", text: freshInput.messages[0].text }], timestamp: freshInput.messages[0].ts }]);
  const before = disk(sm);
  sm.appendMessage({ role: "system", content: system, sections: { fixture: "fixture section" }, timestamp: ++ts });
  sm.appendContextEdit(old.editedUser, { content: replacement });
  sm.appendContextEdit(old.editedTool, { content: toolEdit });
  sm.appendContextEdit(old.hidden, null);
  const u = sm.appendUsage("cache_warm", "fixture", "synthetic", usage, note);
  const compact = sm.appendCompaction("new checkpoint", old.editedUser, 120);
  user(sm, "new question"); assistant(sm, "new answer");
  assert(disk(sm).subarray(0, before.length).equals(before));
  const reopened = await open(personal);
  assertOldEntries(reopened, old.sessions.personal);
  const projection = reopened.buildSessionProjection();
  const projected = (id: string) => {
    const row = projection.entries.find(e => e.sourceEntry.id === id); assert(row); return row.messages;
  };
  assert.equal(projected(old.editedUser)[0].role, "user");
  assert(JSON.stringify(projected(old.editedUser)).includes(replacement));
  const edited = projected(old.editedTool)[0];
  assert(edited.role === "toolResult");
  assert.deepEqual(edited.content, [{ type: "text", text: toolEdit }]);
  assert.deepEqual(edited.details, { fixture: toolRaw }); // context_edit replaces only content, not metadata
  assert.deepEqual(projected(old.hidden), []);
  assert.deepEqual(projected(u.id), []);
  assert.deepEqual(projected(compact).map(m => m.role), ["system", "compactionSummary"]);
  const after = snapshot(reopened), model = JSON.stringify(after.llm.map(m => m.content));
  assert(after.llm.some(m => m.role === "system" && JSON.stringify(m).includes(system)));
  for (const marker of [original, toolRaw, omitted, note]) assert(!model.includes(marker));
  await checkCandidateUI(reopened, [replacement, toolEdit, system, note]);
  await memory.write({ ...memoryKey, content: "project data @1.6.0" });
  const data = { snapshot: after, freshId, fresh };
  save("written-1.6", data);
  console.log(`${phase} ${version}: old raw IDs/content, namespace, receipt and user-only import verified; projected edits/omission/system checkpoint differ from original UI and paired tools`);
  return data;
}
type Upgrade = Awaited<ReturnType<typeof upgrade>>;
async function oldCopy(written: Upgrade) {
  const sm = await open(personal), before = disk(sm), seen = snapshot(sm);
  assertOldEntries(sm, written.snapshot);
  assert.equal(seen.sha256, written.snapshot.sha256); assert.deepEqual(seen.branch, written.snapshot.branch);
  assert.deepEqual(seen.entries, written.snapshot.entries);
  assert.deepEqual(snapshot(await open({ projectRoot, sessionId: written.freshId })), written.fresh);
  const oldModel = JSON.stringify(seen.llm.map(m => m.content));
  for (const raw of [original, toolRaw, omitted]) assert(oldModel.includes(raw));
  for (const absent of [replacement, toolEdit, system, note]) assert(!oldModel.includes(absent));
  const oldMislabelsSystem = live(sm).some(e => e.type === "message-end" && e.role === "assistant" && e.text === system);
  assert(oldMislabelsSystem);
  assert.equal((await memory.read(memoryKey)).content, "project data @1.6.0");
  const q = user(sm, "synthetic old-writer continuation"), a = assistant(sm, "synthetic old-writer reply");
  assert(disk(sm).subarray(0, before.length).equals(before));
  assert.equal(sm.getEntry(q)?.parentId, seen.leaf); assert.equal(sm.getEntry(a)?.parentId, q);
  const data = { seen, rawPrefixUnchanged: true, oldMislabelsSystem, q, a, snapshot: snapshot(await open(personal)) };
  save("continued-0.85", data);
  console.log(`${phase} ${version}: all ${seen.entries.length} raw entries opened; model ignored edits/omission and system, old UI mislabeled system. Appended two linked entries on a COPY only`);
  return data;
}
type OldCopy = Awaited<ReturnType<typeof oldCopy>>;
async function reconcile(old: Seed, written: Upgrade, copy: OldCopy) {
  const sm = await open(personal), now = snapshot(sm);
  assertOldEntries(sm, old.sessions.personal); assertOldEntries(sm, written.snapshot);
  assert.deepEqual(now.entries, copy.snapshot.entries); assert.equal(now.sha256, copy.snapshot.sha256);
  assert.equal(now.leaf, copy.a); assert.deepEqual(now.branch, [...written.snapshot.branch, copy.q, copy.a]);
  const delta = now.entries.slice(written.snapshot.entries.length);
  assert.deepEqual(delta.map(e => e.id), [copy.q, copy.a]);
  assert.deepEqual(now.llm, [...written.snapshot.llm, ...delta.map(e => { assert(e.type === "message"); return e.message; })]);
  assert.notDeepEqual(now.llm, copy.snapshot.llm);
  await checkCandidateUI(sm, [replacement, toolEdit, system, note]);
  const rr = await historyRoutes.readRunResult(run) as ReadRunResultResponse;
  assert.deepEqual(rr.messages, [{ entryId: old.ta, text: "old scoped answer" }]);
  assert.equal((await memory.read(memoryKey)).content, "project data @1.6.0");
  save("reconciled-1.6", { snapshot: now, rawDelta: delta.map(e => e.id), equalModelInputAcrossVersions: false, allowInPlaceDowngrade: false });
  console.log(`${phase} ${version}: ${now.entries.length} raw entries, old receipt and both appended IDs accounted for; new projection restored, old continuation was based on DIFFERENT input`);
}
if (phase === "seed") await seed();
else {
  const old = load<Seed>("sealed-0.85.1/seed");
  if (phase === "upgrade") await upgrade(old);
  else if (phase === "restore") {
    await oldChecks(old);
    console.log(`${phase} ${version}: matched old HOME + project backup restored original entry graph, receipt and model input`);
  } else {
    const written = load<Upgrade>("evidence/written-1.6");
    if (phase === "old-copy") await oldCopy(written);
    else await reconcile(old, written, load<OldCopy>("evidence/continued-0.85"));
  }
}
