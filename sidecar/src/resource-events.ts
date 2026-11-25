import type { Event } from "./protocol";

// Product data events are emitted only after persistence succeeds. Connections
// subscribe once and unsubscribe on close; tools and RPC share this path.
const listeners = new Set<(event: Event) => void>();
export function subscribeResources(listener: (event: Event) => void): () => void {
 listeners.add(listener); return () => { listeners.delete(listener); };
}
export function resourceChanged(type: "memory-changed" | "planning-changed" | "resources-changed", fields: Pick<Event, "projectRoot" | "resourceName" | "resourceScope" | "memoryContext"> = {}) {
 for (const listener of listeners) { try { listener({ type, sessionId: "", ...fields }); } catch { /* A closed view cannot roll back a committed write. */ } }
}
