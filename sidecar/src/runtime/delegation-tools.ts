// Plan 05: Collaboration delegation tools (11 tools) + agent_before_settle boundary extension.
// All state, child session lifecycle, and concurrency belong to Go internal/orchestration/collab
// via NativeBridge v2 ("collab"). Team Bot sessions (scoped) and child delegation sessions
// (triggeredBy === "delegation") never mount delegate_* tools.
import { arr, bool, num, obj, oneOf, opt, str } from "@earendil-works/pi-schema";
import type {
  AgentBeforeSettleEvent,
  BoundaryResult as SdkBoundaryResult,
  ExtensionAPI,
  ToolDefinition,
} from "@earendil-works/pi-coding-agent";
import type { NativeSession } from "../native/bridge";

export interface DelegationToolsOptions {
  noDelegation?: boolean;
  readOnly?: boolean;
  scoped?: boolean;
  triggeredBy?: string;
}

const COLLAB_WAIT_BUFFER_MS = 30_000;
const COLLAB_WAIT_MAX_TIMEOUT_MS = 7_230_000;
const COLLAB_RESULT_CUSTOM_TYPE = "sable-collaboration-result";

const itemSchema = obj({
  task: str({ description: "自包含的完整子任务说明（子会话无父上下文）" }),
  title: opt(str({ description: "看板标题" })),
  role: opt(oneOf(["explore", "research", "implement", "review", "custom"])),
  expectedOutput: opt(str({ description: "期望返回格式/要点" })),
  modelId: opt(str({ description: "可选子 Agent 模型 ID" })),
  model: opt(str({ description: "可选子 Agent 模型 ID（同 modelId）" })),
  thinkingLevel: opt(str({ description: "可选思考深度（off|minimal|low|medium|high|xhigh）" })),
});

export function canMountDelegationTools(
  native?: NativeSession,
  opts: DelegationToolsOptions = {},
): boolean {
  if (!native?.has("collab")) return false;
  if (opts.noDelegation || opts.readOnly || opts.scoped) return false;
  if (opts.triggeredBy === "delegation") return false;
  return true;
}

/** Build the 11 collab delegation tools routed through Go NativeHost ("collab"). */
export function delegationToolsFor(
  native?: NativeSession,
  opts: DelegationToolsOptions = {},
): ToolDefinition[] {
  if (!canMountDelegationTools(native, opts) || !native) {
    return [];
  }

  const wrap = (
    name: string,
    action: string,
    description: string,
    parameters: unknown,
    timeoutMsFor?: (params: Record<string, unknown>) => number | undefined,
  ): ToolDefinition =>
    ({
      name,
      label: `collab/${action}`,
      description,
      parameters,
      async execute(toolCallId: string, params: unknown, signal?: AbortSignal) {
        if (signal?.aborted) throw new Error(`${name} cancelled`);
        const raw = (params && typeof params === "object" ? params : {}) as Record<string, unknown>;
        const payload =
          action === "delegate" || action === "delegate_batch"
            ? { toolCallId, ...raw }
            : raw;
        const timeoutMs = timeoutMsFor?.(raw);
        const result = await native.call("collab", action, payload, signal, timeoutMs);
        return {
          content: [{ type: "text" as const, text: JSON.stringify(result) }],
          details: { action },
        };
      },
    }) as unknown as ToolDefinition;

  const waitTimeoutMs = (p: Record<string, unknown>): number => {
    const secs = typeof p.timeoutSeconds === "number" && Number.isFinite(p.timeoutSeconds) && p.timeoutSeconds > 0
      ? Math.min(7200, Math.trunc(p.timeoutSeconds))
      : 3600;
    return Math.min(COLLAB_WAIT_MAX_TIMEOUT_MS, secs * 1000 + COLLAB_WAIT_BUFFER_MS);
  };

  return [
    wrap(
      "list_available_agent_models",
      "models",
      "列出当前可分配给协作子 Agent 的已配置模型列表。",
      obj({}),
    ),
    wrap(
      "delegate_agent",
      "delegate",
      "派发一个协作子 Agent 并行执行独立子任务。派发即返回（不等待）；完成后用 wait_for_delegations 收敛。子任务说明必须自包含。",
      itemSchema,
    ),
    wrap(
      "delegate_agents",
      "delegate_batch",
      "批量派发多个协作子 Agent（各自独立并行）。派发即返回；完成后用 wait_for_delegations 统一收敛。",
      obj({
        items: arr(itemSchema, { description: "子任务列表（每项自包含）" }),
        sharedContext: opt(str({ description: "各子任务共用的背景信息（会拼入任务说明）" })),
      }),
    ),
    wrap(
      "wait_for_delegations",
      "wait",
      "等待协作子 Agent 收敛（屏障）。默认等全部完成；mode=any 时至少 minCompleted 个完成即返回；若有子 Agent 因 ask_user 阻塞会立即唤醒父会话。",
      obj({
        ids: opt(arr(str(), { description: "要等的委派 ID；缺省=本会话当前活跃范围全部未终态" })),
        mode: opt(oneOf(["all", "any"])),
        minCompleted: opt(num({ description: "mode=any 时最少完成数（默认 1）" })),
        timeoutSeconds: opt(num({ description: "最长等待秒（默认 3600，上限 7200）" })),
      }),
      waitTimeoutMs,
    ),
    wrap(
      "list_delegations",
      "list",
      "列出本会话的协作子 Agent（含状态、角色、标题与结果预览）。",
      obj({
        includeCompleted: opt(bool({ description: "是否包含已完成项，默认 true" })),
      }),
    ),
    wrap(
      "get_delegation_results",
      "get",
      "按 ID 精读委派结果。full=true 时只允许单个 ID；支持按 preview/full 模式读取。",
      obj({
        ids: arr(str(), { description: "委派 ID 列表" }),
        full: opt(bool({ description: "读全文（单 ID）" })),
      }),
    ),
    wrap(
      "set_delegation_thinking_level",
      "set_thinking_level",
      "调整指定协作子 Agent 的思考深度。",
      obj({
        id: str({ description: "委派 ID" }),
        thinkingLevel: str({ description: "思考深度（off|minimal|low|medium|high|xhigh）" }),
      }),
    ),
    wrap(
      "stop_delegation",
      "stop",
      "停止一个协作子 Agent（running/pending/blocked 均可）。",
      obj({ id: str({ description: "委派 ID" }) }),
    ),
    wrap(
      "stop_delegations",
      "stop_batch",
      "批量停止协作子 Agent。",
      obj({ ids: arr(str(), { description: "委派 ID 列表" }) }),
    ),
    wrap(
      "answer_delegation_question",
      "answer",
      "回答处于 blocked 状态的协作子 Agent 通过 ask_user 提出的阻塞问题并恢复其执行。",
      obj({
        id: str({ description: "委派 ID" }),
        answer: str({ description: "给子 Agent 的回答文本" }),
        answers: opt(arr(str(), { description: "多题场景下的逐题回答" })),
      }),
    ),
    wrap(
      "continue_delegation",
      "continue",
      "向已完成的协作子 Agent 追加后续指令（子会话保留完整上下文）。",
      obj({
        id: str({ description: "委派 ID" }),
        message: str({ description: "追加指令" }),
      }),
    ),
  ];
}

export interface CollabReceipt {
  id: string;
  status: string;
  turnCount: number;
}

interface CollabBoundaryResponse {
  settled?: boolean;
  continue?: boolean;
  status?: string;
  results?: unknown[];
  blocked?: unknown[];
  blockerText?: string;
  pendingIds?: string[];
  receipts?: CollabReceipt[];
  summary?: string;
}

/**
 * Plan 05: agent_before_settle forced-convergence extension.
 * Before a parent run settles normally, consults Go `collab.boundary` with already-delivered
 * receipts. If active children are still running, Go blocks until they finish or block on ask_user;
 * any undelivered results or blockers are injected as a hidden `sable-collaboration-result`
 * custom_message with `continue: true` so the parent must synthesize them before finishing.
 */
export function buildCollabBoundaryExtension(native?: NativeSession, opts: DelegationToolsOptions = {}) {
  const deliveredReceipts: CollabReceipt[] = [];

  return {
    factory(pi: ExtensionAPI) {
      if (!canMountDelegationTools(native, opts) || !native) return;

      pi.on("agent_before_settle", async (event: AgentBeforeSettleEvent): Promise<SdkBoundaryResult | undefined> => {
        // Never block abort/error settlement — let cancellation complete immediately.
        if (event.outcome !== "completed") return undefined;

        let res: CollabBoundaryResponse;
        try {
          res = (await native.call(
            "collab",
            "boundary",
            { receipts: deliveredReceipts },
            undefined,
            COLLAB_WAIT_MAX_TIMEOUT_MS,
          )) as CollabBoundaryResponse;
        } catch {
          return undefined;
        }

        if (!res || res.settled || !res.continue) {
          return undefined;
        }

        if (Array.isArray(res.receipts) && res.receipts.length > 0) {
          for (const r of res.receipts) {
            if (!deliveredReceipts.some((x) => x.id === r.id && x.status === r.status && x.turnCount === r.turnCount)) {
              deliveredReceipts.push(r);
            }
          }
        }

        const parts: string[] = [];
        if (res.blockerText) {
          parts.push(res.blockerText);
        }
        if (res.summary) {
          parts.push(res.summary);
        }
        if (parts.length === 0) {
          parts.push(JSON.stringify({
            status: res.status ?? "converged",
            results: res.results ?? [],
            blocked: res.blocked ?? [],
            pendingIds: res.pendingIds ?? [],
          }));
        }

        return {
          continue: true,
          entries: [
            {
              type: "custom_message",
              customType: COLLAB_RESULT_CUSTOM_TYPE,
              content: parts.join("\n\n"),
              display: false,
              details: {
                status: res.status ?? "converged",
                receipts: res.receipts ?? [],
                pendingIds: res.pendingIds ?? [],
              },
            },
          ],
        };
      });
    },
  };
}
