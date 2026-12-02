// 工具面组装（SC-2 拆分自 session.ts 的 PiSession.create 职责三）：
// 本模块是 sidecar 内唯一知道 readOnly 白名单、MCP 桥接
// （bridge.ensure/asCustomTools）、权限扩展
// （PermissionGate + buildPermissionExtension）与
// DefaultResourceLoader 的地方。
//
// Why 独立成模块：这几样东西决定「会话能看到哪些工具、工具调用
// 走什么裁决」——变化理由单一（工具面策略），与模型解析/会话存储
// 正交；内置提示词收敛（SC-1）的扩展注入也只改这里。
import {
  DefaultResourceLoader,
  SettingsManager,
  createBashToolDefinition,
  getAgentDir,
  type ResourceLoader,
  type ToolDefinition,
} from "@earendil-works/pi-coding-agent";
import type { Event, SessionRequest } from "../protocol";
import { allowedRootsFor, buildPermissionExtension, PermissionGate } from "../permissions";
import { askUserToolFor, QuestionsGate } from "./questions";
import { planningToolsFor } from "./planning-tools";
import { automationToolsFor } from "./automation-tools";
import { buildCollabBoundaryExtension, type DelegationToolsOptions } from "./delegation-tools";
import type { NativeSession } from "../native/bridge";
import { buildPromptExtension, readProjectContext, type PromptOptions } from "../prompt";
import { bridge, MCPBridge } from "../mcp";
import { capabilityManifest, capabilityNamespace, capabilitySkills } from "./capabilities";
import { memoryToolsFor } from "../memory/tools";
import { buildMemoryExtension } from "../memory/recall";
import { vaultToolsFor } from "./vault-tools";
import { memoryStoreFor } from "./memory-store";
import { buildSecretsExtension, normalizeSecretName, secretEnvMap, validSecretName } from "./secrets";
import { buildCodemodeExtension, buildToolSearchExtension } from "./codemode";
import { scopedAgentRoot, scopeKey } from "./store";
import { existsSync } from "node:fs";
import { join } from "node:path";
import { resolveDefaultSkillsDir } from "../skills/default-skills";

/** assembleToolchain 的产物：createAgentSession 的工具面片段
 *  （tools/customTools 只在命中时携带，不写 undefined 键）与权限
 *  gate（编排层在拿到 sessionId 后 bind）。 */
export interface ToolchainResult {
  promptOptions: PromptOptions;
  mcpToolServers: Record<string, string>;
  dispose(): Promise<void>;
  options: {
    tools?: string[];
    customTools?: ToolDefinition[];
    settingsManager: SettingsManager;
    resourceLoader: ResourceLoader;
  };
  permissions: PermissionGate;
  /** questions 裁决 AskUser 挂起提问（resolveQuestion RPC 调 gate.resolve）。 */
  questions: QuestionsGate;
}

/** 测试注入用的最小 bridge 面（与 mcp.bridge 结构兼容）。 */
export interface BridgeLike {
  ensure(): Promise<void>;
  asCustomTools(): ToolDefinition[];
  toolServers?(): Record<string, string>;
  deferredDirectory?(): string | undefined;
}

/** Loader-only, read-only snapshot of both settings scopes. Pi
 * resolves packages BEFORE applying noExtensions, and reload re-reads storage;
 * applyOverrides alone cannot disable those scoped package lists. Keep their
 * local skill/prompt paths in the original scope, but never persist SDK writes
 * or let reload restore package installation/command configuration. */
function planLoaderSettings(cwd: string, agentDir: string): SettingsManager {
  const source = SettingsManager.create(cwd, agentDir);
  const scopes = { global: source.getGlobalSettings(), project: source.getProjectSettings() };
  for (const settings of Object.values(scopes)) {
    delete settings.packages;
    delete settings.npmCommand;
  }
  return SettingsManager.fromStorage({
    withLock(scope, read) {
      // Deliberately ignore the returned write: this snapshot is loader-only.
      read(JSON.stringify(scopes[scope]));
    },
  });
}

export type RuntimeSessionOptions = SessionRequest & Pick<DelegationToolsOptions, "noDelegation">;

/** 组装会话工具面。返回的 options 片段与旧实现的赋值顺序逐段等价：
 *  readOnly 白名单 → MCP 工具并入 customTools（连接失败降级，不阻塞
 *  会话创建）→ 权限扩展 + 资源加载器（reload 后交给 SDK）。
 *  deps 仅供测试注入 fake bridge，生产调用缺省真 bridge 单例。 */
export async function assembleToolchain(
  req: Pick<
    RuntimeSessionOptions,
    | "projectRoot"
    | "projectTrusted"
    | "readOnly"
    | "fullAccess"
    | "attachedDirs"
    | "vault"
    | "planningEnabled"
    | "calendarEnabled"
    | "triggeredBy"
    | "efficiencyMode"
    | "scope"
    | "botConfig"
    | "botCapabilities"
    | "protectedPaths"
    | "botSecrets"
    | "groupNotice"
    | "noDelegation"
  >,
  emit: (e: Event) => void,
  deps: { bridge?: BridgeLike; native?: NativeSession } = {},
): Promise<ToolchainResult> {
  // 工具白名单/自定义工具只在命中时写键（不带 undefined 键），
  // 便于编排层展开合并时不覆盖其他来源。
  const fragment: { tools?: string[]; customTools?: ToolDefinition[] } = {};
  const scoped = !!scopeKey(req.scope);
  const manifest = capabilityManifest(req);
  const assigned = await capabilitySkills(req, manifest);
  const botSecrets = req.botSecrets ?? [];
  const secretEnv = secretEnvMap(botSecrets);
  const ownedBridge = scoped && !req.readOnly
    ? new MCPBridge(
        manifest?.items.flatMap(item =>
          item.mcp ? [{...item.mcp, env: Object.fromEntries(Object.entries(item.mcp.env ?? {}).map(([key,value]) => {
            const reference = /^\$((?:PILOT|DSH)_SECRET_[A-Z0-9_]+)$/.exec(value);
            if (!reference) return [key,value];
            return [key,secretEnv[reference[1]] ?? ""];
          }))}] : [],
        ) ?? [],
        capabilityNamespace(req),
      )
    : undefined;
  const dispose = async () => { try { await ownedBridge?.close(); } finally { await assigned.dispose(); } };
  try {
    const contextRoot = scopedAgentRoot(req);
    const memoryStore = memoryStoreFor(req);
    if (req.readOnly) {
      // 计划模式：只读工具白名单（写操作在工具层直接不可用）。
      fragment.tools = ["read", "grep", "ls", "find"];
    }
    // Unknown MCP tools are not read-only. Do not even initialize their servers
    // in plan mode: startup itself can have side effects.
    let mcpToolServers: Record<string, string> = {};
    let hasDeferredMcp = false;
    let mcpDirectory: string | undefined;
    if (!req.readOnly) {
      const activeBridge = ownedBridge ?? deps.bridge ?? bridge;
      await activeBridge.ensure();
      const mcpTools = activeBridge.asCustomTools();
      hasDeferredMcp = mcpTools.some((t) => (t as { exposure?: string }).exposure === "deferred");
      if (hasDeferredMcp) {
        mcpDirectory = activeBridge.deferredDirectory?.();
      }
      fragment.customTools = mcpTools;
      mcpToolServers = activeBridge.toolServers?.() ?? {};
    }
    // 记忆工具（PP-01）：会话级 projectRoot 闭包绑定；readOnly
    // （计划模式）不挂写工具，与白名单同源。
    const projectChat = !scoped && !req.readOnly && !req.noDelegation && (!req.triggeredBy || req.triggeredBy === "user");
    fragment.customTools = [...(fragment.customTools ?? []), ...memoryToolsFor({
      projectRoot: req.projectRoot,
      projectChat,
      readOnly: req.readOnly,
      store: memoryStore,
    })];
    // AskUser 工具（PP-02）：提问无副作用，计划模式同样可用；挂起
    // 机制经 questions gate（会话 abort/关闭时 flush 取消）。
    const questions = new QuestionsGate("pending", emit);
    if (!req.noDelegation) fragment.customTools = [...(fragment.customTools ?? []), askUserToolFor(questions)];
    // 规划工具（Plan 01）：25 个 planning_* 统一走 Go NativeBridge ("planning")；
    // 计划模式（readOnly）仅挂只读查询类。
    const planTools = planningToolsFor(deps.native, {
      readOnly: req.readOnly,
      planningEnabled: req.planningEnabled,
      calendarEnabled: req.calendarEnabled,
    });
    fragment.customTools = [...(fragment.customTools ?? []), ...planTools];
    // Vault（Plan 03）：仅挂 vault_open；读写由原生 read/grep/ls/find/edit/write
    // 经 PermissionGate (allowedRoots / readOnlyRoots) 强制单活库与默认只读守卫。
    fragment.customTools = [...(fragment.customTools ?? []), ...vaultToolsFor(deps.native, req.vault)];
    // Automation（Plan 05）：7 个自动化定时任务工具，经 Go NativeBridge ("automation")。
    fragment.customTools = [
      ...(fragment.customTools ?? []),
      ...automationToolsFor(deps.native, { readOnly: req.readOnly, triggeredBy: req.triggeredBy }),
    ];
    if (!req.readOnly && Object.keys(secretEnv).length > 0) {
      fragment.customTools = [
        ...(fragment.customTools ?? []),
        createBashToolDefinition(req.projectRoot, {
          spawnHook: ctx => ({ ...ctx, env: { ...ctx.env, ...secretEnv } }),
        }) as unknown as ToolDefinition,
      ];
    }
    if (req.readOnly) {
      // The SDK tools option is an allowlist for BOTH built-ins and customTools.
      // Keep an explicit trusted-name list; no prefix-based/MCP read-only guesses.
      const safe = new Set([
        "memory_read",
        "memory_search",
        "ask_user",
        "vault_open",
        "planning_list_todos",
        "planning_get_todo",
        "planning_list_calendar_events",
        "planning_get_calendar_event",
        "planning_list_groups",
        "planning_list_tags",
        "planning_list_active_reminders",
        "list_workspaces",
        "list_automations",
        "get_automation",
      ]);
      const tools = (fragment.customTools ?? []).filter(t => safe.has(t.name));
      fragment.customTools = tools;
      fragment.tools = ["read", "grep", "ls", "find", ...tools.map(t => t.name)];
    }
    // 权限确认扩展：tool_call 拦截（写操作/命令挂起等 Go 裁决）；
    // prompt 扩展：before_agent_start 收敛内置提示词（SC-1 接线，
    // readOnly 传入使规范段与工具白名单同源）。多扩展改 systemPrompt
    // 时 SDK 链式合并，prompt.ts 的 sentinel 保证链中重复收敛安全。
    // allowedRoots（PP-04 + Plan 03）：projectRoot + attachedDirs + 可写活跃 Vault；
    // 只读活跃 Vault 放进 readOnlyRoots，仅允许 read/grep/ls/find，写操作返回明确提示。
    const vaultWritable = !!(req.vault?.enabled && req.vault.activeRoot && req.vault.allowWrites);
    const vaultReadOnly = !!(req.vault?.enabled && req.vault.activeRoot && !req.vault.allowWrites);
    const extraDirs = vaultWritable ? [...(req.attachedDirs ?? []), req.vault!.activeRoot!] : req.attachedDirs;
    const readOnlyRoots = vaultReadOnly ? [req.vault!.activeRoot!] : [];
    const defaultSkillsDir = !scoped ? resolveDefaultSkillsDir() : "";
    const hasDefaultSkills = Boolean(defaultSkillsDir && existsSync(defaultSkillsDir));
    const systemReadOnlyRoots = hasDefaultSkills ? [defaultSkillsDir] : [];
    const fullAccess = req.fullAccess === true && !req.readOnly && !req.noDelegation && (!req.triggeredBy || req.triggeredBy === "user");
    const permissions = new PermissionGate(
      "pending",
      emit,
      allowedRootsFor(req.projectRoot, extraDirs),
      req.projectRoot,
      assigned.readFiles,
      req.protectedPaths,
      !req.noDelegation,
      botSecrets,
      readOnlyRoots,
      systemReadOnlyRoots,
      fullAccess,
    );
    const agentDir = scoped ? join(contextRoot, "agent") : getAgentDir();
    const secretNames = botSecrets.map(s => normalizeSecretName(s.name)).filter(validSecretName);
    const promptOptions: PromptOptions = {
      botConfig: req.botConfig,
      groupNotice: req.groupNotice,
      secretNames,
      readOnly: req.readOnly,
      fullAccess,
      efficiencyMode: req.efficiencyMode,
      contextBlock: await readProjectContext(req.projectRoot),
      mcpDirectory,
    };
    const settingsManager = scoped ? SettingsManager.inMemory()
      : req.readOnly ? planLoaderSettings(req.projectRoot, agentDir)
      : SettingsManager.create(req.projectRoot, agentDir, { projectTrusted: req.projectTrusted === true });
    const loader = new DefaultResourceLoader({
      cwd: req.projectRoot,
      agentDir,
      settingsManager,
      ...(scoped ? {
        noSkills: true, noPromptTemplates: true, noThemes: true,
        skillsOverride: () => ({skills: assigned.skills, diagnostics: []}),
      } : hasDefaultSkills ? {
        additionalSkillPaths: [defaultSkillsDir],
      } : {}),
      // Discovered extensions execute code on load and may replace allowed tools.
      // Plan mode loads only the trusted inline factories below.
      noExtensions: scoped || req.readOnly,
      extensionFactories: [
        buildPermissionExtension(permissions).factory,
        buildMemoryExtension(req.projectRoot, memoryStore, projectChat).factory,
        buildSecretsExtension(botSecrets).factory,
        ...(!req.readOnly && hasDeferredMcp
          ? [
              buildToolSearchExtension({ defaultActive: true }).factory,
              buildCodemodeExtension({ defaultActive: true }).factory,
            ]
          : []),
        buildPromptExtension(promptOptions).factory,
        buildCollabBoundaryExtension(deps.native, {
          noDelegation: req.noDelegation,
          readOnly: req.readOnly,
          scoped,
          triggeredBy: req.triggeredBy,
        }).factory,
      ],
    });
    await loader.reload();
    return { options: { ...fragment, settingsManager, resourceLoader: loader }, permissions, questions, promptOptions, mcpToolServers, dispose };
  } catch(error) { await dispose(); throw error; }
}
