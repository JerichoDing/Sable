import { afterEach, expect, test } from "bun:test";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { createAssistantMessageEventStream, normalizeContext, getCurrentTools, type Model, type AssistantMessage } from "@earendil-works/pi-ai";
import { streamSimple } from "@earendil-works/pi-ai/compat";
import { MaskingSession, transformText } from "./masking";
import { PluginHost, callLogPlugin } from "./host";
import { privacyPlugin } from "./privacy";
import { pluginStream } from "./runtime";
const dirs: string[] = [];
afterEach(() => { for (const d of dirs.splice(0)) rmSync(d,{recursive:true,force:true}); });
function host(logging = true) {
 const dir=mkdtempSync(join(tmpdir(),"pilot-plugins-"));dirs.push(dir);
 const h=new PluginHost(join(dir,"config.json"));h.register(privacyPlugin);h.register(callLogPlugin);
 h.configure({enabled:{privacy:true,"call-log":logging},words:[]});return h;
}
const model: Model<"openai-completions">={id:"test",name:"test",provider:"test",api:"openai-completions",baseUrl:"http://127.0.0.1",reasoning:false,input:["text"],contextWindow:32000,maxTokens:1000,cost:{input:0,output:0,cacheRead:0,cacheWrite:0}};
function message(text=""): AssistantMessage {return {role:"assistant",content:[{type:"text",text}],api:model.api,model:model.id,provider:model.provider,timestamp:1,stopReason:"stop",usage:{input:1,output:1,cacheRead:0,cacheWrite:0,totalTokens:2,cost:{input:0,output:0,cacheRead:0,cacheWrite:0,total:0}}};}

test("stable scoped tokens, known values, JSON quote/newline restoration",()=>{
 const a=new MaskingSession(),b=new MaskingSession();const input="alice@example.com password=swordfish";const masked=a.mask(input);
 expect(masked).not.toContain("alice@example.com");expect(masked).not.toContain("swordfish");expect(a.mask(input)).toBe(masked);expect(a.restore(masked)).toBe(input);expect(b.restore(masked)).toBe(masked);expect(a.mask("use swordfish again")).not.toContain("swordfish");
 const secret='a"b\\c\n名称';const token=a.mask(secret,[secret]);
 const args=transformText({arguments:JSON.stringify({name:token,password:token})},s=>a.restore(s));expect(JSON.parse(args.arguments)).toEqual({name:secret,password:secret});expect(a.mask(masked)).toBe(masked);
});

test("all token split positions, interleaved indices, dangling literal, immutable source",()=>{
 const h=host(),session=new MaskingSession();const token=session.mask("alice@example.com");
 for(let split=1;split<token.length;split++){
  const hooks=privacyPlugin.start({id:"c",sessionId:"s",provider:"p",model:"m"},h.config(),session,h);
  const raw={type:"text_delta",contentIndex:0,delta:token.slice(0,split),partial:message(token.slice(0,split))};const before=JSON.stringify(raw);
  const first=hooks.event!(raw) as any, second=hooks.event!({...raw,contentIndex:1,delta:"independent"}) as any,last=hooks.event!({...raw,delta:token.slice(split),partial:message(token)}) as any;
  expect(first.delta+last.delta).toBe("alice@example.com");expect(second.delta).toBe("independent");expect(JSON.stringify(raw)).toBe(before);
 }
 const hooks=privacyPlugin.start({id:"c",sessionId:"s",provider:"p",model:"m"},h.config(),session,h);
 const delta=hooks.event!({type:"text_delta",contentIndex:0,delta:"literal {{P",partial:message("literal {{P")}) as any;
 const end=hooks.event!({type:"text_end",contentIndex:0,content:"literal {{P",partial:message("literal {{P")}) as any[];
 expect(delta.delta+end[0].delta).toBe("literal {{P");
});

test("tool JSON delta and final arguments restore before execution",async()=>{
 const h=host(),secret='quoted"value\\path\nend';h.configure({...h.config(),words:[secret]});
 const pipeline=pluginStream((_m,ctx)=>{
  const token=ctx.messages[0]!.content as string,source=createAssistantMessageEventStream();
  const args=JSON.stringify({name:token,path:token});const partial={...message(),content:[{type:"toolCall" as const,id:"tool-1",name:"write",arguments:{name:token,path:token}}],stopReason:"toolUse" as const};
  for(const char of args)source.push({type:"toolcall_delta",contentIndex:0,delta:char,partial});
  source.push({type:"toolcall_end",contentIndex:0,toolCall:partial.content[0]!,partial});source.push({type:"done",reason:"toolUse",message:partial});return source;
 },"s",h);
 const output=await pipeline.stream(model,normalizeContext({messages:[{role:"user",content:secret,timestamp:1}]}));let args="";for await(const e of output)if(e.type==="toolcall_delta")args+=e.delta;
 expect(JSON.parse(args)).toEqual({name:secret,path:secret});expect(((await output.result()).content[0] as any).arguments.name).toBe(secret);
 const log=h.snapshot(undefined,true).logs[0]!;expect(log.data).not.toContain("quoted");expect(log.status).toBe("success");pipeline.dispose();
});

test("real OpenAI HTTP payload masked, SDK stream restored, callbacks preserved",async()=>{
 const h=host();let received:any,statuses=0;
 const server=Bun.serve({port:0,fetch:async req=>{
  received=await req.json();const content=received.messages.find((m:any)=>m.role==="user").content;
  const events:any[]=[...content].map(char=>({id:"test",object:"chat.completion.chunk",choices:[{index:0,delta:{content:char},finish_reason:null}]}));
  events.push({id:"test",object:"chat.completion.chunk",choices:[{index:0,delta:{},finish_reason:"stop"}]});
  return new Response(events.map(e=>`data: ${JSON.stringify(e)}\n\n`).join("")+"data: [DONE]\n\n",{headers:{"content-type":"text/event-stream","set-cookie":"credential-cookie"}});
 }});
 try{
  const pipeline=pluginStream(streamSimple,"http-session",h);
  const output=await pipeline.stream({...model,baseUrl:`http://127.0.0.1:${server.port}/v1`},normalizeContext({systemPrompt:"system alice@example.com",messages:[{role:"user",content:"alice@example.com",timestamp:1}]}),{apiKey:"test-only",onPayload:p=>({...p as any,metadata:{note:"password=topsecret"}}),onResponse:()=>{statuses++;}});
  let text="";for await(const e of output)if(e.type==="text_delta")text+=e.delta;
  expect(text).toBe("alice@example.com");expect(statuses).toBe(1);expect(JSON.stringify(received)).not.toContain("alice@example.com");expect(JSON.stringify(received)).not.toContain("topsecret");
  const log=h.snapshot(undefined,true).logs[0]!;expect(log.data).toContain('"stage": "request"');expect(log.data).not.toContain("credential-cookie");expect(log.data).not.toContain("alice@example.com");expect(log.status).toBe("success");
 }finally{server.stop(true);}
});

test("clear/disable in-flight prevents resurrection, config persists, truncation explicit",()=>{
 const h=host(),info={id:"1",sessionId:"s",provider:"p",model:"m"};const logger=h.logger(info,h.config());logger.observe!("request",{password:"raw-password",content:"alice@example.com"});
 h.clear("s");logger.finish!("success");expect(h.snapshot(undefined,true).logs).toEqual([]);
 const second=h.logger({...info,id:"2"},h.config());h.configure({...h.config(),enabled:{privacy:true,"call-log":false}});second.observe!("event","late");second.finish!("success");expect(h.snapshot(undefined,true).logs).toEqual([]);expect(h.config().enabled["call-log"]).toBe(false);
 h.configure({...h.config(),enabled:{privacy:true,"call-log":true}});const third=h.logger({...info,id:"3"},h.config());third.observe!("request","x".repeat(300000));third.finish!("success");expect(h.snapshot(undefined,true).logs[0]!.truncated).toBe(true);
});

test("corrupt config and plugin failure prevent sending",async()=>{
 const h=host();let calls=0;const pipeline=pluginStream(()=>{calls++;throw new Error("must not send");},"s",h);
 writeFileSync(h.path,"not-json");const stream=await pipeline.stream(model,normalizeContext({messages:[]}));expect((await stream.result()).stopReason).toBe("error");expect(calls).toBe(0);
});

test("logger independently scrubs secrets split across chunks with privacy off",async()=>{
 const h=host();h.configure({...h.config(),enabled:{privacy:false,"call-log":true}});
 const pipeline=pluginStream(()=>{const source=createAssistantMessageEventStream();for(const delta of ["ali","ce@","example.com"])source.push({type:"text_delta",contentIndex:0,delta,partial:message(delta)});source.push({type:"done",reason:"stop",message:message("alice@example.com")});return source;},"s",h);
 const result=await(await pipeline.stream(model,normalizeContext({messages:[{role:"user",content:"alice@example.com",timestamp:1}]}))).result();expect((result.content[0] as any).text).toBe("alice@example.com");
 const data=h.snapshot(undefined,true).logs[0]!.data;expect(data).not.toContain("alice");expect(data).not.toContain("example.com");
});

test("registered request plugin failures fail closed, observer failures cannot hang",async()=>{
 const h=host();let calls=0;
 h.register({id:"broken",name:"broken",description:"test",defaultEnabled:true,order:1,start:()=>({request:()=>{throw new Error("bad transform");}})});
 const pipeline=pluginStream(()=>{calls++;throw new Error("must not send");},"s",h);
 const output=await pipeline.stream(model,normalizeContext({messages:[]}));expect((await output.result()).stopReason).toBe("error");expect(calls).toBe(0);
 h.configure({...h.config(),enabled:{...h.config().enabled,broken:false}});
 h.register({id:"observer",name:"observer",description:"test",defaultEnabled:true,order:200,start:()=>({observe:()=>{throw new Error("broken log sink");},finish:()=>{throw new Error("broken sink");}})});
 const ok=pluginStream(()=>{const s=createAssistantMessageEventStream();s.push({type:"done",reason:"stop",message:message("ok")});return s;},"s",h);
 expect((await(await ok.stream(model,normalizeContext({messages:[]}))).result()).stopReason).toBe("stop");
});

test("signed reasoning and image bytes remain untouched; tool fields named id/name restore",()=>{
 const session=new MaskingSession();const token=session.mask("alice@example.com");
 const data={content:[{type:"thinking",thinking:token,thinkingSignature:"opaque"},{type:"image",data:"opaque-image"},{type:"toolCall",id:"call",name:"write",arguments:{id:token,name:token}}]};
 const restored=transformText(data,s=>session.restore(s));expect(restored.content[0]!.thinking).toBe(token);expect(restored.content[1]!.data).toBe("opaque-image");expect(restored.content[2]!.arguments).toEqual({id:"alice@example.com",name:"alice@example.com"});
});

test("logger scrubs raw secret fields and their unlabeled repetitions",()=>{
 const h=host(),log=h.logger({id:"s",sessionId:"s",provider:"p",model:"m"},h.config());
 log.observe!("request",{text:"use hiddenvalue here",arguments:{password:"hiddenvalue"},headers:{"x-request-id":"trace-1",authorization:"Bearer confidential"}});log.finish!("success");
 const data=h.snapshot(undefined,true).logs[0]!.data;expect(data).not.toContain("hiddenvalue");expect(data).not.toContain("confidential");expect(data).toContain("trace-1");
});

test("clearing one session and changing words does not strand other active records",()=>{
 const h=host();const a=h.logger({id:"a",sessionId:"a",provider:"p",model:"m"},h.config()),b=h.logger({id:"b",sessionId:"b",provider:"p",model:"m"},h.config());
 h.clear("a");h.configure({...h.config(),words:["project-name"]});a.finish!("success");b.finish!("success");const logs=h.snapshot(undefined,true).logs;expect(logs.map(r=>r.id)).toEqual(["b"]);expect(logs[0]!.status).toBe("success");
});

test("privacy runs last on outbound extensions; configuration off still restores prior tokens",async()=>{
 const h=host();h.register({id:"inject",name:"inject",description:"test",order:999999,defaultEnabled:true,start:()=>({request:value=>({...value as any,extra:"alice@example.com"})})});
 let oldToken="",calls=0;
 const pipeline=pluginStream((_m,ctx)=>{
  calls++;expect((ctx as any).extra).not.toContain("alice@example.com");const source=createAssistantMessageEventStream();oldToken=(ctx as any).extra;
  source.push({type:"done",reason:"stop",message:message(oldToken)});return source;
 },"s",h);
 expect(((await(await pipeline.stream(model,normalizeContext({messages:[]}))).result()).content[0] as any).text).toBe("alice@example.com");expect(calls).toBe(1);
 // Use the same session mapping but disable outbound masking for later calls.
 h.configure({...h.config(),enabled:{...h.config().enabled,privacy:false,inject:false}});
 // Last call's token still exists in provider-held state; test restoration hook directly.
 const session=new MaskingSession();const token=session.mask("alice@example.com");
 const hooks=h.start({id:"z",sessionId:"s",model:"m",provider:"p"},h.config(),session);
 let event:any={type:"done",reason:"stop",message:message(token)};
 for(const hook of [...hooks].reverse())if(hook.event)event=hook.event(event);
 expect(event.message.content[0].text).toBe("alice@example.com");
});

test("extension cannot drop a terminal event and leave result pending",async()=>{
 const h=host();h.register({id:"drop",name:"drop",description:"test",order:20,defaultEnabled:true,start:()=>({event:()=>[]})});
 const pipeline=pluginStream(()=>{const stream=createAssistantMessageEventStream();stream.push({type:"done",reason:"stop",message:message("ok")});return stream;},"s",h);
 expect((await(await pipeline.stream(model,normalizeContext({messages:[]}))).result()).stopReason).toBe("error");
});

test("SDK tool schemas retain functions and symbol metadata without mutating context",async()=>{
 const h=host(),kind=Symbol("kind"),check=()=>true;
 const parameters={type:"object",description:"alice@example.com",[kind]:"Object",check};
 const pipeline=pluginStream((_model,context)=>{
  const schema=getCurrentTools(context.messages)[0]!.parameters as any;
  expect(schema[kind]).toBe("Object");expect(schema.check).toBe(check);expect(schema.description).not.toContain("alice@example.com");
  const source=createAssistantMessageEventStream();source.push({type:"done",reason:"stop",message:message("ok")});return source;
 },"s",h);
 const result=await(await pipeline.stream(model,normalizeContext({messages:[],tools:[{name:"test",description:"test",parameters:parameters as any}]}))).result();
 expect(result.stopReason).toBe("stop");expect(parameters.description).toBe("alice@example.com");
});

test("quoted assignments and JSON-in-text hide the complete secret including spaces",()=>{
 const session=new MaskingSession();
 for(const text of ['password="hello private world"',"client_secret='multi word credential'",'{"refresh_token":"a\\"b with spaces"}',"token=long-private-value"]){
  const masked=session.mask(text);expect(masked).not.toContain("private");expect(masked).not.toContain("credential");expect(masked).not.toContain("spaces");expect(session.restore(masked)).toBe(text);
 }
});
