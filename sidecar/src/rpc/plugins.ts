import type { RpcHandler } from "./index";
import type { TransportPluginsRequest } from "../protocol";
import { transportPlugins } from "../plugins/runtime";
export const pluginRoutes: Record<string, RpcHandler> = {
  async transportPlugins(params) {
    const p = params as TransportPluginsRequest;
    if (!p || !["get", "configure", "logs", "clear"].includes(p.action) || (p.sessionId !== undefined && typeof p.sessionId !== "string")) throw new Error("插件请求无效");
    if (p.action === "configure") transportPlugins.configure(p.config);
    if (p.action === "clear") transportPlugins.clear(p.sessionId);
    return transportPlugins.snapshot(p.sessionId, p.action === "logs" || p.action === "clear");
  },
};
