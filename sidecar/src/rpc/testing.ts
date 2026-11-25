// 测试专用构造器（rpc/*.test.ts 共用；只被测试引用，不进 sidecar bundle）。
// why: dispatch 拆分后的 handler 是纯逻辑（params + RpcContext → 结果），
// 用 fake 会话表 + 记录型 emit 即可逐方法断言，不需要起 ws 服务。
import type { CompactionResult, Event } from "../protocol";
import type { LocalSession, SessionFactory } from "../session";
import type { RpcContext } from "./index";

/** 记录型 fake 会话：所有生命周期调用按序记录到 calls，供副作用顺序断言。 */
export interface FakeSession extends LocalSession {
  calls: string[];
  /** 手动控制回合完成时机（prompt 默认立即完成；覆盖它测 fire-and-forget）。 */
  resolveTurn?: () => void;
}

export function fakeSession(
  id: string,
  extra: Partial<LocalSession> & { permissions?: unknown } = {},
): FakeSession {
  const calls: string[] = [];
  return {
    id,
    calls,
    async prompt(text: string) {
      calls.push(`prompt:${text}`);
    },
    async abort() {
      calls.push("abort");
    },
    setThinkingLevel(level: string) {
      calls.push(`thinking:${level}`);
      return { level, available: ["off", "minimal", "low", "medium", "high"] };
    },
    async compact(_customInstructions?: string): Promise<CompactionResult> {
      calls.push("compact");
      return {
        summary: "fake summary",
        firstKeptEntryId: "entry-1",
        tokensBefore: 100,
        estimatedTokensAfter: 40,
      };
    },
    async close() {
      calls.push("close");
    },
    replay() {
      calls.push("replay");
    },
    ...extra,
  } as FakeSession;
}

export interface TestHarness {
  ctx: RpcContext;
  /** emit 收集到的事件（按序）。 */
  events: Event[];
  sessions: Map<string, LocalSession>;
}

/** 构造 fake RpcContext：默认 sessionFactory 返回 fakeSession。 */
export function makeCtx(factory?: SessionFactory): TestHarness {
  const events: Event[] = [];
  const sessions = new Map<string, LocalSession>();
  const sessionFactory: SessionFactory =
    factory ??
    (async (req) => ({
      session: fakeSession(req.sessionId ?? "s-fake"),
    }));
  return {
    events,
    sessions,
    ctx: { emit: (e) => events.push(e), sessions, sessionFactory },
  };
}
