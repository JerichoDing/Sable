import { expect, test } from "bun:test";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { openSessionManager, scopedAgentRoot, scopeKey } from "./store";
import { MemoryStore } from "../memory/store";
import { sessionRoutes } from "../rpc/sessions";
import { fakeSession, makeCtx } from "../rpc/testing";
import { historyRoutes } from "../rpc/history";
import { SessionMetadataStore } from "./session-metadata";
import { RunReceipts } from "./run-receipts";
import { sessionDirFor } from "./store";

test("real SDK transcript restores only in the matching Bot/context", async () => {
 const root = await mkdtemp(join(tmpdir(),"pilot-scopes-"));
 try {
  const request = { projectRoot: join(root,"project"), sessionId:"scope-session", scope: {teamId:"team",botId:"bot",contextId:"direct"} };
  const [first] = await openSessionManager(request,root);
  first.appendMessage({role:"user",content:"private fixture",timestamp:1} as never);
  first.appendMessage({role:"assistant",content:[{type:"text",text:"reply"}],timestamp:2} as never);
  const [restored, found] = await openSessionManager(request,root);
  expect(found).toBe(true); expect(restored.getEntries().length).toBeGreaterThan(0);
  for (const scope of [undefined, {...request.scope,botId:"other"}, {...request.scope,contextId:"group"}, {...request.scope,teamId:"other"}]) {
   const [isolated,found] = await openSessionManager({...request,scope},root);
   expect(found).toBe(false); expect(isolated.getEntries()).toHaveLength(0);
  }
  expect(scopedAgentRoot({...request,projectRoot:join(root,"other")},root)).not.toBe(scopedAgentRoot(request,root));
 } finally { await rm(root,{recursive:true,force:true}); }
});

test("scope IDs reject partial, null and path-like values before session creation", async () => {
 const {ctx}=makeCtx(async()=>{ throw new Error("factory must not run"); });
 for (const scope of [null,{}, {teamId:"team",botId:"bot",contextId:"../escape"}, {teamId:"team",botId:"bot",contextId:"a/b"}]) {
  expect(()=>scopeKey(scope as never)).toThrow("invalid session scope");
  await expect(sessionRoutes.createSession({projectRoot:tmpdir(),scope},ctx)).rejects.toThrow("invalid session scope");
 }
});

test("live session scope cannot be rebound or mutated via legacy metadata routes", async () => {
 const session=fakeSession("scoped");
 const {ctx}=makeCtx(async()=>({session}));
 const scope={teamId:"team",botId:"bot",contextId:"context"};
 await sessionRoutes.createSession({projectRoot:tmpdir(),sessionId:"scoped",scope},ctx);
 for (const other of [undefined,{...scope,botId:"other"},{...scope,contextId:"other"}]) {
  await expect(sessionRoutes.createSession({projectRoot:tmpdir(),sessionId:"scoped",scope:other},ctx)).rejects.toThrow("scope mismatch");
 }
 await expect(sessionRoutes.deleteSession({projectRoot:tmpdir(),sessionId:"scoped"},ctx)).rejects.toThrow("scoped metadata");
 await expect(sessionRoutes.setSessionArchived({projectRoot:tmpdir(),sessionId:"scoped",archived:true},ctx)).rejects.toThrow("scoped metadata");
 await expect(sessionRoutes.renameSession({projectRoot:tmpdir(),sessionId:"scoped",name:"外部名称"},ctx)).rejects.toThrow("scoped metadata");
 expect(ctx.sessions.get("scoped")).toBe(session);
 expect(session.calls).toEqual(["replay"]);
 await sessionRoutes.closeSession({sessionId:"scoped"},ctx);
});

test("memory global and project layers remain separate for two contexts sharing cwd", async () => {
 const root=await mkdtemp(join(tmpdir(),"pilot-memory-scopes-"));
 try {
  const store=(id:string)=>new MemoryStore({globalRoot:join(root,id,"global"),projectMemoryRoot:join(root,id,"project")});
  const a=store("a"),b=store("b");
  for (const scope of ["global","project"] as const) {
   await a.write({scope,projectRoot:root,name:"topic",content:"context A"});
   expect((await a.read({scope,projectRoot:root,name:"topic"})).content).toContain("context A");
   await expect(b.read({scope,projectRoot:root,name:"topic"})).rejects.toThrow();
  }
 } finally { await rm(root,{recursive:true,force:true}); }
});

test("scoped history, archive and deletion use only the authorized namespace and retain receipts",async()=>{
 const projectRoot=await mkdtemp(join(tmpdir(),"pilot-scope-history-"));
 const a={teamId:"team",botId:"a",contextId:"direct"},b={...a,botId:"b"};
 const request={projectRoot,scope:a,sessionId:"a-one"};
 try {
  for(const [scope,id,text] of [[a,"a-one","A-only needle"],[a,"a-two","second A"],[b,"b-one","B-only needle"],[undefined,"legacy","legacy-only needle"]] as const){
   const [sm]=await openSessionManager({projectRoot,scope,sessionId:id});
   sm.appendMessage({role:"user",content:text,timestamp:1} as never);
   sm.appendMessage({role:"assistant",content:[{type:"text",text:"reply"}],timestamp:2} as never);
  }
  const {ctx}=makeCtx(async()=>{throw new Error("metadata must never construct an Agent");});
  const list=await sessionRoutes.listSessions({projectRoot,scope:a},ctx) as {sessions:{id:string}[]};
  expect(new Set(list.sessions.map(s=>s.id))).toEqual(new Set(["a-one","a-two"]));
  const search=await historyRoutes.searchSessions({projectRoots:[projectRoot],scope:b,query:"needle"},ctx) as {sessions:{id:string}[]};
  expect(search.sessions.map(s=>s.id)).toEqual(["b-one"]);
  const legacy=await historyRoutes.searchSessions({projectRoots:[projectRoot],query:"needle"},ctx) as {sessions:{id:string}[]};
  expect(legacy.sessions.map(s=>s.id)).toEqual(["legacy"]);
  await expect(historyRoutes.readSession({projectRoot,scope:b,sessionId:"a-one"},ctx)).rejects.toThrow("not found");
  const transcript=await historyRoutes.readSession(request,ctx) as {events:{text?:string}[]};
  expect(transcript.events.some(e=>e.text?.includes("A-only"))).toBe(true);
  await expect(sessionRoutes.setSessionArchived({...request,scope:b,archived:true},ctx)).rejects.toThrow("unknown session");
  await expect(sessionRoutes.renameSession({...request,scope:b,name:"错误作用域"},ctx)).rejects.toThrow("unknown session");
  await Promise.all(["a-one","a-two"].map(sessionId=>sessionRoutes.setSessionArchived({...request,sessionId,archived:true},ctx)));
  const metadata=await new SessionMetadataStore(scopedAgentRoot(request)).read(projectRoot);
  expect(Object.keys(metadata.archived).sort()).toEqual(["a-one","a-two"]);
  const bList=await sessionRoutes.listSessions({projectRoot,scope:b},ctx) as {sessions:{id:string}[]};
  expect(bList.sessions.map(s=>s.id)).toEqual(["b-one"]);
  const receipts=new RunReceipts(request);
  await receipts.accept("retained-run");
  await receipts.settle({sessionId:request.sessionId,runId:"retained-run",state:"succeeded"});
  await sessionRoutes.deleteSession(request,ctx);
  await expect(historyRoutes.readSession(request,ctx)).rejects.toThrow("not found");
  expect((await receipts.read("retained-run")).state).toBe("succeeded");
  expect((await sessionRoutes.listSessions({projectRoot,scope:a,archive:"all"},ctx) as {sessions:{id:string}[]}).sessions.map(s=>s.id)).toEqual(["a-two"]);
  for(const scope of [null,{}, {...a,contextId:"../escape"}]) {
   await expect(historyRoutes.searchSessions({projectRoots:[],scope},ctx)).rejects.toThrow("invalid session scope");
   await expect(sessionRoutes.listSessions({projectRoot,scope},ctx)).rejects.toThrow("invalid session scope");
  }
 } finally {
  for(const scope of [a,b])await rm(scopedAgentRoot({projectRoot,scope}),{recursive:true,force:true});
  await rm(sessionDirFor(projectRoot),{recursive:true,force:true});
  await rm(projectRoot,{recursive:true,force:true});
 }
});

test("scoped deletion refuses a running session without stopping it",async()=>{
 const projectRoot=await mkdtemp(join(tmpdir(),"pilot-scope-busy-"));
 const request={projectRoot,sessionId:"busy",scope:{teamId:"team",botId:"bot",contextId:"context"}};
 let finish!:()=>void;
 const turn=new Promise<void>(resolve=>{finish=resolve;});
 let ended!:()=>void;
 const terminal=new Promise<void>(resolve=>{ended=resolve;});
 const session=fakeSession("busy",{prompt:()=>turn});
 const {ctx}=makeCtx(async()=>({session}));
 ctx.emit=e=>{if(e.type==="session-end")ended();};
 try {
  await sessionRoutes.createSession(request,ctx);
  await sessionRoutes.prompt({sessionId:"busy",runId:"run",text:"fixture"},ctx);
  await expect(sessionRoutes.deleteSession(request,ctx)).rejects.toThrow("idle session");
  expect(ctx.sessions.get("busy")).toBe(session);
  expect(session.calls).not.toContain("close");
  finish();await terminal;
  await sessionRoutes.deleteSession(request,ctx);
  expect(ctx.sessions.has("busy")).toBe(false);
 } finally { finish();await rm(scopedAgentRoot(request),{recursive:true,force:true});await rm(projectRoot,{recursive:true,force:true}); }
});
