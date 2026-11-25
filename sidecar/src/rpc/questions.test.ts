// resolveQuestion 路由测试（PP-02 Task 2）：会话定位、参数校验、
// Echo 会话（无 questions）与未知 questionId 的错误路径。
import { describe, expect, test } from "bun:test";
import { fakeSession, makeCtx } from "./testing";
import { QuestionsGate } from "../runtime/questions";
import { questionRoutes } from "./questions";
import type { Event } from "../protocol";

describe("resolveQuestion", () => {
  function gateSession(id: string) {
    const events: Event[] = [];
    const gate = new QuestionsGate(id, (e) => events.push(e));
    return { sess: fakeSession(id, { questions: gate } as never), gate, events };
  }

  test("有效提交：gate 收到答案，返回 {}", async () => {
    const { ctx, sessions } = makeCtx();
    const { sess, gate, events } = gateSession("s1");
    sessions.set("s1", sess as never);
    const p = gate.ask([{ question: "q", options: [{ label: "A" }, { label: "B" }] }]);
    const qid = events[0].questionId!;
    const res = await questionRoutes.resolveQuestion(
      { sessionId: "s1", questionId: qid, answers: { q: "A" } },
      ctx,
    );
    expect(res).toEqual({});
    expect(await p).toEqual({ q: "A" });
  });

  test("未知 session：报 unknown session", async () => {
    const { ctx } = makeCtx();
    await expect(
      questionRoutes.resolveQuestion({ sessionId: "nope", questionId: "q", answers: { a: "b" } }, ctx),
    ).rejects.toThrow(/unknown session/);
  });

  test("Echo 会话（无 questions）：报 unknown question", async () => {
    const { ctx, sessions } = makeCtx();
    sessions.set("echo", fakeSession("echo") as never);
    await expect(
      questionRoutes.resolveQuestion({ sessionId: "echo", questionId: "q", answers: { a: "b" } }, ctx),
    ).rejects.toThrow(/unknown question/);
  });

  test("未知 questionId：报 unknown question（消息逐字等价）", async () => {
    const { ctx, sessions } = makeCtx();
    const { sess } = gateSession("s2");
    sessions.set("s2", sess as never);
    await expect(
      questionRoutes.resolveQuestion({ sessionId: "s2", questionId: "gone", answers: { a: "b" } }, ctx),
    ).rejects.toThrow(/unknown question: gone/);
  });

  test("参数校验：缺 sessionId / questionId / answers", async () => {
    const { ctx } = makeCtx();
    await expect(questionRoutes.resolveQuestion({}, ctx)).rejects.toThrow(/sessionId/);
    await expect(questionRoutes.resolveQuestion({ sessionId: "s" }, ctx)).rejects.toThrow(/questionId/);
    await expect(questionRoutes.resolveQuestion({ sessionId: "s", questionId: "q" }, ctx)).rejects.toThrow(/answers/);
    await expect(
      questionRoutes.resolveQuestion({ sessionId: "s", questionId: "q", answers: {} }, ctx),
    ).rejects.toThrow(/answers/);
  });
});
