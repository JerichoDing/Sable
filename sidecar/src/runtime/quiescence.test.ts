import { expect,test } from "bun:test";
import { mkdtemp,rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { sessionRoutes } from "../rpc/sessions";
import { fakeSession,makeCtx } from "../rpc/testing";
import { RunReceipts } from "./run-receipts";

test("scoped quiescence fences late dispatch, waits for creation and preserves other Bots",async()=>{
 if(process.env.MYGO_QUIESCE_CHILD!=="1"){
  const root=await mkdtemp(join(tmpdir(),"pilot-quiesce-"));
  try{
   const child=Bun.spawn([process.execPath,"test",import.meta.path],{env:{...process.env,HOME:root,USERPROFILE:root,MYGO_QUIESCE_CHILD:"1"},stdout:"pipe",stderr:"pipe"});
   const [code,out,err]=await Promise.all([child.exited,new Response(child.stdout).text(),new Response(child.stderr).text()]);
   expect({code,diagnostics:code?out+err:""}).toEqual({code:0,diagnostics:""});
  }finally{await rm(root,{recursive:true,force:true})}
  return;
 }
 const root=join(process.env.HOME!,"work");
 const scope={teamId:"team",botId:"one",contextId:"direct"};
 const req={projectRoot:root,scope,sessionId:"one",runId:"old"};
 let failClose=true;
 const a=fakeSession("one",{async close(){a.calls.push("close");if(failClose)throw new Error("close failed")}});
 const b=fakeSession("two");
 const {ctx}=makeCtx(async r=>({session:r.sessionId==="one"?a:b}));
 await sessionRoutes.createSession(req,ctx);
 await sessionRoutes.createSession({...req,scope:{...scope,botId:"two"},sessionId:"two"},ctx);
 await expect(sessionRoutes.quiesceRun({...req,scope:{...scope,botId:"other"}},ctx)).rejects.toThrow("scope mismatch");
 expect(a.calls).toEqual(["replay"]);
 await expect(sessionRoutes.quiesceRun(req,ctx)).rejects.toThrow("close failed");
 await expect(sessionRoutes.prompt({sessionId:"one",runId:"old",text:"late"},ctx)).rejects.toThrow("quiesced");
 await expect(sessionRoutes.createSession(req,ctx)).rejects.toThrow("quiesced");
 await sessionRoutes.prompt({sessionId:"two",runId:"other",text:"other Bot continues"},ctx);
 expect(b.calls).toContain("prompt:other Bot continues");
 failClose=false;
 expect(await sessionRoutes.quiesceRun(req,ctx)).toMatchObject({sessionId:"one",runId:"old",quiesced:true,state:"accepted"});
 expect(ctx.sessions.has("one")).toBe(false);
 expect(ctx.sessions.get("two")).toBe(b);
 const fresh=fakeSession("one");ctx.sessionFactory=async()=>({session:fresh});
 await sessionRoutes.createSession(req,ctx);
 await expect(sessionRoutes.prompt({sessionId:"one",runId:"old",text:"late after reopen"},ctx)).rejects.toThrow("quiesced");
 const next=makeCtx(async()=>({session:fakeSession("one")}));
 await sessionRoutes.createSession(req,next.ctx);
 await expect(sessionRoutes.prompt({sessionId:"one",runId:"old",text:"late after reconnect"},next.ctx)).rejects.toThrow("already accepted");
 expect((await new RunReceipts(req).read("old")).state).toBe("accepted");

 let release!:()=>void;
 const gate=new Promise<void>(resolve=>{release=resolve});
 const creatingReq={...req,sessionId:"creating",runId:"never-dispatched"};
 const pendingSession=fakeSession("creating");
 const pending=makeCtx(async()=>{await gate;return {session:pendingSession}});
 const creation=sessionRoutes.createSession(creatingReq,pending.ctx);
 await expect(sessionRoutes.quiesceRun({...creatingReq,scope:{...scope,botId:"other"}},pending.ctx)).rejects.toThrow("creating session scope");
 const closing=sessionRoutes.quiesceRun(creatingReq,pending.ctx);
 await expect(sessionRoutes.prompt({sessionId:"creating",runId:"never-dispatched",text:"late"},pending.ctx)).rejects.toThrow("quiesced");
 release();await creation;
 expect(await closing).toMatchObject({quiesced:true,state:"accepted"});
 expect(pendingSession.calls).toEqual(["replay","close"]);
 expect(pending.sessions.size).toBe(0);

 const failedReq={...req,sessionId:"failed-persistence",runId:"uncertain-persistence"};
 const failedSession=fakeSession(failedReq.sessionId);
 const failed=makeCtx(async()=>({session:failedSession}));
 await sessionRoutes.createSession(failedReq,failed.ctx);
 const accept=RunReceipts.prototype.accept;
 RunReceipts.prototype.accept=async function(id){await accept.call(this,id);throw new Error("fixture fsync failed")};
 try {
  await expect(sessionRoutes.quiesceRun(failedReq,failed.ctx)).rejects.toThrow("fixture fsync failed");
  expect(failedSession.calls).toEqual(["replay"]);
  await expect(sessionRoutes.prompt({sessionId:failedReq.sessionId,runId:failedReq.runId,text:"late"},failed.ctx)).rejects.toThrow("quiesced");
 }finally{RunReceipts.prototype.accept=accept}
 expect(await sessionRoutes.quiesceRun(failedReq,failed.ctx)).toMatchObject({quiesced:true,state:"accepted"});
});
