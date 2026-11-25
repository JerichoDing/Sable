import { join } from "node:path";
import { MemoryStore } from "../memory/store";
import type { SessionRequest } from "../protocol";
import { scopeKey, scopedAgentRoot } from "./store";

// Agent tools and management RPCs must select the same namespace.
export function memoryStoreFor(req: Pick<SessionRequest, "projectRoot" | "scope">): MemoryStore {
  if (!scopeKey(req.scope)) return new MemoryStore();
  const root = scopedAgentRoot(req);
  return new MemoryStore({globalRoot: join(root, "memory", "global"), projectMemoryRoot: join(root, "memory", "project"), context: {projectRoot:req.projectRoot,scope:{...req.scope!}}});
}
