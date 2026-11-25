// events 模块测试：构造 AgentSessionEvent 夹具，断言映射出的协议 v1
// Event 逐字段等价（message_start/end 的 mid 规则、delta/thinking 分流、
// tool 三事件、agent_end willRetry、queue_update、未知事件不转发）。
// 夹具用 partial 对象 cast（SDK 的 Message 字段面远大于映射所需）。
import { describe, expect, it } from "bun:test";
import type { AgentSessionEvent } from "@earendil-works/pi-coding-agent";
import type { Event } from "../protocol";
import { createEventMapper } from "./events";

/** 收集 emit 事件的便捷夹具。 */
function collector(): { events: Event[]; emit: (e: Event) => void } {
  const events: Event[] = [];
  return { events, emit: (e) => events.push(e) };
}

/** cast 助手：夹具只填映射触碰的字段。 */
function asEvent(partial: Record<string, unknown>): AgentSessionEvent {
  return partial as unknown as AgentSessionEvent;
}

const SID = "sess-1";

describe("message_start / message_end", () => {
  it("memory/custom strings and tool results never become assistant replies", () => {
    const {events, emit} = collector();
    const map = createEventMapper(SID, emit);
    for (const role of ["custom", "toolResult", "bashExecution", "system"]) {
      for (const type of ["message_start", "message_end"]) map(asEvent({type, message: {role, content: "private context"}}));
    }
    expect(events).toEqual([]);
    map(asEvent({type: "message_end", message: {role: "user", content: "ordinary user text"}}));
    expect(events[0]).toMatchObject({role: "user", text: "ordinary user text"});
  });
  it("SDK 错误与取消 stopReason 保留，工具失败不冒充整个任务失败", () => {
    const { events, emit } = collector();
    const map = createEventMapper(SID, emit);
    map(asEvent({ type: "message_end", message: { role: "assistant", stopReason: "error", errorMessage: "provider unavailable", content: [] } }));
    map(asEvent({ type: "message_end", message: { role: "assistant", stopReason: "aborted", content: [] } }));
    map(asEvent({ type: "tool_execution_end", toolCallId: "tool", toolName: "read", isError: true, result: {} }));
    map(asEvent({ type: "message_end", message: { role: "assistant", stopReason: "stop", content: [] } }));
    expect(events[0]).toMatchObject({ outcome: "failed", error: "provider unavailable" });
    expect(events[1]).toMatchObject({ outcome: "cancelled" });
    expect(events[2]?.outcome).toBeUndefined();
    expect(events[3]?.outcome).toBeUndefined();
  });
  it("start：timestamp 存在时 mid 用 timestamp", () => {
    const { events, emit } = collector();
    const map = createEventMapper(SID, emit);
    map(
      asEvent({
        type: "message_start",
        message: { role: "assistant", content: [], timestamp: 42 },
      }),
    );
    expect(events).toEqual([
      {
        type: "message-start",
        sessionId: SID,
        messageId: "assistant-42",
        messageTs: 42,
        role: "assistant",
      },
    ]);
  });

  it("end：无 timestamp 时 mid 用自增 msgSeq（跨 start/end 共用计数器）", () => {
    const { events, emit } = collector();
    const map = createEventMapper(SID, emit);
    map(
      asEvent({ type: "message_start", message: { role: "user", content: [] } }),
    );
    map(
      asEvent({ type: "message_end", message: { role: "user", content: [] } }),
    );
    expect(events.map((e) => e.messageId)).toEqual(["user-1", "user-2"]);
  });

  it("end：content 中多个 text 块拼接，非 text 块（thinking）排除", () => {
    const { events, emit } = collector();
    const map = createEventMapper(SID, emit);
    map(
      asEvent({
        type: "message_end",
        message: {
          role: "assistant",
          timestamp: 7,
          content: [
            { type: "thinking", thinking: "推理" },
            { type: "text", text: "a" },
            { type: "text" },
            { type: "text", text: "b" },
          ],
        },
      }),
    );
    expect(events).toEqual([
      {
        type: "message-end",
        sessionId: SID,
        messageId: "assistant-7",
        messageTs: 7,
        role: "assistant",
        text: "ab",
      },
    ]);
  });

  it("end：无 content 结构（bash 执行等 custom 消息）落空串", () => {
    const { events, emit } = collector();
    createEventMapper(SID, emit)(
      asEvent({
        type: "message_end",
        message: { role: "assistant", timestamp: 9 },
      }),
    );
    expect(events[0].text).toBe("");
  });

  it("msgSeq 是每个 mapper 实例独立的（每会话一份）", () => {
    const a = collector();
    const b = collector();
    createEventMapper(SID, a.emit)(
      asEvent({ type: "message_start", message: { role: "user", content: [] } }),
    );
    createEventMapper(SID, b.emit)(
      asEvent({ type: "message_start", message: { role: "user", content: [] } }),
    );
    expect(a.events[0].messageId).toBe("user-1");
    expect(b.events[0].messageId).toBe("user-1");
  });
});

describe("message_update 分流", () => {
  it("text_delta → message-delta", () => {
    const { events, emit } = collector();
    createEventMapper(SID, emit)(
      asEvent({
        type: "message_update",
        assistantMessageEvent: { type: "text_delta", delta: "你好" },
      }),
    );
    expect(events).toEqual([
      { type: "message-delta", sessionId: SID, text: "你好" },
    ]);
  });

  it("thinking_delta → thinking-delta", () => {
    const { events, emit } = collector();
    createEventMapper(SID, emit)(
      asEvent({
        type: "message_update",
        assistantMessageEvent: { type: "thinking_delta", delta: "想想" },
      }),
    );
    expect(events).toEqual([
      { type: "thinking-delta", sessionId: SID, text: "想想" },
    ]);
  });

  it("其他 inner 类型（tool_call 等）不转发", () => {
    const { events, emit } = collector();
    createEventMapper(SID, emit)(
      asEvent({
        type: "message_update",
        assistantMessageEvent: { type: "tool_call" },
      }),
    );
    expect(events).toEqual([]);
  });
});

describe("tool_execution 三事件", () => {
  it("start：args JSON 序列化，缺省为 {}", () => {
    const { events, emit } = collector();
    createEventMapper(SID, emit)(
      asEvent({
        type: "tool_execution_start",
        toolCallId: "tc1",
        toolName: "read",
        args: { path: "/tmp/x" },
      }),
    );
    expect(events).toEqual([
      {
        type: "tool-start",
        sessionId: SID,
        toolCallId: "tc1",
        toolName: "read",
        toolInput: '{"path":"/tmp/x"}',
      },
    ]);
  });

  it("update：带 partialResult 序列化", () => {
    const { events, emit } = collector();
    createEventMapper(SID, emit)(
      asEvent({
        type: "tool_execution_update",
        toolCallId: "tc1",
        toolName: "read",
        args: undefined,
        partialResult: { lines: 3 },
      }),
    );
    expect(events).toEqual([
      {
        type: "tool-update",
        sessionId: SID,
        toolCallId: "tc1",
        toolName: "read",
        toolInput: "{}",
        toolResult: '{"lines":3}',
      },
    ]);
  });

  it("end：result 序列化 + isError 透传", () => {
    const { events, emit } = collector();
    createEventMapper(SID, emit)(
      asEvent({
        type: "tool_execution_end",
        toolCallId: "tc2",
        toolName: "bash",
        result: undefined,
        isError: true,
      }),
    );
    expect(events).toEqual([
      {
        type: "tool-end",
        sessionId: SID,
        toolCallId: "tc2",
        toolName: "bash",
        toolResult: "{}",
        toolIsError: true,
      },
    ]);
  });
});

describe("回合与队列", () => {
  it("agent_start → agent-start", () => {
    const { events, emit } = collector();
    createEventMapper(SID, emit)(asEvent({ type: "agent_start" }));
    expect(events).toEqual([{ type: "agent-start", sessionId: SID }]);
  });

  it("agent_end → agent-end 且 willRetry 原样透传（true=自动重试非终态）", () => {
    const withRetry = collector();
    createEventMapper(SID, withRetry.emit)(
      asEvent({ type: "agent_end", messages: [], willRetry: true }),
    );
    expect(withRetry.events).toEqual([
      { type: "agent-end", sessionId: SID, willRetry: true },
    ]);

    const noRetry = collector();
    createEventMapper(SID, noRetry.emit)(
      asEvent({ type: "agent_end", messages: [], willRetry: false }),
    );
    expect(noRetry.events).toEqual([
      { type: "agent-end", sessionId: SID, willRetry: false },
    ]);
  });

  it("queue_update → steering/followUp 计数", () => {
    const { events, emit } = collector();
    createEventMapper(SID, emit)(
      asEvent({ type: "queue_update", steering: ["a", "b"], followUp: [] }),
    );
    expect(events).toEqual([
      { type: "queue-update", sessionId: SID, steering: 2, followUp: 0 },
    ]);
  });

  it("compaction_start → compaction-start", () => {
    const { events, emit } = collector();
    createEventMapper(SID, emit)(
      asEvent({ type: "compaction_start", reason: "manual" }),
    );
    expect(events).toEqual([
      { type: "compaction-start", sessionId: SID, compactionReason: "manual" },
    ]);
  });

  it("compaction_end → compaction-end，保留摘要/重试/错误字段", () => {
    const { events, emit } = collector();
    createEventMapper(SID, emit)(
      asEvent({
        type: "compaction_end",
        reason: "overflow",
        aborted: false,
        willRetry: true,
        result: {
          summary: "摘要",
          firstKeptEntryId: "e-1",
          tokensBefore: 1200,
          estimatedTokensAfter: 400,
          details: { readFiles: ["a.go"] },
        },
        errorMessage: "",
      }),
    );
    expect(events).toEqual([
      {
        type: "compaction-end",
        sessionId: SID,
        compactionReason: "overflow",
        compactionAborted: false,
        willRetry: true,
        compactionSummary: "摘要",
        firstKeptEntryId: "e-1",
        tokensBefore: 1200,
        estimatedTokensAfter: 400,
        compactionDetails: { readFiles: ["a.go"] },
      },
    ]);
  });

  it("compaction_end 无 result 时仍保留 aborted/error", () => {
    const { events, emit } = collector();
    createEventMapper(SID, emit)(
      asEvent({
        type: "compaction_end",
        reason: "manual",
        aborted: true,
        willRetry: false,
        result: undefined,
        errorMessage: "cancelled",
      }),
    );
    expect(events).toEqual([
      {
        type: "compaction-end",
        sessionId: SID,
        compactionReason: "manual",
        compactionAborted: true,
        willRetry: false,
        error: "cancelled",
      },
    ]);
  });

  it("v1 未覆盖的 SDK 事件（bash_execution 等）不转发", () => {
    const { events, emit } = collector();
    createEventMapper(SID, emit)(asEvent({ type: "agent_settled" }));
    expect(events).toEqual([]);
  });
});

it("does not send the SDK's structured duplicate to desktop tool cards", () => {
  const { events, emit } = collector();
  const map = createEventMapper(SID, emit);
  const result = { content: [{ type: "text", text: "display" }], details: { truncated: true }, structuredContent: { stdout: "x".repeat(1024 * 1024) } };
  map(asEvent({ type: "tool_execution_update", partialResult: result }));
  map(asEvent({ type: "tool_execution_end", result, isError: true }));
  for (const e of events) expect(JSON.parse(e.toolResult!)).toEqual({ content: result.content, details: result.details });
  expect(events[1]!.toolIsError).toBe(true);
  expect(result.structuredContent.stdout.length).toBe(1024 * 1024); // Leave SDK/codemode's own result intact.
});
