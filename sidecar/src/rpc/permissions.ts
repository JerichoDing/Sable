// 权限域 handler：resolvePermission（R-M2.1）。
// why: 权限裁决只依赖「会话表 → gate」，与会话生命周期/回合流
// 不同域；错误消息与拆分前 main.ts dispatch 的对应 case 逐字
// 等价（Go 侧依赖 unknown session / unknown permission request
// 文本区分错误类型）。
import { lifecycleFor } from "../runtime/session-lifecycle";
import type { RpcHandler } from "./index";

export const permissionRoutes: Record<string, RpcHandler> = {
  async resolvePermission(params, ctx) {
    const p = (params ?? {}) as {
      sessionId: string;
      requestId: string;
      allow: boolean;
      reason?: string;
    };
    const session = lifecycleFor(ctx!).session(ctx!,p.sessionId);
    if (typeof p.requestId !== "string" || !p.requestId || typeof p.allow !== "boolean" || (p.reason !== undefined && typeof p.reason !== "string")) {
      throw new Error("invalid permission decision");
    }
    if (!session) throw new Error(`unknown session: ${p.sessionId}`);
    if (!session.permissions?.resolve(p.requestId, p.allow, p.reason)) {
      throw new Error(`unknown permission request: ${p.requestId}`);
    }
    return {};
  },
};
