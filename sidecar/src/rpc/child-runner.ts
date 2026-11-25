// 测试子进程 runner：在隔离 HOME 环境下执行一个 RPC handler，stdout
// 打一行结果 JSON。
// why: Bun 的 os.homedir() 在进程启动时快照 $HOME，测试进程运行中改
// env 无效；而 models/resources 域的 handler 经 channel.ts（模块加载
// 时固化 PILOT_AGENT_ROOT）与 mcp.ts（configPath 每次 homedir()）触达
// 真实 ~/.mygo-pilot 路径——这些 handler 必须在「启动时注入 HOME」的子
// 进程里跑（与 scripts/e2e-*.ts 的隔离惯例一致，不动真实数据）。
// 用法：bun child-runner.ts <method> [paramsJSON]
// 输出：{ result, events } 或 { error: "<message>" }（stdout 单行）。
import type { Event } from "../protocol";
import type { LocalSession, SessionFactory } from "../session";
import { modelRoutes } from "./models";
import { resourceRoutes } from "./resources";

const [method, paramsRaw] = process.argv.slice(2);
const params = paramsRaw ? JSON.parse(paramsRaw) : undefined;

// 事件收集（不外发）：createSession 等经 factory 触发事件的场景可断言。
const events: Event[] = [];
// runner 不测会话生命周期：factory 一律报错（防误用真实 SDK）。
const sessionFactory: SessionFactory = async () => {
  throw new Error("child-runner: sessionFactory unavailable");
};
const sessions = new Map<string, LocalSession>();

const routes = { ...modelRoutes, ...resourceRoutes };
const finish = (payload: unknown) => {
  console.log(JSON.stringify(payload));
  // 显式退出：MCP 连接的 15s 超时 setTimeout 不会被清除，事件循环
  // 会空等 timer 到期才退（实测子进程拖满 15s）。
  process.exit(0);
};
async function call(method: string, params: unknown) {
  const handler = routes[method];
  if (!handler) return { error: "handler not found: " + method };
  try {
    const result = await handler(params, { emit: e => events.push(e), sessions, sessionFactory });
    return { result, events: events.splice(0) };
  } catch (err) {
    return { error: err instanceof Error ? err.message : String(err) };
  }
}

// Multiple edits of one fixture must share its HOME and runtime registry.
if (method === "modelEdits") {
  const replies = [];
  for (const edit of params) replies.push(await call("setModelsConfig", edit));
  finish(replies);
} else if (method === "sequence") {
  const replies = [];
  for (const step of params) replies.push(await call(step.method, step.params));
  finish(replies);
} else {
  finish(await call(method, params));
}
