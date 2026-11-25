// PP-13：Obsidian Vault 只读工具。Vault 原文不写回、不纳入工作台，
// 只允许在用户显式配置的根目录内读取 Markdown。
import { readdir, readFile, realpath, stat } from "node:fs/promises";
import { join, relative, resolve } from "node:path";
import { Type as TypeBox } from "typebox";

interface ToolResult {
  content: Array<{ type: string; text?: string }>;
  isError?: boolean;
}

const MAX_NOTE_BYTES = 1024 * 1024;

const ok = (text: string): ToolResult => ({ content: [{ type: "text", text }] });
const err = (text: string): ToolResult => ({ content: [{ type: "text", text }], isError: true });

async function vaultRootPath(root: string): Promise<string> {
  if (!root) throw new Error("未配置 Obsidian Vault 根目录");
  const real = await realpath(root).catch(() => { throw new Error("Vault 根目录不存在或不可读"); });
  const info = await stat(real);
  if (!info.isDirectory()) throw new Error("Vault 根目录必须是目录");
  return real;
}

async function insideVault(root: string, candidate: string): Promise<string> {
  const realRoot = await vaultRootPath(root);
  const requested = resolve(realRoot, candidate);
  const real = await realpath(requested).catch(() => { throw new Error("Vault 笔记不存在"); });
  const rel = relative(realRoot, real);
  if (rel.startsWith("..") || rel.includes(".." + "/") || rel.includes("..\\") || resolve(realRoot, rel) !== real) {
    throw new Error("Vault 路径越界");
  }
  if (!/\.(md|markdown)$/i.test(real)) throw new Error("Vault 只读工具仅支持 Markdown 笔记");
  return real;
}

async function collectNotes(root: string, dir: string, depth: number, out: string[]): Promise<void> {
  if (depth > 5 || out.length >= 100) return;
  for (const entry of await readdir(dir, { withFileTypes: true })) {
    if (entry.name.startsWith(".")) continue;
    const path = join(dir, entry.name);
    if (entry.isDirectory()) {
      await collectNotes(root, path, depth + 1, out);
    } else if (/\.(md|markdown)$/i.test(entry.name)) {
      out.push(relative(root, path));
      if (out.length >= 100) return;
    }
  }
}

export function vaultToolsFor(vaultRoot: string): any[] {
  const vaultList = {
    name: "vault_list",
    label: "vault/list",
    description: "列出已配置 Obsidian Vault 中的 Markdown 笔记。只读，不修改 Vault。",
    parameters: TypeBox.Object({
      query: TypeBox.Optional(TypeBox.String({ description: "可选的相对路径或标题片段" })),
    }),
    async execute(_id: string, params: unknown): Promise<ToolResult> {
      try {
        const root = await vaultRootPath(vaultRoot);
        const out: string[] = [];
        await collectNotes(root, root, 0, out);
        const query = String((params as { query?: string })?.query ?? "").toLowerCase();
        const matched = out.filter((p) => !query || p.toLowerCase().includes(query));
        return ok(matched.length ? matched.join("\n") : `（Vault 中没有匹配笔记：${query || "全部"}）`);
      } catch (e) {
        return err(e instanceof Error ? e.message : String(e));
      }
    },
  };

  const vaultRead = {
    name: "vault_read",
    label: "vault/read",
    description: "读取 Obsidian Vault 中一篇 Markdown 笔记。path 必须是相对 Vault 根目录的路径。",
    parameters: TypeBox.Object({
      path: TypeBox.String({ description: "相对 Vault 根目录的 Markdown 路径" }),
    }),
    async execute(_id: string, params: unknown): Promise<ToolResult> {
      const path = String((params as { path?: string })?.path ?? "").trim();
      if (!path) return err("path 必填");
      try {
        const full = await insideVault(vaultRoot, path);
        const info = await stat(full);
        if (info.size > MAX_NOTE_BYTES) return err("Vault 笔记超过 1MB，拒绝读取");
        return ok(await readFile(full, "utf-8"));
      } catch (e) {
        return err(e instanceof Error ? e.message : String(e));
      }
    },
  };

  return [vaultList, vaultRead];
}
