import { arr, bool, int, num, obj, oneOf, opt, str, type Properties } from "@earendil-works/pi-schema";
import type { ToolDefinition } from "@earendil-works/pi-coding-agent";
import type { NativeSession } from "../native/bridge";
import type {
  ComputerCuaCallResult,
  ComputerPreviewStatus,
  ComputerReadTextResult,
} from "../protocol";

/** Computer Use tools (Plan 06): backed by Go managed Cua Driver channel,
 * in-process CGo Apple Vision OCR, and ScreenCaptureKit live preview state machine.
 * Grants and emergency stop live exclusively in the native Go host; a tool cannot
 * self-grant, select unauthorized targets, or bypass emergency revocation.
 */
export function computerToolsFor(native?: NativeSession, readOnly = false): ToolDefinition[] {
  if (readOnly || !native?.has("computer")) return [];

  const entries: Array<{
    name: string;
    action: string;
    description: string;
    parameters: Properties;
    macOnly?: boolean;
  }> = [
    {
      name: "computer_status",
      action: "status",
      description: "查看当前会话的电脑控制授权状态、Cua Driver 可用性、预览状态与急停状态。",
      parameters: {},
    },
    {
      name: "computer_permissions",
      action: "permissions",
      description: "检查 Sable（录屏预览）与 CuaDriver.app（辅助功能/录屏）双身份系统权限状态。",
      parameters: {},
    },
    {
      name: "computer_driver_status",
      action: "driver_status",
      description: "探测本机 Cua Driver 安装版本、二进制路径与健康状态。",
      parameters: {},
    },
    {
      name: "computer_cua_call",
      action: "cua_call",
      description:
        "经 Sable 托管通道调用 cua-driver 语义桌面控制动作（如 list_windows、snapshot、click、type、press_key 等）；" +
        "受会话授权、单会话锁与 ⌘+Shift+Esc 全局急停硬约束。网页任务优先使用 in-app-browser，不要操作 Sable 自身窗口。",
      parameters: {
        tool: str({ minLength: 1, description: "cua-driver 工具名（如 list_windows、snapshot、click、type）" }),
        args: opt(obj({}, { open: true, description: "传给 cua-driver 的 JSON 参数对象" })),
        session: opt(str({ description: "可选 cua-driver 会话标识" })),
      },
    },
    {
      name: "computer_preview",
      action: "preview",
      description:
        "控制桌面控制实时预览浮窗（action='show' 开启/更新预览目标，action='finish' 结束预览）。" +
        "仅返回 JSON 状态元数据，永不向模型输出原始预览帧像素。",
      parameters: {
        action: oneOf(["show", "finish"]),
        target: opt(str({ description: "目标应用名称或窗口描述" })),
        label: opt(str({ description: "浮窗展示的任务标签" })),
        pid: opt(int({ minimum: 0, description: "目标进程 PID" })),
        windowId: opt(int({ minimum: 0, description: "目标 macOS CGWindowID" })),
      },
    },
    {
      name: "computer_read_text",
      action: "read_text",
      description:
        "使用本机 Apple Vision OCR 识别目标窗口或区域文字（支持中英文、region 裁剪与 waitForText 轮询），" +
        "返回 screenshot_pixels_top_left 像素坐标框与 captureId，适合微信等无完整 AX 树的界面。",
      parameters: {
        pid: opt(int({ minimum: 0, description: "目标进程 PID" })),
        windowId: opt(int({ minimum: 0, description: "目标窗口 ID" })),
        app: opt(str({ description: "目标应用名或 Bundle ID" })),
        region: opt(obj({
          x: num({ minimum: 0 }),
          y: num({ minimum: 0 }),
          width: num({ minimum: 1 }),
          height: num({ minimum: 1 }),
        })),
        languages: opt(arr(str(), { maxItems: 8 })),
        waitForText: opt(str({ description: "可选等待出现的目标文字片段" })),
        timeoutMs: opt(int({ minimum: 100, maximum: 30000 })),
        includeCapture: opt(bool({ description: "是否在返回中附带 captureId" })),
      },
      macOnly: true,
    },
    {
      name: "computer_stop",
      action: "stop",
      description: "立即停止当前会话的电脑控制、终止预览并触发 cua-driver 权限回收；后续需用户重新授权。",
      parameters: {},
    },
  ];

  const isMac = process.platform === "darwin";

  return entries
    .filter((entry) => !entry.macOnly || isMac)
    .map((entry) => ({
      name: entry.name,
      label: `computer/${entry.action}`,
      description: entry.description,
      parameters: obj(entry.parameters),
      async execute(_id: string, params: unknown, signal?: AbortSignal) {
        if (signal?.aborted) throw new Error("computer operation cancelled");
        const raw = await native.call("computer", entry.action, params ?? {}, signal);
        if (entry.action === "preview") {
          const st = (raw ?? {}) as ComputerPreviewStatus;
          // PreviewStatus is strictly metadata; never return image bytes.
          const { ...metadata } = st;
          return { content: [{ type: "text", text: JSON.stringify(metadata) }], details: { action: entry.action } };
        }
        if (entry.action === "read_text") {
          const ocr = (raw ?? {}) as ComputerReadTextResult;
          return { content: [{ type: "text", text: JSON.stringify(ocr) }], details: { action: entry.action } };
        }
        if (entry.action === "cua_call") {
          const res = (raw ?? {}) as ComputerCuaCallResult & { imageBase64?: string; mimeType?: string };
          const { imageBase64, mimeType, ...metadata } = res;
          const content: Array<{ type: string; text?: string; data?: string; mimeType?: string }> = [
            { type: "text", text: JSON.stringify(metadata) },
          ];
          if (imageBase64 && (mimeType === "image/png" || mimeType === "image/jpeg")) {
            content.push({ type: "image", data: imageBase64, mimeType });
          }
          return { content, details: { action: entry.action } };
        }
        return { content: [{ type: "text", text: JSON.stringify(raw ?? {}) }], details: { action: entry.action } };
      },
    } as ToolDefinition));
}
