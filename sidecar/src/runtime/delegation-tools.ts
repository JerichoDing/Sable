// delegation_* 工具组（PP-06 Task 4）：父会话 Agent 的协作子 Agent 面。
// 纪律（描述里对 Agent 明示）：派发即返回不等待；结果靠
// wait_for_delegations 屏障收敛；精读用 get_delegation_results 按需。
// 工具组只在父会话挂载——engine spawn 子会话时不挂本组（防递归委派，
// D-PP6c）。
import { Type as TypeBox } from "typebox";
import type { ToolDefinition } from "@earendil-works/pi-coding-agent";
import type { DelegationEngine } from "../delegation/engine";

interface ToolResult {
  content: Array<{ type: string; text?: string }>;
  isError?: boolean;
}

const ok = (text: string): ToolResult => ({ content: [{ type: "text", text }] });
const err = (text: string): ToolResult => ({ content: [{ type: "text", text }], isError: true });

/** 委派项 schema（单发与批量共用）。 */
const itemSchema = TypeBox.Object({
  task: TypeBox.String({ description: "自包含的完整子任务说明（子会话无父上下文）" }),
  title: TypeBox.Optional(TypeBox.String({ description: "看板标题" })),
  role: TypeBox.Optional(TypeBox.Union([
    TypeBox.Literal("explore"), TypeBox.Literal("research"), TypeBox.Literal("implement"),
    TypeBox.Literal("review"), TypeBox.Literal("custom"),
  ])),
  expectedOutput: TypeBox.Optional(TypeBox.String({ description: "期望返回格式/要点" })),
  model: TypeBox.Optional(TypeBox.String({ description: "可选子 Agent 模型 ID" })),
});

/** 组装 delegation 工具面（engine 由调用方构造注入——父会话 id 绑定）。 */
export function delegationToolsFor(engine: DelegationEngine): ToolDefinition[] {
  const wrap = (
    name: string,
    description: string,
    parameters: unknown,
    run: (params: Record<string, unknown>) => Promise<string>,
  ): ToolDefinition =>
    ({
      name,
      label: `collab/${name.replace(/^delegate_/, "").replace(/^delegations$/, "list")}`,
      description,
      parameters,
      async execute(_id: string, params: unknown) {
        try {
          return ok(await run((params ?? {}) as Record<string, unknown>));
        } catch (e) {
          return err(e instanceof Error ? e.message : String(e));
        }
      },
    }) as unknown as ToolDefinition;

  return [
    wrap(
      "delegate_agent",
      "派发一个协作子 Agent 并行执行独立子任务。派发即返回（不等待）；完成后用 wait_for_delegations 收敛。子任务说明必须自包含。",
      TypeBox.Object({ ...itemSchema.properties }),
      async (p) => {
        const d = await engine.start({
          parentId: engine.parentId(),
          task: String(p.task ?? ""),
          title: p.title as string | undefined,
          role: p.role as string | undefined,
          expectedOutput: p.expectedOutput as string | undefined,
          model: p.model as string | undefined,
        });
        return `已派发 ${d.id}（${d.status}）。用 wait_for_delegations 等待，get_delegation_results 精读。`;
      },
    ),
    wrap(
      "delegate_agents",
      "批量派发多个协作子 Agent（各自独立并行）。派发即返回；完成后用 wait_for_delegations 统一收敛。",
      TypeBox.Object({
        items: TypeBox.Array(itemSchema, { description: "子任务列表（每项自包含）" }),
        sharedContext: TypeBox.Optional(TypeBox.String({ description: "各子任务共用的背景信息（会拼入任务说明）" })),
      }),
      async (p) => {
        const items = (p.items ?? []) as Array<Record<string, unknown>>;
        if (!Array.isArray(items) || items.length === 0) return "items 为空";
        const shared = typeof p.sharedContext === "string" ? p.sharedContext : "";
        const ids: string[] = [];
        for (const it of items) {
          const task = shared ? `【共享背景】${shared}\n\n【任务】${String(it.task ?? "")}` : String(it.task ?? "");
          const d = await engine.start({
            parentId: engine.parentId(),
            task,
            title: it.title as string | undefined,
            role: it.role as string | undefined,
            expectedOutput: it.expectedOutput as string | undefined,
            model: it.model as string | undefined,
          });
          ids.push(d.id);
        }
        return `已批量派发 ${ids.length} 个：${ids.join(", ")}。`;
      },
    ),
    wrap(
      "wait_for_delegations",
      "等待协作子 Agent 收敛（屏障）。默认等全部完成；mode=any 时至少 minCompleted 个完成即返回。未完成的返回其当前状态。",
      TypeBox.Object({
        ids: TypeBox.Optional(TypeBox.Array(TypeBox.String(), { description: "要等的委派 ID；缺省=本会话全部未终态" })),
        mode: TypeBox.Optional(TypeBox.Union([TypeBox.Literal("all"), TypeBox.Literal("any")])),
        minCompleted: TypeBox.Optional(TypeBox.Number({ description: "mode=any 时最少完成数（默认 1）" })),
        timeoutSeconds: TypeBox.Optional(TypeBox.Number({ description: "最长等待秒（默认 3600，上限 7200）" })),
      }),
      async (p) => {
        const mode = p.mode === "any" ? "any" : "all";
        const minCompleted = Math.max(1, Number(p.minCompleted ?? 1));
        const timeoutMs = Math.min(7200, Number(p.timeoutSeconds ?? 3600)) * 1000;
        const wantIds = Array.isArray(p.ids) ? (p.ids as string[]) : null;
        const TERMINAL = new Set(["completed", "failed", "stopped", "interrupted"]);
        const deadline = Date.now() + timeoutMs;
        for (;;) {
          const all = (await engine.listForParent()).filter(
            (d) => !wantIds || wantIds.includes(d.id),
          );
          const active = all.filter((d) => !TERMINAL.has(d.status));
          const completed = all.filter((d) => d.status === "completed").length;
          const converged =
            mode === "all" ? active.length === 0 : completed >= Math.min(minCompleted, all.length || 1);
          if (converged) {
            return all
              .map((d) => `${d.id} ${d.status}${d.resultPreview ? "：" + d.resultPreview.slice(0, 200) : ""}`)
              .join("\n");
          }
          if (Date.now() >= deadline) {
            return `等待超时（${timeoutMs / 1000}s）。当前状态：\n${all.map((d) => `${d.id} ${d.status}`).join("\n")}`;
          }
          await Bun.sleep(500);
        }
      },
    ),
    wrap(
      "get_delegation_results",
      "按 ID 精读委派结果全文。full=true 时只允许一个 ID。",
      TypeBox.Object({
        ids: TypeBox.Array(TypeBox.String(), { description: "委派 ID 列表" }),
        full: TypeBox.Optional(TypeBox.Boolean({ description: "读全文（单 ID）" })),
      }),
      async (p) => {
        const ids = (p.ids ?? []) as string[];
        if (ids.length === 0) return "ids 为空";
        const full = p.full === true;
        if (full && ids.length > 1) return "full 只允许单个 ID";
        const out: string[] = [];
        for (const id of ids) {
          const r = await engine.resultOf(id, full);
          out.push(r === null ? `${id} 不存在` : r);
        }
        return out.join("\n\n---\n\n");
      },
    ),
    wrap(
      "list_delegations",
      "列出本会话的协作子 Agent（含状态与结果预览）。",
      TypeBox.Object({}),
      async () => {
        const list = await engine.listForParent();
        if (list.length === 0) return "（无委派）";
        return list.map((d) => `${d.id} [${d.status}] ${d.title ?? d.task.slice(0, 40)}`).join("\n");
      },
    ),
    wrap(
      "stop_delegation",
      "停止一个协作子 Agent（running/pending 均可）。",
      TypeBox.Object({ id: TypeBox.String() }),
      async (p) => {
        const d = await engine.stop(String(p.id ?? ""));
        return `已停止 ${d.id}（${d.status}）`;
      },
    ),
    wrap(
      "stop_delegations",
      "批量停止协作子 Agent。",
      TypeBox.Object({ ids: TypeBox.Array(TypeBox.String()) }),
      async (p) => {
        const ids = (p.ids ?? []) as string[];
        const out: string[] = [];
        for (const id of ids) {
          try {
            const d = await engine.stop(id);
            out.push(`${id}: ${d.status}`);
          } catch (e) {
            out.push(`${id}: ${e instanceof Error ? e.message : String(e)}`);
          }
        }
        return out.join("\n");
      },
    ),
    wrap(
      "continue_delegation",
      "向已完成的协作子 Agent 追加后续指令（会话保留完整上下文）。",
      TypeBox.Object({
        id: TypeBox.String(),
        message: TypeBox.String({ description: "追加指令" }),
      }),
      async (p) => {
        const d = await engine.continue(String(p.id ?? ""), String(p.message ?? ""));
        return `已续派 ${d.id}（${d.status}）`;
      },
    ),
  ];
}
