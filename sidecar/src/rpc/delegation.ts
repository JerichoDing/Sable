import { activeDelegation } from "../delegation/engine";
import { delegationSummary, sharedRegistry } from "../delegation/registry";
import type { DelegationInfo } from "../protocol";
import type { RpcHandler } from "./index";

export const delegationRoutes: Record<string, RpcHandler> = {
  async listDelegations(params) {
    const p = (params ?? {}) as { sessionId?: string };
    if (!p.sessionId) throw new Error("sessionId is required");
    const list: DelegationInfo[] = await sharedRegistry().listByParent(p.sessionId);
    return { delegations: list };
  },

  async getDelegationResults(params) {
    const p = (params ?? {}) as { id?: string; full?: boolean };
    if (!p.id) throw new Error("id is required");
    const d = await sharedRegistry().get(p.id);
    if (!d) throw new Error(`delegation not found: ${p.id}`);
    const full = p.full === true;
    if (full && d.fullText === undefined) {
      // 尚无全文（未完成或空结果）：返回 preview。
      return { delegation: delegationSummary(d), fullText: d.resultPreview ?? "" };
    }
    return { delegation: delegationSummary(d), fullText: full ? d.fullText ?? "" : "" };
  },

  async stopDelegation(params) {
    const p = (params ?? {}) as { id?: string };
    if (!p.id) throw new Error("id is required");
    // 找到该委派的父会话引擎（句柄在那里）。
    const d = await sharedRegistry().get(p.id);
    if (!d) throw new Error(`delegation not found: ${p.id}`);
    if (d.status !== "running" && d.status !== "pending") return { delegation: delegationSummary(d) };
    const engine = activeDelegation(d.id);
    if (!engine) throw new Error(`delegation ${p.id} not running in this process`);
    const stopped = await engine.stop(p.id);
    return { delegation: stopped };
  },
};
