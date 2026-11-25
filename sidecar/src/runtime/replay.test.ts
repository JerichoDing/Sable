// replay 模块测试：mock SessionManager.getEntries（Pick 收窄让 mock 合法），
// 断言 thinking 一次到位、工具卡片配对、user/assistant 的 message-end
// 顺序与字段、非 message entry 跳过。
import { describe, expect, it } from "bun:test";
import { SessionManager, type SessionEntry } from "@earendil-works/pi-coding-agent";
import type { Event } from "../protocol";
import { buildReplay } from "./replay";

/** 造一个 message entry 夹具。 */
function msgEntry(message: unknown, id?: string, parentId: string | null = null): SessionEntry {
  return { type: "message", id, parentId, message } as unknown as SessionEntry;
}

const SID = "sess-replay";

describe("buildReplay", () => {
  it("message timestamps survive replay; missing dates are not fabricated",()=>{
    const events:Event[]=[];
    const fallback={...msgEntry({role:"assistant",content:[]}),timestamp:"2020-01-02T03:04:05.000Z"};
    buildReplay(SID,{getEntries:()=>[msgEntry({role:"user",content:"dated",timestamp:1577934000000}),fallback,msgEntry({role:"user",content:"undated"})]},e=>events.push(e))();
    expect(events.map(e=>e.messageTs)).toEqual([1577934000000,Date.parse(fallback.timestamp),undefined]);
  });
  it("user 消息：只发一条 message-end（无 delta/thinking）", () => {
    const events: Event[] = [];
    const replay = buildReplay(
      SID,
      { getEntries: () => [msgEntry({ role: "user", content: [{ type: "text", text: "问题" }] })] },
      (e) => events.push(e),
    );
    replay();
    expect(events).toEqual([
      {
        type: "message-end",
        sessionId: SID,
        messageId: "hist-user-1",
        role: "user",
        text: "问题",
      },
    ]);
  });

  it("assistant 消息：thinking 一次到位 → 工具配对 → message-end 全文", () => {
    const events: Event[] = [];
    const replay = buildReplay(
      SID,
      {
        getEntries: () => [
          msgEntry({
            role: "assistant",
            content: [
              { type: "thinking", thinking: "先想想" },
              { type: "text", text: "结论" },
              { type: "toolCall", id: "tc-9", name: "read", arguments: { path: "/x" } },
            ],
          }),
        ],
      },
      (e) => events.push(e),
    );
    replay();
    expect(events).toEqual([
      { type: "thinking-delta", sessionId: SID, text: "先想想" },
      {
        type: "tool-start",
        sessionId: SID,
        toolCallId: "tc-9",
        toolName: "read",
        toolInput: '{"path":"/x"}',
      },
      {
        type: "tool-end",
        sessionId: SID,
        toolCallId: "tc-9",
        toolName: "read",
        toolResult: "{}",
      },
      {
        type: "message-end",
        sessionId: SID,
        messageId: "hist-assistant-1",
        role: "assistant",
        text: "结论",
      },
    ]);
  });

  it("工具结果 entry 按 toolCallId 回放可读输出与错误标记", () => {
    const events: Event[] = [];
    buildReplay(
      SID,
      {
        getEntries: () => [
          msgEntry({
            role: "assistant",
            content: [{ type: "toolCall", id: "bash-1", name: "bash", arguments: { command: "printf hi" } }],
          }, "assistant-entry"),
          msgEntry({
            role: "toolResult",
            toolCallId: "bash-1",
            isError: true,
            content: [{ type: "text", text: "hi\\nexit 1" }],
            details: { truncation: { truncated: true } },
          }, "result-entry", "assistant-entry"),
        ],
      },
      (e) => events.push(e),
    )();
    expect(events[1]).toEqual({
      type: "tool-end",
      sessionId: SID,
      toolCallId: "bash-1",
      toolName: "bash",
      toolResult: JSON.stringify({
        content: [{ type: "text", text: "hi\\nexit 1" }],
        isError: true,
        details: { truncation: { truncated: true } },
      }),
      toolIsError: true,
    });
    expect(events.some((e) => e.role === "assistant" && e.type === "message-end")).toBe(true);
  });

  it("pairs delayed results on their own SDK branch, even when a provider reuses the call ID", () => {
    const sm = SessionManager.inMemory();
    const call = () => sm.appendMessage({ role: "assistant", content: [{ type: "toolCall", id: "same", name: "read", arguments: {} }], timestamp: 1 } as never);
    const result = (text: string) => sm.appendMessage({ role: "toolResult", toolCallId: "same", toolName: "read", isError: false, content: [{ type: "text", text }], timestamp: 3 });
    const fork = call();
    sm.appendMessage({ role: "user", content: "intervening message", timestamp: 2 });
    result("original");
    sm.branch(fork);
    call(); result("sibling");
    const events: Event[] = [];
    buildReplay(SID, sm, e => events.push(e))();
    expect(events.filter(e => e.type === "tool-end").map(e => JSON.parse(e.toolResult!).content[0].text)).toEqual(["original", "sibling"]);
  });

  it("工具块缺 id/name 时用 hist-tool-<seq> 与 tool 兜底", () => {
    const events: Event[] = [];
    buildReplay(
      SID,
      {
        getEntries: () => [
          msgEntry({
            role: "assistant",
            content: [{ type: "toolCall", arguments: undefined }],
          }),
        ],
      },
      (e) => events.push(e),
    )();
    expect(events[0]).toEqual({
      type: "tool-start",
      sessionId: SID,
      toolCallId: "hist-tool-1",
      toolName: "tool",
      toolInput: "{}",
    });
    expect(events[1]).toEqual({
      type: "tool-end",
      sessionId: SID,
      toolCallId: "hist-tool-1",
      toolName: "tool",
      toolResult: "{}",
    });
  });

  it("多消息：seq 连续递增，user/assistant 前缀正确", () => {
    const events: Event[] = [];
    buildReplay(
      SID,
      {
        getEntries: () => [
          msgEntry({ role: "user", content: [{ type: "text", text: "q1" }] }),
          msgEntry({ role: "assistant", content: [{ type: "text", text: "a1" }] }),
          msgEntry({ role: "user", content: [{ type: "text", text: "q2" }] }),
        ],
      },
      (e) => events.push(e),
    )();
    expect(
      events.map((e) => `${e.type}:${e.messageId}:${e.role}`),
    ).toEqual([
      "message-end:hist-user-1:user",
      "message-end:hist-assistant-2:assistant",
      "message-end:hist-user-3:user",
    ]);
  });

  it("only user and assistant produce transcript rows; system and orphan tool results never impersonate replies", () => {
    const events: Event[] = [];
    buildReplay(SID, { getEntries: () => [
      { type: "compaction", summary: "s" } as SessionEntry,
      msgEntry({ role: "system", content: "private prompt" }),
      msgEntry({ role: "custom", content: "internal" }),
      msgEntry({ role: "toolResult", content: [] }),
      msgEntry({ content: [{ type: "text", text: "unknown" }] }),
      msgEntry({ role: "user", content: "visible" }),
    ] }, e => events.push(e))();
    expect(events).toEqual([{ type: "message-end", role: "user", text: "visible", sessionId: SID, messageId: "hist-user-1" }]);
  });

  it("无 thinking 块时不发 thinking-delta（空串也不发）", () => {
    const events: Event[] = [];
    buildReplay(
      SID,
      {
        getEntries: () => [
          msgEntry({
            role: "assistant",
            content: [{ type: "thinking", thinking: "" }],
          }),
        ],
      },
      (e) => events.push(e),
    )();
    expect(events.map((e) => e.type)).toEqual(["message-end"]);
  });
});

it("replays images as typed blocks without base64 in message text", () => {
 const events: Event[] = [];
 buildReplay(SID,{getEntries:()=>[msgEntry({role:"user",content:[{type:"text",text:"look"},{type:"image",mimeType:"image/png",data:"aGVsbG8="}]})]},e=>events.push(e))();
 expect(events[0]?.text).toBe("look");
 expect(events[0]?.images).toEqual([{name:"图片 1",mimeType:"image/png",data:"aGVsbG8="}]);
});
