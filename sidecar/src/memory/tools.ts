// Agent 记忆工具（PP-01 Task 5）：memory_read / memory_write /
// memory_search。契约见 docs/Proma对标规划.md PP-01 与
// docs/memory-format.md——工具是 MemoryStore 的薄包装，会话级
// projectRoot 在组装时闭包绑定；readOnly（计划模式）不挂写工具。
//
// 形态与 mcp.ts 的 customTools 同构（defineTool 语义：name/label/
// description/parameters(TypeBox)/execute）。
// TypeBox 经 pi-ai 重导出（SDK 的 parameters 用它）。
import { Type as TypeBox } from "typebox";
import { MemoryNotFoundError, MemoryStore } from "./store";

export interface MemoryToolOptions {
  projectRoot: string;
  readOnly?: boolean;
  store?: MemoryStore;
}

interface ToolResult {
  content: Array<{ type: string; text?: string }>;
  isError?: boolean;
}

function ok(text: string): ToolResult {
  return { content: [{ type: "text", text }] };
}

function err(text: string): ToolResult {
  return { content: [{ type: "text", text }], isError: true };
}

/** 组装会话的记忆工具面。 */
export function memoryToolsFor(opts: MemoryToolOptions): any[] {
  const store = opts.store ?? new MemoryStore();
  const projectRoot = opts.projectRoot;

  const memoryRead = {
    name: "memory_read",
    label: "memory/read",
    description:
      "读取记忆文件。name 为空时返回索引层全文（scope=global 返回全局画像 + 预算，scope=project 返回 MEMORY.md 索引）；" +
      "name 非空时返回该专题正文。记忆是跨会话的长期事实源。",
    parameters: TypeBox.Object({
      scope: TypeBox.Union([TypeBox.Literal("global"), TypeBox.Literal("project")], { description: "global=跨项目画像；project=当前项目" }),
      name: TypeBox.Optional(TypeBox.String({ description: "文件名（如 topic.md）；空 = 索引层" })),
    }),
    async execute(_id: string, params: unknown): Promise<ToolResult> {
      const p = (params ?? {}) as { scope?: string; name?: string };
      if (p.scope !== "global" && p.scope !== "project") return err("scope 必须是 global 或 project");
      const name = p.name?.trim() ?? "";
      try {
        if (!name) {
          // 索引层：global=画像全文+预算，project=MEMORY.md。
          if (p.scope === "global") {
            const rd = await store.read({ scope: "global", name: "user_profile.md" });
            const prefs = await store.preferences.load();
            return ok(`${rd.content}\n\n(画像 ${rd.content.length}/${prefs.globalLimit} 字符)`);
          }
          try {
            const rd = await store.read({ scope: "project", name: "MEMORY.md", projectRoot });
            return ok(rd.content);
          } catch (error) {
            if (!(error instanceof MemoryNotFoundError)) throw error;
            return ok(`（项目还没有 MEMORY.md 索引；首次写入专题时自动出现）`);
          }
        }
        const rd = await store.read({
          scope: p.scope,
          name,
          projectRoot: p.scope === "project" ? projectRoot : undefined,
        });
        return ok(rd.content);
      } catch (e) {
        return err(e instanceof Error ? e.message : String(e));
      }
    },
  };

  const memoryWrite = {
    name: "memory_write",
    label: "memory/write",
    description:
      "写入记忆文件。mode=replace 全文替换（重写索引/画像时用）；mode=appendLine 追加一条 `- ` 单行条目（记录新事实的常规方式）。" +
      "只有明确稳定、会重复影响后续协作的事实才写；一次性细节不要写。",
    parameters: TypeBox.Object({
      scope: TypeBox.Union([TypeBox.Literal("global"), TypeBox.Literal("project")]),
      name: TypeBox.String({ description: "目标文件名（user_profile.md / MEMORY.md / <topic>.md）" }),
      content: TypeBox.String({ description: "replace=完整正文；appendLine=单行条目（以 - 开头）" }),
      mode: TypeBox.Optional(TypeBox.Union([TypeBox.Literal("replace"), TypeBox.Literal("appendLine")])),
    }),
    async execute(_id: string, params: unknown): Promise<ToolResult> {
      const p = (params ?? {}) as { scope?: string; name?: string; content?: string; mode?: string };
      if (!p.name || typeof p.content !== "string") return err("name 与 content 必填");
      if (p.scope !== "global" && p.scope !== "project") return err("scope 必须是 global 或 project");
      const mode = p.mode ?? "appendLine";
      let content = p.content;
      if (mode === "appendLine") {
        // 容忍行尾空白/换行；正文内换行仍是多行内容。
        const body = p.content.replace(/\s+$/, "");
        if (body.includes("\n")) return err("appendLine 只接受单行条目（多行内容请用 mode=replace）");
        if (!body) return err("content 不能为空");
        const line = body.startsWith("- ") ? body : `- ${body}`;
        let prev = "";
        try {
          prev = await store.read({
            scope: p.scope,
            name: p.name,
            projectRoot: p.scope === "project" ? projectRoot : undefined,
          }).then((r) => r.content);
        } catch (error) {
          if (!(error instanceof MemoryNotFoundError)) return err(error instanceof Error ? error.message : String(error));
          // 新文件：从空开始；安全错误不能伪装成新文件。
        }
        content = prev ? `${prev.replace(/\n*$/, "\n")}${line}\n` : `${line}\n`;
      }
      try {
        const res = await store.write({
          scope: p.scope,
          name: p.name,
          projectRoot: p.scope === "project" ? projectRoot : undefined,
          content,
        });
        return ok(`已写入 ${p.scope}/${p.name}（${res.chars} 字符）${res.warn ? `\n警告：${res.warn}` : ""}`);
      } catch (e) {
        return err(e instanceof Error ? e.message : String(e));
      }
    },
  };

  const memorySearch = {
    name: "memory_search",
    label: "memory/search",
    description: "按关键词检索记忆（全局画像 + 项目索引与专题），返回 file:line 片段。回答用户问题前先查记忆。",
    parameters: TypeBox.Object({
      query: TypeBox.String({ description: "关键词（子串匹配）" }),
      scope: TypeBox.Optional(TypeBox.Union([TypeBox.Literal("global"), TypeBox.Literal("project")])),
    }),
    async execute(_id: string, params: unknown): Promise<ToolResult> {
      const p = (params ?? {}) as { query?: string; scope?: string };
      if (!p.query) return err("query 必填");
      const scopes: Array<"global" | "project"> = p.scope === "global" || p.scope === "project" ? [p.scope] : ["global", "project"];
      const hits: string[] = [];
      try {
        const files = (await store.list(projectRoot, scopes)).files;
        for (const f of files) {
          let content: string;
          try {
            // Revalidate through the shared store: listing is not permission
            // to subsequently follow a different symlink from a raw readFile.
            content = (await store.read({ scope: f.scope, projectRoot, name: f.name })).content;
          } catch (error) {
            if (!(error instanceof MemoryNotFoundError)) throw error;
            continue;
          }
          content.split("\n").forEach((line, i) => {
            if (line.includes(p.query!)) hits.push(`${f.scope}/${f.name}:${i + 1} ${line.trim().slice(0, 80)}`);
          });
        }
        return ok(hits.length ? hits.join("\n") : `（无命中：${p.query}）`);
      } catch (error) {
        return err(error instanceof Error ? error.message : String(error));
      }
    },
  };

  return opts.readOnly ? [memoryRead, memorySearch] : [memoryRead, memoryWrite, memorySearch];
}
