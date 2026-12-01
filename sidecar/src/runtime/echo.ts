// Echo mock 会话（R-M0.1；R-M0.3 基准复用）。SC-2 从 session.ts 原样
// 迁出：mock 不属于「核心调度」职责，留在编排层会稀释 session.ts；
// session.ts 以 `export { echoSessionFactory } from "./runtime/echo"`
// 维持原导出面（main.ts 的 import 路径不变）。
import type { CompactionResult, Event, PromptImage, RolePurpose, SessionRequest } from "../protocol";
import type { LocalSession, PromptTurnContext, SessionFactory } from "../session";

let counter = 0;
const nextId = () =>
  `s-${Date.now().toString(36)}-${(counter++).toString(36)}`;

/** EchoSession：流式回发。两种模式：
 *  - 普通：切块 8ms/块回发（服务面回归测试用）。
 *  - bench：text 形如 "bench:<n>:<size>" 时，立即回发 n 个 size 字节
 *    事件，无间隔（吞吐/延迟度量用，R-M0.3）。 */
export class EchoSession implements LocalSession {
  readonly id: string;
  private readonly emit: (e: Event) => void;
  private closed = false;
  private aborted = false;
  private activePrompt = false;
  private steered: Array<{ text: string; quote?: string }> = [];

  constructor(id: string, emit: (e: Event) => void) {
    this.id = id;
    this.emit = emit;
  }

  async prompt(text: string, _images?: PromptImage[], _role?: RolePurpose, context?: PromptTurnContext): Promise<void> {
    if (this.closed) throw new Error("session closed");
    this.aborted = false;
    this.activePrompt = true;
    this.steered = [];
    try {
    const bench = /^bench:(\d+):(\d+)$/.exec(text);
    if (bench) {
      const n = Number(bench[1]);
      const size = Number(bench[2]);
      const chunk = "x".repeat(Math.max(1, size));
      for (let i = 0; i < n; i++) {
        this.emit({ type: "message-delta", sessionId: this.id, text: chunk });
      }
      // bench 模式不演完整回合（吞吐度量口径），终态由 main.ts 统一。
      return;
    }
    // 完整事件序列（协议 v1 面）：message 生命周期 + 回合。
    this.emit({ type: "agent-start", sessionId: this.id });
    this.emit({
      type: "message-start",
      sessionId: this.id,
      messageId: "user-1",
      role: "user",
    });
    this.emit({
      type: "message-end",
      sessionId: this.id,
      messageId: "user-1",
      role: "user",
      text,
		...(context?.quote ? { quote: context.quote } : {}),
    });
    this.emit({
      type: "message-start",
      sessionId: this.id,
      messageId: "assistant-1",
      role: "assistant",
    });
    this.emit({
      type: "tool-start",
      sessionId: this.id,
      toolCallId: "t1",
      toolName: "read",
      toolInput: "{}",
    });
    this.emit({
      type: "tool-end",
      sessionId: this.id,
      toolCallId: "t1",
      toolName: "tool read",
      toolResult: "{}",
    });
    const reply =
      `echo: ${text}` +
      `\n\n> Echo session (mock)。真实 Agent 会话走 piSessionFactory。` +
      `\n\n\`\`\`go\nfunc main() { println("sable sidecar") }\n\`\`\``;
    for (let i = 0; i < reply.length; i += 48) {
      if (this.aborted) break;
      const delta = reply.slice(i, i + 48);
      this.emit({
        type: "message-delta",
        sessionId: this.id,
        text: delta,
      });
      await Bun.sleep(8);
    }
    if (!this.aborted && this.steered.length > 0) {
      this.emit({
        type: "message-end",
        sessionId: this.id,
        messageId: "assistant-1",
        role: "assistant",
        text: reply,
      });
      let steerSeq = 0;
      while (!this.aborted && this.steered.length > 0) {
        const next = this.steered.shift()!;
        const nextText = next.text;
        steerSeq++;
        this.emit({ type: "message-start", sessionId: this.id, messageId: `user-steer-${steerSeq}`, role: "user" });
        this.emit({ type: "message-end", sessionId: this.id, messageId: `user-steer-${steerSeq}`, role: "user", text: nextText, ...(next.quote ? { quote: next.quote } : {}) });
        this.emit({ type: "message-start", sessionId: this.id, messageId: `assistant-steer-${steerSeq}`, role: "assistant" });
        const steerReply = `echo steer: ${nextText}`;
        this.emit({ type: "message-delta", sessionId: this.id, text: steerReply });
        this.emit({ type: "message-end", sessionId: this.id, messageId: `assistant-steer-${steerSeq}`, role: "assistant", text: steerReply });
      }
      this.emit({ type: "agent-end", sessionId: this.id });
      this.emit({ type: "session-end", sessionId: this.id });
      return;
    }
    this.emit({
      type: "message-end",
      sessionId: this.id,
      messageId: "assistant-1",
      role: "assistant",
      text: this.aborted ? "（已停止）" : reply,
    });
    this.emit({ type: "agent-end", sessionId: this.id });
    this.emit({ type: "session-end", sessionId: this.id });
    } finally {
      this.activePrompt = false;
    }
  }

  async steer(text: string, _images?: PromptImage[], quote?: string): Promise<boolean> {
    if (this.closed || this.aborted || !this.activePrompt) {
      return false;
    }
    this.steered.push({ text, quote });
    return true;
  }

  async abort(): Promise<void> {
    this.aborted = true;
  }

  setThinkingLevel(level: string): { level: string; available: string[] } {
    const available = ["off", "minimal", "low", "medium", "high"];
    return { level: available.includes(level) ? level : "off", available };
  }

  async compact(customInstructions?: string): Promise<CompactionResult> {
    if (this.closed) throw new Error("session closed");
    const result: CompactionResult = {
      summary: customInstructions ? `echo compact: ${customInstructions}` : "echo compact checkpoint",
      firstKeptEntryId: "echo-entry-1",
      tokensBefore: 0,
      estimatedTokensAfter: 0,
    };
    this.emit({
      type: "compaction-start",
      sessionId: this.id,
      compactionReason: "manual",
    });
    this.emit({
      type: "compaction-end",
      sessionId: this.id,
      compactionReason: "manual",
      compactionSummary: result.summary,
      firstKeptEntryId: result.firstKeptEntryId,
      tokensBefore: result.tokensBefore,
      estimatedTokensAfter: result.estimatedTokensAfter,
    });
    return result;
  }

  async close(): Promise<void> {
    this.closed = true;
  }
}

/** Echo 会话工厂：吞吐基准（R-M0.3）与无凭据环境使用。 */
export const echoSessionFactory: SessionFactory = async (req: SessionRequest, emit) => {
  void req;
  const id = req.sessionId ?? nextId();
  return { session: new EchoSession(id, emit) };
};
