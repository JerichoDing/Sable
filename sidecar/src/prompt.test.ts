// SC-1 测试：convergeSystemPrompt 的锚点手术 + buildPromptExtension 接线。
// 夹具按 SDK buildSystemPrompt 默认路径的真实结构手工构造
// （node_modules/@earendil-works/pi-coding-agent/dist/core/system-prompt.js
// 已核对：身份头 → Available tools → In addition → Guidelines → pi docs →
// appendSystemPrompt → <project_context> → skills → cwd 行），
// 保证收敛逻辑面对的是 SDK 真实输出形状，而不是想当然的简化版。
import { describe, expect, test } from "bun:test";
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";
import { buildPromptExtension, convergeSystemPrompt } from "./prompt";

const SENTINEL = "<!-- mygo-pilot:converged -->";
const SECTION_TITLE = "## mygo-pilot 行为规范";
const CWD_LINE = "Current working directory: /Users/demo/mygo";

/** 还原 SDK 默认 system prompt 的完整结构（含全部可选段）。 */
const FIXTURE = [
  "You are an expert coding assistant operating inside pi, a coding agent harness. " +
    "You help users by reading files, executing commands, editing code, and writing new files.",
  "",
  "Available tools:",
  "- read: Read the contents of a file",
  "- bash: Execute a bash command",
  "- edit: Edit a single file using exact string replacement",
  "- write: Write content to a file",
  "",
  "In addition to the tools above, you may have access to other custom tools depending on the project.",
  "",
  "Guidelines:",
  "- Be concise in your responses",
  "- Show file paths clearly when working with files",
  "",
  "Pi documentation (read only when the user asks about pi itself, its SDK, extensions, themes, skills, or TUI):",
  "- Main documentation: /demo/node_modules/@earendil-works/pi-coding-agent/README.md",
  "- Additional docs: /demo/node_modules/@earendil-works/pi-coding-agent/docs",
  "- Examples: /demo/node_modules/@earendil-works/pi-coding-agent/examples (extensions, custom tools, SDK)",
  "- When reading pi docs or examples, resolve docs/... under Additional docs and examples/... under Examples, not the current working directory",
  "- When asked about: extensions (docs/extensions.md, examples/extensions/), themes (docs/themes.md), skills (docs/skills.md), prompt templates (docs/prompt-templates.md), TUI components (docs/tui.md), keybindings (docs/keybindings.md), SDK integrations (docs/sdk.md), custom providers (docs/custom-provider.md), adding models (docs/models.md), pi packages (docs/packages.md), environment variables (docs/environment-variables.md)",
  "- When working on pi topics, read the docs and examples, and follow .md cross-references before implementing",
  "- Always read pi .md files completely and follow links to related docs (e.g., tui.md for TUI API details)",
  "",
  "APPEND-KEEP-ME-789：调用方经 appendSystemPrompt 追加的段落。",
  "",
  "<project_context>",
  "",
  "Project-specific instructions and guidelines:",
  "",
  '<project_instructions path="/Users/demo/AGENTS.md">',
  "# 工作区规则",
  "CONTEXT-KEEP-ME-123：此段必须逐字保留。",
  "</project_instructions>",
  "",
  "</project_context>",
  "",
  "",
  "The following skills provide specialized instructions for specific tasks.",
  "Use the read tool to load a skill's file when the task matches its description.",
  "When a skill file references a relative path, resolve it against the skill directory (parent of SKILL.md / dirname of the path) and use that absolute path in tool commands.",
  "",
  "<available_skills>",
  "  <skill>",
  "    <name>demo-skill</name>",
  "    <description>Skill-keep-me-456</description>",
  "    <location>/Users/demo/.mygo-pilot/skills/demo/SKILL.md</location>",
  "  </skill>",
  "</available_skills>",
  CWD_LINE, // SDK：cwd 行紧跟 </available_skills>，无空行
].join("\n");

/** 夹具中从工具锚点到 cwd 行之前的「中间区域」，收敛后必须逐字节保留。 */
const MIDDLE = FIXTURE.slice(
  FIXTURE.indexOf("Available tools:"),
  FIXTURE.lastIndexOf("Current working directory:"),
);

describe("convergeSystemPrompt：锚点手术", () => {
  test("身份头被替换为 mygo-pilot 身份，pi harness 身份消失", () => {
    const out = convergeSystemPrompt(FIXTURE);
    expect(out.startsWith("You are Pilot Agent")).toBe(true);
    expect(out).not.toContain("coding agent harness");
    expect(out).not.toContain("operating inside pi,");
    // 接缝结构与原版一致：身份段后空行接工具清单
    expect(out).toContain("\n\nAvailable tools:\n- read: Read the contents of a file");
    // 工具锚点只出现一次（没有因手术产生重复段）
    expect(out.split("Available tools:").length - 1).toBe(1);
  });

  test("Available tools → cwd 之前的中间区域逐字保留", () => {
    const out = convergeSystemPrompt(FIXTURE);
    expect(out).toContain(MIDDLE);
  });

  test("project_context 与 skills 内容逐字保留", () => {
    const out = convergeSystemPrompt(FIXTURE);
    expect(out).toContain('<project_instructions path="/Users/demo/AGENTS.md">');
    expect(out).toContain("CONTEXT-KEEP-ME-123");
    expect(out).toContain("</project_context>");
    expect(out).toContain("<available_skills>");
    expect(out).toContain("Skill-keep-me-456");
    expect(out).toContain("</available_skills>");
    expect(out).toContain("APPEND-KEEP-ME-789");
  });

  test("规范段追加且带 sentinel；cwd 行保持最后一行", () => {
    const out = convergeSystemPrompt(FIXTURE);
    expect(out).toContain(SECTION_TITLE);
    expect(out).toContain(SENTINEL);
    expect(out).toContain("默认使用中文回复");
    // cwd 仍是最后一行，规范段插在它之前
    expect(out.trimEnd().endsWith(CWD_LINE)).toBe(true);
    expect(out.indexOf(SECTION_TITLE)).toBeLessThan(out.lastIndexOf("Current working directory:"));
  });

  test("幂等：二次收敛逐字节不变；sentinel 优先于 opts 差异", () => {
    const once = convergeSystemPrompt(FIXTURE);
    expect(convergeSystemPrompt(once)).toBe(once);
    // 已收敛的串即使换 opts 也直接返回（一个会话一个模式，sentinel 防叠加优先）
    expect(convergeSystemPrompt(once, { readOnly: true })).toBe(once);
  });

  test("readOnly 差异：追加只读约束，普通模式没有", () => {
    const normal = convergeSystemPrompt(FIXTURE);
    const ro = convergeSystemPrompt(FIXTURE, { readOnly: true });
    expect(ro).not.toBe(normal);
    expect(ro).toContain("不得写入、修改或删除任何文件");
    expect(ro).toContain("计划模式");
    expect(normal).not.toContain("不得写入、修改或删除任何文件");
    // readOnly 结果同样幂等
    expect(convergeSystemPrompt(ro, { readOnly: true })).toBe(ro);
  });
});

describe("convergeSystemPrompt：无锚点兜底", () => {
  test("custom prompt（含 cwd 行）：头部原样保留，尾部补身份说明与规范段", () => {
    const custom = "You are a finance report helper.\nCurrent working directory: /tmp";
    const out = convergeSystemPrompt(custom);
    // 头部不替换（保守前向兼容），身份以 Note 形式补在尾部
    expect(out.startsWith("You are a finance report helper.")).toBe(true);
    expect(out).toContain("Note: you are Pilot Agent");
    expect(out).toContain(SENTINEL);
    // cwd 行仍是最后一行
    expect(out.trimEnd().endsWith("Current working directory: /tmp")).toBe(true);
  });

  test("正文中夹带的 Available tools:（非行首）不误判为锚点", () => {
    const trap = "Custom helper. I can show Available tools: on request.\nCurrent working directory: /tmp";
    const out = convergeSystemPrompt(trap);
    expect(out.startsWith("Custom helper.")).toBe(true); // 头未被手术替换
    expect(out).toContain("I can show Available tools: on request.");
    expect(out).toContain(SENTINEL);
  });

  test("行首但后随空格的 Available tools: 同样不误判", () => {
    const trap = "Tools list below\nAvailable tools: all of them\nCurrent working directory: /a";
    const out = convergeSystemPrompt(trap);
    expect(out.startsWith("Tools list below")).toBe(true);
    expect(out).toContain("Note: you are Pilot Agent");
  });

  test("乱码/无结构字符串：不抛异常、原文不丢", () => {
    const weird = "✔✔→✓✓ ⟨混✓合⟩ 符号串";
    const out = convergeSystemPrompt(weird);
    expect(out).toContain(weird);
    expect(out).toContain(SENTINEL);
  });

  test("空串：不抛异常，返回可用的身份说明 + 规范段", () => {
    const out = convergeSystemPrompt("");
    expect(out.startsWith("Note: you are Pilot Agent")).toBe(true);
    expect(out).toContain(SENTINEL);
    expect(out.startsWith("\n")).toBe(false); // 无前导空行
  });
});

describe("buildPromptExtension：before_agent_start 接线", () => {
  /** 捕获 handler 的最小 ExtensionAPI 假体（只覆盖本扩展用到的 on）。 */
  function captureHandler(
    ext: ReturnType<typeof buildPromptExtension>,
  ): (event: { systemPrompt: string }) => unknown {
    let handler: ((event: { systemPrompt: string }) => unknown) | undefined;
    const fakeApi = {
      on: (event: string, cb: unknown) => {
        if (event === "before_agent_start") handler = cb as typeof handler;
      },
    } as unknown as ExtensionAPI;
    ext.factory(fakeApi);
    if (!handler) throw new Error("before_agent_start handler 未注册");
    return handler;
  }

  test("形状：name 与 factory 符合 InlineExtension 约定", () => {
    const ext = buildPromptExtension();
    expect(ext.name).toBe("mygo-pilot-prompt");
    expect(typeof ext.factory).toBe("function");
  });

  test("默认：handler 返回收敛后的 systemPrompt 整串替换", () => {
    const handler = captureHandler(buildPromptExtension());
    const result = handler({ systemPrompt: FIXTURE }) as { systemPrompt: string };
    expect(result.systemPrompt).toBe(convergeSystemPrompt(FIXTURE));
    expect(result.systemPrompt).toContain(SENTINEL);
  });

  test("readOnly：opts 透传到收敛逻辑", () => {
    const handler = captureHandler(buildPromptExtension({ readOnly: true }));
    const result = handler({ systemPrompt: FIXTURE }) as { systemPrompt: string };
    expect(result.systemPrompt).toContain("不得写入、修改或删除任何文件");
  });
});

 test("角色偏向只来自显式选择，可替换、清除且保留只读约束", () => {
  const normal = convergeSystemPrompt(FIXTURE);
  expect(normal).not.toContain("用户选择的角色用途");
  const research = convergeSystemPrompt(FIXTURE, { rolePurpose: "research", readOnly: true });
  expect(research).toContain("可追溯的来源");
  expect(research).toContain("不得写入、修改或删除任何文件");
  const writing = convergeSystemPrompt(research, { rolePurpose: "writing" });
  expect(writing).toContain("受众、结构、措辞与语气");
  expect(writing).not.toContain("可追溯的来源");
  expect(writing).toContain("不得写入、修改或删除任何文件");
  expect(convergeSystemPrompt(writing, { rolePurpose: "writing" })).toBe(writing);
  const general = convergeSystemPrompt(writing, { rolePurpose: "" });
  expect(general).not.toContain("用户选择的角色用途");
  expect(general).toContain("不得写入、修改或删除任何文件");
  expect(general.endsWith(CWD_LINE)).toBe(true);
 });
