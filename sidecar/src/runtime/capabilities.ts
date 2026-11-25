import { createHash, randomBytes } from "node:crypto";
import { mkdir, mkdtemp, readdir, rm, writeFile } from "node:fs/promises";
import { join } from "node:path";
import type { Skill } from "@earendil-works/pi-coding-agent";
import type { BotCapabilityManifest, SessionRequest } from "../protocol";
import { validateMCPConfig } from "../mcp-config";
import { scopedAgentRoot, scopeKey } from "./store";

/** Validate before any server or resource is loaded. Missing manifests on old
 * scoped callers mean an empty selection, never inheritance from global state. */
export function capabilityManifest(req: Pick<SessionRequest,"scope"|"botConfig"|"botCapabilities">): BotCapabilityManifest | undefined {
  const input=req.botCapabilities;
  if (input===undefined) return undefined;
  if (!scopeKey(req.scope) || !input || !Number.isSafeInteger(input.botRevision) || input.botRevision<1 || input.botRevision!==req.botConfig?.revision ||
    !Array.isArray(input.items) || input.items.length>128 || Buffer.byteLength(JSON.stringify(input))>1024*1024) throw new Error("invalid Bot capability manifest");
  const names=new Set<string>();
  const items=input.items.map(item=>{
    if (!item || typeof item.name!=="string" || item.name.length>32 || !/^[a-z][a-z0-9]*(?:-[a-z0-9]+)*$/.test(item.name) || names.has(item.name) ||
      !Number.isSafeInteger(item.revision) || item.revision<1 || typeof item.description!=="string" || [...item.description].length>2000) throw new Error("invalid Bot capability definition");
    names.add(item.name);
    if (item.kind==="mcp") {
      if (!item.mcp || item.mcp.name!==item.name || item.mcp.disabled || item.skill!==undefined) throw new Error("invalid assigned MCP");
      return {...item,mcp:validateMCPConfig([item.mcp])[0]!};
    }
    if (item.kind!=="skill" || item.mcp!==undefined || typeof item.skill!=="string" || !item.skill.trim() || item.skill.includes("\0") || Buffer.byteLength(item.skill)>256*1024) throw new Error("invalid assigned Skill");
    return {...item};
  }).sort((a,b)=>a.name.localeCompare(b.name));
  return {botRevision:input.botRevision,items};
}

// A process nonce distinguishes files left by an earlier use of the same PID.
// Only this format is reclaimed; unknown/legacy directories remain untouched.
const resourceOwner = randomBytes(16).toString("hex");
async function reclaimSkillResources(parent: string): Promise<void> {
  let entries;
  try { entries = await readdir(parent,{withFileTypes:true}); }
  catch(error) { if ((error as NodeJS.ErrnoException).code === "ENOENT") return; throw error; }
  for (const entry of entries) {
    const match = /^session-([1-9][0-9]*)-([a-f0-9]{32})-/.exec(entry.name);
    if (!entry.isDirectory() || !match) continue;
    const pid = Number(match[1]);
    if (!Number.isSafeInteger(pid)) continue;
    if (pid === process.pid && match[2] === resourceOwner) continue;
    if (pid !== process.pid) {
      try { process.kill(pid,0); continue; }
      catch(error) { if ((error as NodeJS.ErrnoException).code !== "ESRCH") continue; }
    }
    await rm(join(parent,entry.name),{recursive:true,force:true});
  }
}

export async function capabilitySkills(req: Pick<SessionRequest,"scope"|"projectRoot">, manifest?: BotCapabilityManifest): Promise<{skills:Skill[]; readFiles:string[]; dispose:()=>Promise<void>}> {
  const definitions=manifest?.items.filter(item=>item.kind==="skill") ?? [];
  if (!scopeKey(req.scope)) return {skills:[],readFiles:[],dispose:async()=>{}};
  const parent=join(scopedAgentRoot(req),"capability-resources");
  await reclaimSkillResources(parent);
  if (!definitions.length) return {skills:[],readFiles:[],dispose:async()=>{}};
  await mkdir(parent,{recursive:true,mode:0o700});
  const root=await mkdtemp(join(parent,`session-${process.pid}-${resourceOwner}-`));
  const dispose=()=>rm(root,{recursive:true,force:true});
  const skills:Skill[]=[];
  try {
    for (const item of definitions) {
      const baseDir=join(root,item.name);
      await mkdir(baseDir,{mode:0o700});
      const filePath=join(baseDir,"SKILL.md");
      await writeFile(filePath,item.skill!,{mode:0o400,flag:"wx"});
      skills.push({name:item.name,description:item.description || `Assigned skill: ${item.name}`,filePath,baseDir,disableModelInvocation:false,
        sourceInfo:{path:filePath,source:`capability:${item.name}@${item.revision}`,scope:"temporary",origin:"top-level",baseDir}});
    }
    return {skills,readFiles:skills.map(s=>s.filePath),dispose};
  } catch(error) { await dispose(); throw error; }
}

export function capabilityNamespace(req: Pick<SessionRequest,"scope">): string {
  return createHash("sha256").update(req.scope!.teamId).digest("hex");
}
