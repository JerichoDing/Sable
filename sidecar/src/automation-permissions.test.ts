import { test, expect } from "bun:test";
import { PermissionGate } from "./permissions";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import type { AutomationGrant } from "./protocol";

test("unattended grants deny without opening an approval and remain latched", async () => {
 const root = mkdtempSync(join(tmpdir(),"pilot-auto-"));
 try {
  const events: unknown[] = [], denied: string[] = [];
  const gate = new PermissionGate("s", e=>events.push(e), [root], root);
  const grant: AutomationGrant = {taskId:"task",roots:[root],tools:["write"],shell:false,browserSites:[],mcpTools:[],calendarTargets:[]};
  gate.setAutomation(grant, reason=>denied.push(reason)); gate.beginTurn();
  grant.shell = true; // Mutating the editor cannot broaden this run.
  expect(await gate.handle({toolName:"write",input:{path:"ok.txt"}})).toEqual({});
  expect((await gate.handle({toolName:"bash",input:{command:"touch /tmp/out"}})).block).toBe(true);
  expect((await gate.handle({toolName:"read",input:{path:"ok.txt"}})).block).toBe(true);
  expect(denied).toHaveLength(1); expect(events).toHaveLength(0);
  gate.setAutomation(undefined); gate.beginTurn();
  expect(await gate.handle({toolName:"read",input:{path:"ok.txt"}})).toEqual({});
 } finally { rmSync(root,{recursive:true,force:true}); }
});

test("unattended exact MCP allowlist and paths cannot expand authority", async () => {
 const root=mkdtempSync(join(tmpdir(),"pilot-auto-"));
 try {
  const gate=new PermissionGate("s",()=>{throw new Error("must not ask")},[root],root);
  const grant:AutomationGrant={taskId:"t",roots:[root],tools:["planning_delete_todo","delegate_agent","delegate_agents","wait_for_delegations","ask_user","computer_observe","computer_click"],shell:false,browserSites:[],mcpTools:["ServiceRead"],calendarTargets:[]};
  for (const name of ["ServiceWrite","planning_delete_todo","delegate_agent","delegate_agents","wait_for_delegations","ask_user","computer_observe","computer_click","write"]) {
   gate.setAutomation(grant);gate.beginTurn();expect((await gate.handle({toolName:name,input:{path:"../out"}})).block).toBe(true);
  }
  gate.setAutomation(grant);gate.beginTurn();expect(await gate.handle({toolName:"ServiceRead"})).toEqual({});
 } finally {rmSync(root,{recursive:true,force:true})}
});
