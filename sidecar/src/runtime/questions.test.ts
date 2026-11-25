// AskUser 挂起机制测试（PP-02 Task 2）：gate 挂起/裁决/取消 + 工具层
// 校验。RPC 路由（resolveQuestion）在 rpc/questions.test.ts。
import { describe, expect, test } from "bun:test";
import type { Event, Question } from "../protocol";
import { ANSWERS_CANCELLED, askUserToolFor, QuestionsGate } from "./questions";

const sampleQs: Question[] = [
  {
    question: "用哪个方案？",
    header: "方案",
    options: [
      { label: "A", description: "快速" },
      { label: "B" },
    ],
  },
];

function newGate() {
  const events: Event[] = [];
  const gate = new QuestionsGate("s-test", (e) => events.push(e));
  return { gate, events };
}

describe("QuestionsGate", () => {
  test("ask 推送事件并挂起；resolve 提交答案后继续", async () => {
    const { gate, events } = newGate();
    const p = gate.ask(sampleQs);
    expect(gate.size).toBe(1);
    expect(events).toHaveLength(1);
    expect(events[0].type).toBe("question-request");
    expect(events[0].questionId).toBeTruthy();
    expect(events[0].questions?.[0].options[0].label).toBe("A");

    const ok2 = gate.resolve(events[0].questionId!, { "用哪个方案？": "A" });
    expect(ok2).toBe(true);
    expect(await p).toEqual({ "用哪个方案？": "A" });
    expect(gate.size).toBe(0);
  });

  test("resolve 未知 questionId 返回 false", () => {
    const { gate } = newGate();
    expect(gate.resolve("nope", {})).toBe(false);
  });

  test("flush 取消全部挂起（答案为取消标记）", async () => {
    const { gate } = newGate();
    const p = gate.ask(sampleQs);
    gate.flush();
    expect(await p).toBe(ANSWERS_CANCELLED);
    expect(gate.size).toBe(0);
    // flush 后再 resolve 无效。
    expect(gate.resolve("any", {})).toBe(false);
  });
});

describe("ask_user 工具", () => {
  function txt(r: { content: Array<{ text?: string }>; isError?: boolean }): string {
    return r.content.map((c) => c.text ?? "").join("\n");
  }

  test("完整链路：挂起 → 提交 → 工具返回用户选择", async () => {
    const { gate, events } = newGate();
    const tool = askUserToolFor(gate);
    const p = tool.execute("tc1", { questions: sampleQs });
    await new Promise((r) => setTimeout(r, 5));
    expect(events).toHaveLength(1);
    gate.resolve(events[0].questionId!, { "用哪个方案？": "B" });
    const r = await p;
    expect(r.isError).toBeFalsy();
    expect(txt(r)).toContain("B");
  });

  test("取消（flush）返回错误说明", async () => {
    const { gate, events } = newGate();
    const tool = askUserToolFor(gate);
    const p = tool.execute("tc2", { questions: sampleQs });
    await new Promise((r) => setTimeout(r, 5));
    gate.flush();
    const r = await p;
    expect(r.isError).toBe(true);
    expect(txt(r)).toMatch(/取消/);
    void events;
  });

  test("题目形状校验：空 questions / 选项不足 / 空 label", async () => {
    const { gate } = newGate();
    const tool = askUserToolFor(gate);
    expect((await tool.execute("e1", {})).isError).toBe(true);
    expect((await tool.execute("e2", { questions: [] })).isError).toBe(true);
    expect((await tool.execute("e3", { questions: [{ question: "q", options: [{ label: "only" }] }] })).isError).toBe(true);
    const r = await tool.execute("e4", {
      questions: [{ question: "q", options: [{ label: " " }, { label: "B" }] }],
    });
    expect(r.isError).toBe(true);
    expect(txt(r)).toMatch(/label/);
  });
});
