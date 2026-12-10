// 资源域 handler 测试：listSkills（进程内：getAgentDir 动态读
// PI_CODING_AGENT_DIR，可安全重定向）与 MCP 三方法（子进程：bridge
// 的 mcp.json 路径经 homedir() 触达真实 ~/.sable，Bun 下运行中改
// HOME 无效，须经 child-runner 启动时注入，不动真实数据）。
import { describe, expect, test, beforeAll, afterAll } from "bun:test";
import { spawnSync } from "node:child_process";
import { mkdir, mkdtemp, readFile, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { resourceRoutes } from "./resources";
import { makeCtx } from "./testing";

const RUNNER = join(import.meta.dir, "child-runner.ts");

interface ServerItem {
  name: string;
  status: string;
  error?: string;
  tools: Array<{ name: string; description: string }>;
}

/** 在隔离 HOME 子进程里执行 MCP 域 handler。 */
function runMcp(method: string, params: unknown, home: string) {
  const p = spawnSync(
    process.execPath,
    [RUNNER, method, params === undefined ? "" : JSON.stringify(params)],
    { env: { ...process.env, HOME: home }, encoding: "utf-8" },
  );
  if (p.status !== 0) throw new Error(`child runner failed: ${p.stderr.slice(-500)}`);
  return JSON.parse(p.stdout.trim().split("\n").pop()!) as {
    result?: { servers: ServerItem[] };
    error?: string;
  };
}

const listSkills = resourceRoutes.listSkills as (p: unknown) => Promise<{
  skills: Array<{ id?: string; name: string; description: string; source: string; path: string; enabled?: boolean }>;
}>;
const installSkill = resourceRoutes.installSkill as (p: unknown) => Promise<{ skill: { id?: string; name: string; enabled?: boolean; path: string } }>;
const setSkillEnabled = resourceRoutes.setSkillEnabled as (p: unknown) => Promise<{ skill: { id?: string; name: string; enabled?: boolean; path: string } }>;

// ---------------------------------------------------------------------------
// listSkills：进程内（PI_CODING_AGENT_DIR 动态生效）
// ---------------------------------------------------------------------------
let realAgentDir: string | undefined;
let home: string;
let globalSkills: string;
let projectRoot: string;

beforeAll(async () => {
  realAgentDir = process.env.PI_CODING_AGENT_DIR;
  home = await mkdtemp(join(tmpdir(), "sc3-res-home-"));
  globalSkills = join(home, "pi-agent", "skills");
  process.env.PI_CODING_AGENT_DIR = join(home, "pi-agent"); // getAgentDir 重定向

  // 全局 skill：带 frontmatter（name/description 带引号，验 strip）。
  await mkdir(join(globalSkills, "alpha"), { recursive: true });
  await writeFile(
    join(globalSkills, "alpha", "SKILL.md"),
    `---\nname: "Alpha Skill"\ndescription: '全局技能'\n---\n正文`,
  );
  // 全局无 SKILL.md 的目录：跳过。
  await mkdir(join(globalSkills, "skipme"), { recursive: true });

  // 项目 skill：无 frontmatter → name 落目录名、description 空串。
  projectRoot = await mkdtemp(join(tmpdir(), "sc3-res-proj-"));
  await mkdir(join(projectRoot, ".pi", "skills", "beta"), { recursive: true });
  await writeFile(join(projectRoot, ".pi", "skills", "beta", "SKILL.md"), "无 frontmatter 正文");
});
afterAll(() => {
  if (realAgentDir === undefined) delete process.env.PI_CODING_AGENT_DIR;
  else process.env.PI_CODING_AGENT_DIR = realAgentDir;
});

describe("listSkills", () => {
  test("全局+项目双目录扫描：frontmatter 解析与回退、无 SKILL.md 跳过", async () => {
    const res = await listSkills({ projectRoot });
    const alpha = res.skills.find((s) => s.source === "global" && s.name === "Alpha Skill");
    expect(alpha).toBeTruthy();
    expect(alpha!.description).toBe("全局技能"); // 单引号被剥
    expect(alpha!.path).toBe(join(globalSkills, "alpha", "SKILL.md"));
    const beta = res.skills.find((s) => s.source === "project" && s.name === "beta");
    expect(beta).toBeTruthy();
    expect(beta!.description).toBe(""); // 无 frontmatter → 空串
    expect(res.skills.find((s) => s.path.includes("skipme"))).toBeUndefined(); // 无 SKILL.md 跳过
  });

  test("未关联工作区时只列出全局与内置技能", async () => {
    const previous = process.cwd();
    try {
      process.chdir(projectRoot);
      const res = await listSkills({ projectRoot: "" });
      expect(res.skills.some((s) => s.source === "global")).toBe(true);
      expect(res.skills.some((s) => s.source === "project")).toBe(false);
    } finally {
      process.chdir(previous);
    }
  });

  test("projectRoot 缺省回退 process.cwd()（不抛错）", async () => {
    const res = await listSkills(undefined);
    expect(Array.isArray(res.skills)).toBe(true);
  });

  test("frontmatter 之外的键不解析（轻量解析器只认 name/description）", async () => {
    await mkdir(join(globalSkills, "gamma"), { recursive: true });
    await writeFile(
      join(globalSkills, "gamma", "SKILL.md"),
      `---\nauthor: someone\nname: gamma-skill\ndescription: 只认这两个键\n---\n`,
    );
    const res = await listSkills({ projectRoot });
    const gamma = res.skills.find((s) => s.name === "gamma-skill");
    expect(gamma!.description).toBe("只认这两个键");
  });
});

describe("installSkill / setSkillEnabled", () => {
  test("本地目录安装到 project scope，复制 SKILL.md 并可启停", async () => {
    const source = await mkdtemp(join(tmpdir(), "sc3-skill-source-"));
    await writeFile(join(source, "SKILL.md"), "---\nname: Local Helper\ndescription: 本地导入\n---\n正文");
    await mkdir(join(source, "refs"), { recursive: true });
    await writeFile(join(source, "refs", "note.txt"), "reference");

    const installed = await installSkill({ projectRoot, source, scope: "project" });
    expect(installed.skill.id).toBe("local-helper");
    expect(installed.skill.enabled).toBe(true);
    expect(installed.skill.path).toBe(join(projectRoot, ".pi", "skills", "local-helper", "SKILL.md"));
    expect(await readFile(join(projectRoot, ".pi", "skills", "local-helper", "refs", "note.txt"), "utf-8")).toBe("reference");

    const disabled = await setSkillEnabled({ projectRoot, id: "local-helper", scope: "project", enabled: false });
    expect(disabled.skill.enabled).toBe(false);
    expect(disabled.skill.path.endsWith("SKILL.md.disabled")).toBe(true);
    const listed = await listSkills({ projectRoot });
    expect(listed.skills.find((s) => s.id === "local-helper")?.enabled).toBe(false);

    const enabled = await setSkillEnabled({ projectRoot, id: "local-helper", scope: "project", enabled: true });
    expect(enabled.skill.enabled).toBe(true);
  });

  test("URL 直接 Markdown 安装使用可替换 fetch，非 URL scheme 拒绝", async () => {
    const resources = await import("./resources");
    const restore = resources.setSkillFetchForTest(async () => new Response("---\nname: Remote Skill\ndescription: URL\n---\n正文", { status: 200 }));
    try {
      const installed = await installSkill({ projectRoot, source: "https://example.test/remote.md", scope: "project" });
      expect(installed.skill.id).toBe("remote-skill");
      expect(await readFile(installed.skill.path, "utf-8")).toContain("Remote Skill");
    } finally {
      restore();
    }
    await expect(installSkill({ projectRoot, source: "file:///tmp/skill", scope: "project" })).rejects.toThrow("http or https");
  });

  test("重名、路径穿越和空文档拒绝", async () => {
    await expect(installSkill({ projectRoot, source: join(globalSkills, "alpha"), scope: "project" })).resolves.toBeTruthy();
    await expect(installSkill({ projectRoot, source: join(globalSkills, "alpha"), scope: "project" })).rejects.toThrow("already exists");
    await expect(setSkillEnabled({ projectRoot, id: "../escape", scope: "project", enabled: true })).rejects.toThrow("无效的技能标识");
  });
});

// ---------------------------------------------------------------------------
// MCP 面：子进程隔离（见文件头说明）
// ---------------------------------------------------------------------------
describe("MCP 面（listMCPServers / setMCPConfig / reloadMCP）", () => {
  test("无配置：ensure 幂等，servers 为空", async () => {
    const home = await mkdtemp(join(tmpdir(), "sc3-mcp-empty-"));
    const { result, error } = runMcp("listMCPServers", undefined, home);
    expect(error).toBeUndefined();
    expect(result!.servers).toEqual([]);
  });

  test("setMCPConfig：mcp.json 整体覆盖写入（空字段省略/disabled 序列化）+ reload 后状态回读", async () => {
    const home = await mkdtemp(join(tmpdir(), "sc3-mcp-cfg-"));
    const { result, error } = runMcp(
      "setMCPConfig",
      {
        servers: [
          { name: "gone", command: "nonexistent-cmd-sc3" }, // 连不上 → error
          { name: "off", command: "anything", disabled: true }, // 不连接 → disabled
          { name: "full", command: "cmd", args: ["--x"], env: { K: "V" } },
        ],
      },
      home,
    );
    expect(error).toBeUndefined();
    // 文件内容：args/env 保留，空 args/env/disabled 省略，结尾带换行。
    const raw = await readFile(join(home, ".sable", "agent", "mcp.json"), "utf-8");
    expect(raw.endsWith("\n")).toBe(true);
    const cfg = JSON.parse(raw);
    expect(cfg.servers.gone).toEqual({ command: "nonexistent-cmd-sc3" });
    expect(cfg.servers.off).toEqual({ command: "anything", disabled: true });
    expect(cfg.servers.full).toEqual({ command: "cmd", args: ["--x"], env: { K: "V" } });
    // 状态回读：error（连接失败）与 disabled 并存。
    const byName = Object.fromEntries(result!.servers.map((s) => [s.name, s.status]));
    expect(byName.gone).toBe("error");
    expect(byName.off).toBe("disabled");
  });

  test("reloadMCP：重读同一配置，列表不丢", async () => {
    const home = await mkdtemp(join(tmpdir(), "sc3-mcp-reload-"));
    // Seed the persisted config. The previous test already covers the setter;
    // cold-start just the reader here, without starting an extra Pi runtime.
    const agent = join(home, ".sable", "agent");
    await mkdir(agent, { recursive: true });
    await writeFile(join(agent, "mcp.json"), JSON.stringify({ servers: { off: { command: "anything", disabled: true } } }));
    const { result, error } = runMcp("reloadMCP", undefined, home);
    expect(error).toBeUndefined();
    expect(result!.servers.map((s) => s.name)).toEqual(["off"]);
  });
});
