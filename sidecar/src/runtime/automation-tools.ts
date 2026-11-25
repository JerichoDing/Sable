// Plan 05: Unified Automation tools (7 tools) backed by Go internal/orchestration/automation
// via NativeBridge v2 ("automation").
import { arr, bool, int, obj, oneOf, opt, str, type Properties } from "@earendil-works/pi-schema";
import type { ToolDefinition } from "@earendil-works/pi-coding-agent";
import type { NativeSession } from "../native/bridge";

export interface AutomationToolsOptions {
  readOnly?: boolean;
  triggeredBy?: string;
}

const READ_ONLY_ACTIONS = new Set([
  "list_workspaces",
  "list_automations",
  "get_automation",
]);

const grantSchema = opt(
  obj({
    allowProjectWrite: opt(bool({ description: "是否允许修改项目目录文件（会触发待授权确认）" })),
    roots: opt(arr(str(), { description: "额外允许访问的目录" })),
    tools: opt(arr(str(), { description: "授权工具列表" })),
    shell: opt(bool({ description: "是否允许执行 shell 命令（会触发待授权确认）" })),
    mcpTools: opt(arr(str(), { description: "授权的 MCP 工具名列表（PascalCase）" })),
    browserSites: opt(arr(str(), { description: "授权访问的浏览器站点" })),
    calendarTargets: opt(arr(str(), { description: "授权操作的日历目标" })),
  }),
);

/** Build the 7 automation management tools routed through Go NativeHost ("automation"). */
export function automationToolsFor(
  native?: NativeSession,
  opts: AutomationToolsOptions = {},
): ToolDefinition[] {
  if (!native?.has("automation")) return [];
  const readOnly = opts.readOnly === true || opts.triggeredBy === "delegation";

  const specs: Array<{ action: string; description: string; fields: Properties }> = [
    {
      action: "list_workspaces",
      description: "列出当前可用的 Sable 工作区列表（用于为自动化任务选择 projectRoot）。",
      fields: {},
    },
    {
      action: "list_automations",
      description: "列出已配置的自动化定时任务及其调度状态、授权状态与最近运行记录。",
      fields: {
        projectRoot: opt(str()),
        enabledOnly: opt(bool()),
      },
    },
    {
      action: "get_automation",
      description: "按 ID 读取单个自动化任务详情、最近运行历史与工作笔记路径。",
      fields: {
        id: str({ description: "自动化任务 ID" }),
      },
    },
    {
      action: "create_automation",
      description:
        "创建新的自动化定时任务（默认只读基线授权；若请求写项目、shell、MCP 或浏览器权限会进入 pending_grant 等待用户确认）。",
      fields: {
        name: str({ description: "任务名称" }),
        prompt: str({ description: "每次触发时执行的完整提示词" }),
        projectRoot: opt(str({ description: "绑定工作区目录；省略默认当前会话项目" })),
        model: opt(str()),
        sched: opt(oneOf(["every", "daily", "weekly", "monthly", "once"])),
        minutes: opt(int({ minimum: 1 })),
        at: opt(str({ description: "HH:MM 或 once 时的 RFC3339 时间" })),
        dayOfWeek: opt(int({ minimum: 0, maximum: 6 })),
        dayOfMonth: opt(int({ minimum: 1, maximum: 31 })),
        activeStart: opt(str()),
        activeEnd: opt(str()),
        weekdays: opt(arr(int({ minimum: 0, maximum: 6 }))),
        timeZone: opt(str()),
        sessionMode: opt(oneOf(["reuse", "fresh"])),
        resultAttentionMode: opt(oneOf(["always", "on_change", "on_error", "silent"])),
        maxRuns: opt(int({ minimum: 0 })),
        enabled: opt(bool()),
        grant: grantSchema,
        allowProjectWrite: opt(bool()),
        shell: opt(bool()),
        mcpTools: opt(arr(str())),
      },
    },
    {
      action: "update_automation",
      description: "更新自动化任务配置或调度（自动化会话内仅允许自更新当前任务且不得自我提权）。",
      fields: {
        id: opt(str({ description: "任务 ID（自动化运行时内可省略以更新自身）" })),
        name: opt(str()),
        prompt: opt(str()),
        projectRoot: opt(str()),
        model: opt(str()),
        sched: opt(oneOf(["every", "daily", "weekly", "monthly", "once"])),
        minutes: opt(int({ minimum: 1 })),
        at: opt(str()),
        dayOfWeek: opt(int({ minimum: 0, maximum: 6 })),
        dayOfMonth: opt(int({ minimum: 1, maximum: 31 })),
        activeStart: opt(str()),
        activeEnd: opt(str()),
        weekdays: opt(arr(int({ minimum: 0, maximum: 6 }))),
        timeZone: opt(str()),
        sessionMode: opt(oneOf(["reuse", "fresh"])),
        resultAttentionMode: opt(oneOf(["always", "on_change", "on_error", "silent"])),
        maxRuns: opt(int({ minimum: 0 })),
        enabled: opt(bool()),
        grant: grantSchema,
        allowProjectWrite: opt(bool()),
        shell: opt(bool()),
        mcpTools: opt(arr(str())),
      },
    },
    {
      action: "delete_automation",
      description: "删除指定自动化任务。",
      fields: {
        id: str({ description: "任务 ID" }),
      },
    },
    {
      action: "run_automation_now",
      description: "立即触发一次指定自动化任务（跳过下一次定时等待）。",
      fields: {
        id: str({ description: "任务 ID" }),
      },
    },
  ];

  return specs
    .filter((s) => !readOnly || READ_ONLY_ACTIONS.has(s.action))
    .map(
      (spec) =>
        ({
          name: spec.action,
          label: `automation/${spec.action}`,
          description: spec.description,
          parameters: obj(spec.fields),
          async execute(_id: string, params: unknown, signal?: AbortSignal) {
            if (signal?.aborted) throw new Error(`${spec.action} cancelled`);
            const result = await native.call("automation", spec.action, params ?? {}, signal);
            return {
              content: [{ type: "text" as const, text: JSON.stringify(result) }],
              details: { action: spec.action },
            };
          },
        }) as unknown as ToolDefinition,
    );
}
