// planning_* 工具组（PP-03 Task 4）：Agent 会话内操作清单/日程/提醒。
// 八个工具薄封装同一 PlanningStore（进程级，与 RPC 同域）；日期字符串
// → Unix 毫秒转换在此层。命名沿用 RPC 语义，无 delete（首版 YAGNI）。
import { Type as TypeBox } from "typebox";
import type { ToolDefinition } from "@earendil-works/pi-coding-agent";
import { PlanningStore } from "../planning/store";

interface ToolResult {
  content: Array<{ type: string; text?: string }>;
  isError?: boolean;
}

const ok = (text: string): ToolResult => ({ content: [{ type: "text", text }] });
const err = (text: string): ToolResult => ({ content: [{ type: "text", text }], isError: true });

/** 日期字符串 → Unix 毫秒；数字透传；非法报错文案（返回 NaN）。 */
function toMillis(v: unknown, name: string): number {
  if (typeof v === "number" && v > 0) return v;
  if (typeof v === "string") {
    const t = Date.parse(v);
    if (!Number.isNaN(t)) return t;
  }
  return NaN;
}

function fmtDate(ms?: number): string {
  if (!ms) return "";
  return new Date(ms).toISOString();
}

/** 组装 planning 工具面（store 注入便于测试；生产进程单例）。 */
export function planningToolsFor(store: PlanningStore): ToolDefinition[] {
  const wrap = (
    name: string,
    description: string,
    parameters: unknown,
    run: (params: Record<string, unknown>) => Promise<string>,
  ): ToolDefinition =>
    ({
      name,
      label: `planning/${name.replace(/^planning_/, "")}`,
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
    ...(["todo", "event", "reminder", "group", "tag"] as const).map(entity => wrap(
      `planning_delete_${entity}`, `删除${entity}；删除任务或日程同时删除关联提醒。`,
      TypeBox.Object({id: TypeBox.String()}), async p => { await store.change({entity,action:"delete",id:String(p.id)});return "已删除"; })),
    wrap("planning_restore_todo", "恢复已完成任务", TypeBox.Object({id:TypeBox.String()}), async p=>{await store.change({entity:"todo",action:"restore",id:String(p.id)});return "已恢复";}),
    wrap("planning_list_events", "按时间范围列出日程", TypeBox.Object({startAt:TypeBox.Optional(TypeBox.Number()),endAt:TypeBox.Optional(TypeBox.Number())}), async p=>JSON.stringify(await store.listEvents(p))),
    wrap("planning_snooze_reminder", "推迟提醒到指定时间",TypeBox.Object({id:TypeBox.String(),triggerAt:TypeBox.Number()}),async p=>{await store.change({entity:"reminder",action:"snooze",id:String(p.id),triggerAt:Number(p.triggerAt)});return "已推迟";}),
    wrap("planning_list_groups", "列出规划分组",TypeBox.Object({}),async()=>JSON.stringify(await store.listGroups())),
    wrap("planning_list_tags", "列出规划标签",TypeBox.Object({}),async()=>JSON.stringify(await store.listTags())),
    wrap("planning_create_group", "创建规划分组",TypeBox.Object({name:TypeBox.String(),scope:TypeBox.Union([TypeBox.Literal("todo"),TypeBox.Literal("calendar")])}),async p=>JSON.stringify(await store.createGroup(p as any))),
    wrap("planning_create_tag", "创建规划标签",TypeBox.Object({name:TypeBox.String()}),async p=>JSON.stringify(await store.createTag(p as any))),
    ...(["group","tag"] as const).map(entity=>wrap(`planning_update_${entity}`,`重命名${entity}`,TypeBox.Object({id:TypeBox.String(),name:TypeBox.String()}),async p=>{await store.change({entity,action:"update",id:String(p.id),name:String(p.name)});return "已更新";})),
    wrap("planning_update_event", "修改日程（完整替换，保留未改字段）",TypeBox.Object({id:TypeBox.String(),title:TypeBox.String(),startAt:TypeBox.Number(),endAt:TypeBox.Optional(TypeBox.Number()),allDay:TypeBox.Optional(TypeBox.Boolean()),notes:TypeBox.Optional(TypeBox.String()),groupId:TypeBox.Optional(TypeBox.String()),tagIds:TypeBox.Optional(TypeBox.Array(TypeBox.String()))}),async p=>JSON.stringify(await store.updateEvent(p as any))),
    wrap(
      "planning_create_todo",
      "创建清单项（待办）。dueAt 接受 Unix 毫秒或 ISO 日期字符串。priority: low|medium|high。",
      TypeBox.Object({
        title: TypeBox.String({ description: "清单标题" }),
        notes: TypeBox.Optional(TypeBox.String()),
        priority: TypeBox.Optional(TypeBox.Union([TypeBox.Literal("low"), TypeBox.Literal("medium"), TypeBox.Literal("high")])),
        groupId: TypeBox.Optional(TypeBox.String()),
        dueAt: TypeBox.Optional(TypeBox.Union([TypeBox.String(), TypeBox.Number()], { description: "截止时间（ISO 字符串或 Unix 毫秒）" })),
      }),
      async (p) => {
        const t = await store.createTodo({
          title: String(p.title),
          notes: p.notes ? String(p.notes) : undefined,
          priority: p.priority as "low" | "medium" | "high" | undefined,
          groupId: p.groupId ? String(p.groupId) : undefined,
          dueAt: p.dueAt === undefined ? undefined : toMillis(p.dueAt, "dueAt"),
        });
        return `已创建清单：${t.title}（id=${t.id}${t.dueAt ? `，截止 ${fmtDate(t.dueAt)}` : ""}）`;
      },
    ),
    wrap(
      "planning_list_todos",
      "列清单项。status 过滤 open|completed；dueBefore 只返回截止早于该时刻的项。",
      TypeBox.Object({
        status: TypeBox.Optional(TypeBox.Union([TypeBox.Literal("open"), TypeBox.Literal("completed")])),
        dueBefore: TypeBox.Optional(TypeBox.Union([TypeBox.String(), TypeBox.Number()])),
      }),
      async (p) => {
        const todos = await store.listTodos({
          status: p.status ? String(p.status) : undefined,
          dueBefore: p.dueBefore === undefined ? undefined : toMillis(p.dueBefore, "dueBefore"),
        });
        if (!todos.length) return "（无匹配清单项）";
        return todos
          .map((t) => `- [${t.status === "completed" ? "x" : " "}] ${t.title}（id=${t.id}${t.dueAt ? `，截止 ${fmtDate(t.dueAt)}` : ""}${t.priority ? `，${t.priority}` : ""}）`)
          .join("\n");
      },
    ),
    wrap(
      "planning_complete_todo",
      "完成一个清单项。",
      TypeBox.Object({ id: TypeBox.String({ description: "清单 id（todo-…）" }) }),
      async (p) => {
        await store.completeTodo(String(p.id));
        return `已完成：${p.id}`;
      },
    ),
    wrap(
      "planning_update_todo",
      "更新清单项（全量字段，零值即清除该字段；id 必填）。",
      TypeBox.Object({
        id: TypeBox.String(),
        title: TypeBox.String(),
        notes: TypeBox.Optional(TypeBox.String()),
        priority: TypeBox.Optional(TypeBox.Union([TypeBox.Literal("low"), TypeBox.Literal("medium"), TypeBox.Literal("high")])),
        groupId: TypeBox.Optional(TypeBox.String()),
        dueAt: TypeBox.Optional(TypeBox.Union([TypeBox.String(), TypeBox.Number()])),
      }),
      async (p) => {
        const t = await store.updateTodo({
          id: String(p.id),
          title: String(p.title),
          status: "open",
          notes: p.notes ? String(p.notes) : undefined,
          priority: p.priority as "low" | "medium" | "high" | undefined,
          groupId: p.groupId ? String(p.groupId) : undefined,
          dueAt: p.dueAt === undefined ? undefined : toMillis(p.dueAt, "dueAt"),
        });
        return `已更新：${t.title}（id=${t.id}）`;
      },
    ),
    wrap(
      "planning_create_event",
      "创建日程（startAt 必填；ISO 字符串或 Unix 毫秒）。",
      TypeBox.Object({
        title: TypeBox.String(),
        startAt: TypeBox.Union([TypeBox.String(), TypeBox.Number()]),
        endAt: TypeBox.Optional(TypeBox.Union([TypeBox.String(), TypeBox.Number()])),
        notes: TypeBox.Optional(TypeBox.String()),
      }),
      async (p) => {
        const startAt = toMillis(p.startAt, "startAt");
        if (Number.isNaN(startAt)) throw new Error("startAt 无法解析");
        const ev = await store.createEvent({
          title: String(p.title),
          startAt,
          endAt: p.endAt === undefined ? undefined : toMillis(p.endAt, "endAt"),
          notes: p.notes ? String(p.notes) : undefined,
        });
        return `已创建日程：${ev.title}（id=${ev.id}，开始 ${fmtDate(ev.startAt)}）`;
      },
    ),
    wrap(
      "planning_create_reminder",
      "为清单/日程创建定点提醒（targetType: todo|calendar_event；triggerAt 后 UI 侧到点弹系统通知）。",
      TypeBox.Object({
        targetType: TypeBox.Union([TypeBox.Literal("todo"), TypeBox.Literal("calendar_event")]),
        targetId: TypeBox.String(),
        triggerAt: TypeBox.Union([TypeBox.String(), TypeBox.Number()]),
      }),
      async (p) => {
        const triggerAt = toMillis(p.triggerAt, "triggerAt");
        if (Number.isNaN(triggerAt)) throw new Error("triggerAt 无法解析");
        const r = await store.createReminder({
          targetType: p.targetType as "todo" | "calendar_event",
          targetId: String(p.targetId),
          triggerAt,
        });
        return `已设提醒：${r.targetType}/${r.targetId} → ${fmtDate(triggerAt)}（id=${r.id}）`;
      },
    ),
    wrap(
      "planning_list_reminders",
      "列全部提醒（含已触发未确认）。",
      TypeBox.Object({}),
      async () => {
        const rems = await store.listReminders();
        if (!rems.length) return "（无提醒）";
        return rems.map((r) => `- ${r.acked ? "已确认" : "待触发"} ${fmtDate(r.triggerAt)} → ${r.targetType}/${r.targetId}（id=${r.id}）`).join("\n");
      },
    ),
    wrap(
      "planning_ack_reminder",
      "确认（关闭）一个提醒。",
      TypeBox.Object({ id: TypeBox.String() }),
      async (p) => {
        await store.ackReminder(String(p.id));
        return `已确认提醒：${p.id}`;
      },
    ),
  ];
}
