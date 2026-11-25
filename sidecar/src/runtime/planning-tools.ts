// planning_* 工具组（Plan 01）：25 个个人任务与日程工具，统一经 NativeBridge v2 ("planning")
// 路由至 Go SQLite 权威数据层（internal/planning/host.go）。
import { arr, bool, num, obj, oneOf, opt, str, union, type Properties } from "@earendil-works/pi-schema";
import type { ToolDefinition } from "@earendil-works/pi-coding-agent";
import type { NativeSession } from "../native/bridge";

export interface PlanningToolsOptions {
  readOnly?: boolean;
  planningEnabled?: boolean;
  calendarEnabled?: boolean;
}

const READ_ONLY_ACTIONS = new Set([
  "list_todos",
  "get_todo",
  "list_calendar_events",
  "get_calendar_event",
  "list_groups",
  "list_tags",
  "list_active_reminders",
]);

const CALENDAR_ACTIONS = new Set([
  "list_calendar_events",
  "get_calendar_event",
  "create_calendar_event",
  "update_calendar_event",
  "delete_calendar_event",
]);

/** Convert ISO date string or Unix ms number into Unix ms; throws on invalid input. */
function parseTimestamp(value: unknown, field: string): number {
  if (typeof value === "number" && Number.isFinite(value) && value > 0) {
    return Math.trunc(value);
  }
  if (typeof value === "string") {
    const trimmed = value.trim();
    if (trimmed !== "") {
      const parsed = Date.parse(trimmed);
      if (!Number.isNaN(parsed)) return parsed;
    }
  }
  throw new Error(`${field} 无法解析为有效时间（需 ISO 日期字符串或 Unix 毫秒）`);
}

function parseOptionalTimestamp(value: unknown, field: string): number | null | undefined {
  if (value === undefined) return undefined;
  if (value === null || value === "") return null;
  return parseTimestamp(value, field);
}

/** Build the 25 planning_* Pi Agent tools backed by Go NativeHost ("planning"). */
export function planningToolsFor(
  native?: NativeSession,
  opts: PlanningToolsOptions = {},
): ToolDefinition[] {
  if (opts.planningEnabled === false || !native?.has("planning")) {
    return [];
  }
  const readOnly = opts.readOnly === true;
  const calendarEnabled = opts.calendarEnabled !== false;

  const tsSchema = union([str(), num()], { description: "ISO 8601 日期字符串或 Unix 毫秒时间戳" });

  const specs: Array<{
    action: string;
    description: string;
    fields: Properties;
    normalize?: (p: Record<string, unknown>) => Record<string, unknown>;
  }> = [
    // --- Todo (6) ---
    {
      action: "list_todos",
      description: "按状态、分组、标签或截止时间筛选待办清单项。",
      fields: {
        status: opt(oneOf(["open", "completed", "all"])),
        groupId: opt(str()),
        tagId: opt(str()),
        dueBefore: opt(tsSchema),
        dueAfter: opt(tsSchema),
        search: opt(str()),
        limit: opt(num({ minimum: 1, maximum: 500 })),
      },
      normalize: (p) => ({
        ...p,
        ...(p.dueBefore !== undefined ? { dueBefore: parseTimestamp(p.dueBefore, "dueBefore") } : {}),
        ...(p.dueAfter !== undefined ? { dueAfter: parseTimestamp(p.dueAfter, "dueAfter") } : {}),
      }),
    },
    {
      action: "get_todo",
      description: "按 ID 读取单条待办清单详情（含 updatedAt 乐观锁版本与关联信息）。",
      fields: { id: str({ description: "待办 ID" }) },
    },
    {
      action: "create_todo",
      description: "创建待办清单项。dueAt 接受 ISO 字符串或 Unix 毫秒；priority 为 none|low|medium|high。",
      fields: {
        title: str({ description: "待办标题" }),
        notes: opt(str()),
        priority: opt(oneOf(["none", "low", "medium", "high"])),
        groupId: opt(str()),
        tagIds: opt(arr(str())),
        dueAt: opt(tsSchema),
        hasDueTime: opt(bool()),
        projectRoot: opt(str()),
      },
      normalize: (p) => ({
        ...p,
        ...(p.dueAt !== undefined ? { dueAt: parseTimestamp(p.dueAt, "dueAt") } : {}),
      }),
    },
    {
      action: "update_todo",
      description: "局部 Patch 更新待办清单项（仅修改传入字段，未传字段保持原样；可传 expectedUpdatedAt 做乐观锁校验）。",
      fields: {
        id: str(),
        title: opt(str()),
        notes: opt(str()),
        priority: opt(oneOf(["none", "low", "medium", "high"])),
        groupId: opt(union([str(), oneOf([""])])),
        tagIds: opt(arr(str())),
        dueAt: opt(union([str(), num()])),
        clearDueAt: opt(bool()),
        hasDueTime: opt(bool()),
        projectRoot: opt(str()),
        expectedUpdatedAt: opt(num()),
      },
      normalize: (p) => {
        const out: Record<string, unknown> = { id: p.id };
        if (p.title !== undefined) out.title = p.title;
        if (p.notes !== undefined) out.notes = p.notes;
        if (p.priority !== undefined) out.priority = p.priority;
        if (p.groupId !== undefined) out.groupId = p.groupId === "" ? null : p.groupId;
        if (p.tagIds !== undefined) out.tagIds = p.tagIds;
        if (p.clearDueAt === true) {
          out.dueAt = null;
        } else if (p.dueAt !== undefined) {
          out.dueAt = parseOptionalTimestamp(p.dueAt, "dueAt");
        }
        if (p.hasDueTime !== undefined) out.hasDueTime = p.hasDueTime;
        if (p.projectRoot !== undefined) out.projectRoot = p.projectRoot;
        if (p.expectedUpdatedAt !== undefined) out.expectedUpdatedAt = p.expectedUpdatedAt;
        return out;
      },
    },
    {
      action: "complete_todo",
      description: "标记待办完成或恢复未完成（completed 默认 true）。",
      fields: {
        id: str(),
        completed: opt(bool()),
        expectedUpdatedAt: opt(num()),
      },
    },
    {
      action: "delete_todo",
      description: "删除待办清单项（关联提醒同步删除；需确认，无人值守不可删除）。",
      fields: { id: str() },
    },

    // --- Calendar (5) ---
    {
      action: "list_calendar_events",
      description: "按时间区间或分组列出日程事件。",
      fields: {
        startAt: opt(tsSchema),
        endAt: opt(tsSchema),
        groupId: opt(str()),
        tagId: opt(str()),
        search: opt(str()),
        limit: opt(num({ minimum: 1, maximum: 500 })),
      },
      normalize: (p) => ({
        ...p,
        ...(p.startAt !== undefined ? { startAt: parseTimestamp(p.startAt, "startAt") } : {}),
        ...(p.endAt !== undefined ? { endAt: parseTimestamp(p.endAt, "endAt") } : {}),
      }),
    },
    {
      action: "get_calendar_event",
      description: "按 ID 读取单条日程事件详情。",
      fields: { id: str() },
    },
    {
      action: "create_calendar_event",
      description: "创建日程事件（startAt 必填，接受 ISO 字符串或 Unix 毫秒）。",
      fields: {
        title: str(),
        notes: opt(str()),
        location: opt(str()),
        startAt: tsSchema,
        endAt: opt(tsSchema),
        allDay: opt(bool()),
        groupId: opt(str()),
        tagIds: opt(arr(str())),
      },
      normalize: (p) => ({
        ...p,
        startAt: parseTimestamp(p.startAt, "startAt"),
        ...(p.endAt !== undefined ? { endAt: parseTimestamp(p.endAt, "endAt") } : {}),
      }),
    },
    {
      action: "update_calendar_event",
      description: "局部 Patch 更新日程事件（仅修改传入字段；支持 expectedUpdatedAt 乐观锁）。",
      fields: {
        id: str(),
        title: opt(str()),
        notes: opt(str()),
        location: opt(str()),
        startAt: opt(tsSchema),
        endAt: opt(tsSchema),
        allDay: opt(bool()),
        groupId: opt(str()),
        tagIds: opt(arr(str())),
        expectedUpdatedAt: opt(num()),
      },
      normalize: (p) => ({
        ...p,
        ...(p.startAt !== undefined ? { startAt: parseTimestamp(p.startAt, "startAt") } : {}),
        ...(p.endAt !== undefined ? { endAt: parseTimestamp(p.endAt, "endAt") } : {}),
      }),
    },
    {
      action: "delete_calendar_event",
      description: "删除日程事件（关联提醒同步删除；需确认，无人值守不可删除）。",
      fields: { id: str() },
    },

    // --- Group (4) ---
    {
      action: "list_groups",
      description: "列出待办或日程分组（kind 可选：todo|calendar）。",
      fields: { kind: opt(oneOf(["todo", "calendar"])) },
    },
    {
      action: "create_group",
      description: "创建待办或日程分组。",
      fields: {
        name: str(),
        kind: oneOf(["todo", "calendar"]),
        color: opt(str()),
      },
    },
    {
      action: "update_group",
      description: "更新分组名称、颜色或排序。",
      fields: {
        id: str(),
        kind: opt(oneOf(["todo", "calendar"])),
        name: opt(str()),
        color: opt(str()),
        sortOrder: opt(num()),
      },
    },
    {
      action: "delete_group",
      description: "删除分组（需确认，无人值守不可删除）。",
      fields: {
        id: str(),
        kind: opt(oneOf(["todo", "calendar"])),
      },
    },

    // --- Tag (4) ---
    {
      action: "list_tags",
      description: "列出所有规划标签。",
      fields: {},
    },
    {
      action: "create_tag",
      description: "创建规划标签。",
      fields: {
        name: str(),
        color: opt(str()),
      },
    },
    {
      action: "update_tag",
      description: "更新规划标签名称或颜色。",
      fields: {
        id: str(),
        name: opt(str()),
        color: opt(str()),
      },
    },
    {
      action: "delete_tag",
      description: "删除规划标签（需确认，无人值守不可删除）。",
      fields: { id: str() },
    },

    // --- Reminder (6) ---
    {
      action: "list_active_reminders",
      description: "列出当前活跃（未确认）的提醒列表。",
      fields: {},
    },
    {
      action: "create_reminder",
      description: "为待办或日程创建提醒（支持指定 triggerAt 或相对 offsetMinutes）。",
      fields: {
        targetType: oneOf(["todo", "calendar_event"]),
        targetId: str(),
        triggerAt: opt(tsSchema),
        offsetMinutes: opt(num()),
      },
      normalize: (p) => ({
        ...p,
        ...(p.triggerAt !== undefined ? { triggerAt: parseTimestamp(p.triggerAt, "triggerAt") } : {}),
      }),
    },
    {
      action: "update_reminder",
      description: "更新提醒的触发时间或提前分钟数。",
      fields: {
        id: str(),
        triggerAt: opt(tsSchema),
        offsetMinutes: opt(num()),
      },
      normalize: (p) => ({
        ...p,
        ...(p.triggerAt !== undefined ? { triggerAt: parseTimestamp(p.triggerAt, "triggerAt") } : {}),
      }),
    },
    {
      action: "acknowledge_reminder",
      description: "确认并关闭一条提醒。",
      fields: { id: str() },
    },
    {
      action: "snooze_reminder",
      description: "将提醒延后指定分钟数（默认 15 分钟）。",
      fields: {
        id: str(),
        minutes: num({ minimum: 1, maximum: 10080 }),
      },
    },
    {
      action: "delete_reminder",
      description: "删除一条提醒（需确认，无人值守不可删除）。",
      fields: { id: str() },
    },
  ];

  return specs
    .filter((spec) => {
      if (!calendarEnabled && CALENDAR_ACTIONS.has(spec.action)) return false;
      if (readOnly && !READ_ONLY_ACTIONS.has(spec.action)) return false;
      return true;
    })
    .map((spec) => ({
      name: `planning_${spec.action}`,
      label: `planning/${spec.action}`,
      description: spec.description,
      parameters: obj(spec.fields),
      async execute(_id: string, params: unknown, signal?: AbortSignal) {
        if (signal?.aborted) throw new Error("planning operation cancelled");
        const raw = (params ?? {}) as Record<string, unknown>;
        const args = spec.normalize ? spec.normalize(raw) : raw;
        const result = await native.call("planning", spec.action, args, signal);
        return {
          content: [{ type: "text", text: JSON.stringify(result) }],
          details: { action: spec.action },
        };
      },
    } as ToolDefinition));
}
