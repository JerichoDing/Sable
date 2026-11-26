// 会话域 handler 测试：hello / createSession / listSessions /
// deleteSession / closeSession / prompt / abort / compactSession。
// 断言口径 = 拆分前 main.ts dispatch 对应 case 的行为（校验消息、
// 返回结构、副作用顺序逐字段等价）。
//
// 磁盘夹具说明：Bun 的 os.homedir() 启动时快照，运行中改 HOME 无效
// → sessionDirFor 落在真实 ~/.sable/agent/sessions/ 下；用 mkdtemp
// 的唯一 projectRoot 保证编码目录唯一（不碰既有数据），afterAll
// 统一清理。
// 另：SDK SessionManager 的 _persist 在会话出现首条 assistant 消息前
// 不落盘——seedSession 必须 user+assistant 成对 append。
import { describe, expect, test, beforeAll, afterAll } from "bun:test";
import { mkdtemp, readFile, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { SessionManager } from "@earendil-works/pi-coding-agent";
import { ERR_CODE_RUN_NOT_ACTIVE } from "../protocol";
import { sessionRoutes } from "./sessions";
import { EchoSession } from "../runtime/echo";
import { sessionDirFor } from "../runtime/store";
import { fakeSession, makeCtx } from "./testing";

const call = (
  m: string,
) => sessionRoutes[m] as (p: unknown, c: ReturnType<typeof makeCtx>["ctx"]) => Promise<unknown>;

let root: string;

beforeAll(async () => {
  root = await mkdtemp(join(tmpdir(), "sc3-sess-"));
});
afterAll(async () => {
  // 清理本文件在真实 ~/.sable/agent/sessions/ 下的唯一编码目录。
  await rm(sessionDirFor(root), { recursive: true, force: true }).catch(() => {});
});

/** 用 SessionManager 权威 API 在磁盘上造一个会话（user+assistant 成对，触发落盘）。 */
async function seedSession(firstMessage: string) {
  const dir = sessionDirFor(root);
  const sm = SessionManager.create(root, dir);
  const now = Date.now();
  sm.appendMessage({
    role: "user",
    content: [{ type: "text", text: firstMessage }],
    timestamp: now,
  } as never);
  sm.appendMessage({
    role: "assistant",
    content: [{ type: "text", text: "ack" }],
    timestamp: now + 1,
  } as never);
  return sm.getSessionId();
}

describe("hello", () => {
  test("返回三字段版本信息", async () => {
    const res = await call("hello")(undefined, makeCtx().ctx);
    expect(res).toEqual({
      sidecarVersion: "0.2.0",
      piSdkVersion: "dev", // 测试环境无 build --define 注入
      protocolVersion: 2,
      capabilities: ["zero-tool-side-questions", "persisted-side-questions", "execution-evidence", "scoped-capabilities", "session-archive", "session-runs", "session-history", "scoped-run-receipts", "scoped-run-quiescence", "scoped-session-history", "scoped-bot-config", "scoped-memory", "scoped-run-results", "scoped-team-goals", "scoped-team-handoffs", "authenticated-transport", "native-rpc-v1", "telemetry-diagnostics"],
    });
  });
});

describe("createSession", () => {
  test("缺 projectRoot 抛错（消息逐字等价）", async () => {
    const { ctx } = makeCtx();
    expect(call("createSession")(undefined, ctx)).rejects.toThrow("projectRoot is required");
    expect(call("createSession")({}, ctx)).rejects.toThrow("projectRoot is required");
  });

  test("响应字段 + 会话入表 + replay 在响应前触发一次", async () => {
    const session = fakeSession("s-new");
    const { ctx } = makeCtx(async (req, emit) => {
      emit({ type: "agent-start", sessionId: session.id });
      return { session, resolvedModel: "prov/m1" };
    });
    const res = await call("createSession")({ projectRoot: root }, ctx);
    expect(res).toEqual({ sessionId: "s-new", resolvedModel: "prov/m1", replayEvents: 0 });
    expect(ctx.sessions.get("s-new")).toBe(session);
    // wire 格式：resolvedModel 有值时出现；modelFallback undefined 被序列化省略
    expect(JSON.parse(JSON.stringify(res))).toEqual({ sessionId: "s-new", resolvedModel: "prov/m1", replayEvents: 0 });
    // Replay finishes before the response declares its event count.
    expect(session.calls).toEqual(["replay"]);
    await Bun.sleep(0);
    expect(session.calls).toEqual(["replay"]); // 不重复
  });

  test("factory 结果无 resolvedModel 时 wire 上省略该键", async () => {
    const { ctx } = makeCtx(async () => ({ session: fakeSession("s-bare") }));
    const res = await call("createSession")({ projectRoot: root }, ctx);
    expect(JSON.parse(JSON.stringify(res))).toEqual({ sessionId: "s-bare", replayEvents: 0 });
  });
});

describe("listSessions", () => {
  test("缺 projectRoot 抛错", async () => {
    expect(call("listSessions")(undefined, makeCtx().ctx)).rejects.toThrow("projectRoot is required");
  });

  test("返回 SessionInfo 映射（id/messageCount/firstMessage）", async () => {
    const sid = await seedSession("hello world");
    const res = (await call("listSessions")({ projectRoot: root }, makeCtx().ctx)) as {
      sessions: Array<{ id: string; messageCount: number; firstMessage?: string; modifiedMs: number }>;
    };
    const hit = res.sessions.find((s) => s.id === sid);
    expect(hit).toBeTruthy();
    expect(hit!.messageCount).toBe(2); // user + assistant
    expect(hit!.firstMessage).toBe("hello world");
    expect(typeof hit!.modifiedMs).toBe("number");
  });

  test("归档仅隐藏；筛选、恢复和项目边界不改变对话文件", async () => {
    const sid = await seedSession("archive history");
    const { ctx } = makeCtx();
    const infos = await SessionManager.list(root, sessionDirFor(root));
    const path = infos.find(i => i.id === sid)!.path;
    const original = await readFile(path, "utf8");
    await call("setSessionArchived")({ projectRoot: root, sessionId: sid, archived: true }, ctx);
    const list = async (archive?: string) => (await call("listSessions")({ projectRoot: root, archive }, ctx)) as {
      sessions: Array<{ id: string; archived?: boolean }>;
    };
    expect((await list()).sessions.some(i => i.id === sid)).toBe(false);
    expect((await list("archived")).sessions.find(i => i.id === sid)?.archived).toBe(true);
    expect((await list("all")).sessions.some(i => i.id === sid)).toBe(true);
    await expect(call("setSessionArchived")({ projectRoot: join(root, "another"), sessionId: sid, archived: false }, ctx))
      .rejects.toThrow("unknown session");
    await call("setSessionArchived")({ projectRoot: root, sessionId: sid, archived: false }, ctx);
    expect((await list()).sessions.some(i => i.id === sid)).toBe(true);
    expect(await readFile(path, "utf8")).toBe(original);
    await expect(list("bad-filter")).rejects.toThrow("invalid archive filter");
  });
});

describe("deleteSession", () => {
  test("内存命中：出表 → flush → close；磁盘未命中不报错", async () => {
    const calls: string[] = [];
    const s = fakeSession("s-mem", {
      permissions: { flush: () => calls.push("flush") } as never,
      close: async () => {
        expect(ctx.sessions.has("s-mem")).toBe(false);
        calls.push("close");
      },
    });
    const { ctx } = makeCtx();
    ctx.sessions.set("s-mem", s);
    const res = await call("deleteSession")({ sessionId: "s-mem", projectRoot: root }, ctx);
    expect(res).toEqual({});
    expect(calls).toEqual(["flush", "close"]); // flush 先于 close
    expect(ctx.sessions.has("s-mem")).toBe(false);
  });

  test("内存未命中 + 磁盘命中：落盘文件被删除", async () => {
    const sid = await seedSession("to be deleted");
    const dir = sessionDirFor(root);
    const before = await SessionManager.list(root, dir);
    expect(before.find((i) => i.id === sid)).toBeTruthy();
    const res = await call("deleteSession")({ sessionId: sid, projectRoot: root }, makeCtx().ctx);
    expect(res).toEqual({});
    const after = await SessionManager.list(root, dir).catch(() => []);
    expect(after.find((i) => i.id === sid)).toBeUndefined();
  });

  test("两处都未命中：静默返回 {}", async () => {
    const res = await call("deleteSession")({ sessionId: "ghost", projectRoot: root }, makeCtx().ctx);
    expect(res).toEqual({});
  });
});

describe("closeSession", () => {
  test("出表 → flush → close（与 deleteSession 一致，关闭时不接收新 prompt）", async () => {
    const calls: string[] = [];
    const s = fakeSession("s-close", {
      permissions: { flush: () => calls.push("flush") } as never,
      close: async () => {
        calls.push("close");
      },
    });
    const { ctx } = makeCtx();
    ctx.sessions.set("s-close", s);
    const res = await call("closeSession")({ sessionId: "s-close" }, ctx);
    expect(res).toEqual({});
    expect(ctx.sessions.has("s-close")).toBe(false); // 出表先于 flush/close
    expect(calls).toEqual(["flush", "close"]);
  });

  test("未知 sessionId：静默返回 {}", async () => {
    expect(await call("closeSession")({ sessionId: "ghost" }, makeCtx().ctx)).toEqual({});
  });
});

describe("prompt", () => {
  test("未知 session 抛错（消息逐字等价）", async () => {
    expect(call("prompt")({ sessionId: "nope", text: "hi" }, makeCtx().ctx)).rejects.toThrow(
      "unknown session: nope",
    );
  });

  test("fire-and-forget：不 await 回合；回合完成补发 session-end", async () => {
    let resolveTurn: () => void = () => {};
    const s = fakeSession("s-p", {
      prompt: () =>
        new Promise<void>((r) => {
          resolveTurn = r;
        }) as never,
    });
    const { ctx, events } = makeCtx();
    ctx.sessions.set("s-p", s);
    const res = await call("prompt")({ sessionId: "s-p", text: "hi", runId: "run-success" }, ctx);
    expect(res).toEqual({}); // RPC 立即返回
    expect(events).toEqual([]); // 终态未补发
    resolveTurn();
    await Bun.sleep(0);
    expect(events).toEqual([{ type: "session-end", sessionId: "s-p", runId: "run-success", outcome: "succeeded" }]);
  });

  test("回合出错：session-end 带 error 字段", async () => {
    const s = fakeSession("s-err", {
      prompt: () => Promise.reject(new Error("boom")) as never,
    });
    const { ctx, events } = makeCtx();
    ctx.sessions.set("s-err", s);
    await call("prompt")({ sessionId: "s-err", text: "x", runId: "run-error" }, ctx);
    await Bun.sleep(0);
    expect(events).toEqual([{ type: "session-end", sessionId: "s-err", error: "boom", runId: "run-error", outcome: "failed" }]);
  });
});

describe("setThinkingLevel", () => {
  test("缺少参数/未知 session 报错，成功透传 SDK clamp", async () => {
    expect(call("setThinkingLevel")({}, makeCtx().ctx)).rejects.toThrow("sessionId is required");
    expect(call("setThinkingLevel")({ sessionId: "s" }, makeCtx().ctx)).rejects.toThrow("level is required");
    expect(call("setThinkingLevel")({ sessionId: "nope", level: "high" }, makeCtx().ctx)).rejects.toThrow("unknown session: nope");
    const s = fakeSession("s-thinking");
    const { ctx } = makeCtx();
    ctx.sessions.set(s.id, s);
    expect(await call("setThinkingLevel")({ sessionId: s.id, level: "high" }, ctx)).toEqual({
      level: "high", available: ["off", "minimal", "low", "medium", "high"],
    });
    expect(s.calls).toContain("thinking:high");
  });
});

describe("compactSession", () => {
  test("缺少 sessionId 与未知 session 均报错", async () => {
    expect(call("compactSession")({}, makeCtx().ctx)).rejects.toThrow("sessionId is required");
    expect(call("compactSession")({ sessionId: "nope" }, makeCtx().ctx)).rejects.toThrow("unknown session: nope");
  });

  test("透传 customInstructions 并返回 SDK 结果", async () => {
    const s = fakeSession("s-compact");
    const { ctx } = makeCtx();
    ctx.sessions.set(s.id, s);
    const result = await call("compactSession")(
      { sessionId: s.id, customInstructions: "保留 API 约束" },
      ctx,
    );
    expect(result).toEqual({
      summary: "fake summary",
      firstKeptEntryId: "entry-1",
      tokensBefore: 100,
      estimatedTokensAfter: 40,
    });
    expect(s.calls).toEqual(["compact"]);
  });
});

describe("abort", () => {
  test("未知 session 抛错（消息逐字等价）", async () => {
    expect(call("abort")({ sessionId: "nope" }, makeCtx().ctx)).rejects.toThrow("unknown session: nope");
  });

  test("先 flush 挂起权限再 abort（顺序）", async () => {
    const calls: string[] = [];
    const s = fakeSession("s-ab", {
      permissions: { flush: () => calls.push("flush") } as never,
      abort: async () => {
        calls.push("abort");
      },
    });
    const { ctx } = makeCtx();
    ctx.sessions.set("s-ab", s);
    expect(await call("abort")({ sessionId: "s-ab" }, ctx)).toEqual({});
    expect(calls).toEqual(["flush", "abort"]);
  });
});

describe("steerSession", () => {
  test("缺少参数或未知会话报错，空闲或 runId 不匹配返回 RUN_NOT_ACTIVE", async () => {
    expect(call("steerSession")({}, makeCtx().ctx)).rejects.toThrow("sessionId is required");
    expect(call("steerSession")({ sessionId: "s" }, makeCtx().ctx)).rejects.toThrow("text is required");
    expect(call("steerSession")({ sessionId: "nope", text: "hi" }, makeCtx().ctx)).rejects.toThrow("unknown session: nope");

    const { ctx, events } = makeCtx();
    const echo = new EchoSession("s-echo-idle", (e) => events.push(e));
    ctx.sessions.set(echo.id, echo);
    expect(await call("steerSession")({ sessionId: echo.id, text: "nudge" }, ctx)).toEqual({
      accepted: false,
      code: ERR_CODE_RUN_NOT_ACTIVE,
    });
  });

  test("活跃回合接受 steerSession 并通过 EchoSession 输出引导增量", async () => {
    const { ctx, events } = makeCtx();
    const echo = new EchoSession("s-echo-live", (e) => events.push(e));
    ctx.sessions.set(echo.id, echo);

    await call("prompt")({ sessionId: echo.id, text: "hello world", runId: "run-1" }, ctx);
    await Bun.sleep(4);

    expect(
      await call("steerSession")({ sessionId: echo.id, runId: "wrong-run", text: "nope" }, ctx),
    ).toEqual({
      accepted: false,
      code: ERR_CODE_RUN_NOT_ACTIVE,
    });
    expect(
      await call("steerSession")({ sessionId: echo.id, runId: "run-1", text: "focus here" }, ctx),
    ).toEqual({ accepted: true });

    for (let i = 0; i < 40; i++) {
      if (events.some((e) => e.type === "session-end")) break;
      await Bun.sleep(10);
    }

    const deltas = events
      .filter((e) => e.type === "message-delta")
      .map((e) => e.text ?? "")
      .join("");
    expect(deltas).toContain("echo steer: focus here");
    expect(events.some((e) => e.type === "session-end" && e.runId === "run-1" && e.outcome === "succeeded")).toBe(true);
  });
});
