import { resourceChanged } from "../resource-events";
// 记忆存储（PP-01）：三层记忆的磁盘事实源。格式契约见
// docs/memory-format.md（v1 冻结）——路径、预算、快照与归档语义
// 不要在本文件里私自偏离。
//
// 设计：全内存不做缓存，每次操作直读直写（记忆文件小且低频，
// 简单优先）；rev 是内容 sha256 前 12 位（乐观并发）；写前快照
// 落 history/<name>/<ts>.md；归档 = 移动 + 索引行移除（幂等）。
import { createHash } from "node:crypto";
import { pilotDataContainer, pilotHome, projectDataContainer } from "../home";
import { constants } from "node:fs";
import { copyFile, readdir, readFile, rename, rm, writeFile, mkdir } from "node:fs/promises";
import { basename, dirname, join, resolve as resolvePath } from "node:path";
import { isMissing, MemoryBoundary } from "./paths";
import { MemoryPreferencesStore } from "./preferences";
import type {
  ArchiveMemoryRequest,
  ListMemoryResponse,
  MemoryFile,
  MemoryContext,
  ReadMemoryResponse,
  WriteMemoryRequest,
  WriteMemoryResponse,
} from "../protocol";

/** 文件名白名单：docs/memory-format.md §1（拒绝穿越/分隔符/隐藏文件）。 */
const NAME_RE = /^[a-zA-Z0-9_-]+(\.md)?$/;

/** 索引行长度警告阈值。 */
const INDEX_LINE_MAX = 120;

export class MemoryConflictError extends Error {
  constructor(currentRev: string) {
    super(`内容冲突：文件已被修改（当前 rev=${currentRev}），请重新读取并合并修改`);
    this.name = "MemoryConflictError";
  }
}

export class MemoryNotFoundError extends Error {
  constructor(name: string) {
    super(`记忆文件不存在：${name}`);
    this.name = "MemoryNotFoundError";
  }
}

export interface MemoryStoreOptions {
  context?: MemoryContext;
  /** Product context storage, independent of the shared project directory. */
  projectMemoryRoot?: string;
  /** 测试注入；缺省 PILOT_MEMORY_ROOT 环境变量，再缺省 <数据目录>/memory。 */
  globalRoot?: string;
}

interface ScopedPath {
  boundary: MemoryBoundary;
  name: string;
}

/** 快照文件名解析：ts 主体 + 可选同秒后缀（-2、-3…）。 */
const SNAP_RE = /^(\d{8}-\d{6})(?:-(\d+))?\.md$/;

// Serialize mutations across all store instances, including Agent tools and
// scoped management RPCs. Archive also edits the index, so lock the directory.
const mutations = new Map<string, Promise<unknown>>();
async function mutate<T>(root: string, body: () => Promise<T>): Promise<T> {
  const previous = mutations.get(root) ?? Promise.resolve();
  const task = previous.catch(() => {}).then(body);
  mutations.set(root, task);
  try { return await task; }
  finally { if (mutations.get(root) === task) mutations.delete(root); }
}

function snapKey(file: string): [string, number] | null {
  const m = SNAP_RE.exec(file);
  if (!m) return null;
  return [m[1], m[2] ? Number(m[2]) : 1];
}

export class MemoryStore {
  private readonly context?: MemoryContext;
  readonly preferences: MemoryPreferencesStore;
  private readonly globalRoot: string;
  private readonly globalBoundary: MemoryBoundary;
  private readonly scopedProjectBoundary?: MemoryBoundary;
  private readonly projectBoundaries = new Map<string, MemoryBoundary>();

  constructor(opts: MemoryStoreOptions = {}) {
    this.context = opts.context;
    if (opts.projectMemoryRoot) {
      const root = resolvePath(opts.projectMemoryRoot);
      this.scopedProjectBoundary = new MemoryBoundary(dirname(root), [basename(root)]);
    }
    // Explicit configuration authorizes its parent; default storage is anchored
    // at HOME so a data-container symlink cannot silently grant another directory.
    const configured = opts.globalRoot ?? process.env.PILOT_MEMORY_ROOT;
    const container = pilotDataContainer();
    this.globalRoot = configured ?? join(pilotHome(), container, "memory");
    this.globalBoundary = configured !== undefined
      ? new MemoryBoundary(dirname(resolvePath(configured)), [basename(resolvePath(configured))])
      : new MemoryBoundary(pilotHome(), [container, "memory"]);
    this.preferences = new MemoryPreferencesStore(name => this.globalBoundary.entryPath(name));
  }

  /** 全局层配置路径；读取必须经本 store 的安全访问层。 */
  get globalLayerRoot(): string {
    return this.globalRoot;
  }

  private boundaryFor(scope: "global" | "project", projectRoot?: string): MemoryBoundary {
    if (scope === "global") return this.globalBoundary;
    if (this.scopedProjectBoundary) return this.scopedProjectBoundary;
    if (!projectRoot) throw new Error("project scope 需要 projectRoot");
    const root = resolvePath(projectRoot);
    let boundary = this.projectBoundaries.get(root);
    if (!boundary) {
      boundary = new MemoryBoundary(root, [projectDataContainer(root), "memory"]);
      this.projectBoundaries.set(root, boundary);
    }
    return boundary;
  }

  /** Every entry point shares filename + canonical path validation. */
  private resolve(scope: "global" | "project", name: string, projectRoot?: string): ScopedPath {
    if (!NAME_RE.test(name)) throw new Error(`非法文件名：${name}（仅 [a-zA-Z0-9_-]+ 且不允许路径分隔）`);
    const fileName = name.endsWith(".md") ? name : `${name}.md`;
    const boundary = this.boundaryFor(scope, projectRoot);
    boundary.path(fileName);
    return { boundary, name: fileName };
  }

  private rev(content: string): string {
    return createHash("sha256").update(content, "utf8").digest("hex").slice(0, 12);
  }

  /** Publish complete historical copies without replacing an existing revision. */
  private async keepCopy(boundary: MemoryBoundary, directory: string[], prefix: string, content: string): Promise<string> {
    await mkdir(boundary.path(...directory), { recursive: true });
    const d = new Date();
    const p2 = (n: number) => String(n).padStart(2, "0");
    const stamp = `${d.getFullYear()}${p2(d.getMonth() + 1)}${p2(d.getDate())}-${p2(d.getHours())}${p2(d.getMinutes())}${p2(d.getSeconds())}`;
    const temporary = boundary.path(...directory, `.memory-${crypto.randomUUID()}.tmp`);
    try {
      await writeFile(temporary, content, { mode: 0o600, flag: "wx" });
      for (let n = 1; ; n++) {
        const name = `${prefix}${stamp}${n === 1 ? "" : `-${n}`}.md`;
        const destination = boundary.entryPath(...directory, name);
        try {
          await copyFile(temporary, destination, constants.COPYFILE_EXCL);
          return destination;
        } catch (error) {
          if ((error as NodeJS.ErrnoException).code !== "EEXIST") throw error;
        }
      }
    } finally {
      await rm(temporary, { force: true });
    }
  }

  /** 写前把当前内容快照进 history/<name>/（文件不存在则跳过）。 */
  private async snapshot(p: ScopedPath): Promise<void> {
    let current: string;
    try {
      current = await readFile(p.boundary.path(p.name), "utf8");
    } catch (error) {
      if (!isMissing(error)) throw error;
      return;
    }
    const topic = p.name.replace(/\.md$/, "");
    await this.keepCopy(p.boundary, ["history", topic], "", current);
  }

  /** 历史快照列表（新→旧；ts 主体字典序 + 同秒后缀数值序）。 */
  async listVersions(args: {
    scope: "global" | "project";
    name: string;
    projectRoot?: string;
  }): Promise<string[]> {
    const p = this.resolve(args.scope, args.name, args.projectRoot);
    const topic = p.name.replace(/\.md$/, "");
    try {
      const entries = (await readdir(p.boundary.path("history", topic))).filter((e) => snapKey(e) !== null);
      for (const entry of entries) p.boundary.path("history", topic, entry);
      return entries.sort((a, b) => {
        const [ta, sa] = snapKey(a)!;
        const [tb, sb] = snapKey(b)!;
        return ta !== tb ? (ta < tb ? 1 : -1) : sb - sa;
      });
    } catch (error) {
      if (!isMissing(error)) throw error;
      return [];
    }
  }

  async list(projectRoot: string, scopes: Array<"global" | "project"> = ["global", "project"]): Promise<ListMemoryResponse> {
    const files: MemoryFile[] = [];
    const prefs = await this.preferences.load();
    for (const scope of scopes) {
      const boundary = this.boundaryFor(scope, projectRoot);
      let entries: string[];
      try {
        entries = await readdir(boundary.path());
      } catch (error) {
        if (!isMissing(error)) throw error;
        continue;
      }
      for (const e of entries.sort()) {
        if (!e.endsWith(".md") || !NAME_RE.test(e)) continue;
        const content = await readFile(boundary.path(e), "utf8");
        const budget = scope === "global" && e === "user_profile.md" ? prefs.globalLimit : scope === "project" && e === "MEMORY.md" ? prefs.projectLimit : undefined;
        files.push({ scope, name: e, chars: content.length, rev: this.rev(content), ...(budget === undefined ? {} : { budget }) });
      }
    }
    return { files };
  }

  async read(args: {
    scope: "global" | "project";
    name: string;
    projectRoot?: string;
    /** 非空时读该历史快照（docs/memory-format.md §1）。 */
    version?: string;
  }): Promise<ReadMemoryResponse> {
    const p = this.resolve(args.scope, args.name, args.projectRoot);
    let content: string;
    if (args.version) {
      // 快照名已由 NAME_RE/snapKey 域约束；仍拒绝路径分隔（双保险）。
      if (/[\\/]/.test(args.version)) throw new Error(`非法版本名：${args.version}`);
      try {
        content = await readFile(
          p.boundary.path("history", p.name.replace(/\.md$/, ""), args.version),
          "utf8",
        );
      } catch (error) {
        if (!isMissing(error)) throw error;
        throw new MemoryNotFoundError(`${args.name}@${args.version}`);
      }
      return { content, rev: this.rev(content) };
    }
    try {
      content = await readFile(p.boundary.path(p.name), "utf8");
    } catch (error) {
      if (!isMissing(error)) throw error;
      throw new MemoryNotFoundError(args.name);
    }
    return {
      content,
      rev: this.rev(content),
      versions: await this.listVersions(args),
    };
  }

  /** 预算/规范警告（docs/memory-format.md §3/§4），不阻断写入。 */
  private async warnFor(name: string, content: string): Promise<string> {
    const prefs = await this.preferences.load();
    if (name === "user_profile.md" && content.length > prefs.globalLimit) {
      return `全局画像 ${content.length} 字符，超过 ${prefs.globalLimit} 预算，请精简或下沉`;
    }
    if (name === "MEMORY.md" && content.length > prefs.projectLimit) {
      return `项目索引 ${content.length} 字符，超过 ${prefs.projectLimit} 预算，考虑归档主题`;
    }
    if (name === "MEMORY.md") {
      const long = content.split("\n").find((l) => l.startsWith("- [") && l.length > INDEX_LINE_MAX);
      if (long) return `索引行超 ${INDEX_LINE_MAX} 字符（"${long.slice(0, 30)}…"），索引只写路由不写结论`;
    }
    return "";
  }

  async appendLine(req: WriteMemoryRequest & { scope: "global" | "project" }): Promise<WriteMemoryResponse> {
    const p = this.resolve(req.scope, req.name, req.projectRoot);
    const body = req.content.trimEnd();
    if (!body || /[\r\n]/.test(body)) throw new Error("appendLine 只接受非空单行条目");
    const line = body.startsWith("- ") ? body : `- ${body}`;
    return mutate(p.boundary.path(), async () => {
      let current = "";
      try { current = await readFile(p.boundary.path(p.name), "utf8"); }
      catch (error) { if (!isMissing(error)) throw error; }
      if (current.split(/\r?\n/).includes(line)) {
        return { rev: this.rev(current), chars: current.length, warn: await this.warnFor(p.name, current) };
      }
      const content = (current ? current.replace(/\n*$/, "\n") : "") + line + "\n";
      return this.writeLocked({ ...req, content });
    });
  }

  async write(req: WriteMemoryRequest & { scope?: "global" | "project" }): Promise<WriteMemoryResponse> {
    const scope = req.scope ?? (req.projectRoot ? "project" : "global");
    const p = this.resolve(scope, req.name, req.projectRoot);
    return mutate(p.boundary.path(), () => this.writeLocked(req));
  }

  private async writeLocked(req: WriteMemoryRequest & { scope?: "global" | "project" }): Promise<WriteMemoryResponse> {
    const scope = req.scope ?? (req.projectRoot ? "project" : "global");
    const p = this.resolve(scope, req.name, req.projectRoot);
    if (req.rev || req.createOnly) {
      let current: string | null = null;
      try {
        current = await readFile(p.boundary.path(p.name), "utf8");
      } catch (error) {
        if (!isMissing(error)) throw error;
        // 文件已不存在而调用方还持有旧 rev：同样视为冲突。
      }
      if (req.createOnly ? current !== null : current === null || this.rev(current) !== req.rev) {
        throw new MemoryConflictError(current === null ? "" : this.rev(current));
      }
    }
    const warn = await this.warnFor(p.name, req.content);
    await this.snapshot(p);
    await mkdir(p.boundary.path(), { recursive: true });
    const temporary = p.boundary.path(`.memory-${crypto.randomUUID()}.tmp`);
    try {
      await writeFile(temporary, req.content, { mode: 0o600, flag: "wx" });
      await rename(temporary, p.boundary.path(p.name));
    } finally {
      await rm(temporary, { force: true });
    }
    resourceChanged("memory-changed", { projectRoot: req.projectRoot, resourceScope: scope, resourceName: p.name, memoryContext: this.context });
    return { rev: this.rev(req.content), chars: req.content.length, warn };
  }

  async archive(req: ArchiveMemoryRequest): Promise<void> {
    const p = this.resolve("project", req.name, req.projectRoot);
    return mutate(p.boundary.path(), () => this.archiveLocked(req));
  }

  private async archiveLocked(req: ArchiveMemoryRequest): Promise<void> {
    const p = this.resolve("project", req.name, req.projectRoot);
    let content: string;
    try {
      content = await readFile(p.boundary.path(p.name), "utf8");
    } catch (error) {
      if (!isMissing(error)) throw error;
      throw new MemoryNotFoundError(req.name);
    }
    const index = this.resolve("project", "MEMORY.md", req.projectRoot);
    let keptIndex: string | undefined;
    try {
      const idx = await readFile(index.boundary.path(index.name), "utf8");
      const target = req.name.replace(/\.md$/, "");
      const lines = idx.split("\n");
      const kept = lines.filter((line) => !line.includes(`](${target}.md)`) && !line.includes(`](${target})`));
      if (p.boundary.path(p.name) !== index.boundary.path(index.name) && kept.length !== lines.length) {
        index.boundary.path("history", "MEMORY");
        keptIndex = kept.join("\n");
      }
    } catch (error) {
      if (!isMissing(error)) throw error;
    }
    const archived = await this.keepCopy(p.boundary, ["archive"], p.name.slice(0, -3) + "-", content);
    try {
      if (keptIndex !== undefined) {
        await this.writeLocked({ projectRoot: req.projectRoot, name: index.name, content: keptIndex, scope: "project" });
      }
    } catch (error) {
      await rm(archived);
      throw error;
    }
    // Delete only the source entry, after its archive and index are committed.
    await rm(p.boundary.entryPath(p.name));
    resourceChanged("memory-changed", { projectRoot: req.projectRoot, resourceScope: "project", resourceName: p.name, memoryContext: this.context });
  }
}
