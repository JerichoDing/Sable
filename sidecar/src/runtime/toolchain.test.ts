// toolchain 模块测试：经 deps.bridge 注入 fake（隔离真实 ~/.sable 的
// mcp.json 与 stdio 连接），验证 readOnly 白名单、MCP 工具并入、
// 权限 gate 与资源加载器产物。agentDir 经 PI_CODING_AGENT_DIR 环境变量
// 指向临时目录（SDK getAgentDir 尊重该变量），loader 不触碰真实 home。
import { afterEach, describe, expect, it } from "bun:test";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { DefaultResourceLoader, type ToolDefinition } from "@earendil-works/pi-coding-agent";
import { PermissionGate } from "../permissions";
import type { Event } from "../protocol";
import { assembleToolchain, type BridgeLike } from "./toolchain";

/** 计数 fake bridge：记录 ensure 次数、返回固定 customTools。 */
function fakeBridge(tools: unknown[] = []): BridgeLike & { ensureCalls: () => number } {
  let calls = 0;
  return {
    ensure: async () => {
      calls++;
    },
    asCustomTools: () => tools as never,
    ensureCalls: () => calls,
  };
}

let tmpAgentDirs: string[] = [];
/** 原始 env 值：null 表示尚未捕获（首个 run 前）；捕获后跨多次 run
 *  稳定，避免第二次 run 把已替换的临时值当原始值存下。 */
let originalAgentDir: string | undefined | null = null;

afterEach(async () => {
  if (originalAgentDir !== null) {
    if (originalAgentDir === undefined) delete process.env.PI_CODING_AGENT_DIR;
    else process.env.PI_CODING_AGENT_DIR = originalAgentDir;
    originalAgentDir = null;
  }
  for (const d of tmpAgentDirs) {
    await rm(d, { recursive: true, force: true }).catch(() => {});
  }
  tmpAgentDirs = [];
});

/** 隔离 agentDir 后跑一次组装。 */
async function run(req: { projectRoot: string; readOnly?: boolean; fullAccess?: boolean }, br: BridgeLike) {
  const dir = await mkdtemp(join(tmpdir(), "sc2-toolchain-"));
  tmpAgentDirs.push(dir);
  if (originalAgentDir === null) {
    originalAgentDir = process.env.PI_CODING_AGENT_DIR;
  }
  process.env.PI_CODING_AGENT_DIR = dir;
  const events: Event[] = [];
  const result = await assembleToolchain(
    req,
    (e) => events.push(e),
    { bridge: br },
  );
  return { result, events };
}

describe("assembleToolchain", () => {
  it("readOnly=true：只读白名单 + 加载器 + 权限 gate（无 MCP 工具）", async () => {
    const cwd = await mkdtemp(join(tmpdir(), "sc2-proj-"));
    try {
      const br = fakeBridge();
      const { result, events } = await run({ projectRoot: cwd, readOnly: true }, br);
      expect(result.options.tools).toEqual(["read", "grep", "ls", "find", "memory_read", "memory_search", "ask_user"]);
      // PP-01 起记忆工具常驻（readOnly 只挂 read/search）；无 NativeSession 时不挂 NativeBridge 工具。
      expect(result.options.customTools?.map((t) => t.name)).toEqual([
        "memory_read",
        "memory_search",
        "ask_user",
      ]);
      expect(result.options.resourceLoader).toBeInstanceOf(DefaultResourceLoader);
      expect(result.permissions).toBeInstanceOf(PermissionGate);
      expect(br.ensureCalls()).toBe(0);
      expect(events).toEqual([]); // 组装阶段不产生协议事件
    } finally {
      await rm(cwd, { recursive: true, force: true }).catch(() => {});
    }
  });

  it("readOnly 缺省：不写 tools 键（SDK 默认工具面）", async () => {
    const cwd = await mkdtemp(join(tmpdir(), "sc2-proj-"));
    try {
      const { result } = await run({ projectRoot: cwd }, fakeBridge());
      expect(result.options.tools).toBeUndefined();
      expect("tools" in result.options).toBe(false);
    } finally {
      await rm(cwd, { recursive: true, force: true }).catch(() => {});
    }
  });

  it("clarification is available in every mode and full access bypasses tool approval", async () => {
    const cwd = await mkdtemp(join(tmpdir(), "sc2-modes-"));
    try {
      for (const mode of [{}, { fullAccess: true }, { readOnly: true }]) {
        const { result, events } = await run({ projectRoot: cwd, ...mode }, fakeBridge());
        expect(result.options.customTools?.some(tool => tool.name === "ask_user")).toBe(true);
        if (mode.fullAccess) {
          expect(await result.permissions.handle({ toolName: "write", input: { path: "draft", content: "text" } })).toEqual({});
          expect(events).toEqual([]);
        }
        await result.dispose();
      }
    } finally { await rm(cwd, { recursive: true, force: true }); }
  });

  it("MCP 工具非空：并入 customTools 且保持顺序", async () => {
    const cwd = await mkdtemp(join(tmpdir(), "sc2-proj-"));
    try {
      const toolA = { name: "SrvA" } as unknown as ToolDefinition;
      const toolB = { name: "SrvB" } as unknown as ToolDefinition;
      const { result } = await run({ projectRoot: cwd }, fakeBridge([toolA, toolB]));
      // MCP 工具在前，记忆工具（PP-01）随后常驻。
      expect(result.options.customTools?.slice(0, 2)).toEqual([toolA, toolB]);
      expect(result.options.customTools?.map((t) => t.name).slice(2)).toEqual([
        "memory_read",
        "memory_write",
        "memory_search",
        "ask_user",
      ]);
      // Plan mode skips unknown MCP; SDK's allowlist includes safe custom tools.
      const ro = await run({ projectRoot: cwd, readOnly: true }, fakeBridge([toolA]));
      expect(ro.result.options.tools).toEqual(["read", "grep", "ls", "find", "memory_read", "memory_search", "ask_user"]);
      expect(ro.result.options.customTools?.map((t) => t.name)).toEqual([
        "memory_read",
        "memory_search",
        "ask_user",
      ]);
    } finally {
      await rm(cwd, { recursive: true, force: true }).catch(() => {});
    }
  });
});
