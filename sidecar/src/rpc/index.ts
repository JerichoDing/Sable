// RPC 路由表（SC-3 拆分核心）：方法名 → handler 的唯一注册点。
// why: 原 main.ts 的 dispatch() 是 ~300 行巨型 switch，15 个方法、
// 六域纠缠；拆分后 main.ts 只留进程壳。新增一个 RPC 方法 =
// 域文件加一个 handler + 此表注册一行（高内聚：一个域的变化只改
// 一个文件）。
//
// 依赖规则（低耦合约定）：
//   - rpc/ 不 import main.ts（方向保持 main → rpc 单向）；
//   - 域文件之间不互相 import，共享类型经本文件，共享小工具经
//     version.ts / paths.ts；
//   - 对 session.ts 只依赖其公共导出面（LocalSession / SessionFactory）。
import type { NativeBridge } from "../native/bridge";
import type { Event } from "../protocol";
import type { LocalSession, SessionFactory } from "../session";
import type { PermissionGate } from "../permissions";
import { pluginRoutes } from "./plugins";
import { sideQuestionRoutes } from "./side-questions";
import { historyRoutes } from "./history";
import { sessionRoutes } from "./sessions";
import { SubscriptionAuth } from "../runtime/subscriptions";
import type { SubscriptionAuthRequest } from "../protocol";
import { assertSubscriptionNoOverride, modelRoutes } from "./models";
import { resourceRoutes } from "./resources";
import { importRoutes } from "./import";
import { permissionRoutes } from "./permissions";
import { memoryRoutes } from "./memory";
import { questionRoutes } from "./questions";
import { planningRoutes } from "./planning";
import { delegationRoutes } from "./delegation";
import { diagnosticsRoutes } from "./diagnostics";

// LocalSession 的权限能力（PiSession 有，Echo 无）。
// why: 此 augmentation 自 main.ts 迁移至此——rpc 层（sessions/
// permissions 域）是唯一访问 session.permissions 的地方；SC-2 保持
// LocalSession 原形状，可选字段继续由这里补型。
declare module "../session" {
  interface LocalSession {
    permissions?: PermissionGate;
    questions?: import("../runtime/questions").QuestionsGate;
  }
}

/** handler 的运行环境：main.ts 每个连接构造一份（emit 是该连接的
 *  打戳推送；sessions/sessionFactory 是进程级共享）。 */
export interface RpcContext {
 native?: NativeBridge;
  /** 该连接的打戳事件推送（ts 由 main.ts 的 emit 闭包统一补）。 */
  emit: (e: Event) => void;
  signal?: AbortSignal;
  requestSignal?: AbortSignal;
  /** 内存会话表（进程级，跨连接共享——同一 sessionId 仅存一份）。 */
  sessions: Map<string, LocalSession>;
  /** echo/pi 会话工厂（main.ts 按 PI_SIDECAR_SESSION_MODE 选好传入）。 */
  sessionFactory: SessionFactory;
}

export type RpcHandler = (params?: unknown, ctx?: RpcContext) => Promise<unknown>;

/** 方法名 → handler 的路由表；未知方法由 main.ts 统一抛 -32601。 */
export function buildRouteTable(): Map<string, RpcHandler> {
  const authByConnection = new WeakMap<AbortSignal, SubscriptionAuth>();
  return new Map<string, RpcHandler>([
    ['configureNative', async (params,ctx) => {
      if (!ctx?.native) throw new Error('native channel unavailable');
      return { capabilities: ctx.native.configure((params as {capabilities?: unknown})?.capabilities) };
    }],
    ['subscriptionAuth', async (params, ctx) => {
      if (!ctx?.signal) throw new Error('订阅登录需要有效连接');
      const req = params as SubscriptionAuthRequest;
      if (!req || typeof req.providerId !== 'string') throw new Error('订阅请求无效');
      if (req.action === 'start') await assertSubscriptionNoOverride(req.providerId);
      let auth = authByConnection.get(ctx.signal);
      if (!auth) { auth = new SubscriptionAuth(); authByConnection.set(ctx.signal, auth); }
      return auth.handle(req, ctx.signal);
    }],
    ...Object.entries(sessionRoutes),
    ...Object.entries(sideQuestionRoutes),
    ...Object.entries(historyRoutes),
    ...Object.entries(pluginRoutes),
    ...Object.entries(modelRoutes),
    ...Object.entries(resourceRoutes),
    ...Object.entries(importRoutes),
    ...Object.entries(permissionRoutes),
    ...Object.entries(memoryRoutes),
    ...Object.entries(questionRoutes),
    ...Object.entries(planningRoutes),
    ...Object.entries(delegationRoutes),
    ...Object.entries(diagnosticsRoutes),
  ]);
}
