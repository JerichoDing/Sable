import { expect, test } from "bun:test";
import { usageEvidence, validUsage } from "./usage";

test("SDK defaults, missing and malformed counters remain unknown rather than free",()=>{
 for(const usage of [undefined,{}, {input:0,output:0,cacheRead:0,cacheWrite:0,totalTokens:0,cost:{total:0}}, {input:-1,output:1,cacheRead:0,cacheWrite:0,totalTokens:0}, {input:NaN}, {input:2**54}]) {
  const e=usageEvidence({provider:"test",model:"model",usage});
  expect(e.status).toBe("unknown");expect(e.totalTokens).toBe(0);expect(validUsage(e)).toBe(true);
 }
});
test("SDK usage preserves cache and actual response model without asserting a verified price",()=>{
 const e=usageEvidence({provider:"test",model:"alias",responseModel:"actual",stopReason:"error",usage:{input:9,output:4,cacheRead:6,cacheWrite:3,totalTokens:22,cost:{total:0.001}}});
 expect(e).toEqual({model:"test/alias",responseModel:"actual",status:"sdk",input:9,output:4,cacheRead:6,cacheWrite:3,totalTokens:22,sdkCostUSD:0.001,stopReason:"error"});
 expect(validUsage({...e,input:-1})).toBe(false);expect(validUsage({...e,sdkCostUSD:Infinity})).toBe(false);
});
