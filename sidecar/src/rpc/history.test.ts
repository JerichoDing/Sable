import { afterAll, expect, test } from "bun:test";
import { SessionManager } from "@earendil-works/pi-coding-agent";
import { mkdtemp, rm, readFile, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { historyRoutes } from "./history";
import { sessionMetadata } from "../runtime/session-metadata";
import { sessionDirFor } from "../runtime/store";
import type { ReadSessionResponse, SearchSessionsResponse } from "../protocol";

const roots: string[] = [];
afterAll(async () => { for (const root of roots) { await rm(sessionDirFor(root), { recursive:true, force:true }); await rm(root,{recursive:true,force:true}); } });
async function seed(title: string) {
 const root=await mkdtemp(join(tmpdir(),"pilot-history-")); roots.push(root);
 const sm=SessionManager.create(root,sessionDirFor(root));
 sm.appendMessage({role:"user",content:title,timestamp:1} as never);
 sm.appendMessage({role:"assistant",content:[{type:"text",text:"深层正文 needle"},{type:"toolCall",id:"call-1",name:"read",arguments:{path:"file"}}],timestamp:2} as never);
 sm.appendMessage({role:"toolResult",toolCallId:"call-1",toolName:"read",content:[{type:"text",text:"文件内容"}],timestamp:3} as never);
 sm.appendMessage({role:"user",content:[{type:"text",text:"next"}],timestamp:4} as never);
 sm.appendMessage({role:"assistant",content:[{type:"text",text:"last"}],timestamp:5} as never);
 return {root,sm,id:sm.getSessionId()};
}

test("history searches all requested projects, body, archive and pages without any session factory",async()=>{
 const a=await seed("first"),b=await seed("second");
 await sessionMetadata.setArchived(b.root,b.id,true);
 const request={projectRoots:[a.root,b.root],query:"needle",limit:1,archive:"all"};
 const first=await historyRoutes.searchSessions!(request) as SearchSessionsResponse;
 const second=await historyRoutes.searchSessions!({...request,offset:first.nextOffset}) as SearchSessionsResponse;
 expect(first.total).toBe(2); expect(second.nextOffset).toBe(-1);
 expect(new Set([...first.sessions,...second.sessions].map(s=>s.id))).toEqual(new Set([a.id,b.id]));
 const archived=await historyRoutes.searchSessions!({...request,archive:"archived"}) as SearchSessionsResponse;
 expect(archived.sessions.map(s=>s.id)).toEqual([b.id]);
 const active=await historyRoutes.searchSessions!({...request,archive:"active"}) as SearchSessionsResponse;
 expect(active.sessions.map(s=>s.id)).toEqual([a.id]);
});

test("手动名称优先于迟到的 SDK 标题并参与归档搜索", async () => {
 const a = await seed("original");
 await sessionMetadata.rename(a.root, a.id, "用户指定标题");
 a.sm.appendSessionInfo("迟到的自动标题");
 await sessionMetadata.setArchived(a.root, a.id, true);
 const result = await historyRoutes.searchSessions({projectRoots:[a.root], query:"用户指定", archive:"all"}) as SearchSessionsResponse;
 expect(result.sessions.map(s => [s.id, s.name, s.archived])).toEqual([[a.id, "用户指定标题", true]]);
 const stale = await historyRoutes.searchSessions({projectRoots:[a.root], query:"迟到的自动标题", archive:"all"}) as SearchSessionsResponse;
 expect(stale.sessions).toHaveLength(0);
});

test("read-only pages preserve text and cross-page tool results, archive and file contents",async()=>{
 const a=await seed("string content");
 await sessionMetadata.setArchived(a.root,a.id,true);
 const path=a.sm.getSessionFile()!; const before=await readFile(path,"utf8");
 const first=await historyRoutes.readSession!({projectRoot:a.root,sessionId:a.id,limit:2}) as ReadSessionResponse;
 expect(first.total).toBe(4); expect(first.nextOffset).toBe(2);
 expect(first.events[0]?.text).toBe("string content");
 expect(first.events.find(e=>e.type==="tool-end")?.toolResult).toContain("文件内容");
 expect(first.events.every(e=>e.replay)).toBe(true);
 const next=await historyRoutes.readSession!({projectRoot:a.root,sessionId:a.id,limit:2,offset:2,revision:first.revision}) as ReadSessionResponse;
 expect(next.nextOffset).toBe(-1); expect(next.events.filter(e=>e.type==="message-end").map(e=>e.text)).toEqual(["next","last"]);
 expect(await readFile(path,"utf8")).toBe(before);
 expect((await sessionMetadata.read(a.root)).archived[a.id]).toBe(true);
 a.sm.appendMessage({role:"user",content:"changed",timestamp:6} as never);
 await expect(historyRoutes.readSession!({projectRoot:a.root,sessionId:a.id,offset:2,revision:first.revision})).rejects.toThrow("历史已更新");
 const other=await seed("other");
 await expect(historyRoutes.readSession!({projectRoot:other.root,sessionId:a.id})).rejects.toThrow("not found");
 await expect(historyRoutes.readSession!({projectRoot:a.root,sessionId:a.id,offset:-1})).rejects.toThrow("invalid history page");
});

test("read/search do not repair the source JSONL, even when its final newline is missing", async () => {
  const { root, sm, id } = await seed("frozen history");
  const file = sm.getSessionFile()!;
  const original = (await readFile(file, "utf8")).trimEnd();
  await writeFile(file, original);
  const found = await historyRoutes.searchSessions({ projectRoots: [root], query: "needle" }) as SearchSessionsResponse;
  expect(found.sessions.map(s => s.id)).toEqual([id]);
  const page = await historyRoutes.readSession({ projectRoot: root, sessionId: id }) as ReadSessionResponse;
  expect(page.total).toBe(4);
  expect(await readFile(file, "utf8")).toBe(original);
});

test("1.6 model-only entries do not consume a UI page or replace the raw tool output", async () => {
  const { root, sm, id } = await seed("audit history");
  const tool = sm.getEntries().find(e => e.type === "message" && e.message.role === "toolResult")!;
  sm.appendContextEdit(tool.id, { content: "model-only tool text" });
  sm.appendMessage({ role: "system", content: "system-only instruction", timestamp: 6 });
  sm.appendUsage("cache_warm", "fixture", "test", { input: 1, output: 0, cacheRead: 0, cacheWrite: 0, totalTokens: 1,
    cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 } }, "usage-only note");
  sm.appendMessage({ role: "user", content: "after system", timestamp: 7 });
  const model = JSON.stringify(sm.buildSessionProjection().messages);
  expect(model).toContain("model-only tool text");
  expect(model).toContain("system-only instruction");
  expect(model).not.toContain("usage-only note");
  const full = await historyRoutes.readSession({ projectRoot: root, sessionId: id }) as ReadSessionResponse;
  expect(full.total).toBe(5);
  expect(full.events.find(e => e.type === "tool-end")?.toolResult).toContain("文件内容");
  const last = await historyRoutes.readSession({ projectRoot: root, sessionId: id, offset: 4, limit: 1 }) as ReadSessionResponse;
  expect(last.events.map(e => e.text)).toEqual(["after system"]);
  expect(last.nextOffset).toBe(-1);
  for (const query of ["system-only instruction", "model-only tool text", "usage-only note"]) {
    expect(JSON.stringify(full.events)).not.toContain(query);
    expect((await historyRoutes.searchSessions({ projectRoots: [root], query }) as SearchSessionsResponse).total).toBe(0);
  }
});

test("history search matches visible message text, not message metadata or tool calls", async () => {
 const a = await seed("unique-visible-title");
 for (const query of ["assistant", "toolCall", "call-1", "文件内容", '"arguments"']) {
  const result = await historyRoutes.searchSessions!({projectRoots:[a.root], query}) as SearchSessionsResponse;
  expect(result.sessions).toHaveLength(0);
 }
 for (const query of ["unique-visible-title", "needle", "next"]) {
  const result = await historyRoutes.searchSessions!({projectRoots:[a.root], query}) as SearchSessionsResponse;
  expect(result.sessions.map(s => s.id)).toEqual([a.id]);
 }
});

test("an oversized history message preserves navigation to subsequent messages", async () => {
  const { root, sm, id } = await seed("bounded transcript");
  sm.appendMessage({ role: "user", content: "界".repeat(2 * 1024 * 1024), timestamp: 6 } as never);
  sm.appendMessage({ role: "assistant", content: [{ type: "text", text: "after large entry" }], timestamp: 7 } as never);
  const read = async (offset: number) => await historyRoutes.readSession!({
    projectRoot: root, sessionId: id, offset, limit: 1,
  }) as ReadSessionResponse;
  const large = await read(4);
  expect(Buffer.byteLength(JSON.stringify(large))).toBeLessThan(4 * 1024 * 1024);
  expect(large.nextOffset).toBe(5);
  expect(large.events.some(e => e.text?.includes("预览已截断"))).toBe(true);
  expect((await read(large.nextOffset)).events.some(e => e.text === "after large entry")).toBe(true);
});

test("oversized tool history keeps the message entry ID for navigation", async () => {
  const { root, sm, id } = await seed("tool-heavy");
  const calls = Array.from({length:600}, (_, i) => ({type:"toolCall", id:`call-${i}`, name:"read", arguments:{value:"x".repeat(9000)}}));
  const entryId = sm.appendMessage({role:"assistant",content:[{type:"text",text:"target"}, ...calls],timestamp:6} as never);
  const page = await historyRoutes.readSession({projectRoot:root,sessionId:id,offset:4,limit:1}) as ReadSessionResponse;
  expect(Buffer.byteLength(JSON.stringify(page))).toBeLessThan(4*1024*1024);
  expect(page.events.some(event => event.type === "message-end" && event.entryId === entryId && event.text === "target")).toBe(true);
});

test("a changed search result invalidates the next offset", async () => {
  const { root, id } = await seed("search revision");
  const p = { projectRoots: [root], archive: "all", limit: 1 };
  const first = await historyRoutes.searchSessions!(p) as SearchSessionsResponse;
  await sessionMetadata.setArchived(root, id, true);
  await expect(historyRoutes.searchSessions!({ ...p, revision: first.revision, offset: 1 })).rejects.toThrow("重新搜索");
});

test("deleted messages disappear from pages, search and session previews without rewriting the audit", async () => {
 const { deleteMessageFromContext } = await import("../runtime/message-deletion");
 const { sessionRoutes } = await import("./sessions");
 const a = await seed("hidden-unique-question");
 const entries = a.sm.getEntries().filter(e => e.type === "message");
 const first = entries.find(e => e.type === "message" && e.message.role === "user")!;
 const reply = entries.find(e => e.type === "message" && e.message.role === "assistant")!;
 const path = a.sm.getSessionFile()!;
 const before = await readFile(path, "utf8");
 const session = {sessionManager:a.sm, isIdle:true, refreshContext() {}};
 deleteMessageFromContext(session, first.id);
 deleteMessageFromContext(session, reply.id);
 const after = await readFile(path, "utf8");
 expect(after.startsWith(before)).toBe(true);
 const page = await historyRoutes.readSession({projectRoot:a.root, sessionId:a.id, limit:50}) as ReadSessionResponse;
 expect(page.total).toBe(2);
 expect(page.events.filter(e => e.type === "message-end").map(e => e.text)).toEqual(["next", "last"]);
 for (const query of ["hidden-unique-question", "needle"]) {
   const search = await historyRoutes.searchSessions({projectRoots:[a.root], query}) as SearchSessionsResponse;
   expect(search.total).toBe(0);
 }
 const list = await sessionRoutes.listSessions({projectRoot:a.root, includePreview:true}) as {sessions:Array<{id:string; firstMessage?:string; lastMessage?:string; messageCount:number}>};
 expect(list.sessions.find(s => s.id === a.id)).toMatchObject({firstMessage:"next", lastMessage:"last", messageCount:2});
});

test("deleting a historical sibling hides it without changing the active model branch", async () => {
 const { finishPendingMessageDeletions } = await import("../runtime/message-deletion");
 const { sessionRoutes } = await import("./sessions");
 const { makeCtx } = await import("./testing");
 const root=await mkdtemp(join(tmpdir(),"pilot-sibling-")); roots.push(root);
 const sm=SessionManager.create(root,sessionDirFor(root));
 const start=sm.appendMessage({role:"user",content:"root prompt",timestamp:1});
 const old=sm.appendMessage({role:"assistant",content:[{type:"text",text:"old sibling unique"}],timestamp:2} as never);
 sm.branch(start);
 sm.appendMessage({role:"assistant",content:[{type:"text",text:"active branch answer"}],timestamp:3} as never);
 const id=sm.getSessionId(), before=JSON.stringify(sm.buildSessionContext().messages);
 const {ctx}=makeCtx(async()=>{throw new Error("history deletion must not start Agent")});
 await sessionRoutes.deleteSessionMessage({projectRoot:root,sessionId:id,entryId:old},ctx);
 const reopened=SessionManager.open(sm.getSessionFile()!,sessionDirFor(root));
 finishPendingMessageDeletions({sessionManager:reopened,isIdle:true,refreshContext(){}});
 expect(JSON.stringify(reopened.buildSessionContext().messages)).toBe(before);
 expect(reopened.getBranch().filter(e=>e.type==="context_edit")).toHaveLength(0);
 expect(reopened.getEntry(old)).toBeDefined();
 const page=await historyRoutes.readSession({projectRoot:root,sessionId:id,limit:50}) as ReadSessionResponse;
 expect(page.events.some(e=>e.entryId===old)).toBe(false);
 expect(page.events.some(e=>e.text==="active branch answer")).toBe(true);
 const search=await historyRoutes.searchSessions({projectRoots:[root],query:"old sibling unique"}) as SearchSessionsResponse;
 expect(search.total).toBe(0);
 const list=await sessionRoutes.listSessions({projectRoot:root,includePreview:true}) as {sessions:Array<{id:string;lastMessage?:string}>};
 expect(list.sessions.find(s=>s.id===id)?.lastMessage).toBe("active branch answer");
});
