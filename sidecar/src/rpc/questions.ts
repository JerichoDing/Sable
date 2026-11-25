// AskUser 域 handlers：resolveQuestion。
// why: 与 permissions 域同构（pending map 在 QuestionsGate，路由只做
// 会话定位与参数校验）；Echo 会话无 questions 能力 → 与 permissions
// 同样报未知请求。
import type { ResolveQuestionRequest } from "../protocol";
import { lifecycleFor } from "../runtime/session-lifecycle";
import type { RpcHandler } from "./index";

export const questionRoutes: Record<string, RpcHandler> = {
  async resolveQuestion(params, ctx): Promise<Record<string, never>> {
    const p = (params ?? {}) as ResolveQuestionRequest;
    if (!p.sessionId) throw new Error("sessionId is required");
    if (!p.questionId) throw new Error("questionId is required");
    if (!p.answers || typeof p.answers !== "object" || Array.isArray(p.answers) || Object.keys(p.answers).length === 0 || Object.values(p.answers).some(answer => typeof answer !== "string")) {
      throw new Error("answers is required");
    }
    const session = lifecycleFor(ctx!).session(ctx!,p.sessionId);
    if (!session) throw new Error(`unknown session: ${p.sessionId}`);
    if (!session.questions) {
      throw new Error(`unknown question: ${p.questionId}`);
    }
    if (!session.questions.resolve(p.questionId, p.answers)) {
      throw new Error(`unknown question: ${p.questionId}`);
    }
    return {};
  },
};
