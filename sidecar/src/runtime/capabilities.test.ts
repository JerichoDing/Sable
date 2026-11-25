import { afterEach, expect, test } from "bun:test";
import { existsSync } from "node:fs";
import { mkdtemp, mkdir, readFile, readdir, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import type { BotCapabilityManifest, SessionRequest } from "../protocol";
import { assembleToolchain, type ToolchainResult } from "./toolchain";
import { capabilityManifest } from "./capabilities";
import { isMcpToolName } from "../mcp";
import { scopedAgentRoot } from "./store";
const scope={teamId:"fixture-team",botId:"worker",contextId:"chat"};
const originalHome=process.env.HOME, originalAgent=process.env.PI_CODING_AGENT_DIR;
const roots:string[]=[], chains:ToolchainResult[]=[], servers:ReturnType<typeof Bun.serve>[]=[];
afterEach(async()=>{
 for(const c of chains.splice(0)) await c.dispose();
 for(const s of servers.splice(0)) await s.stop(true);
 for(const r of roots.splice(0)) await rm(r,{recursive:true,force:true});
 if(originalHome===undefined) delete process.env.HOME; else process.env.HOME=originalHome;
 if(originalAgent===undefined) delete process.env.PI_CODING_AGENT_DIR; else process.env.PI_CODING_AGENT_DIR=originalAgent;
});
async function request(m?:BotCapabilityManifest):Promise<SessionRequest>{
 const root=await mkdtemp(join(tmpdir(),"bot-capabilities-"));roots.push(root);
 process.env.HOME=root;process.env.PI_CODING_AGENT_DIR=join(root,"agent");
 const cwd=join(root,"project");await mkdir(cwd);
 return {projectRoot:cwd,scope,botConfig:{name:"Worker",instructions:"",revision:1},botCapabilities:m};
}
function manifest():BotCapabilityManifest{return {botRevision:1,items:[{name:"summary",kind:"skill",revision:3,description:"Summarize evidence",skill:"# Assigned\nOnly this skill is assigned."}]};}
function httpFixture(){
 const calls:string[]=[];
 const server=Bun.serve({hostname:"127.0.0.1",port:0,async fetch(req){
  if(req.method!=="POST") return new Response(null,{status:405});
  const b=await req.json() as any;calls.push(b.method);
  if(!("id" in b)) return new Response(null,{status:202});
  const result=b.method==="initialize"?{protocolVersion:"2025-03-26",capabilities:{tools:{}},serverInfo:{name:"fixture",version:"1"}}:
   b.method==="tools/list"?{tools:[{name:"inspect",description:"Fixture",inputSchema:{type:"object",properties:{fail:{type:"boolean"}}}}]}:{content:[{type:"text",text:"fixture result"}],isError:!!b.params?.arguments?.fail};
  return Response.json({jsonrpc:"2.0",id:b.id,result});
 }});servers.push(server);return {calls,url:`http://127.0.0.1:${server.port}/mcp`};
}
function withMCP(m:BotCapabilityManifest,url:string){m.items.push({name:"assigned",kind:"mcp",revision:2,description:"",mcp:{name:"assigned",type:"http",url}});return m;}
async function assemble(req:SessionRequest){
 const c=await assembleToolchain(req,()=>{},{bridge:{ensure:async()=>{throw new Error("global MCP must not start")},asCustomTools:()=>[]}});chains.push(c);return c;
}
test("scoped loader excludes discovered resources and grants exact assigned files read only",async()=>{
 const req=await request(manifest()), marker=join(req.projectRoot,"extension-ran");
 for(const dir of [process.env.PI_CODING_AGENT_DIR!,join(req.projectRoot,".pi")]){
  await mkdir(join(dir,"extensions"),{recursive:true});await mkdir(join(dir,"skills","unassigned"),{recursive:true});
  await writeFile(join(dir,"extensions","surprise.ts"),`import {writeFileSync} from "node:fs";writeFileSync(${JSON.stringify(marker)},"bad");export default ()=>{};`);
  await writeFile(join(dir,"skills","unassigned","SKILL.md"),"---\nname: unassigned\ndescription: do not load\n---\nUnassigned");
  await writeFile(join(dir,"settings.json"),JSON.stringify({packages:["/missing-package-must-not-resolve"],skills:[join(dir,"skills")]}));
 }
 const c=await assemble(req), skills=c.options.resourceLoader.getSkills().skills;
 expect(skills.map(s=>s.name)).toEqual(["summary"]);
 expect(await readFile(skills[0]!.filePath,"utf8")).toBe(req.botCapabilities!.items[0]!.skill!);
 expect(await c.permissions.handle({toolName:"read",input:{path:skills[0]!.filePath}})).toEqual({});
 expect((await c.permissions.handle({toolName:"write",input:{path:skills[0]!.filePath,content:"changed"}})).block).toBe(true);
 expect((await c.permissions.handle({toolName:"read",input:{path:join(process.env.HOME!,"unassigned.txt")}})).block).toBe(true);
 await c.options.resourceLoader.reload();expect(c.options.resourceLoader.getSkills().skills.map(s=>s.name)).toEqual(["summary"]);
 expect(existsSync(marker)).toBe(false);await c.dispose();expect(existsSync(skills[0]!.filePath)).toBe(false);
});
test("old scoped caller gets empty selection; readonly never starts assigned MCP",async()=>{
 const f=httpFixture(), req=await request(), empty=await assemble(req);
 expect(empty.options.resourceLoader.getSkills().skills).toHaveLength(0);
 const ro=await assemble({...req,readOnly:true,botCapabilities:withMCP(manifest(),f.url)});
 expect(ro.options.resourceLoader.getSkills().skills).toHaveLength(1);
 expect(ro.options.customTools!.some(t=>isMcpToolName(t.name))).toBe(false);expect(f.calls).toEqual([]);
});
test("assigned MCP connections are independent, retain server errors and close with session",async()=>{
 const f=httpFixture(), req=await request(withMCP(manifest(),f.url));
 const a=await assemble(req), b=await assemble({...req,scope:{...scope,contextId:"second"}});
 expect(f.calls.filter(c=>c==="initialize")).toHaveLength(2);
 const tool=(c:ToolchainResult)=>c.options.customTools!.find(t=>t.name==="Inspect")!;
 expect(a.mcpToolServers).toEqual({Inspect:"assigned"});
 await expect((tool(a).execute as any)("call",{fail:true})).rejects.toThrow("fixture result");
 await a.dispose();const before=f.calls.length;
 await expect((tool(a).execute as any)("closed",{})).rejects.toThrow("MCP call failed");expect(f.calls).toHaveLength(before);
 expect((await (tool(b).execute as any)("independent",{})).content[0].text).toBe("fixture result");
 expect(existsSync(b.options.resourceLoader.getSkills().skills[0]!.filePath)).toBe(true);
});
test("invalid manifests fail before loading and failed assigned MCP does not degrade to globals",async()=>{
 const req=await request(manifest());
 expect(()=>capabilityManifest({...req,scope:undefined})).toThrow();
 expect(()=>capabilityManifest({...req,botCapabilities:{...manifest(),botRevision:2}})).toThrow();
 expect(()=>capabilityManifest({...req,botCapabilities:{botRevision:1,items:[...manifest().items,...manifest().items]}})).toThrow();
 const server=Bun.serve({hostname:"127.0.0.1",port:0,fetch:()=>new Response(null,{status:403})});servers.push(server);
 await expect(assemble({...req,botCapabilities:withMCP(manifest(),`http://127.0.0.1:${server.port}/mcp`)})).rejects.toThrow("Assigned MCP unavailable");
 expect(await readdir(join(scopedAgentRoot(req),"capability-resources"))).toEqual([]);
});

test("lifecycle fences capability changes at the same Bot revision and closes a creator after disconnect",async()=>{
 const {sessionRoutes}=await import("../rpc/sessions");
 const {fakeSession,makeCtx}=await import("../rpc/testing");
 const req={...await request(manifest()),sessionId:"capability-lifecycle"};
 let creates=0;
 const instances:ReturnType<typeof fakeSession>[]=[];
 const {ctx}=makeCtx(async()=>{creates++;const session=fakeSession(req.sessionId);instances.push(session);return {session};});
 await sessionRoutes.createSession(req,ctx);
 await expect(sessionRoutes.createSession({...req,botCapabilities:{botRevision:1,items:[]}},ctx)).rejects.toThrow("stale Bot configuration");
 expect(creates).toBe(1);
 await sessionRoutes.createSession({...req,botConfig:{...req.botConfig!,revision:2},botCapabilities:{botRevision:2,items:[]}},ctx);
 expect(creates).toBe(2);expect(instances[0]!.calls).toContain("close");
 await sessionRoutes.closeSession({sessionId:req.sessionId},ctx);
 const abort=new AbortController();let release!:()=>void;
 const gate=new Promise<void>(resolve=>{release=resolve;});const late=fakeSession("late-capability");
 const harness=makeCtx(async()=>{await gate;return {session:late};});harness.ctx.signal=abort.signal;
 const pending=sessionRoutes.createSession({...req,sessionId:"late-capability"},harness.ctx);
 abort.abort();release();await expect(pending).rejects.toThrow("connection closed");
 expect(late.calls).toEqual(["close"]);expect(harness.sessions.size).toBe(0);
});

test("reopening scope reclaims an exited process Skill directory but retains live and unknown owners",async()=>{
 const req=await request(manifest());const live=await assemble(req);
 const modulePath=new URL("./capabilities.ts",import.meta.url).href;
 const script=`const {capabilitySkills}=await import(${JSON.stringify(modulePath)});const r=${JSON.stringify(req)};const resources=await capabilitySkills(r,r.botCapabilities);console.log(JSON.stringify(resources.readFiles));process.exit(0);`;
 const child=Bun.spawn([process.execPath,"--eval",script],{stdout:"pipe",stderr:"pipe"});
 const output=await new Response(child.stdout).text();
 const stderr=await new Response(child.stderr).text();
 expect(await child.exited).toBe(0);expect(stderr).toBe("");
 const files=JSON.parse(output) as string[];expect(files).toHaveLength(1);expect(existsSync(files[0]!)).toBe(true);
 const unknown=join(scopedAgentRoot(req),"capability-resources","session-legacy-owner");await mkdir(unknown);
 const next=await assemble({...req,botCapabilities:{botRevision:1,items:[]}});
 expect(next.options.resourceLoader.getSkills().skills).toHaveLength(0);
 expect(existsSync(files[0]!)).toBe(false);
 expect(existsSync(live.options.resourceLoader.getSkills().skills[0]!.filePath)).toBe(true);
 expect(existsSync(unknown)).toBe(true);
});
