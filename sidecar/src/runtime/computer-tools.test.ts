import { expect, test } from "bun:test";
import { computerToolsFor } from "./computer-tools";
import type { NativeSession } from "../native/bridge";

test("computer tools need native capability and are absent in read-only sessions", () => {
 const native: NativeSession = {has: () => false, call: async () => ({})};
 expect(computerToolsFor()).toEqual([]);
 expect(computerToolsFor(native)).toEqual([]);
 native.has = () => true;
 expect(computerToolsFor(native,true)).toEqual([]);
});
test("computer observation forwards cancellation, returns image separately and cannot grant or choose target",async()=>{
 const calls:unknown[][]=[];
 const native:NativeSession={has:c=>c==="computer",call:async(...args)=>{calls.push(args);return {captureId:"capture-a",imageBase64:"pixels",mimeType:"image/png"}}};
 const tools=computerToolsFor(native);
 expect(tools.some(t=>/grant|target/.test(t.name))).toBe(false);
 const observe=tools.find(t=>t.name==="computer_observe")!;
 const controller=new AbortController();
 const result=await (observe.execute as any)("1",{},controller.signal);
 expect(calls[0]).toEqual(["computer","observe",{},controller.signal]);
 expect(result.content[1]).toEqual({type:"image",data:"pixels",mimeType:"image/png"});
 expect(result.content[0].text).not.toContain("pixels");
 controller.abort();
 await expect((observe.execute as any)("2",{},controller.signal)).rejects.toThrow("cancelled");
 expect(calls).toHaveLength(1);
 const click=tools.find(t=>t.name==="computer_click")!;
 expect((click.parameters as any).additionalProperties).toBe(false);
 expect((click.parameters as any).properties.sessionId).toBeUndefined();
 expect((click.parameters as any).properties.targetId).toBeUndefined();
});
test("native rejection stays an SDK tool error",async()=>{
 const native:NativeSession={has:()=>true,call:async()=>{throw new Error("not granted")}};
 await expect((computerToolsFor(native)[1].execute as any)("1",{})).rejects.toThrow("not granted");
});
