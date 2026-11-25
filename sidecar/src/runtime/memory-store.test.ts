import { expect, test } from "bun:test";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { memoryRoutes } from "../rpc/memory";
import { memoryStoreFor } from "./memory-store";
import { subscribeResources } from "../resource-events";
import type { Event } from "../protocol";

test("scoped memory management shares Agent storage with isolation and atomic revisions", async () => {
  // HOME must be isolated before module import (Bun caches homedir).
  if (process.env.MYGO_MEMORY_CHILD !== "1") {
    const root = await mkdtemp(join(tmpdir(), "pilot-memory-rpc-"));
    try {
      const child = Bun.spawn([process.execPath, "test", import.meta.path], {
        env: {...process.env, HOME: root, USERPROFILE: root, MYGO_MEMORY_CHILD: "1"},
        stdout: "pipe", stderr: "pipe",
      });
      const [code, output, errors] = await Promise.all([child.exited, new Response(child.stdout).text(), new Response(child.stderr).text()]);
      expect({code, diagnostics: code ? output+errors : ""}).toEqual({code: 0, diagnostics: ""});
    } finally { await rm(root, {recursive: true, force: true}); }
    return;
  }
  const projectRoot = join(process.env.HOME!, "project");
  const context = {projectRoot, scope: {teamId: "team", botId: "one", contextId: "direct"}};
  const agent = memoryStoreFor(context);
  const events: Event[]=[];
  const unsubscribe=subscribeResources(e=>events.push(e));
  for (const layer of ["global", "project"] as const) {
    const request = {context, projectRoot: layer === "project" ? projectRoot : undefined, name: "topic.md"};
    const first = await memoryRoutes.writeMemory({...request, content: "original", createOnly: true}) as {rev: string};
    expect((await agent.read({scope: layer, projectRoot, name: "topic.md"})).content).toBe("original");
    for (const scope of [undefined, {...context.scope, botId: "two"}, {...context.scope, contextId: "group"}, {...context.scope, teamId: "other"}]) {
      const foreign = scope ? {...context, scope} : undefined;
      await expect(memoryRoutes.readMemory({...request, context: foreign})).rejects.toThrow();
    }
    await expect(memoryRoutes.writeMemory({...request, content: "overwrite", createOnly: true})).rejects.toMatchObject({code: -32001});
    // Different instances for Agent writes and RPC writes still share a lock.
    const writes = await Promise.allSettled([
      agent.write({scope: layer, projectRoot, name: "topic.md", content: "Agent update", rev: first.rev}),
      memoryRoutes.writeMemory({...request, content: "UI update", rev: first.rev}),
    ]);
    expect(writes.filter(r => r.status === "fulfilled")).toHaveLength(1);
    expect(writes.filter(r => r.status === "rejected")).toHaveLength(1);
    const read = await memoryRoutes.readMemory(request) as {content: string; versions: string[]};
    expect(["Agent update", "UI update"]).toContain(read.content);
    expect(read.versions).toHaveLength(1);
    const snapshot = await memoryRoutes.readMemory({...request, version: read.versions[0]}) as {content: string};
    expect(snapshot.content).toBe("original");
  }
  const listed = await memoryRoutes.listMemory({context, projectRoot}) as {files: {scope: string}[]};
  expect(listed.files.map(f => f.scope).sort()).toEqual(["global", "project"]);
  await memoryRoutes.archiveMemory({context, projectRoot, name: "topic.md"});
  await expect(memoryRoutes.readMemory({context, projectRoot, name: "topic.md"})).rejects.toThrow();
  expect((await agent.read({scope: "global", name: "topic.md"})).content).not.toBe("");
  for (const invalid of [null, {}, {...context, scope: {teamId: "t"}}, {...context, projectRoot: "relative"}]) {
    await expect(memoryRoutes.writeMemory({context: invalid, name: "bad.md", content: "x"})).rejects.toThrow();
  }
  await expect(memoryRoutes.writeMemory({context, projectRoot: join(projectRoot, "other"), name: "bad.md", content: "x"})).rejects.toThrow("mismatch");
  unsubscribe();
  expect(events).toHaveLength(5); // two creates, two successful CAS writes, archive
  expect(events.every(e=>JSON.stringify(e.memoryContext)===JSON.stringify(context))).toBe(true);
});
