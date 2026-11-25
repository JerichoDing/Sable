import type { RpcContext, RpcHandler } from "./index";
import type { SideQuestionRequest, CancelSideQuestionRequest } from "../protocol";
import { SideQuestions } from "../runtime/side-question";

const owners = new WeakMap<AbortSignal, SideQuestions>();
function owner(ctx?: RpcContext) {
  if (!ctx?.signal) throw new Error("side questions require a live connection");
  let service = owners.get(ctx.signal);
  if (!service) { service = new SideQuestions(ctx); owners.set(ctx.signal, service); }
  return service;
}
export const sideQuestionRoutes: Record<string, RpcHandler> = {
  acknowledgeSideQuestion: async (params, ctx) => owner(ctx).acknowledge(params as CancelSideQuestionRequest),
  sideQuestion: async (params, ctx) => owner(ctx).ask(params as SideQuestionRequest),
  cancelSideQuestion: async (params, ctx) => owner(ctx).cancel(params as CancelSideQuestionRequest),
};
