// 规划域 handlers（PP-03 Task 3）：14 方法薄封装 PlanningStore；
// 参数校验（枚举/必填）在此层，存储语义在 store。store 是进程级单例
// （PILOT_PLANNING_ROOT 可覆盖，测试经 setPlanningStoreForTesting 注入）。
import type {
  CalendarEvent,
  Todo,
} from "../protocol";
import { PlanningStore } from "../planning/store";
import type { RpcHandler } from "./index";

let store = new PlanningStore();

/** 测试注入（仅测试引用）。 */
export function setPlanningStoreForTesting(s: PlanningStore): void {
  store = s;
}

const PRIORITIES = new Set(["", "low", "medium", "high"]);

function requireStr(v: unknown, name: string): string {
  if (typeof v !== "string" || !v.trim()) throw new Error(`${name} is required`);
  return v;
}

function asTodo(p: Record<string, unknown>): Todo {
  if (PRIORITIES.has(String(p.priority ?? "")) === false) {
    throw new Error(`priority 非法：${p.priority}（low|medium|high）`);
  }
  const t: Todo = {
    id: requireStr(p.id, "id"),
    title: requireStr(p.title, "title"),
    status: p.status === "completed" ? "completed" : "open",
  };
  if (p.notes) t.notes = String(p.notes);
  if (p.priority) t.priority = p.priority as Todo["priority"];
  if (p.groupId) t.groupId = String(p.groupId);
  if (Array.isArray(p.tagIds)) t.tagIds = (p.tagIds as unknown[]).map(String);
  if (typeof p.dueAt === "number" && p.dueAt > 0) t.dueAt = p.dueAt;
  return t;
}

export const planningRoutes: Record<string, RpcHandler> = {
  async mutatePlanning(params) {
    await store.change(params as import("../protocol").PlanningMutation);
    return {};
  },
  async listTodos(params) {
    const p = (params ?? {}) as { status?: string; dueBefore?: number };
    if (p.status && p.status !== "open" && p.status !== "completed") {
      throw new Error(`status 非法：${p.status}`);
    }
    return { todos: await store.listTodos(p) };
  },

  async createTodo(params) {
    const p = (params ?? {}) as Record<string, unknown>;
    return store.createTodo(asTodo({ ...p, id: "auto", status: "open" }));
  },

  async updateTodo(params) {
    const p = (params ?? {}) as Record<string, unknown>;
    return store.updateTodo(asTodo(p));
  },

  async completeTodo(params) {
    const p = (params ?? {}) as { id?: string };
    await store.completeTodo(requireStr(p.id, "id"));
    return {};
  },

  async listCalendarEvents(params) {
    const p = (params ?? {}) as { startAt?: number; endAt?: number };
    return { events: await store.listEvents(p) };
  },

  async createCalendarEvent(params) {
    const p = (params ?? {}) as Record<string, unknown>;
    return store.createEvent(asEvent({ ...p, id: "auto" }));
  },

  async updateCalendarEvent(params) {
    const p = (params ?? {}) as Record<string, unknown>;
    return store.updateEvent(asEvent(p));
  },

  async listReminders() {
    return { reminders: await store.listReminders() };
  },

  async createReminder(params) {
    const p = (params ?? {}) as { targetType?: string; targetId?: string; triggerAt?: number };
    if (p.targetType !== "todo" && p.targetType !== "calendar_event") {
      throw new Error(`targetType 非法：${p.targetType}`);
    }
    if (typeof p.triggerAt !== "number" || p.triggerAt <= 0) throw new Error("triggerAt is required");
    return store.createReminder({
      targetType: p.targetType,
      targetId: requireStr(p.targetId, "targetId"),
      triggerAt: p.triggerAt,
    });
  },

  async ackReminder(params) {
    const p = (params ?? {}) as { id?: string };
    await store.ackReminder(requireStr(p.id, "id"));
    return {};
  },

  async listGroups() {
    return { groups: await store.listGroups() };
  },

  async createGroup(params) {
    const p = (params ?? {}) as { name?: string; scope?: string };
    if (p.scope !== "todo" && p.scope !== "calendar") throw new Error(`scope 非法：${p.scope}`);
    return store.createGroup({ name: requireStr(p.name, "name"), scope: p.scope });
  },

  async listTags() {
    return { tags: await store.listTags() };
  },

  async createTag(params) {
    const p = (params ?? {}) as { name?: string };
    return store.createTag({ name: requireStr(p.name, "name") });
  },
};

function asEvent(p: Record<string, unknown>): Omit<CalendarEvent, "id"> & { id: string } {
  const ev: Omit<CalendarEvent, "id"> & { id: string } = {
    id: typeof p.id === "string" && p.id ? p.id : "auto",
    title: requireStr(p.title, "title"),
    startAt: 0,
  };
  if (typeof p.startAt !== "number" || p.startAt <= 0) throw new Error("startAt is required");
  ev.startAt = p.startAt;
  if (typeof p.endAt === "number" && p.endAt > 0) ev.endAt = p.endAt;
  if (p.allDay === true) ev.allDay = true;
  if (p.notes) ev.notes = String(p.notes);
  if (p.groupId) ev.groupId = String(p.groupId);
  if (Array.isArray(p.tagIds)) ev.tagIds = (p.tagIds as unknown[]).map(String);
  return ev;
}
