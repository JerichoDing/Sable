// 记忆域 handlers：listMemory / readMemory / writeMemory / archiveMemory。
// why: PP-01 记忆系统的 RPC 面；全部薄封装 MemoryStore（fs 事实源），
// 不落业务判断。store 是进程级单例；测试经 setMemoryStoreForTesting
// 注入临时目录实例。
import type {
  ArchiveMemoryRequest,
  ListMemoryRequest,
  ListMemoryResponse,
  ReadMemoryRequest,
  ReadMemoryResponse,
  WriteMemoryRequest,
  WriteMemoryResponse,
} from "../protocol";
import { MemoryConflictError, MemoryNotFoundError, MemoryStore } from "../memory/store";
import type { RpcHandler } from "./index";
import { isAbsolute, resolve } from "node:path";
import { scopeKey } from "../runtime/store";
import { memoryStoreFor } from "../runtime/memory-store";
import type { MemoryContext } from "../protocol";

/** server 定义错误码（JSON-RPC 自定义区间；Go 侧 ErrRevConflict 检测依赖它）。 */
export const ERR_MEMORY_CONFLICT = -32001;
export const ERR_MEMORY_NOT_FOUND = -32002;

/** store 异常 → 带 code 的 RPC 错误（main.ts 透传 code）。 */
function coded(e: unknown): Error {
  if (e instanceof MemoryConflictError) return Object.assign(new Error(e.message), { code: ERR_MEMORY_CONFLICT });
  if (e instanceof MemoryNotFoundError) return Object.assign(new Error(e.message), { code: ERR_MEMORY_NOT_FOUND });
  return e instanceof Error ? e : new Error(String(e));
}

let store = new MemoryStore();

function selectedStore(p: { context?: MemoryContext; projectRoot?: string }): MemoryStore {
  if (p.context === undefined) return store;
  const context = p.context;
  if (!context || typeof context.projectRoot !== "string" || !isAbsolute(context.projectRoot) || !scopeKey(context.scope)) throw new Error("invalid memory context");
  if (p.projectRoot && resolve(p.projectRoot) !== resolve(context.projectRoot)) throw new Error("memory context project mismatch");
  return memoryStoreFor(context);
}

/** 测试注入（仅测试引用，不进 sidecar bundle 逻辑）。 */
export function setMemoryStoreForTesting(s: MemoryStore): void {
  store = s;
}

export const memoryRoutes: Record<string, RpcHandler> = {
  async getMemoryPreferences() { return store.preferences.load(); },
  async setMemoryPreferences(params) { return store.preferences.save(params); },
  async listMemory(params): Promise<ListMemoryResponse> {
    const p = (params ?? {}) as ListMemoryRequest;
    if (!p.projectRoot) throw new Error("projectRoot is required");
    try {
      return await selectedStore(p).list(p.projectRoot);
    } catch (e) {
      throw coded(e);
    }
  },

  async readMemory(params): Promise<ReadMemoryResponse> {
    const p = (params ?? {}) as ReadMemoryRequest;
    if (!p.name) throw new Error("name is required");
    try {
      return await selectedStore(p).read({
        scope: p.projectRoot ? "project" : "global",
        name: p.name,
        projectRoot: p.projectRoot,
        version: p.version,
      });
    } catch (e) {
      throw coded(e);
    }
  },

  async writeMemory(params): Promise<WriteMemoryResponse> {
    const p = (params ?? {}) as WriteMemoryRequest;
    if (!p.name) throw new Error("name is required");
    try {
      return await selectedStore(p).write({
        scope: p.projectRoot ? "project" : "global",
        name: p.name,
        projectRoot: p.projectRoot,
        content: p.content,
        rev: p.rev,
        createOnly: p.createOnly,
      });
    } catch (e) {
      throw coded(e);
    }
  },

  async archiveMemory(params): Promise<void> {
    const p = (params ?? {}) as ArchiveMemoryRequest;
    if (!p.projectRoot) throw new Error("projectRoot is required");
    if (!p.name) throw new Error("name is required");
    try {
      await selectedStore(p).archive(p);
    } catch (e) {
      throw coded(e);
    }
  },
};
