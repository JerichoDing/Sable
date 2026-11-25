import { expect, test } from "bun:test";
import { mkdtemp, readdir, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { RunReceipts } from "./run-receipts";
import { scopedAgentRoot } from "./store";
import { sessionRoutes } from "../rpc/sessions";
import { fakeSession, makeCtx } from "../rpc/testing";
import type { Event } from "../protocol";

test("durable receipt has one accept winner, survives reopen, isolates full scope and rejects corruption", async () => {
  const root = await mkdtemp(join(tmpdir(), "pilot-receipts-"));
  const request = { projectRoot: root, scope: {teamId:"team",botId:"bot",contextId:"context"},sessionId:"session" };
  try {
    const a = new RunReceipts(request, root), b = new RunReceipts(request, root);
    const results = await Promise.allSettled(Array.from({length:16}, (_,i)=>(i%2?a:b).accept("run")));
    expect(results.filter(r=>r.status==="fulfilled")).toHaveLength(1);
    expect((await b.read("run")).state).toBe("accepted");
    await b.settle({sessionId:"session",runId:"run",state:"succeeded"});
    expect((await new RunReceipts(request,root).read("run")).state).toBe("succeeded");
    await expect(a.settle({sessionId:"session",runId:"run",state:"failed"})).rejects.toThrow();
    for (const variant of [{...request,sessionId:"other"},{...request,projectRoot:join(root,"other")},
      ...["teamId","botId","contextId"].map(key=>({...request,scope:{...request.scope,[key]:"other"}}))]) {
      expect((await new RunReceipts(variant,root).read("run")).state).toBe("unknown");
    }
    const runsDir=join(scopedAgentRoot(request,root),"runs");
    const sessionDir=join(runsDir,(await readdir(runsDir))[0]!);
    const path=join(sessionDir,(await readdir(sessionDir))[0]!);
    await writeFile(path,"{broken");
    await expect(a.read("run")).rejects.toThrow();
    await expect(a.accept("run")).rejects.toThrow();
    expect(()=>new RunReceipts({...request,scope:undefined} as never,root)).toThrow("complete scope");
  } finally { await rm(root,{recursive:true,force:true}); }
});

test("scoped lifecycle persists before event delivery and reopened connection cannot dispatch the same run", async () => {
  const root=await mkdtemp(join(tmpdir(),"pilot-receipt-life-"));
  const request={projectRoot:root,sessionId:"session",scope:{teamId:"team",botId:"bot",contextId:"context"}};
  try {
    let finish!:()=>void;
    const turn=new Promise<void>(resolve=>{finish=resolve;});
    let terminal!: (e:Event)=>void;
    const ended=new Promise<Event>(resolve=>{terminal=resolve;});
    const session=fakeSession("session",{prompt:()=>turn,
      executionCapabilities:()=>({readOnly:true,advertisedTools:["read"],botRevision:4,assigned:[{name:"summary",kind:"skill",revision:2}]}),
      messageEntryIDs:()=>["prior-unflushed-entry"],
      messageEntries:async()=>[{entryId:"prior-unflushed-entry",role:"user"},{entryId:"this-run-entry",role:"assistant",usage:{model:"test/model",status:"sdk",input:10,output:2,cacheRead:3,cacheWrite:0,totalTokens:15}}],
    });
    const {ctx}=makeCtx(async()=>({session}));
    ctx.emit=e=>{if(e.type==="session-end")terminal(e);};
    await sessionRoutes.createSession(request,ctx);
    await sessionRoutes.prompt({sessionId:"session",runId:"run",text:"fixture"},ctx);
    expect(await sessionRoutes.runStatus({...request,runId:"run"},ctx)).toMatchObject({state:"accepted"});
    finish();
    expect(await ended).toMatchObject({outcome:"succeeded",runId:"run",capabilities:{readOnly:true,advertisedTools:["read"],botRevision:4,assigned:[{name:"summary",kind:"skill",revision:2}]},messages:[{entryId:"this-run-entry",usage:{totalTokens:15,status:"sdk"}}]});
    expect(await sessionRoutes.runStatus({...request,runId:"run"},ctx)).toMatchObject({state:"succeeded",messages:[{entryId:"this-run-entry",role:"assistant"}]});
    await sessionRoutes.closeSession({sessionId:"session"},ctx);
    expect(await new RunReceipts(request).read("run")).toMatchObject({capabilities:{readOnly:true,advertisedTools:["read"],botRevision:4,assigned:[{name:"summary",kind:"skill",revision:2}]},messages:[{entryId:"this-run-entry",usage:{totalTokens:15}}]});
    const next=fakeSession("session");
    const {ctx:reconnected}=makeCtx(async()=>({session:next}));
    await sessionRoutes.createSession(request,reconnected);
    await expect(sessionRoutes.prompt({sessionId:"session",runId:"run",text:"retry"},reconnected)).rejects.toThrow();
    expect(next.calls).toEqual(["replay"]);
    await sessionRoutes.closeSession({sessionId:"session"},reconnected);
  } finally { await rm(scopedAgentRoot(request),{recursive:true,force:true}); await rm(root,{recursive:true,force:true}); }
});
