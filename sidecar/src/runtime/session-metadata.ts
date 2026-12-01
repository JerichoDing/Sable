// Product metadata stays outside Pi JSONL. A serialized, atomic writer keeps
// simultaneous archive operations from replacing each other's changes.
import { createHash, randomUUID } from "node:crypto";
import { lstat, mkdir, readFile, rename, rm, writeFile } from "node:fs/promises";
import { isAbsolute, join, resolve } from "node:path";
import type { SessionTopic } from "../protocol";
import { PILOT_AGENT_ROOT, sessionDirFor } from "./store";

export const welcomeEntryID = "sable-welcome";

interface Metadata {
  version: 1;
  projectRoot: string;
  archived: Record<string, true>;
  pinned?: Record<string, true>;
  names?: Record<string, string>;
  groups?: Record<string, string>;
  models?: Record<string, string>;
  welcomes?: Record<string, { text: string; deleted: boolean }>;
  topics?: Record<string, SessionTopic[]>;
}

export function projectKey(root: string): string {
  if (typeof root !== "string" || !isAbsolute(root) || root.includes("\0")) {
    throw new Error("projectRoot must be an absolute path");
  }
  return resolve(root);
}

function missing(error: unknown): boolean {
  return (error as NodeJS.ErrnoException).code === "ENOENT";
}

export function validSessionName(value: unknown): value is string {
  return typeof value === "string" && value === value.trim() && value.length > 0 &&
    [...value].length <= 100 && !/[\r\n\p{Cc}]/u.test(value);
}

function validTopic(value: SessionTopic): boolean {
  return !!value && typeof value === "object" && typeof value.id === "string" &&
    /^[0-9a-f-]{36}$/.test(value.id) && validSessionName(value.name) &&
    typeof value.text === "string" && value.text.trim().length > 0 && value.text.length <= 1_000_000;
}

export function sessionDisplayName(metadata: Metadata, id: string, fallback?: string): string | undefined {
  return metadata.names && Object.hasOwn(metadata.names, id) ? metadata.names[id] : fallback;
}

export class SessionMetadataStore {
  // All instances share the per-file queue. Scoped RPCs and live sessions may
  // instantiate separate stores for the same root; their writes still serialize.
  private static readonly writers = new Map<string, Promise<unknown>>();
  constructor(private readonly root = PILOT_AGENT_ROOT) {}

  private location(project: string) {
    project = projectKey(project);
    // SDK's encoded directory names can collide (a/b and a-b). Keep metadata
    // separate by the exact normalized root, and check the stored root too.
    const key = createHash("sha256").update(project).digest("hex");
    const dir = sessionDirFor(project, this.root);
    return { project, dir, file: join(dir, `.sable-metadata-${key}.json`) };
  }

  private async checkPath(dir: string, file: string): Promise<void> {
    // Reject redirected session containers and metadata files. The configured
    // home/root may itself be a legitimate canonical user location.
    for (const path of [join(this.root, "sessions"), dir, file]) {
      try {
        const stat = await lstat(path);
        if (stat.isSymbolicLink() || (path === file ? !stat.isFile() : !stat.isDirectory())) {
          throw new Error("会话元数据路径无效");
        }
      } catch (error) { if (!missing(error)) throw error; }
    }
  }

  async read(project: string): Promise<Metadata> {
    const { project: normalized, dir, file } = this.location(project);
    await this.checkPath(dir, file);
    let text: string;
    try { text = await readFile(file, "utf8"); }
    catch (error) {
      if (missing(error)) return { version: 1, projectRoot: normalized, archived: {} };
      throw error;
    }
    const data = JSON.parse(text) as Metadata;
    if (data?.topics !== undefined && (!data.topics || typeof data.topics !== "object" || Array.isArray(data.topics) ||
        Object.values(data.topics).some(topics => !Array.isArray(topics) || topics.some(topic => !validTopic(topic))))) {
      throw new Error("会话元数据损坏，未覆盖原文件");
    }
    if (data?.version !== 1 || data.projectRoot !== normalized ||
        !data.archived || typeof data.archived !== "object" || Array.isArray(data.archived) ||
        Object.values(data.archived).some(value => value !== true) ||
        (data.pinned !== undefined && (!data.pinned || typeof data.pinned !== "object" || Array.isArray(data.pinned) ||
          Object.values(data.pinned).some(value => value !== true))) ||
        (data.names !== undefined && (!data.names || typeof data.names !== "object" || Array.isArray(data.names) ||
          Object.values(data.names).some(value => !validSessionName(value)))) ||
        (data.welcomes !== undefined && (!data.welcomes || typeof data.welcomes !== "object" || Array.isArray(data.welcomes) ||
          Object.values(data.welcomes).some(value => !value || typeof value.text !== "string" || !value.text || value.text.length > 1024 || typeof value.deleted !== "boolean"))) ||
        (data.models !== undefined && (!data.models || typeof data.models !== "object" || Array.isArray(data.models) ||
          Object.values(data.models).some(value => typeof value !== "string" || !value || value.length > 512 || /[\p{Cc}]/u.test(value)))) ||
        (data.groups !== undefined && (!data.groups || typeof data.groups !== "object" || Array.isArray(data.groups) ||
          Object.values(data.groups).some(value => typeof value !== "string" || (value !== "" && (!isAbsolute(value) || value.includes("\0") || resolve(value) !== value)))))) {
      throw new Error("会话元数据损坏，未覆盖原文件");
    }
    return data;
  }

  async setArchived(project: string, sessionId: string, archived: boolean): Promise<void> {
    if (typeof archived !== "boolean") throw new Error("invalid archive request");
    await this.update(project, sessionId, data => {
      if (archived) {
        Object.defineProperty(data.archived, sessionId, { value: true, writable: true, enumerable: true, configurable: true });
        if (data.pinned) delete data.pinned[sessionId];
      } else delete data.archived[sessionId];
    });
  }

  async setPinned(project: string, sessionId: string, pinned: boolean): Promise<void> {
    if (typeof pinned !== "boolean") throw new Error("invalid pin request");
    await this.update(project, sessionId, data => {
      if (pinned && data.archived[sessionId]) throw new Error("archived session cannot be pinned");
      if (pinned) Object.defineProperty(data.pinned ??= {}, sessionId, { value: true, writable: true, enumerable: true, configurable: true });
      else if (data.pinned) delete data.pinned[sessionId];
    });
  }

  async remove(project: string, sessionId: string): Promise<void> {
    await this.update(project, sessionId, data => {
      delete data.archived[sessionId];
      if (data.pinned) delete data.pinned[sessionId];
      if (data.names) delete data.names[sessionId];
      if (data.groups) delete data.groups[sessionId];
      if (data.models) delete data.models[sessionId];
      if (data.welcomes) delete data.welcomes[sessionId];
      if (data.topics) delete data.topics[sessionId];
    });
  }

  async rename(project: string, sessionId: string, name: string): Promise<void> {
    if (!validSessionName(name)) throw new Error("invalid session name");
    await this.update(project, sessionId, data => {
      Object.defineProperty(data.names ??= {}, sessionId, { value: name, writable: true, enumerable: true, configurable: true });
    });
  }

  async setModel(project: string, sessionId: string, model: string): Promise<void> {
    if (!model || model.length > 512 || /[\p{Cc}]/u.test(model)) throw new Error("invalid session model");
    await this.update(project, sessionId, data => {
      Object.defineProperty(data.models ??= {}, sessionId, { value: model, writable: true, enumerable: true, configurable: true });
    });
  }

  async ensureWelcome(project: string, sessionId: string, name: string): Promise<void> {
    if (!name || name.length > 512) throw new Error("invalid Bot name");
    await this.update(project, sessionId, data => {
      const welcomes = data.welcomes ??= {};
      if (!Object.hasOwn(welcomes, sessionId)) Object.defineProperty(welcomes, sessionId, {
        value: { text: `你好，我是 ${name}。有什么工作可以交给我？`, deleted: false }, writable: true, enumerable: true, configurable: true,
      });
    });
  }

  async deleteWelcome(project: string, sessionId: string): Promise<void> {
    await this.update(project, sessionId, data => {
      const welcome = data.welcomes?.[sessionId];
      if (!welcome) throw new Error("welcome message not found");
      welcome.deleted = true;
    });
  }

  async move(project: string, sessionId: string, groupRoot: string): Promise<void> {
    if (typeof groupRoot !== "string") throw new Error("invalid project group");
    const group = groupRoot === "" ? "" : projectKey(groupRoot);
    await this.update(project, sessionId, data => {
      Object.defineProperty(data.groups ??= {}, sessionId, { value: group, writable: true, enumerable: true, configurable: true });
    });
  }

  async createTopic(project: string, sessionId: string, name: string, text: string): Promise<SessionTopic> {
    const topic = { id: randomUUID(), name, text };
    if (!validTopic(topic)) throw new Error("invalid topic");
    await this.update(project, sessionId, data => {
      const topics = data.topics ??= {};
      const existing = Object.hasOwn(topics, sessionId) ? topics[sessionId] : [];
      Object.defineProperty(topics, sessionId, { value: [...existing, topic], writable: true, enumerable: true, configurable: true });
    });
    return topic;
  }

  async deleteTopic(project: string, sessionId: string, topicId: string): Promise<void> {
    if (typeof topicId !== "string" || !/^[0-9a-f-]{36}$/.test(topicId)) throw new Error("invalid topic id");
    await this.update(project, sessionId, data => {
      if (!data.topics || !Object.hasOwn(data.topics, sessionId)) return;
      const remaining = data.topics[sessionId].filter(topic => topic.id !== topicId);
      if (remaining.length) data.topics[sessionId] = remaining;
      else delete data.topics[sessionId];
    });
  }

  private async update(project: string, sessionId: string, change: (data: Metadata) => void): Promise<void> {
    if (!sessionId || typeof sessionId !== "string" || sessionId.includes("\0")) throw new Error("invalid session id");
    const { project: normalized, dir, file } = this.location(project);
    const previous = SessionMetadataStore.writers.get(file) ?? Promise.resolve();
    const task = previous.catch(() => {}).then(async () => {
      const data = await this.read(normalized);
      const before = JSON.stringify(data);
      change(data);
      if (JSON.stringify(data) === before) return;
      await this.checkPath(dir, file);
      await mkdir(dir, { recursive: true });
      await this.checkPath(dir, file);
      const temporary = join(dir, `.sable-metadata-${randomUUID()}.tmp`);
      try {
        await writeFile(temporary, JSON.stringify(data), { flag: "wx", mode: 0o600 });
        await this.checkPath(dir, file);
        await rename(temporary, file);
      } finally { await rm(temporary, { force: true }); }
    });
    SessionMetadataStore.writers.set(file, task);
    try { await task; }
    finally { if (SessionMetadataStore.writers.get(file) === task) SessionMetadataStore.writers.delete(file); }
  }
}

export const sessionMetadata = new SessionMetadataStore();
