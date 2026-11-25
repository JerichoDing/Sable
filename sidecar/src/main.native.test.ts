import { afterEach, expect, test } from "bun:test";
import WebSocket from "ws";
import { request } from "node:http";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { startSidecar } from "./main";
import { fakeSession } from "./rpc/testing";
import { PermissionGate } from "./permissions";
import { QuestionsGate } from "./runtime/questions";
import { sessionDirFor } from "./runtime/store";
import type { SessionFactory } from "./session";
import type { NativeSession } from "./native/bridge";

const servers: Awaited<ReturnType<typeof startSidecar>>[] = [];
const sockets: WebSocket[] = [];
const roots: string[] = [];
afterEach(async()=>{
 for(const ws of sockets.splice(0))ws.terminate();
 for(const server of servers.splice(0))await server.shutdown();
 for(const root of roots.splice(0)){await rm(sessionDirFor(root),{recursive:true,force:true});await rm(root,{recursive:true,force:true});}
});
async function fixture(factory?:SessionFactory){
 const root=await mkdtemp(join(tmpdir(),"pilot-native-"));roots.push(root);
 const server=await startSidecar(factory??(async req=>({session:fakeSession(req.sessionId!)})));servers.push(server);
 return {root,server};
}
async function connect(server: typeof servers[number]){
 const ws=new WebSocket(`ws://127.0.0.1:${server.port}`,{headers:{Authorization:`Bearer ${server.authToken}`}});sockets.push(ws);
 const messages:any[]=[];const waiters=new Set<(m:any)=>void>();let sequence=0;
 ws.on("message",raw=>{const m=JSON.parse(String(raw));messages.push(m);for(const waiter of [...waiters])waiter(m)});
 await new Promise<void>((resolve,reject)=>{ws.once("open",resolve);ws.once("error",reject)});
 const next=(match:(m:any)=>boolean)=>{
  const existing=messages.find(match);if(existing)return Promise.resolve(existing);
  return new Promise<any>((resolve,reject)=>{
   const timer=setTimeout(()=>{waiters.delete(receive);reject(new Error("missing websocket message"))},5000);
   const receive=(m:any)=>{if(match(m)){clearTimeout(timer);waiters.delete(receive);resolve(m)}};waiters.add(receive);
  });
 };
 const send=(m:unknown)=>ws.send(JSON.stringify(m));
 const call=async(method:string,params:unknown={})=>{const id=++sequence;send({jsonrpc:"2.0",id,method,params});const r=await next(m=>m.id===id);if(r.error)throw new Error(r.error.message);return r.result;};
 return {ws,send,call,next,messages};
}

test("RPC filesystem and invalid error codes are normalized to numeric responses",async()=>{
 for(const [code,expected] of [["EACCES",-32603],[NaN,-32603],[Infinity,-32603],[-32099,-32099]] as const){
  const {root,server}=await fixture(async()=>{throw Object.assign(new Error("fixture rejection"),{code});});
  const client=await connect(server);
  client.send({jsonrpc:"2.0",id:41,method:"createSession",params:{projectRoot:root,sessionId:"rejected"}});
  const response=await client.next(m=>m.id===41);
  expect(response.error).toEqual({code:expected,message:"fixture rejection"});
 }
});

test("WebSocket upgrade rejects missing/wrong token and browser Origin before exposing any RPC",async()=>{
 const {server}=await fixture();
 for(const headers of [{},{Authorization:"Bearer wrong"},{Authorization:`Bearer ${server.authToken}`,Origin:"http://localhost"}]){
  // Bun's ws shim does not implement unexpected-response. Inspect the actual
  // HTTP upgrade response instead of depending on that missing client event.
  const status=await new Promise<number>((resolve,reject)=>{
   const req=request(`http://127.0.0.1:${server.port}`,{headers:{Connection:"Upgrade",Upgrade:"websocket","Sec-WebSocket-Version":"13","Sec-WebSocket-Key":"MDEyMzQ1Njc4OWFiY2RlZg==",...headers}},res=>{res.resume();resolve(res.statusCode!)});
   req.on("upgrade",(_res,socket)=>{socket.destroy();reject(new Error("unauthenticated upgrade accepted"))});req.on("error",reject);req.end();
  });
  expect(status).toBe(401);
 }
 const host=await connect(server);expect((await host.call("hello")).protocolVersion).toBe(2);
});

test("native calls bind session/run/project, coexist with RPC, and are unavailable without host opt-in",async()=>{
 let native:NativeSession|undefined;
 const {server,root}=await fixture(async(req,_emit,services)=>{native=services?.native;return {session:fakeSession(req.sessionId!,{prompt:async()=>{await native!.call("browser","observe",{label:"fixture"})}})}});
 const host=await connect(server);await host.call("createSession",{projectRoot:root,sessionId:"s"});
 await expect(native!.call("browser","observe",{})).rejects.toThrow("active authorized run");
 await host.call("prompt",{sessionId:"s",runId:"disabled",text:"test"});
 expect((await host.next(m=>m.method==="event"&&m.params.runId==="disabled"&&m.params.type==="session-end")).params.outcome).toBe("failed");
 expect(host.messages.some(m=>m.method==="native.call")).toBe(false);
 await host.call("configureNative",{capabilities:["browser"]});
 await host.call("prompt",{sessionId:"s",runId:"enabled",text:"test"});
 const request=await host.next(m=>m.method==="native.call");
 expect(request.params).toMatchObject({sessionId:"s",runId:"enabled",projectRoot:root,capability:"browser",action:"observe"});
 expect((await host.call("hello")).capabilities).toContain("native-rpc-v1");
 host.send({jsonrpc:"2.0",id:request.id,result:{text:"observed"}});
 expect((await host.next(m=>m.method==="event"&&m.params.runId==="enabled"&&m.params.type==="session-end")).params.outcome).toBe("succeeded");
 await expect(native!.call("browser","observe",{})).rejects.toThrow("active authorized run");
});

test("abort cancels reverse RPC and a late response cannot fulfill the next run",async()=>{
 const {server,root}=await fixture(async(req,_emit,services)=>({session:fakeSession(req.sessionId!,{prompt:async()=>{await services!.native!.call("computer","screenshot",{})}})}));
 const host=await connect(server);await host.call("configureNative",{capabilities:["computer"]});await host.call("createSession",{projectRoot:root,sessionId:"s"});
 await host.call("prompt",{sessionId:"s",runId:"old",text:"one"});const old=await host.next(m=>m.method==="native.call");
 await host.call("abort",{sessionId:"s",runId:"old"});await host.next(m=>m.method==="native.cancel"&&m.params.id===old.id);
 expect((await host.next(m=>m.method==="event"&&m.params.type==="session-end"&&m.params.runId==="old")).params.outcome).toBe("cancelled");
 await host.call("prompt",{sessionId:"s",runId:"new",text:"two"});const fresh=await host.next(m=>m.method==="native.call"&&m.id!==old.id);
 host.send({jsonrpc:"2.0",id:old.id,result:{late:true}});await host.call("hello");
 expect(host.messages.some(m=>m.method==="event"&&m.params.type==="session-end"&&m.params.runId==="new")).toBe(false);
 host.send({jsonrpc:"2.0",id:fresh.id,result:{fresh:true}});
 expect((await host.next(m=>m.method==="event"&&m.params.type==="session-end"&&m.params.runId==="new")).params.outcome).toBe("succeeded");
});

test("another authenticated connection cannot resolve an owned permission or question",async()=>{
 let permission!:PermissionGate;let questions!:QuestionsGate;
 const {server,root}=await fixture(async(req,emit)=>{permission=new PermissionGate(req.sessionId!,emit);questions=new QuestionsGate(req.sessionId!,emit);return {session:fakeSession(req.sessionId!,{permissions:permission,questions})}});
 const a=await connect(server),b=await connect(server);await a.call("createSession",{projectRoot:root,sessionId:"s"});
 await expect(b.call("resolvePermission",{sessionId:"s",requestId:"any",allow:true})).rejects.toThrow("another connection");
 await expect(b.call("resolveQuestion",{sessionId:"s",questionId:"any",answers:{answer:"yes"}})).rejects.toThrow("another connection");
 await expect(b.call("abort",{sessionId:"s"})).rejects.toThrow("another connection");
 await expect(b.call("closeSession",{sessionId:"s"})).rejects.toThrow("another connection");
 expect(server.sessions.has("s")).toBe(true);
});

test("plan mode does not expose native capabilities or execute host calls",async()=>{
 let native!:NativeSession;
 const {server,root}=await fixture(async(req,_emit,services)=>{native=services!.native!;return {session:fakeSession(req.sessionId!,{prompt:async()=>{await native.call("browser","navigate",{})}})}});
 const host=await connect(server);await host.call("configureNative",{capabilities:["browser"]});await host.call("createSession",{projectRoot:root,sessionId:"s",readOnly:true});
 expect(native.has("browser")).toBe(false);
 await host.call("prompt",{sessionId:"s",runId:"plan",text:"test"});
 expect((await host.next(m=>m.method==="event"&&m.params.type==="session-end")).params.outcome).toBe("failed");
 expect(host.messages.some(m=>m.method==="native.call")).toBe(false);
});
