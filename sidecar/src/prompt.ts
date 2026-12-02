// 内置提示词收敛（SC-1）：SDK 默认 system prompt 的身份头是
// "You are an expert coding assistant operating inside pi, a coding agent
// harness..."，与 Sable 桌面客户端产品身份不符，也没有
// 产品行为规范。本模块把收敛逻辑收敛到一处：经 InlineExtension 在
// before_agent_start 事件上做「锚点手术」——只动 pi 身份头、尾部追加
// 产品规范段，中间（工具清单/guidelines/pi 文档指引/<project_context>/
// skills/cwd 行）逐字保留。
//
// 为什么用扩展事件而不是重组装 prompt：buildSystemPrompt 未从 SDK 包根
// 导出（已验证），重组装需要复制 SDK 内部逻辑、升级即碎；而
// before_agent_start 的 payload 携带 SDK 已组装好的完整 systemPrompt，
// handler 返回 { systemPrompt } 即整串替换（多扩展时链式），是官方注入点。
import type { RolePurpose, BotConfiguration, VaultUserContext } from "./protocol";
import type { BeforeAgentStartEvent, ExtensionAPI } from "@earendil-works/pi-coding-agent";
import { constants } from "node:fs";
import { lstat, open, opendir, realpath } from "node:fs/promises";
import { join } from "node:path";

/** 每会话的提示词选项。 */
export interface PromptOptions {
  botConfig?: BotConfiguration;
  groupNotice?: string;
  secretNames?: string[];
  rolePurpose?: RolePurpose;
  /** 只读模式（计划模式）——规范段给更保守的工具约束提醒。 */
  readOnly?: boolean;
  fullAccess?: boolean;
  /** 效率模式：减少不必要的解释和重复检查，保持结果可验证。 */
  efficiencyMode?: boolean;
  /** 项目 .context/ 摘要块（PP-04；assembleToolchain 异步预取注入，
   * 保持 convergeSystemPrompt 纯函数）。空串 = 不注入。 */
  contextBlock?: string;
  /** 延迟加载的 MCP 连接器紧凑目录（工具总数超过阈值时由 assembleToolchain 注入）。 */
  mcpDirectory?: string;
  /** 回合级动态规划上下文（`~todo:` / `~event:` 引用展开）。 */
  planningContext?: string;
  /** 回合级用户当前 Obsidian Vault 阅读焦点。 */
  vaultContext?: VaultUserContext;
  /** 回合级显式激活的 Skill 展开块（`<skill ...>`）。 */
  skillContext?: string;
}

/** .context/ 注入预算（字符）：超限截断并标注。 */
export const CONTEXT_BUDGET = 8192;

/**
 * 幂等标记：收敛动作专用的 sentinel（HTML 注释对模型惰性、对程序可检）。
 * 不复用小节标题做标记——标题可能撞上用户 project_context 里的同名文字。
 */
const SENTINEL = "<!-- sable:converged -->";

/** 规范段小节标题（给模型看的分节锚，不是幂等标记）。 */
export const SECTION_TITLE = "## Sable 行为规范";

/** SDK 工具清单段的起始行，身份头手术的锚点。 */
const TOOLS_ANCHOR = "Available tools:";

/** SDK 结尾的 cwd 定位行，规范段插入位置参照（保持它仍是最后一行）。 */
const CWD_ANCHOR = "Current working directory:";

/** Sable 身份头：替换 SDK 的 pi harness 身份段。 */
const IDENTITY =
  "You are Sable Agent, operating inside Sable, a native desktop client " +
  "driven by the Pi Agent SDK. You help the user accomplish coding, " +
  "file operations, and system tasks by reading files, executing commands, " +
  "editing code, and writing new files.";

/** 无锚点兜底时追加的身份说明（头部不动，只补一句身份，保证前向兼容）。 */
const IDENTITY_NOTE =
  "Note: you are Sable Agent, operating inside Sable, a native desktop " +
  "client driven by the Pi Agent SDK.";

/** 通用行为规范（中文，精炼不说教；≤20 行约束）。 */
const COMMON_RULES = [
  "默认使用中文回复，保留必要的技术术语与代码原文。",
  "目标明确时直接行动：低风险、可验证、可回滚的操作不必反复请求确认，完成后汇报结果与关键假设。",
  "需求不明确且需要用户决定时，可使用 ask_user 提出带选项的问题；这与权限审批无关。",
  "最终回答中逐个列出本轮生成或修改的文件及其本地路径。",
  "如实汇报工具调用结果与验证结论，不夸大、不编造；不确定时明确说明。",
];

/** 效率模式追加的行为约束。 */
const EFFICIENCY_RULES = [
  "当前处于效率模式：优先直接执行清晰、低风险的步骤，减少重复解释和无必要的确认；仍需保留必要验证与最终结果摘要。",
];

/** 计划模式（readOnly）追加的只读约束。 */
const READONLY_RULES = [
  "当前处于计划模式（只读）：不得写入、修改或删除任何文件，不得执行有副作用的命令。",
  "计划模式以调研、分析与计划文档产出为主，实施类改动需等用户批准后进行。",
];

/** 定位 SDK 工具清单锚点：必须是独立行首的 "Available tools:" 且后随换行。
 * 为什么加双保险：indexOf 裸匹配会把正文里夹带的 "Available tools:"
 * （如自定义 prompt 的半句话）误当锚点，行首 + 后随换行只有 SDK 的
 * 真实分节才满足。 */
function locateToolsAnchor(sp: string): number {
  let from = 0;
  for (;;) {
    const idx = sp.indexOf(TOOLS_ANCHOR, from);
    if (idx === -1) return -1;
    const atLineStart = idx === 0 || sp[idx - 1] === "\n";
    const followedByNewline = sp[idx + TOOLS_ANCHOR.length] === "\n";
    if (atLineStart && followedByNewline) return idx;
    from = idx + 1;
  }
}

/** 组装规范段正文（不含前后空行；sentinel 紧随标题，便于程序检测）。 */
function buildSpecSection(opts?: PromptOptions): string {
  const rules = [
    ...COMMON_RULES,
    ...(opts?.efficiencyMode ? EFFICIENCY_RULES : []),
    ...(opts?.readOnly ? READONLY_RULES : opts?.fullAccess ? ["当前处于完全访问模式：工具权限无需询问用户；需求不明确时仍可使用 ask_user 澄清。"] : ["当前处于自动模式：一般直接行动；涉及修改、删除或其他危险操作时遵循工具权限审批。"]),
  ];
  return `${SECTION_TITLE}\n\n${SENTINEL}\n\n${rules.map((r) => `- ${r}`).join("\n")}`;
}

/** 以一个空行为分隔拼接两段文本（a 为空时直接返回 b），避免出现
 * 连续多空行或粘连。 */
function joinWithBlankLine(a: string, b: string): string {
  if (a === "") return b;
  if (a.endsWith("\n\n")) return a + b;
  if (a.endsWith("\n")) return `${a}\n${b}`;
  return `${a}\n\n${b}`;
}

/** 把 blocks 依空行分隔追加到 base 尾部；base 为空时不产生前导空行。
 * base 原样保留（含首尾空白），保证"内容不丢"。 */
function appendBlocks(base: string, blocks: string[]): string {
  return blocks.reduce(joinWithBlankLine, base);
}

/** 把 blocks 插到最后一行行首的 cwd 行之前（cwd 保持最后一行）；
 * 无 cwd 行（或不在行首）则退化为纯尾部追加。为什么钉在 cwd 前：
 * SDK 惯例把 cwd 放串尾作模型的就近定位锚，规范段插在它前面，
 * cwd 仍是模型读到的最后一行。 */
function insertBeforeCwdLine(base: string, blocks: string[]): string {
  const idx = base.lastIndexOf(CWD_ANCHOR);
  if (idx <= 0 || base[idx - 1] !== "\n") {
    return appendBlocks(base, blocks); // 无/非行首 cwd → 尾部追加
  }
  const before = base.slice(0, idx); // 含结尾换行
  const after = base.slice(idx); // cwd 行起到结尾
  return joinWithBlankLine(blocks.reduce(joinWithBlankLine, before), after);
}

/**
 * 收敛 SDK 默认 system prompt：替换 pi harness 身份头为 Sable 产品
 * 身份，保留工具/skills/project context/cwd 段，追加产品行为规范段。
 * 幂等（重复调用不叠加），纯函数、无副作用。
 *
 * 规则：
 * 1. 已收敛（含 sentinel）→ 原样返回。
 * 2. 有锚点 → 从串首到 "Available tools:" 行之前替换为 IDENTITY，
 *    其余逐字保留；无锚点 → 头部不动，尾部追加身份说明（前向兼容）。
 * 3. 规范段（标题 + sentinel + 规则列表）插在最后一行 cwd 行之前，
 *    无 cwd 行则直接追加到尾部。
 */
function convergeBasePrompt(systemPrompt: string, opts?: PromptOptions): string {
  // 幂等：sentinel 是收敛动作的指纹，存在即已完成，直接返回不叠加。
  if (systemPrompt.includes(SENTINEL)) return systemPrompt;

  const section = buildSpecSection(opts);
  const anchorIdx = locateToolsAnchor(systemPrompt);

  const ctx = opts?.contextBlock?.trim() ?? "";
  let core: string;
  let blocks: string[];
  if (anchorIdx === -1) {
    // 兜底：结构不认识（custom prompt / 空串 / SDK 升级变形），
    // 保守不动头部，只在尾部补身份说明 + 规范段，原文一字不丢。
    core = systemPrompt;
    blocks = [IDENTITY_NOTE, section];
  } else {
    // 锚点手术：只替换身份头，锚点起（工具清单 → cwd）全部原样保留。
    core = `${IDENTITY}\n\n${systemPrompt.slice(anchorIdx)}`;
    blocks = [section];
  }
  if (ctx) {
    // 项目上下文（PP-04）跟随规范段之后、cwd 之前。
    blocks = [...blocks, ctx];
  }

  return insertBeforeCwdLine(core, blocks);
}

// This preference comes only from an explicit UI choice. Never derive it from
// a role/session name or user message. It changes emphasis, not tool access.
const ROLE_RULES: Record<Exclude<RolePurpose, "">, string> = {
  coding: "优先关注代码实现、可维护性与必要的回归验证，清楚说明修改与验证结果。",
  research: "优先查找并核对证据，区分事实、推断与未知，给出可追溯的来源。",
  writing: "优先关注受众、结构、措辞与语气，保留用户意图，交付可直接使用的文本。",
  planning: "优先明确目标、约束、步骤、依赖与验收条件，形成可执行的计划。",
};
const ROLE_START = "<!-- sable:role-purpose -->";
const ROLE_END = "<!-- /sable:role-purpose -->";

export function validRolePurpose(value: unknown): value is RolePurpose | undefined {
  return value === undefined || value === "" ||
    (typeof value === "string" && Object.hasOwn(ROLE_RULES, value));
}

function escapePromptXml(value: string): string {
  return value
    .replace(/&/g, "&amp;")
    .replace(/"/g, "&quot;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;");
}

function formatVaultUserContextBlock(v: VaultUserContext): string {
  const attrs = [
    `vault="${escapePromptXml(v.vaultName)}"`,
    `root="${escapePromptXml(v.rootPath)}"`,
    `kind="${escapePromptXml(v.kind)}"`,
    `path="${escapePromptXml(v.relativePath)}"`,
    ...(v.source ? [`source="${escapePromptXml(v.source)}"`] : []),
  ].join(" ");
  const quote = v.quote?.trim();
  if (!quote) {
    return `<vault_user_context ${attrs} />`;
  }
  return `<vault_user_context ${attrs}>\n${escapePromptXml(quote)}\n</vault_user_context>`;
}

export function convergeSystemPrompt(systemPrompt: string, opts?: PromptOptions): string {
  // Replacing a previously injected preference also supports switching back to
  // general without accumulating contradictory instructions between turns.
  const clean = systemPrompt.replace(/\n*<!-- sable:role-purpose -->[\s\S]*?<!-- \/sable:role-purpose -->\n*/g, "\n\n");
  let base = convergeBasePrompt(
    clean
      .replace(/\n*<!-- sable:bot -->[\s\S]*?<!-- \/sable:bot -->\n*/g, "\n\n")
      .replace(/\n*<!-- sable:group-notice -->[\s\S]*?<!-- \/sable:group-notice -->\n*/g, "\n\n")
      .replace(/\n*<!-- sable:secrets -->[\s\S]*?<!-- \/sable:secrets -->\n*/g, "\n\n")
      .replace(/\n*<!-- sable:mcp-directory -->[\s\S]*?<!-- \/sable:mcp-directory -->\n*/g, "\n\n")
      .replace(/\n*<!-- sable:turn-context -->[\s\S]*?<!-- \/sable:turn-context -->\n*/g, "\n\n"),
    opts,
  );
  if (opts?.mcpDirectory?.trim()) {
    base = insertBeforeCwdLine(base, [`<!-- sable:mcp-directory -->\n## 已连接的 MCP 连接器（按需加载）\n${opts.mcpDirectory.trim()}\n<!-- /sable:mcp-directory -->`]);
  }
  if (opts?.botConfig) {
    // JSON quotes delimit user-authored configuration, including marker-like
    // text. These instructions never grant Main or native tool permissions.
    const config = JSON.stringify({name:opts.botConfig.name,instructions:opts.botConfig.instructions}).replaceAll("<", "\\u003c");
    base = insertBeforeCwdLine(base, [`<!-- sable:bot -->\n## 用户配置的 Bot\n${config}\n以上名称和说明指定工作身份与职责，不授予团队管理或额外工具权限。\n<!-- /sable:bot -->`]);
  }
  if (opts?.groupNotice?.trim()) {
    const notice = JSON.stringify({ notice: opts.groupNotice.trim() }).replaceAll("<", "\\u003c");
    base = insertBeforeCwdLine(base, [`<!-- sable:group-notice -->\n## 群聊共享说明\n${notice}\n以上为本群协作约定，不授予额外系统权限。\n<!-- /sable:group-notice -->`]);
  }
  if (opts?.secretNames?.length) {
    const vars = opts.secretNames.map(n => `$PILOT_SECRET_${n}（兼容 $DSH_SECRET_${n}）`).join("、");
    base = insertBeforeCwdLine(base, [`<!-- sable:secrets -->\n## 已授权团队密钥环境变量\n当前会话在命令与 MCP 环境中已注入：${vars}。请直接通过环境变量名引用，切勿读取或打印明文值；如需新的密钥请调用 request_secret。\n<!-- /sable:secrets -->`]);
  }
  const turnParts: string[] = [];
  if (opts?.planningContext?.trim()) {
    turnParts.push(opts.planningContext.trim());
  }
  if (opts?.vaultContext) {
    turnParts.push(formatVaultUserContextBlock(opts.vaultContext));
  }
  if (opts?.skillContext?.trim()) {
    turnParts.push(opts.skillContext.trim());
  }
  if (turnParts.length > 0) {
    const safeTurn = turnParts.join("\n\n").replaceAll("<!-- /sable:turn-context -->", "");
    base = insertBeforeCwdLine(base, [`<!-- sable:turn-context -->\n${safeTurn}\n<!-- /sable:turn-context -->`]);
  }
  const purpose = opts?.rolePurpose;
  if (!purpose || !validRolePurpose(purpose)) return base;
  return insertBeforeCwdLine(base, [`${ROLE_START}\n## 用户选择的角色用途\n${ROLE_RULES[purpose]}\n这只是工作偏向；用户当前明确要求优先，不增加工具权限，也不替代计划模式等约束。\n${ROLE_END}`]);
}

/**
 * InlineExtension：before_agent_start 时对 SDK 组装好的 systemPrompt 做
 * 收敛，返回 { systemPrompt } 整串替换（多扩展时 SDK 自动链式合并）。
 */
export function buildPromptExtension(opts?: PromptOptions): {
  name: string;
  factory: (api: ExtensionAPI) => void;
} {
  return {
    name: "sable-prompt",
    factory: (api: ExtensionAPI) => {
      api.on("before_agent_start", (event: BeforeAgentStartEvent) => ({
        systemPrompt: convergeSystemPrompt(event.systemPrompt, opts),
      }));
    },
  };
}

/**
 * readProjectContext（PP-04）：读取 <projectRoot>/.context/ 的摘要块。
 * 优先 README.md 全文；缺省回落一层目录清单（带 / 后缀区分目录）。
 * 无 .context → 空串；总量超 CONTEXT_BUDGET 截断并标注。
 */
export async function readProjectContext(projectRoot: string): Promise<string> {
  try {
    const dir = join(await realpath(projectRoot), ".context");
    if (!(await lstat(dir)).isDirectory() || await realpath(dir) !== dir) return "";
    const path = join(dir, "README.md");
    let source = "README.md";
    let body: string;
    let truncated = false;
    try {
      const entry = await lstat(path);
      if (!entry.isFile() || await realpath(path) !== path) return "";
      const file = await open(path, constants.O_RDONLY | (constants.O_NOFOLLOW ?? 0) | (constants.O_NONBLOCK ?? 0));
      try {
        const actual = await file.stat();
        if (!actual.isFile() || actual.dev !== entry.dev || actual.ino !== entry.ino || await realpath(path) !== path) return "";
        const bytes = Buffer.alloc(CONTEXT_BUDGET + 1);
        const { bytesRead } = await file.read(bytes, 0, bytes.length, 0);
        truncated = bytesRead > CONTEXT_BUDGET;
        body = bytes.toString("utf8", 0, Math.min(bytesRead, CONTEXT_BUDGET));
      } finally { await file.close(); }
    } catch (error) {
      if ((error as NodeJS.ErrnoException).code !== "ENOENT" || await realpath(dir) !== dir) return "";
      const names: string[] = [];
      for await (const entry of await opendir(dir)) {
        names.push(entry.name + (entry.isDirectory() ? "/" : ""));
        if (names.length === 50) break;
      }
      if (await realpath(dir) !== dir) return "";
      source = "目录清单（无 README.md）";
      body = names.join("\n");
    }
    const text = `## 项目上下文（.context/${source}）\n\n${body.trim()}`;
    return truncated || text.length > CONTEXT_BUDGET
      ? text.slice(0, CONTEXT_BUDGET) + "\n\n（已截断：超出 8KB 预算）" : text;
  } catch {
    return "";
  }
}
