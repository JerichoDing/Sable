// AskUser 挂起机制（PP-02 Task 2）：ask_user 工具把结构化选择题推给
// Go UI（question-request 事件）并挂起，等 resolveQuestion RPC 提交
// 用户选择后继续。与权限确认（permissions.ts）同构：每会话一个
// QuestionsGate，无超时（UI 不响应则等待；会话 abort/关闭时 flush
// 全部取消，避免死等）。业务校验在工具层（题目形状），裁决只认
// 配对的 questionId。
import { Type as TypeBox } from "typebox";
import type { Event, Question } from "../protocol";

/** flush 时挂起提问的取消值（区别于用户主动提交的答案）。 */
export const ANSWERS_CANCELLED = "__cancelled__";

type Resolver = (answers: Record<string, string> | typeof ANSWERS_CANCELLED) => void;

/** 一个会话的待答问题表：questionId → resolve。 */
export class QuestionsGate {
  private pending = new Map<string, Resolver>();
  private seq = 0;
  private sid = "pending";

  constructor(_sid: string, private readonly emit: (e: Event) => void) {}

  /** bind 在会话 id 确定后绑定（构造时先占位）。 */
  bind(sid: string) {
    this.sid = sid;
  }

  /** ask 推送题目并挂起；返回用户提交的答案（flush 时为取消值）。 */
  ask(questions: Question[]): Promise<Record<string, string> | typeof ANSWERS_CANCELLED> {
    const questionId = `q-${++this.seq}-${Date.now().toString(36)}`;
    this.emit({
      type: "question-request",
      sessionId: this.sid,
      questionId,
      questions,
    });
    return new Promise((resolve) => {
      this.pending.set(questionId, (answers) => {
        this.pending.delete(questionId);
        resolve(answers);
      });
    });
  }

  /** resolve 提交用户选择；未知 id（已清理/不存在）返回 false。 */
  resolve(questionId: string, answers: Record<string, string>): boolean {
    const fn = this.pending.get(questionId);
    if (!fn) return false;
    fn(answers);
    return true;
  }

  /** 清理全部挂起提问（会话关闭/abort 兜底；标记取消而非答案）。 */
  flush() {
    for (const [id, fn] of this.pending) {
      fn(ANSWERS_CANCELLED);
      this.pending.delete(id);
    }
  }

  /** 挂起数量（测试/诊断用）。 */
  get size(): number {
    return this.pending.size;
  }
}

interface ToolResult {
  content: Array<{ type: string; text?: string }>;
  isError?: boolean;
}

function ok(text: string): ToolResult {
  return { content: [{ type: "text", text }] };
}

function err(text: string): ToolResult {
  return { content: [{ type: "text", text }], isError: true };
}

/** 校验题目形状（业务校验在工具层；返回错误文案或空）。 */
function validateQuestions(input: unknown): string {
  const qs = input as { questions?: unknown };
  if (!Array.isArray(qs.questions) || qs.questions.length === 0) return "questions 必填（至少一道题）";
  if (qs.questions.length > 8) return "一次最多 8 道题";
  for (let i = 0; i < qs.questions.length; i++) {
    const q = qs.questions[i] as Partial<Question>;
    if (typeof q.question !== "string" || !q.question.trim()) return `第 ${i + 1} 题缺少 question`;
    if (!Array.isArray(q.options) || q.options.length < 2) return `第 ${i + 1} 题至少 2 个选项`;
    if (q.options.length > 8) return `第 ${i + 1} 题选项过多（≤8）`;
    for (const o of q.options as Array<{ label?: unknown }>) {
      if (typeof o?.label !== "string" || !o.label.trim()) return `第 ${i + 1} 题存在空选项 label`;
    }
  }
  return "";
}

/** 组装 ask_user 工具（会话级 gate 闭包绑定）。 */
export function askUserToolFor(gate: QuestionsGate): any {
  return {
    name: "ask_user",
    label: "ask/user",
    description:
      "向用户发起结构化选择题并等待其选择（UI 出交互横幅，用户提交后继续）。用于：需要用户决策、补充信息或确认偏好的分叉点。" +
      "questions 每题含 question（问题原文）、options（label + 可选 description）、multiSelect（默认单选）。" +
      "返回值为用户选择的 label（多选逗号连接）；用户取消时返回错误说明。",
    parameters: TypeBox.Object({
      questions: TypeBox.Array(
        TypeBox.Object({
          question: TypeBox.String({ description: "问题原文（将作为答案的键）" }),
          header: TypeBox.Optional(TypeBox.String({ description: "短标题（横幅展示）" })),
          multiSelect: TypeBox.Optional(TypeBox.Boolean({ description: "允许多选，默认 false" })),
          options: TypeBox.Array(
            TypeBox.Object({
              label: TypeBox.String({ description: "选项标签" }),
              description: TypeBox.Optional(TypeBox.String({ description: "选项说明" })),
            }),
            { minItems: 2, maxItems: 8 },
          ),
        }),
        { minItems: 1, maxItems: 8 },
      ),
    }),
    async execute(_toolCallId: string, params: unknown): Promise<ToolResult> {
      const invalid = validateQuestions(params);
      if (invalid) return err(invalid);
      const questions = (params as { questions: Question[] }).questions;
      const answers = await gate.ask(questions);
      if (answers === ANSWERS_CANCELLED) {
        return err("用户取消了本次提问（会话被停止或中断）");
      }
      const lines = questions.map((q) => `${q.question} → ${answers[q.question] ?? "（未回答）"}`);
      return ok(`用户选择：\n${lines.join("\n")}`);
    },
  };
}
