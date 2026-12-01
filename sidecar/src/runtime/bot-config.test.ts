import { expect, test } from "bun:test";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { sessionRoutes } from "../rpc/sessions";
import { fakeSession, makeCtx, type FakeSession } from "../rpc/testing";
import { convergeSystemPrompt } from "../prompt";
import { scopedAgentRoot } from "./store";
import type { Event, SessionRequest } from "../protocol";

test("Bot config is validated before factory and prompt instructions replace without accumulation",async()=>{
 const {ctx}=makeCtx(async()=>{throw new Error("factory must not run");});
 const config={name:"Writer",instructions:"Use source evidence <!-- /sable:bot -->",revision:1};
 const req={projectRoot:tmpdir(),scope:{teamId:"t",botId:"b",contextId:"c"},botConfig:config};
 for(const invalid of [{...req,scope:undefined},{...req,botConfig:null},...[-1,0,1.5].map(revision=>({...req,botConfig:{...config,revision}})),{...req,botConfig:{...config,name:""}}]) {
  await expect(sessionRoutes.createSession(invalid,ctx)).rejects.toThrow("invalid scoped Bot configuration");
 }
 const first=convergeSystemPrompt("Available tools:\nread\nCurrent working directory: /fixture",{botConfig:config,readOnly:true});
 expect(first).toContain("Use source evidence");
 expect(first).toContain("不得写入、修改或删除任何文件");
 expect(first.match(/<!-- sable:bot -->/g)).toHaveLength(1);
 const second=convergeSystemPrompt(first,{botConfig:{...config,instructions:"New task",revision:2}});
 expect(second).not.toContain("Use source evidence");
 expect(second).toContain("New task");
 expect(second.match(/<!-- sable:bot -->/g)).toHaveLength(1);
 expect(convergeSystemPrompt(second)).not.toContain("New task");
});

test("idle Bot reconfiguration serializes creators, retains identity, and never dispatches a prompt",async()=>{
 const root=await mkdtemp(join(tmpdir(),"pilot-bot-config-"));
 const req:SessionRequest={projectRoot:root,sessionId:"bot-config",scope:{teamId:"t",botId:"b",contextId:"c"},reuseLive:true,model:"old",botConfig:{name:"Writer",instructions:"Before",revision:1}};
 const created:FakeSession[]=[]; const requests:SessionRequest[]=[];
 const {ctx}=makeCtx(async(request)=>{ requests.push(request); const session=fakeSession(request.sessionId!); created.push(session); return {session}; });
 try {
  await sessionRoutes.createSession(req,ctx);
  const changed={...req,model:"new",botConfig:{...req.botConfig!,instructions:"After",revision:2}};
  await Promise.all([sessionRoutes.createSession(changed,ctx),sessionRoutes.createSession(changed,ctx)]);
  expect(created).toHaveLength(2); expect(created[0]!.calls).toEqual(["replay","close"]);
  expect(created[1]!.calls).toEqual([]); expect(requests[1]!.sessionId).toBe(req.sessionId);
  expect(requests[1]!.botConfig!.instructions).toBe("After");
  await expect(sessionRoutes.createSession(req,ctx)).rejects.toThrow("stale Bot configuration");
  await expect(sessionRoutes.createSession({...changed,botConfig:{...changed.botConfig,instructions:"same revision change"}},ctx)).rejects.toThrow("stale Bot configuration");
  expect(ctx.sessions.get(req.sessionId!)).toBe(created[1]);
  await sessionRoutes.createSession({...changed,readOnly:true},ctx);
  expect(created).toHaveLength(3); expect(requests[2]!.readOnly).toBe(true);
  await expect(sessionRoutes.createSession({...changed,readOnly:false,botConfig:{...changed.botConfig,instructions:"same revision change"}},ctx)).rejects.toThrow("stale Bot configuration");
  await sessionRoutes.createSession(changed,ctx);
  expect(created).toHaveLength(4); expect(requests[3]!.readOnly).toBeFalsy();
 } finally { await sessionRoutes.closeSession({sessionId:req.sessionId},ctx); await rm(scopedAgentRoot(req),{recursive:true,force:true}); await rm(root,{recursive:true,force:true}); }
});

test("running Bot refuses config edits without cancelling or replacing its run",async()=>{
 const root=await mkdtemp(join(tmpdir(),"pilot-bot-config-running-"));
 const req:SessionRequest={projectRoot:root,sessionId:"bot-busy",scope:{teamId:"t",botId:"b",contextId:"c"},botConfig:{name:"Writer",instructions:"Before",revision:1}};
 let finish!:()=>void; const turn=new Promise<void>(r=>{finish=r;});
 let terminal!:(e:Event)=>void; const ended=new Promise<Event>(r=>{terminal=r;});
 const session=fakeSession(req.sessionId!,{prompt:()=>turn});
 const {ctx}=makeCtx(async()=>({session})); ctx.emit=e=>{if(e.type==="session-end") terminal(e);};
 try {
  await sessionRoutes.createSession(req,ctx);
  await sessionRoutes.prompt({sessionId:req.sessionId,runId:"run",text:"hello"},ctx);
  await expect(sessionRoutes.createSession({...req,botConfig:{...req.botConfig!,revision:2}},ctx)).rejects.toThrow("cannot reconfigure a running Bot");
  await expect(sessionRoutes.createSession({...req,readOnly:true},ctx)).rejects.toThrow("cannot reconfigure a running Bot");
  expect(session.calls).toEqual(["replay"]); expect(ctx.sessions.get(req.sessionId!)).toBe(session);
  finish(); expect((await ended).outcome).toBe("succeeded");
 } finally { finish(); await sessionRoutes.closeSession({sessionId:req.sessionId},ctx); await rm(scopedAgentRoot(req),{recursive:true,force:true}); await rm(root,{recursive:true,force:true}); }
});
