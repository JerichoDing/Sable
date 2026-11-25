import { expect, test } from "bun:test";
import { NativeBridge, isNativeActionReadOnlyAllowed, maxNativeTimeoutMs } from "./bridge";

test("deadline, capability revocation and connection closure cancel outstanding calls",async()=>{
 for(const reason of ["timeout","revoke","close"]){
  const sent:any[]=[];const connection=new AbortController();const bridge=new NativeBridge(m=>sent.push(m),connection.signal);
  bridge.configure(["browser"]);
  const call=bridge.call({sessionId:"s",runId:"r",projectRoot:"/project",capability:"browser",action:"observe",timeoutMs:reason==="timeout"?5:10000},new AbortController().signal);
  const failure=call.then(()=>null,error=>error);
  if(reason==="revoke")bridge.configure([]);if(reason==="close")connection.abort();
  expect(await failure).toBeInstanceOf(Error);expect(sent[1]).toMatchObject({method:"native.cancel",params:{id:sent[0].id}});
  expect(bridge.receive({jsonrpc:"2.0",id:sent[0].id,result:{late:true}})).toBe(true);
 }
});

test("responses use string IDs and malformed/unknown capabilities do not dispatch",async()=>{
 const sent:any[]=[];const bridge=new NativeBridge(m=>sent.push(m),new AbortController().signal);
 expect(()=>bridge.configure(["shell"])).toThrow();bridge.configure(["browser"]);
 const promise=bridge.call({sessionId:"s",runId:"r",projectRoot:"/p",capability:"browser",action:"observe"},new AbortController().signal);
 expect(bridge.receive({jsonrpc:"2.0",id:1,result:{wrong:true}})).toBe(false);
 bridge.receive({jsonrpc:"2.0",id:sent[0].id,result:{correct:true}});expect(await promise).toEqual({correct:true});
 await expect(bridge.call({sessionId:"s",runId:"r",projectRoot:"/p",capability:"computer",action:"observe"},new AbortController().signal)).rejects.toThrow("unavailable");
 expect(sent).toHaveLength(1);
});

test("NativeBridge v2 supports all 7 capabilities, collab long timeouts, and read-only allowlist",async()=>{
 const sent:any[]=[];const bridge=new NativeBridge(m=>sent.push(m),new AbortController().signal);
 expect(bridge.configure(["planning","browser","vault","collab","automation","computer","team"]).sort()).toEqual(["automation","browser","collab","computer","planning","team","vault"]);
 const waitCall=bridge.call({sessionId:"s",runId:"r",projectRoot:"/p",capability:"collab",action:"wait",timeoutMs:7_200_000},new AbortController().signal);
 bridge.receive({jsonrpc:"2.0",id:sent[0].id,result:{done:true}});
 expect(await waitCall).toEqual({done:true});
 await expect(bridge.call({sessionId:"s",runId:"r",projectRoot:"/p",capability:"browser",action:"observe",timeoutMs:300_000},new AbortController().signal)).rejects.toThrow("invalid native timeout");
 expect(maxNativeTimeoutMs("collab","boundary")).toBe(7_230_000);
 expect(isNativeActionReadOnlyAllowed("planning","list_todos")).toBe(true);
 expect(isNativeActionReadOnlyAllowed("planning","create_todo")).toBe(false);
 expect(isNativeActionReadOnlyAllowed("browser","observe")).toBe(false);
});
