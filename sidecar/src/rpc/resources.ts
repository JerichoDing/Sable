// 资源域 handlers：Skills、MCP、CLI Integrations 与 Catalog 的统一能力中心 RPC。
import { getAgentDir } from "@earendil-works/pi-coding-agent";
import { cp, mkdir, mkdtemp, rename, rm, readdir, readFile, stat, writeFile } from "node:fs/promises";
import { basename, dirname, join } from "node:path";
import type {
  BatchImportSkillsRequest,
  BatchImportSkillsResponse,
  ConnectMCPServerRequest,
  CreateSkillEntryRequest,
  DeleteMCPServerRequest,
  DeleteSkillEntryRequest,
  DeleteSkillRequest,
  GetSkillUsageRequest,
  GetSkillUsageResponse,
  InstallSkillRequest,
  InstallSkillResponse,
  IntegrationCatalogItem,
  ListCLIIntegrationsRequest,
  ListCLIIntegrationsResponse,
  ListIntegrationCatalogResponse,
  ListOtherWorkspaceSkillsRequest,
  ListOtherWorkspaceSkillsResponse,
  ListSkillFilesRequest,
  ListSkillFilesResponse,
  McpServerConfig,
  McpServerInfo,
  ReadSkillFileRequest,
  ReadSkillFileResponse,
  RefreshMCPServersRequest,
  RefreshMCPServersResponse,
  RenameSkillEntryRequest,
  SaveSkillRequest,
  SetCLIIntegrationEnabledRequest,
  SetMCPEnabledRequest,
  SetMCPEnabledResponse,
  SetSkillEnabledRequest,
  SkillDocumentRequest,
  SkillFileEntry,
  SkillInfo,
  UpdateSkillFromSourceRequest,
  UpdateSkillFromSourceResponse,
  UpsertMCPServerRequest,
  UpsertMCPServerResponse,
  ValidateMCPServerRequest,
  ValidateMCPServerResponse,
  WorkspaceSkillCandidate,
  WriteSkillFileRequest,
  WriteSkillFileResponse,
} from "../protocol";
import {
  readSkillDocument,
  saveSkillDocument,
  setSkillDocumentEnabled,
  skillRoot,
  skillID,
  isSafeSkillID,
  parseSkill,
} from "../skill-documents";
import { resourceChanged } from "../resource-events";
import { bridge } from "../mcp";
import { saveMCPConfig } from "../mcp-config";
import {
  validateMCPServer,
  upsertMCPServer,
  setMCPEnabled,
  refreshMCPServers,
  readMcpServersFile,
  writeMcpServersFile,
} from "../mcp-validator";
import {
  defaultCliPrefsPath,
  probeCliIntegrations,
  setCliIntegrationEnabled,
  type OfficialCliId,
} from "../cli-probe";
import {
  listSkillFiles,
  readSkillFile,
  writeSkillFile,
  createSkillEntry,
  deleteSkillEntry,
  renameSkillEntry,
  type SkillFileTreeNode,
} from "../skills/skill-files";
import {
  checkSkillUpdate,
  deleteSkill as deleteSkillDir,
  importSkillFromWorkspace,
  readSkillSourceMeta,
  updateSkillFromSource as updateSkillDirFromSource,
} from "../skills/skill-sync";
import { assertCanDisableSkill, assertCanDeleteSkill, isCoreSkill } from "../skills/core-skill-policy";
import { parseSkillFrontmatter, resolveDefaultSkillsDir } from "../skills/default-skills";
import { SkillUsageScanner } from "../skills/skill-usage";
import catalogRaw from "../integrations/catalog.json";
import type { RpcHandler } from "./index";

const usageScanner = new SkillUsageScanner();

function skillDirFor(scope: "global" | "project" | "default", id: string, projectRoot: string): string {
  if (!isSafeSkillID(id)) throw new Error(`invalid skill id: ${id}`);
  if (scope === "default") return join(resolveDefaultSkillsDir(), id);
  return join(skillRoot(scope, projectRoot), id);
}

function flattenSkillFileTree(nodes: SkillFileTreeNode[]): SkillFileEntry[] {
  const out: SkillFileEntry[] = [];
  const walk = (list: SkillFileTreeNode[]) => {
    for (const node of list) {
      out.push({
        name: node.name,
        relativePath: node.path,
        isDir: node.kind === "directory",
        ...(node.size !== undefined ? { size: node.size } : {}),
      });
      if (node.children?.length) walk(node.children);
    }
  };
  walk(nodes);
  return out;
}

function serverInfoByName(name: string): McpServerInfo {
  const found = bridge.list().find((s) => s.name === name);
  if (found) return found;
  return { name, status: "disabled", tools: [] };
}

async function scanSkillsInDir(
  dir: string,
  source: "global" | "project" | "default",
): Promise<SkillInfo[]> {
  const out: SkillInfo[] = [];
  try {
    for (const ent of await readdir(dir, { withFileTypes: true })) {
      if (!ent.isDirectory() || !isSafeSkillID(ent.name)) continue;
      const skillDir = join(dir, ent.name);
      const active = join(skillDir, "SKILL.md");
      const disabled = join(skillDir, "SKILL.md.disabled");
      const mdPath = (await exists(active)) ? active : (await exists(disabled)) ? disabled : "";
      if (!mdPath) continue;
      try {
        const raw = await readFile(mdPath, "utf-8");
        const fm = parseSkillFrontmatter(raw);
        const sourceMeta = await readSkillSourceMeta(skillDir).catch(() => null);
        let hasUpdate = false;
        if (sourceMeta) {
          const check = await checkSkillUpdate(skillDir).catch(() => null);
          hasUpdate = check?.hasUpdate ?? false;
        }
        out.push({
          id: ent.name,
          name: fm.name ?? ent.name,
          description: fm.description ?? "",
          source,
          path: mdPath,
          enabled: mdPath === active,
          ...(fm.version ? { version: fm.version } : {}),
          ...(fm.group ? { group: fm.group } : {}),
          ...(source === "default" ? { isDefault: true } : {}),
          ...(isCoreSkill(ent.name) ? { isCore: true } : {}),
          ...(sourceMeta?.sourcePath ? { importSource: sourceMeta.sourcePath } : {}),
          ...(hasUpdate ? { hasUpdate: true } : {}),
        });
      } catch {
        // 无法读取或解析的 Skill 不进入资源列表。
      }
    }
  } catch {
    // 目录不存在（常见）。
  }
  return out;
}

export const resourceRoutes: Record<string, RpcHandler> = {
  async listSkills(params) {
    // Skills 权威扫描：全局（~/.pi/agent/skills）+ 项目（<cwd>/.pi/skills）+ 内置默认（resources/default-skills），
    // 路径约定与 SDK DefaultResourceLoader 一致。禁用项保留为
    // SKILL.md.disabled，供 UI 恢复，但 SDK 不会加载它。
    const cwd = String((params as { projectRoot?: string })?.projectRoot ?? process.cwd());
    const [globalSkills, projectSkills, defaultSkills] = await Promise.all([
      scanSkillsInDir(join(getAgentDir(), "skills"), "global"),
      cwd ? scanSkillsInDir(join(cwd, ".pi", "skills"), "project") : [],
      scanSkillsInDir(resolveDefaultSkillsDir(), "default"),
    ]);
    const userIds = new Set([...globalSkills, ...projectSkills].map((s) => s.id));
    const mergedDefault = defaultSkills.filter((s) => !userIds.has(s.id));
    return { skills: [...globalSkills, ...projectSkills, ...mergedDefault] };
  },

  async installSkill(params, ctx): Promise<InstallSkillResponse> {
    const p = (params ?? {}) as InstallSkillRequest;
    if (!p.projectRoot) throw new Error("projectRoot is required");
    if (!p.source) throw new Error("source is required");
    if (p.scope !== "global" && p.scope !== "project") throw new Error("scope must be global or project");
    const loaded = await loadSkillSource(p.source, ctx?.requestSignal);
    const id = skillID(loaded.name);
    const root = skillRoot(p.scope, p.projectRoot);
    const target = join(root, id);
    if (await exists(target)) throw new Error(`skill already exists: ${id}`);
    await mkdir(root, { recursive: true });
    const stage = await mkdtemp(join(root, ".install-"));
    try {
      if (loaded.directory) await cp(loaded.directory, stage, { recursive: true });
      else await writeFile(join(stage, "SKILL.md"), loaded.skillMD, "utf8");
      ctx?.requestSignal?.throwIfAborted();
      await rename(stage, target);
    } finally {
      await rm(stage, { recursive: true, force: true });
    }
    const skill = await readSkillInfo(target, p.scope);
    resourceChanged("resources-changed", { projectRoot: p.projectRoot, resourceScope: p.scope, resourceName: id });
    return { skill };
  },

  async readSkill(params) {
    return readSkillDocument((params ?? {}) as SkillDocumentRequest);
  },

  async saveSkill(params) {
    const p = (params ?? {}) as SaveSkillRequest;
    const result = await saveSkillDocument(p);
    resourceChanged("resources-changed", {
      projectRoot: p.projectRoot,
      resourceScope: p.scope,
      resourceName: result.skill.id,
    });
    return result;
  },

  async setSkillEnabled(params) {
    const p = (params ?? {}) as SetSkillEnabledRequest;
    if (!p.enabled) assertCanDisableSkill(p.id);
    const result = await setSkillDocumentEnabled(p);
    resourceChanged("resources-changed", { projectRoot: p.projectRoot, resourceScope: p.scope, resourceName: p.id });
    return result;
  },

  async deleteSkill(params) {
    const p = (params ?? {}) as DeleteSkillRequest;
    if (!p.projectRoot) throw new Error("projectRoot is required");
    if (p.scope === "default") throw new Error("default skills cannot be deleted");
    if (!isSafeSkillID(p.id)) throw new Error(`invalid skill id: ${p.id}`);
    assertCanDeleteSkill(p.id);
    await deleteSkillDir({ skillsDir: skillRoot(p.scope, p.projectRoot), slug: p.id });
    resourceChanged("resources-changed", { projectRoot: p.projectRoot, resourceScope: p.scope, resourceName: p.id });
    return {};
  },

  async listSkillFiles(params): Promise<ListSkillFilesResponse> {
    const p = (params ?? {}) as ListSkillFilesRequest;
    const dir = skillDirFor(p.scope, p.id, p.projectRoot);
    const tree = await listSkillFiles(dir);
    return { files: flattenSkillFileTree(tree) };
  },

  async readSkillFile(params): Promise<ReadSkillFileResponse> {
    const p = (params ?? {}) as ReadSkillFileRequest;
    const dir = skillDirFor(p.scope, p.id, p.projectRoot);
    const res = await readSkillFile(dir, p.relativePath);
    return {
      relativePath: res.path,
      content: res.content ?? "",
      isText: res.isText,
      size: res.size,
      revision: String(Math.trunc(res.mtimeMs)),
    };
  },

  async writeSkillFile(params): Promise<WriteSkillFileResponse> {
    const p = (params ?? {}) as WriteSkillFileRequest;
    if (p.scope === "default") throw new Error("default skills are read-only");
    const dir = skillDirFor(p.scope, p.id, p.projectRoot);
    if (p.revision) {
      const current = await readSkillFile(dir, p.relativePath).catch(() => null);
      if (current && String(Math.trunc(current.mtimeMs)) !== p.revision) {
        throw new Error("skill file revision conflict");
      }
    }
    const res = await writeSkillFile(dir, p.relativePath, p.content);
    resourceChanged("resources-changed", { projectRoot: p.projectRoot, resourceScope: p.scope, resourceName: p.id });
    return { revision: String(Math.trunc(res.mtimeMs)) };
  },

  async createSkillEntry(params) {
    const p = (params ?? {}) as CreateSkillEntryRequest;
    if (p.scope === "default") throw new Error("default skills are read-only");
    const dir = skillDirFor(p.scope, p.id, p.projectRoot);
    await createSkillEntry(dir, p.relativePath, p.isDir ? "directory" : "file", p.content ?? "");
    resourceChanged("resources-changed", { projectRoot: p.projectRoot, resourceScope: p.scope, resourceName: p.id });
    return {};
  },

  async deleteSkillEntry(params) {
    const p = (params ?? {}) as DeleteSkillEntryRequest;
    if (p.scope === "default") throw new Error("default skills are read-only");
    const dir = skillDirFor(p.scope, p.id, p.projectRoot);
    await deleteSkillEntry(dir, p.relativePath);
    resourceChanged("resources-changed", { projectRoot: p.projectRoot, resourceScope: p.scope, resourceName: p.id });
    return {};
  },

  async renameSkillEntry(params) {
    const p = (params ?? {}) as RenameSkillEntryRequest;
    if (p.scope === "default") throw new Error("default skills are read-only");
    const dir = skillDirFor(p.scope, p.id, p.projectRoot);
    await renameSkillEntry(dir, p.fromPath, p.toPath);
    resourceChanged("resources-changed", { projectRoot: p.projectRoot, resourceScope: p.scope, resourceName: p.id });
    return {};
  },

  async listOtherWorkspaceSkills(params): Promise<ListOtherWorkspaceSkillsResponse> {
    const p = (params ?? {}) as ListOtherWorkspaceSkillsRequest;
    const candidates: WorkspaceSkillCandidate[] = [];
    for (const root of p.otherRoots ?? []) {
      if (!root || root === p.projectRoot) continue;
      const skills = await scanSkillsInDir(join(root, ".pi", "skills"), "project");
      for (const skill of skills) {
        candidates.push({ workspaceRoot: root, skill });
      }
    }
    return { candidates };
  },

  async batchImportSkills(params): Promise<BatchImportSkillsResponse> {
    const p = (params ?? {}) as BatchImportSkillsRequest;
    if (!p.targetProjectRoot) throw new Error("targetProjectRoot is required");
    const targetSkillsDir = skillRoot(p.targetScope, p.targetProjectRoot);
    const imported: SkillInfo[] = [];
    const errors: string[] = [];
    for (const item of p.items ?? []) {
      try {
        const res = await importSkillFromWorkspace({
          sourceSkillsDir: dirname(item.sourcePath),
          targetSkillsDir,
          slug: item.slug,
          sourceWorkspace: dirname(dirname(dirname(item.sourcePath))),
        });
        const info = await readSkillInfo(res.targetPath, p.targetScope);
        imported.push(info);
      } catch (err) {
        errors.push(`${item.slug}: ${err instanceof Error ? err.message : String(err)}`);
      }
    }
    if (imported.length > 0) {
      resourceChanged("resources-changed", {
        projectRoot: p.targetProjectRoot,
        resourceScope: p.targetScope,
        resourceName: imported[0]!.id,
      });
    }
    return { imported, ...(errors.length > 0 ? { errors } : {}) };
  },

  async updateSkillFromSource(params): Promise<UpdateSkillFromSourceResponse> {
    const p = (params ?? {}) as UpdateSkillFromSourceRequest;
    if (!p.projectRoot) throw new Error("projectRoot is required");
    const dir = skillDirFor(p.scope, p.id, p.projectRoot);
    const res = await updateSkillDirFromSource(dir);
    const skill = await readSkillInfo(dir, p.scope);
    if (res.updated) {
      resourceChanged("resources-changed", { projectRoot: p.projectRoot, resourceScope: p.scope, resourceName: p.id });
    }
    return { skill, updated: res.updated };
  },

  async getSkillUsage(_params): Promise<GetSkillUsageResponse> {
    const raw = await usageScanner.scan(join(getAgentDir(), "sessions"));
    const usage: GetSkillUsageResponse["usage"] = {};
    for (const [slug, stat] of Object.entries(raw)) {
      usage[slug] = {
        count: stat.count,
        lastUsedAt: stat.lastUsedAt,
      };
    }
    return { usage };
  },

  async listMCPServers() {
    await bridge.ensure();
    return { servers: bridge.list() };
  },

  async setMCPConfig(params) {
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

  async validateMCPServer(params): Promise<ValidateMCPServerResponse> {
    const p = (params ?? {}) as ValidateMCPServerRequest;
    if (!p.server?.name) throw new Error("server.name is required");
    const outcome = await validateMCPServer(p.server);
    return {
      result: {
        success: outcome.success,
        message: outcome.message,
        timestamp: outcome.timestamp,
      },
      tools: outcome.tools,
      ...(outcome.needsAuth ? { needsAuth: true } : {}),
    };
  },

  async upsertMCPServer(params): Promise<UpsertMCPServerResponse> {
    const p = (params ?? {}) as UpsertMCPServerRequest;
    if (!p.server?.name) throw new Error("server.name is required");
    await upsertMCPServer(bridge.configPath(), p.server, {
      wantEnabled: p.validate !== false && !p.server.disabled,
    });
    await bridge.syncServers([p.server.name]);
    return { server: serverInfoByName(p.server.name) };
  },

  async setMCPEnabled(params): Promise<SetMCPEnabledResponse> {
    const p = (params ?? {}) as SetMCPEnabledRequest;
    if (!p.name) throw new Error("name is required");
    await setMCPEnabled(bridge.configPath(), p.name, p.enabled);
    await bridge.syncServers([p.name]);
    return { server: serverInfoByName(p.name) };
  },

  async deleteMCPServer(params) {
    const p = (params ?? {}) as DeleteMCPServerRequest;
    if (!p.name) throw new Error("name is required");
    const configPath = bridge.configPath();
    const servers = await readMcpServersFile(configPath);
    delete servers[p.name];
    await writeMcpServersFile(configPath, servers);
    await bridge.syncServers([p.name]);
    return {};
  },

  async refreshMCPServers(params): Promise<RefreshMCPServersResponse> {
    const p = (params ?? {}) as RefreshMCPServersRequest;
    await refreshMCPServers(bridge.configPath(), { names: p.names });
    await bridge.syncServers(p.names);
    return { servers: bridge.list() };
  },

  async getCLIIntegrationStatuses(params): Promise<ListCLIIntegrationsResponse> {
    const p = (params ?? {}) as ListCLIIntegrationsRequest;
    const prefsPath = p.projectRoot ? defaultCliPrefsPath(p.projectRoot) : undefined;
    const statuses = await probeCliIntegrations({ prefsPath });
    return {
      items: statuses.map((s) => ({
        id: s.id,
        name: s.name,
        command: s.command,
        installed: s.installed,
        authenticated: s.authenticated,
        enabled: s.enabled,
        ...(s.version ? { version: s.version } : {}),
        ...(s.detail ? { detail: s.detail } : {}),
      })),
    };
  },

  async setCLIIntegrationEnabled(params) {
    const p = (params ?? {}) as SetCLIIntegrationEnabledRequest;
    if (!p.id) throw new Error("id is required");
    const prefsPath = defaultCliPrefsPath(p.projectRoot || process.cwd());
    await setCliIntegrationEnabled({ prefsPath, id: p.id as OfficialCliId, enabled: p.enabled });
    return {};
  },

  async listIntegrationCatalog(): Promise<ListIntegrationCatalogResponse> {
    const entries = Array.isArray(catalogRaw) ? catalogRaw : [];
    const items: IntegrationCatalogItem[] = entries.map((raw: any) => ({
      id: String(raw.id ?? ""),
      name: String(raw.name ?? ""),
      category: String(raw.kind ?? raw.category ?? "mcp"),
      description: String(raw.description ?? ""),
      ...(raw.setupUrl ? { docsUrl: String(raw.setupUrl) } : {}),
      template: {
        name: String(raw.serverName ?? raw.id ?? ""),
        type: (raw.entry?.type ?? "http") as McpServerConfig["type"],
        ...(raw.entry?.url ? { url: String(raw.entry.url) } : {}),
        ...(raw.entry?.command ? { command: String(raw.entry.command) } : {}),
        ...(Array.isArray(raw.entry?.args) ? { args: raw.entry.args.map(String) } : {}),
        ...(raw.entry?.headers ? { headers: raw.entry.headers } : {}),
        ...(raw.entry?.env ? { env: raw.entry.env } : {}),
        disabled: true,
      },
    }));
    return { items };
  },
};

type LoadedSkill = { name: string; skillMD: string; directory?: string };

/** 测试可替换的 URL 读取器；生产只允许 http(s) 直接文本响应。 */
export let skillFetch: (input: string, init?: RequestInit) => Promise<Response> = (input, init) => fetch(input, init);
export function setSkillFetchForTest(fn: typeof skillFetch): () => void {
  const old = skillFetch;
  skillFetch = fn;
  return () => {
    skillFetch = old;
  };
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
  const info = await stat(source).catch(() => {
    throw new Error(`skill source not found: ${source}`);
  });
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
  const path = (await exists(active)) ? active : disabled;
  if (!(await exists(path))) throw new Error(`skill file not found: ${basename(dir)}`);
  const fm = parseSkillFrontmatter(await readFile(path, "utf-8"));
  const slug = basename(dir);
  return {
    id: slug,
    name: fm.name ?? slug,
    description: fm.description ?? "",
    source,
    path,
    enabled: path === active,
    ...(fm.version ? { version: fm.version } : {}),
    ...(fm.group ? { group: fm.group } : {}),
    ...(isCoreSkill(slug) ? { isCore: true } : {}),
  };
}

/** 解析 SKILL.md 头部 YAML frontmatter 的 name/description（轻量，
 * 资源导入和 listSkills 共用）。 */
function parseFrontmatter(raw: string): { name?: string; description?: string } {
  const parsed = parseSkill(raw);
  return { name: parsed.name, description: parsed.description };
}
