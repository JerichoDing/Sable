// 资源域 handlers：Skills 与 MCP 列表、配置、连接和热重载。
// why: Skills 与 MCP 同属「Agent 页资源」语义（扫描/配置/热重载），
// 合成一个文件；行为与拆分前 main.ts dispatch 的对应 case 逐字段
// 等价。
import { getAgentDir } from "@earendil-works/pi-coding-agent";
import { cp, mkdir, mkdtemp, rename, rm, readdir, readFile, stat, writeFile } from "node:fs/promises";
import { basename, dirname, join } from "node:path";
import type { ConnectMCPServerRequest, InstallSkillRequest, InstallSkillResponse, McpServerConfig, SetSkillEnabledRequest, SkillInfo, SkillDocumentRequest, SaveSkillRequest } from "../protocol";
import { readSkillDocument, saveSkillDocument, setSkillDocumentEnabled, skillRoot, skillID, isSafeSkillID, parseSkill } from "../skill-documents";
import { resourceChanged } from "../resource-events";
import { bridge } from "../mcp";
import { saveMCPConfig } from "../mcp-config";
import type { RpcHandler } from "./index";

export const resourceRoutes: Record<string, RpcHandler> = {
  async listSkills(params) {
    // Skills 权威扫描：全局（~/.pi/agent/skills）+ 项目（<cwd>/.pi/skills），
    // 路径约定与 SDK DefaultResourceLoader 一致。禁用项保留为
    // SKILL.md.disabled，供 UI 恢复，但 SDK 不会加载它。
    const cwd = String((params as { projectRoot?: string })?.projectRoot ?? process.cwd());
    const out: SkillInfo[] = [];
    for (const [source, dir] of [
      ["global", join(getAgentDir(), "skills")],
      ["project", join(cwd, ".pi", "skills")],
    ] as const) {
      try {
        for (const ent of await readdir(dir, { withFileTypes: true })) {
          if (!ent.isDirectory() || !isSafeSkillID(ent.name)) continue;
          const active = join(dir, ent.name, "SKILL.md");
          const disabled = join(dir, ent.name, "SKILL.md.disabled");
          const mdPath = await exists(active) ? active : (await exists(disabled) ? disabled : "");
          if (!mdPath) continue;
          try {
            const raw = await readFile(mdPath, "utf-8");
            const fm = parseFrontmatter(raw);
            out.push({
              id: ent.name,
              name: fm.name ?? ent.name,
              description: fm.description ?? "",
              source,
              path: mdPath,
              enabled: mdPath === active,
            });
          } catch {
            // 无法读取或解析的 Skill 不进入资源列表。
          }
        }
      } catch {
        // 目录不存在（常见）。
      }
    }
    return { skills: out };
  },

  async installSkill(params,ctx): Promise<InstallSkillResponse> {
    const p = (params ?? {}) as InstallSkillRequest;
    if (!p.projectRoot) throw new Error("projectRoot is required");
    if (!p.source) throw new Error("source is required");
    if (p.scope !== "global" && p.scope !== "project") throw new Error("scope must be global or project");
    const loaded = await loadSkillSource(p.source,ctx?.requestSignal);
    const id = skillID(loaded.name);
    const root = skillRoot(p.scope, p.projectRoot);
    const target = join(root, id);
    if (await exists(target)) throw new Error(`skill already exists: ${id}`);
    await mkdir(root, { recursive: true });
    const stage = await mkdtemp(join(root, ".install-"));
    try {
      if (loaded.directory) await cp(loaded.directory, stage, {recursive:true});
      else await writeFile(join(stage,"SKILL.md"), loaded.skillMD,"utf8");
      ctx?.requestSignal?.throwIfAborted();
      await rename(stage,target);
    } finally { await rm(stage,{recursive:true,force:true}); }
    const skill = await readSkillInfo(target, p.scope);
    resourceChanged("resources-changed", { projectRoot: p.projectRoot, resourceScope: p.scope, resourceName: id });
    return { skill };
  },

  async readSkill(params) { return readSkillDocument((params ?? {}) as SkillDocumentRequest); },
  async saveSkill(params) {
    const p = (params ?? {}) as SaveSkillRequest;
    const result = await saveSkillDocument(p);
    resourceChanged("resources-changed", { projectRoot: p.projectRoot, resourceScope: p.scope, resourceName: result.skill.id });
    return result;
  },
  async setSkillEnabled(params) {
    const p = (params ?? {}) as SetSkillEnabledRequest;
    const result = await setSkillDocumentEnabled(p);
    resourceChanged("resources-changed", { projectRoot: p.projectRoot, resourceScope: p.scope, resourceName: p.id });
    return result;
  },

  async listMCPServers() {
    await bridge.ensure();
    return { servers: bridge.list() };
  },

  async setMCPConfig(params) {
    // 写 ~/.mygo-pilot/agent/mcp.json（R-M3.4）：servers 数组整体覆盖。
    // 注意：bun 编译单二进制里动态 import(node:) 会挂起——静态导入。
    const p = (params ?? {}) as { servers: McpServerConfig[] };
    const path = bridge.configPath();
    await saveMCPConfig(path, p.servers);
    await bridge.reload();
    return { servers: bridge.list() };
  },

  async reloadMCP() {
    await bridge.reload();
    return { servers: bridge.list() };
  },

  async connectMCPServer(params) {
    const { name } = (params ?? {}) as ConnectMCPServerRequest;
    if (typeof name !== "string" || !name.trim()) throw new Error("需要指定连接器名称");
    await bridge.connectServer(name);
    return { servers: bridge.list() };
  },
};

type LoadedSkill = { name: string; skillMD: string; directory?: string };

/** 测试可替换的 URL 读取器；生产只允许 http(s) 直接文本响应。 */
export let skillFetch: (input: string, init?: RequestInit) => Promise<Response> = (input, init) => fetch(input, init);
export function setSkillFetchForTest(fn: typeof skillFetch): () => void {
  const old = skillFetch;
  skillFetch = fn;
  return () => { skillFetch = old; };
}

async function exists(path: string): Promise<boolean> {
  try {
    await stat(path);
    return true;
  } catch {
    return false;
  }
}

async function loadSkillSource(source: string, signal?: AbortSignal): Promise<LoadedSkill> {
  if (/^https?:\/\//i.test(source)) {
    const response = await skillFetch(source, { redirect: "follow", signal });
    if (!response.ok) throw new Error(`skill URL returned HTTP ${response.status}`);
    const skillMD = await response.text();
    if (!skillMD.trim()) throw new Error("skill URL returned an empty document");
    const fm = parseFrontmatter(skillMD);
    return { name: fm.name ?? skillID(basename(new URL(source).pathname.replace(/\.md$/i, "") || "skill")), skillMD };
  }
  if (/^[a-z][a-z0-9+.-]*:/i.test(source)) throw new Error("skill URL must use http or https");
  const info = await stat(source).catch(() => { throw new Error(`skill source not found: ${source}`); });
  const directory = info.isDirectory() ? source : dirname(source);
  const mdPath = info.isDirectory() ? join(source, "SKILL.md") : source;
  if (basename(mdPath) !== "SKILL.md") throw new Error("local skill source must contain SKILL.md");
  const skillMD = await readFile(mdPath, "utf-8");
  if (!skillMD.trim()) throw new Error("SKILL.md is empty");
  const fm = parseFrontmatter(skillMD);
  return { name: fm.name ?? basename(directory), skillMD, ...(info.isDirectory() ? { directory } : {}) };
}

async function readSkillInfo(dir: string, source: "global" | "project"): Promise<SkillInfo> {
  const active = join(dir, "SKILL.md");
  const disabled = join(dir, "SKILL.md.disabled");
  const path = await exists(active) ? active : disabled;
  if (!(await exists(path))) throw new Error(`skill file not found: ${basename(dir)}`);
  const fm = parseFrontmatter(await readFile(path, "utf-8"));
  return {
    id: basename(dir),
    name: fm.name ?? basename(dir),
    description: fm.description ?? "",
    source,
    path,
    enabled: path === active,
  };
}

/** 解析 SKILL.md 头部 YAML frontmatter 的 name/description（轻量，
 * 资源导入和 listSkills 共用）。 */
function parseFrontmatter(raw: string): { name?: string; description?: string } {
  const parsed = parseSkill(raw);
  return { name: parsed.name, description: parsed.description };
}
