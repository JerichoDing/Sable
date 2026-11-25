import { sharedRegistry } from "./delegation/registry";
// Pi sidecar：把 Pi Agent SDK 封装为 JSON-RPC 服务，供 Go 主进程调用
// （协议 v2，启动令牌鉴权）。启动协议：监听 127.0.0.1 随机端口 →
// stdout 打印一行 READY JSON，此后 stdout 不再输出（日志全走 stderr）。
//
// SC-3 拆分后本文件只留进程壳：方法分发全部在 rpc/（路由表全貌见
// docs/handoff/SC-3-rpc.md）；LocalSession.permissions 的模块
// augmentation 迁至 rpc/index.ts（随 "./rpc" 加载对本文件同样生效）。
import { subscribeResources } from "./resource-events";
import { randomBytes, timingSafeEqual } from "node:crypto";
import { NativeBridge } from "./native/bridge";
import { WebSocketServer } from "ws";
import { pilotDataContainer, pilotHome } from "./home";
import { join } from "node:path";
import { PROTOCOL_VERSION, type Event, type Notification, type Request, type Response } from "./protocol";
import { echoSessionFactory, piSessionFactory, type LocalSession, type SessionFactory } from "./session";
import { buildRouteTable } from "./rpc";
import { SIDECAR_VERSION, sdkVersion } from "./rpc/version";

/** JSON-RPC 错误码（对齐常见约定） */
const ERR_METHOD_NOT_FOUND = -32601;
const ERR_INTERNAL = -32603;

function log(...args: unknown[]) {
  console.error("[sidecar]", ...args);
}

function isRequest(msg: unknown): msg is Request {
  const r = msg as Request;
  return !!r && typeof r === "object" && r.jsonrpc === "2.0" &&
    Number.isSafeInteger(r.id) && r.id > 0 && typeof r.method === "string";
}

// 会话工厂选择：默认真实 Pi SDK；PI_SIDECAR_SESSION_MODE=echo 用 mock（无凭据环境/基准）。
const defaultSessionFactory: SessionFactory =
  process.env.PI_SIDECAR_SESSION_MODE === "echo" ? echoSessionFactory : piSessionFactory;

/** Injectable factory is a test seam; production uses the same WebSocket path. */
export async function startSidecar(sessionFactory: SessionFactory = defaultSessionFactory, authToken = randomBytes(32).toString("hex")) {
 if (!/^[a-f0-9]{64}$/.test(authToken)) throw new Error("invalid sidecar authentication configuration");
  const sessions = new Map<string, LocalSession>();
  const routeTable = buildRouteTable();
  let shuttingDown = false;
  let shutdownPromise: Promise<void> | undefined;
  const closing = new WeakMap<LocalSession, Promise<void>>();
  // Includes replaced IDs still held by another connection, until truly closed.
  const liveSessions = new Set<LocalSession>();
  const closeSession = (s: LocalSession): Promise<void> => s.close().catch(() => {});
  const denyAll = (items: LocalSession[], reason: string) => {
    // No await between gates: one slow close must not leave another gate open.
    for (const s of items) {
      s.permissions?.flush(reason);
      s.questions?.flush();
    }
  };

  // 每个连接一个闭包：事件只推给持有该会话的连接。
  const wss = new WebSocketServer({ host: "127.0.0.1", port: 0, maxPayload: 64 * 1024 * 1024,
    verifyClient: ({req}: {req: import("node:http").IncomingMessage}) => {
      const header = req.headers.authorization;
      if (req.headers.origin !== undefined || typeof header !== "string") return false;
      const supplied = Buffer.from(header), expected = Buffer.from(`Bearer ${authToken}`);
      return supplied.length === expected.length && timingSafeEqual(supplied, expected);
    },
  }); // 随机端口
  wss.on("connection", (ws) => {
    // Only token-authenticated, non-browser connections reach this callback.
    // Keep object identity: another connection may have restored the same ID.
    const owned = new Set<LocalSession>();
    let disconnected = false;
    const connectionAbort = new AbortController();
    const ownedFactory: SessionFactory = async (req, sessionEmit, services) => {
      const result = await sessionFactory(req, sessionEmit, services);
      const session = result.session;
      const originalClose = session.close.bind(session);
      session.close = () => {
        const existing = closing.get(session);
        if (existing) return existing;
        const task = Promise.resolve().then(originalClose).finally(() => {
          liveSessions.delete(session);
          owned.delete(session);
        });
        closing.set(session, task);
        return task;
      };
      liveSessions.add(session);
      if (disconnected || shuttingDown || ws.readyState !== ws.OPEN) {
        denyAll([result.session], "连接已断开，未授权操作已阻止");
        await closeSession(result.session);
        throw new Error("connection closed during session creation");
      }
      owned.add(result.session);
      return result;
    };
    ws.on("close", () => {
      disconnected = true;
      connectionAbort.abort();
      const items = [...owned];
      owned.clear();
      denyAll(items, "连接已断开，未授权操作已阻止");
      for (const s of items) {
        if (sessions.get(s.id) === s) sessions.delete(s.id);
        void closeSession(s);
      }
    });
    const send = (data: unknown) => {
      if (ws.readyState === ws.OPEN) ws.send(JSON.stringify(data));
    };
    // 事件统一打戳（Unix 毫秒）：端到端延迟度量（R-M0.3）用。
    const emit = (e: Event) => {
      const stamped = { ts: Date.now(), ...e };
      const n: Notification = { jsonrpc: "2.0", method: "event", params: stamped };
      send(n);
    };

    const unsubscribeResources = subscribeResources(emit);
    connectionAbort.signal.addEventListener("abort", unsubscribeResources, { once: true });
    const native = new NativeBridge(send, connectionAbort.signal);

    const requests = new Map<number, AbortController>();
    ws.on("message", async (raw) => {
      if (shuttingDown || disconnected) return;
      let msg: unknown;
      try {
        msg = JSON.parse(String(raw));
      } catch {
        log("bad json (payload omitted)");
        return;
      }
      const notice = msg as {method?:string;params?:{id?:number};id?:unknown} | null;
      if (notice?.method === "cancelRequest" && notice.id === undefined) {
        if (typeof notice.params?.id === "number") requests.get(notice.params.id)?.abort();
        return;
      }
      if (native.receive(msg)) return;
      if (!isRequest(msg)) {
        log("ignoring non-request (payload omitted)");
        return;
      }

      const cancellable = msg.method === "createSession" || msg.method === "installSkill";
      const controller = cancellable ? new AbortController() : undefined;
      if (controller) requests.set(msg.id, controller);
      try {
        const handler = routeTable.get(msg.method);
        if (!handler) {
          // 未知方法：-32601（拆分前 dispatch default 分支的意图行为；
          // 原 catch 写死 -32603 使该 code 从未生效，此处按意图修正）。
          throw Object.assign(new Error(`method not found: ${msg.method}`), {
            code: ERR_METHOD_NOT_FOUND,
          });
        }
        const result = await handler(msg.params, { emit, sessions, sessionFactory: ownedFactory, signal: connectionAbort.signal, requestSignal: controller && AbortSignal.any([controller.signal,connectionAbort.signal]), native });
        const res: Response = { jsonrpc: "2.0", id: msg.id, result };
        send(res);
      } catch (err) {
        const candidate = (err as { code?: unknown } | null)?.code;
        const error = {
          // Node/Bun filesystem errors carry string codes (e.g. EEXIST).
          // JSON-RPC requires a numeric code; a string makes typed clients
          // discard the response and wait until their request times out.
          code: typeof candidate === "number" && Number.isSafeInteger(candidate) ? candidate : ERR_INTERNAL,
          message: err instanceof Error ? err.message : String(err),
        };
        const res: Response = { jsonrpc: "2.0", id: msg.id, error };
        send(res);
      } finally { if (controller) requests.delete(msg.id); }
    });

    ws.on("error", (err) => log("ws error:", err.message));
  });

  await new Promise<void>((resolve) => wss.once("listening", resolve));
  const addr = wss.address();
  const port = typeof addr === "object" && addr ? addr.port : 0;
  if (!port) throw new Error("failed to bind WebSocket server");

  const shutdown = (): Promise<void> => {
    if (shutdownPromise) return shutdownPromise;
    shuttingDown = true;
    const items = [...new Set([...liveSessions, ...sessions.values()])];
    denyAll(items, "进程正在退出，未授权操作已阻止");
    sessions.clear();
    shutdownPromise = (async () => {
      await Promise.all(items.map(closeSession));
      for (const ws of wss.clients) ws.terminate();
      // Bun 1.3.6's ws/http close callback can hang after upgraded connections.
      // All session aborts have settled; stop accepting without awaiting that
      // callback. The process shell exits only after this shutdown promise.
      wss.close();
    })();
    return shutdownPromise;
  };
  return { port, sessions, shutdown, wss, authToken };
}

async function main() {
  await sharedRegistry().reconcileStale();
  if (!process.env.PI_CODING_AGENT_DIR) {
    process.env.PI_CODING_AGENT_DIR = join(pilotHome(), pilotDataContainer(), "agent");
  }
  const token = process.env.MYGO_PI_AUTH_TOKEN;
  delete process.env.MYGO_PI_AUTH_TOKEN; // Do not pass host authentication to SDK tools or MCP subprocesses.
  if (!token) throw new Error("sidecar must be launched by MyGo Pilot (authentication missing)");
  const { port, shutdown: stopServer } = await startSidecar(defaultSessionFactory, token);
  // READY 行：Go 主进程从 sidecar 的 stdout 读取。此后 stdout 保持干净。
  console.log(
    JSON.stringify({
      event: "ready",
      port,
      pid: process.pid,
      sidecarVersion: SIDECAR_VERSION,
      piSdkVersion: sdkVersion,
      protocolVersion: PROTOCOL_VERSION,
    }),
  );

  const shutdown = async () => {
    await stopServer();
    process.exit(0);
  };
  process.on("SIGINT", shutdown);
  process.on("SIGTERM", shutdown);
  log(`listening on 127.0.0.1:${port} (protocol v${PROTOCOL_VERSION})`);
}

if (import.meta.main) {
  main().catch((err) => {
    log("fatal:", err);
    process.exit(1);
  });
}
