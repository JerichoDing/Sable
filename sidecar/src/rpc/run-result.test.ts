import { expect, test } from "bun:test";
import { SessionManager } from "@earendil-works/pi-coding-agent";
import { mkdtemp,rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { historyRoutes } from "./history";
import { scopedAgentRoot,sessionDirFor } from "../runtime/store";
import { RunReceipts } from "../runtime/run-receipts";
import type { ReadRunResultResponse } from "../protocol";

test("run results resolve exact durable SDK entries and reject foreign scopes/missing entries",async()=>{
 const root=await mkdtemp(join(tmpdir(),"pilot-run-result-"));
 const scope={teamId:"result-"+crypto.randomUUID(),botId:"bot",contextId:"group-context"};
 const agent=scopedAgentRoot({projectRoot:root,scope});
 try {
  const sm=SessionManager.create(root,sessionDirFor(root,agent));
  const user=sm.appendMessage({role:"user",content:"first",timestamp:1} as never);
  const first=sm.appendMessage({role:"assistant",content:[{type:"thinking",thinking:"private reasoning"},{type:"text",text:"first answer"}],timestamp:2} as never);
  const second=sm.appendMessage({role:"assistant",content:[{type:"text",text:"second answer"}],timestamp:3} as never);
  const request={projectRoot:root,scope,sessionId:sm.getSessionId(),runId:"first"};
  const receipts=new RunReceipts(request);
  await receipts.accept("first");await receipts.settle({...request,state:"succeeded",messages:[{entryId:user,role:"user"},{entryId:first,role:"assistant"}]});
  const result=await historyRoutes.readRunResult!(request) as ReadRunResultResponse;
  expect(result.messages).toEqual([{entryId:first,text:"first answer"}]);expect(result.nextOffset).toBe(-1);expect(result.total).toBe(1);
  expect(JSON.stringify(result)).not.toContain("private reasoning");expect(JSON.stringify(result)).not.toContain("second answer");
  await receipts.accept("multi");await receipts.settle({...request,runId:"multi",state:"succeeded",messages:[{entryId:first,role:"assistant"},{entryId:second,role:"assistant"}]});
  const page=await historyRoutes.readRunResult!({...request,runId:"multi",limit:1}) as ReadRunResultResponse;
  expect(page.nextOffset).toBe(1);
  expect((await historyRoutes.readRunResult!({...request,runId:"multi",limit:1,offset:1}) as ReadRunResultResponse).messages[0]?.entryId).toBe(second);
  await expect(historyRoutes.readRunResult!({...request,scope:{...scope,botId:"other"}})).rejects.toThrow("not settled");
  await expect(historyRoutes.readRunResult!({...request,runId:"absent"})).rejects.toThrow("not settled");
  await receipts.accept("missing");await receipts.settle({...request,runId:"missing",state:"succeeded",messages:[{entryId:"missing",role:"assistant"}]});
  await expect(historyRoutes.readRunResult!({...request,runId:"missing"})).rejects.toThrow("missing");
  await receipts.accept("wrong-role");await receipts.settle({...request,runId:"wrong-role",state:"succeeded",messages:[{entryId:user,role:"assistant"}]});
  await expect(historyRoutes.readRunResult!({...request,runId:"wrong-role"})).rejects.toThrow("role");
 } finally {await rm(agent,{recursive:true,force:true});await rm(root,{recursive:true,force:true});}
});

test("run results split an oversized entry and shorten pages without skipping entries",async()=>{
 const root=await mkdtemp(join(tmpdir(),"pilot-run-chunk-"));
 const scope={teamId:"chunk-"+crypto.randomUUID(),botId:"bot",contextId:"group-context"};
 const agent=scopedAgentRoot({projectRoot:root,scope});
 try {
  const sm=SessionManager.create(root,sessionDirFor(root,agent));
  sm.appendMessage({role:"user",content:"go",timestamp:1} as never);
  const huge="é".repeat(700*1024)+"😀".repeat(100*1024); // > 1 MiB of UTF-8
  const ids=[huge,"a".repeat(600*1024),"b".repeat(600*1024),"tail"].map((text,i)=>sm.appendMessage({role:"assistant",content:[{type:"text",text}],timestamp:2+i} as never));
  const request={projectRoot:root,scope,sessionId:sm.getSessionId(),runId:"big"};
  const receipts=new RunReceipts(request);
  await receipts.accept("big");await receipts.settle({...request,state:"succeeded",messages:ids.map(entryId=>({entryId,role:"assistant"}))});
  await expect(historyRoutes.readRunResult!(request)).rejects.toThrow("1 MiB");
  await expect(historyRoutes.readRunResult!({...request,textOffset:4})).rejects.toThrow("cursor");
  const texts=new Map<string,string>();let cursor={offset:0,textOffset:0};let pages=0;
  for(;;){
   const r=await historyRoutes.readRunResult!({...request,chunked:true,limit:20,...cursor}) as ReadRunResultResponse;
   pages++;expect(r.messages.length).toBeGreaterThan(0);
   expect(Buffer.byteLength(r.messages.map(m=>m.text).join(""))).toBeLessThanOrEqual(1024*1024);
   for(const m of r.messages){expect(m.textOffset??0).toBe((texts.get(m.entryId)??"").length);texts.set(m.entryId,(texts.get(m.entryId)??"")+m.text);}
   if(r.nextOffset<0)break;
   cursor={offset:r.nextOffset,textOffset:r.nextTextOffset??0};
  }
  expect(pages).toBeGreaterThan(2);
  expect(texts.get(ids[0]!)).toBe(huge);expect(texts.get(ids[3]!)).toBe("tail");expect(texts.size).toBe(4);
 } finally {await rm(agent,{recursive:true,force:true});await rm(root,{recursive:true,force:true});}
});
