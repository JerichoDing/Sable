import { providerErrorCategory } from "./provider-error";
// 事件映射（SC-2 拆分自 session.ts 的 PiSession.create 职责四）：
// 纯逻辑模块——把 Pi SDK 的 AgentSessionEvent 映射为协议 v1 事件
// （见 protocol.ts），switch 分支与旧 PiSession.mapEvent 逐分支等价。
//
// Why 纯函数工厂：映射不依赖会话对象本身（只要 sessionId 与 msgSeq
// 计数器），闭包持有计数器让状态作用域恰好是一个会话的订阅流。
//
// 映射表（协议 v1）：
//   message_start/end        → message-start/end（含 user/assistant）
//   message_update(text)     → message-delta
//   message_update(thinking) → thinking-delta
//   tool_execution_start     → tool-start
//   tool_execution_update    → tool-update
//   tool_execution_end       → tool-end
//   agent_end                → agent-end（willRetry 语义见分支注释）
//   compaction_start/end     → compaction-start/end（PP-11）
//   queue_update             → queue-update
import type { AgentSessionEvent } from "@earendil-works/pi-coding-agent";
import type { Event, MessagePresentation } from "../protocol";
import { messageTime } from "./message-time";

// Pi 1.x also returns a machine-readable copy of tool output (up to 1 MiB
// for shell tools). The v2 desktop cards consume content/details, not that copy.
function visibleToolResult(result: unknown): string {
  if (result && typeof result === "object" && "structuredContent" in result) {
    const { structuredContent: _, ...visible } = result;
    return JSON.stringify(visible);
  }
  return JSON.stringify(result ?? {});
}

export interface EventMapperHooks {
	mapUserMessage?: (text: string) => { text: string; quote?: string; presentation?: MessagePresentation } | undefined;
  onAssistantMessageStart?: (messageId: string) => void;
  onMessageEnd?: (message: unknown, event: Event) => void;
  onToolStart?: (ev: { toolCallId: string; toolName: string; input: unknown }) => void;
  onToolEnd?: (ev: { toolCallId: string; isError?: boolean; sessionId: string; messageId?: string }) => void;
}

/** 为一个会话订阅流建事件映射器。msgSeq 是 messageId 兜底计数器
 *  （message 无 timestamp 时用自增序号），闭包持有即「每会话一份」，
 *  与旧 PiSession 实例字段的语义一致。 */
export function createEventMapper(
  sessionId: string,
  emit: (e: Event) => void,
  hooks?: EventMapperHooks,
): (ev: AgentSessionEvent) => void {
  let msgSeq = 0;
  let currentAssistantMessageId: string | undefined;
  return (ev: AgentSessionEvent): void => {
    const sid = sessionId;
    switch (ev.type) {
      case "message_start":
      case "message_end": {
        // Memory/custom context and tool results are not assistant replies.
        // SDK custom messages may contain strings; never cast them to arrays.
        if (ev.message.role !== "user" && ev.message.role !== "assistant") break;
        const role = ev.message.role === "user" ? "user" : "assistant";
        const mid = `${role}-${ev.message.timestamp ?? ++msgSeq}`;
        const base = { sessionId: sid, messageId: mid, role, ...messageTime(ev.message.timestamp) } as const;
        if (ev.type === "message_start") {
          if (role === "assistant") {
            currentAssistantMessageId = mid;
          }
          emit({ type: "message-start", ...base });
          if (role === "assistant") {
            hooks?.onAssistantMessageStart?.(mid);
          }
        } else {
          if (role === "assistant") {
            currentAssistantMessageId = undefined;
          }
          // message-end 带完整文本（UI 兜底重放用）；非标准内容
          // 结构（bash 执行等 custom 消息）落空串。
          const msg = ev.message as {
            content?: string | Array<{ type: string; text?: string; mimeType?: string; data?: string }>;
            stopReason?: string;
            errorMessage?: string;
          };
          const text = typeof msg.content === "string" ? msg.content :
            msg.content
              ?.filter((c) => c.type === "text")
              .map((c) => c.text ?? "")
              .join("") ?? "";
          const quoted = role === "user" ? hooks?.mapUserMessage?.(text) : undefined;
          const images = role === "user" && Array.isArray(msg.content) ? msg.content.filter(c => c.type === "image" && typeof c.mimeType === "string" && typeof c.data === "string").map((c, i) => ({ name: quoted?.presentation?.imageNames?.[i] ?? `图片 ${i + 1}`, mimeType: c.mimeType!, data: c.data! })) : [];
          const event: Event = { type: "message-end", ...base, text: quoted?.presentation?.text ?? quoted?.text ?? text, ...(quoted?.quote ? { quote: quoted.quote } : {}), ...(quoted?.presentation ? { presentation: quoted.presentation } : {}),
            ...(images.length ? { images } : {}),
            ...(ev.message.role === "assistant" && msg.stopReason === "error"
              ? { outcome: "failed" as const, error: providerErrorCategory(msg.errorMessage) } : {}),
            ...(ev.message.role === "assistant" && msg.stopReason === "aborted"
              ? { outcome: "cancelled" as const } : {}),
          };
          if (hooks?.onMessageEnd) hooks.onMessageEnd(ev.message, event);
          else emit(event);
        }
        break;
      }
      case "message_update": {
        const inner = ev.assistantMessageEvent;
        if (inner.type === "text_delta") {
          emit({ type: "message-delta", sessionId: sid, text: inner.delta });
        } else if (inner.type === "thinking_delta") {
          emit({ type: "thinking-delta", sessionId: sid, text: inner.delta });
        }
        break;
      }
      case "tool_execution_start":
        emit({
          type: "tool-start",
          sessionId: sid,
          toolCallId: ev.toolCallId,
          toolName: ev.toolName,
          toolInput: JSON.stringify(ev.args ?? {}),
        });
        hooks?.onToolStart?.({
          toolCallId: ev.toolCallId,
          toolName: ev.toolName,
          input: ev.args,
        });
        break;
      case "tool_execution_update":
        emit({
          type: "tool-update",
          sessionId: sid,
          toolCallId: ev.toolCallId,
          toolName: ev.toolName,
          toolInput: JSON.stringify(ev.args ?? {}),
          toolResult: visibleToolResult(ev.partialResult),
        });
        break;
      case "tool_execution_end":
        emit({
          type: "tool-end",
          sessionId: sid,
          toolCallId: ev.toolCallId,
          toolName: ev.toolName,
          toolResult: visibleToolResult(ev.result),
          toolIsError: ev.isError,
        });
        hooks?.onToolEnd?.({
          toolCallId: ev.toolCallId,
          isError: ev.isError,
          sessionId: sid,
          ...(currentAssistantMessageId ? { messageId: currentAssistantMessageId } : {}),
        });
        break;
      case "agent_start":
        emit({ type: "agent-start", sessionId: sid });
        break;
      case "agent_end":
        // willRetry 的 agent-end 非终态（自动重试中）；真正结束时
        // 随后发 session-end（prompt 回调统一处理，见 main.ts）。
        emit({
          type: "agent-end",
          sessionId: sid,
          willRetry: ev.willRetry,
        });
        break;
      case "session_info_changed":
        emit({ type: "session-title-changed", sessionId: sid });
        break;
      case "thinking_level_changed":
        emit({
          type: "thinking-level-changed",
          sessionId: sid,
          thinkingLevel: ev.level,
        });
        break;
      case "compaction_start":
        emit({
          type: "compaction-start",
          sessionId: sid,
          compactionReason: ev.reason,
        });
        break;
      case "compaction_end": {
        const result = ev.result;
        emit({
          type: "compaction-end",
          sessionId: sid,
          compactionReason: ev.reason,
          compactionAborted: ev.aborted,
          willRetry: ev.willRetry,
          ...(result
            ? {
                compactionSummary: result.summary,
                firstKeptEntryId: result.firstKeptEntryId,
                tokensBefore: result.tokensBefore,
                estimatedTokensAfter: result.estimatedTokensAfter,
                compactionDetails: result.details,
              }
            : {}),
          ...(ev.errorMessage ? { error: ev.errorMessage } : {}),
        });
        break;
      }
      case "queue_update":
        emit({
          type: "queue-update",
          sessionId: sid,
          steering: ev.steering.length,
          followUp: ev.followUp.length,
        });
        break;
      default:
        // 其余 SDK 事件（bash_execution 等）v1 不转发；
        // UI 未识别的 type 也会忽略，后续版本按需扩展。
        break;
    }
  };
}
