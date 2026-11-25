// Plan 03：Obsidian Vault 工具面。
// 移除旧只读 vault_list / vault_read（Pi Agent 直接复用原生 read/grep/ls/find/edit/write 受 PermissionGate readOnlyRoots 保护），
// 仅保留 vault_open（经 NativeBridge v2 "vault" 能力，8s ACK 超时，在文档工作区打开并定位目标笔记）。
import { bool, obj, opt, str } from "@earendil-works/pi-schema";
import type { ToolDefinition } from "@earendil-works/pi-coding-agent";
import type { NativeSession } from "../native/bridge";
import type { VaultAccess } from "../protocol";

const VAULT_OPEN_TIMEOUT_MS = 8_000;

export function vaultToolsFor(native?: NativeSession, vault?: VaultAccess): ToolDefinition[] {
  if (!vault?.enabled || !vault.activeRoot || !native?.has("vault")) {
    return [];
  }

  const vaultOpen: ToolDefinition = {
    name: "vault_open",
    label: "vault/open",
    description:
      "在 Sable 文档面板中打开当前活跃 Obsidian Vault 内的指定 Markdown 笔记（可选跳转到标题锚点）。" +
      "读取或检索 Vault 文件请直接使用原生 read/grep/ls/find 工具。",
    parameters: obj({
      relativePath: str({ description: "相对当前活跃 Vault 根目录的 Markdown 路径（如 notes/daily.md）" }),
      heading: opt(str({ description: "可选的标题锚点（不含 #），打开后滚动定位至该小节" })),
      focus: opt(bool({ description: "是否展开并聚焦右侧 Vault 面板，默认 true" })),
    }),
    async execute(_id: string, params: unknown, signal?: AbortSignal) {
      if (signal?.aborted) throw new Error("vault_open cancelled");
      const raw = (params ?? {}) as { relativePath?: unknown; heading?: unknown; focus?: unknown };
      const relativePath = typeof raw.relativePath === "string" ? raw.relativePath.trim() : "";
      if (!relativePath) throw new Error("relativePath 必填");
      const args: Record<string, unknown> = { relativePath };
      if (typeof raw.heading === "string" && raw.heading.trim() !== "") {
        args.heading = raw.heading.trim();
      }
      if (typeof raw.focus === "boolean") {
        args.focus = raw.focus;
      }
      const result = await native.call("vault", "open", args, signal, VAULT_OPEN_TIMEOUT_MS);
      return {
        content: [{ type: "text", text: JSON.stringify(result) }],
        details: { action: "open", relativePath },
      };
    },
  } as ToolDefinition;

  return [vaultOpen];
}
