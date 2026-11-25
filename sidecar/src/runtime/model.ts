// 模型解析（SC-2 拆分自 session.ts 的 PiSession.create 职责二）：
// 本模块是 sidecar 内唯一知道 models.json / ModelRuntime /
// resolveCliModel 的地方（main.ts 的 listModels 尚有一份 ModelRuntime
// 创建，迁移说明见 handoff）。
//
// Why 进程级缓存：旧实现每次 createSession 都 ModelRuntime.create
// （重读 models.json + auth.json + 内建目录），同一进程内纯属浪费；
// 缓存键 = 本次实际采用的 modelsPath（string | null）。
// 注意 models.json 可能被渠道页原地重写（同路径内容变化），缓存键
// 感知不到——所以导出 invalidateModelRuntimeCache() 供渠道写入方
// （未来接线 setMCPConfig/listModels 类似路径）在重写后调用。
import {
  ModelRuntime,
  resolveCliModel,
  type CreateAgentSessionOptions,
  type CreateModelRuntimeOptions,
} from "@earendil-works/pi-coding-agent";
import { pilotAuthPath, isSubscriptionProvider } from "../subscription-providers";
import { existsSync } from "node:fs";
import { readFile } from "node:fs/promises";
import { ensurePilotModelsJson } from "../channel";
import type { SessionRequest } from "../protocol";

/** resolveSessionModel 的产物：createAgentSession 的模型相关片段
 *  （options 只在命中时携带 model/thinkingLevel，不写 undefined 键，
 *  便于编排层直接展开合并）+ runtime 实例 + 展示用全限定 id。 */
export interface ResolvedSessionModel {
  options: Pick<CreateAgentSessionOptions, "model" | "thinkingLevel">;
  modelRuntime: ModelRuntime;
  /** "provider/model"（hello/createSession 响应回传给 Go 侧展示）。 */
  resolvedModel?: string;
  checkEnabled(model: { provider: string; id: string }): Promise<void>;
}

/** 进程级 runtime 缓存条目；键是 modelsPath（null=未启用自定义渠道）。 */
interface RuntimeCacheEntry {
  modelsPath: string | null;
  runtime: ModelRuntime;
}

let cache: RuntimeCacheEntry | undefined;

/** runtime 构造器（默认真实现；测试经 __modelTestHooks 注入 fake）。 */
let createRuntime: (options?: CreateModelRuntimeOptions) => Promise<ModelRuntime> = (
  options,
) => ModelRuntime.create(options);

/** 渠道页重写 models.json 后调用：丢弃缓存，下次解析重建 runtime。 */
export function invalidateModelRuntimeCache(): void {
  cache = undefined;
}

/** 本次应采用的 modelsPath：~/.mygo-pilot/agent/models.json 存在才作为
 *  自定义渠道层加载（与旧实现的 existsSync 分支一致）。 */
function resolveModelsPath(): string | null {
  const pilotModelsJson = ensurePilotModelsJson();
  return existsSync(pilotModelsJson) ? pilotModelsJson : null;
}

/** 取 runtime（带缓存）：键不变则复用；变化（渠道文件出现/消失/换
 *  路径）则重建并替换缓存。 */
async function getModelRuntime(modelsPath: string | null): Promise<ModelRuntime> {
  if (cache?.modelsPath === modelsPath) return cache.runtime;
  const runtime = await createRuntime(
    { modelsPath, authPath: pilotAuthPath() },
  );
  cache = { modelsPath, runtime };
  return runtime;
}

/** 解析 req.model（形如 "deepseek-flash" 或 "provider/model"，模糊
 *  匹配规则同 pi CLI）并返回 createAgentSession 的模型片段。
 *  不传 req.model 时用 SDK 默认（options 为空片段，仍返回 runtime）。
 *  解析失败（error 或无 model）抛错，消息格式与旧实现逐字一致：
 *  `unknown model "<req.model>": <原因>`。 */
export async function resolveSessionModel(
  req: Pick<SessionRequest, "model" | "thinkingLevel">,
  restoreSavedSelection = false,
): Promise<ResolvedSessionModel> {
  const modelsPath = resolveModelsPath();
  let cfg: any;
  if (modelsPath) {
    try { cfg = JSON.parse(await readFile(modelsPath, "utf8")); }
    catch { throw new Error("模型配置无法读取，请修复后重试"); }
  }
  let requestedModel = req.model;
  const modelRuntime = await getModelRuntime(modelsPath);
  const subscriptionModels = cfg?.subscriptionModels as Record<string, string[]> | undefined;
  const hasSelection = Object.keys(subscriptionModels ?? {}).length > 0 || Object.values<any>(cfg?.providers ?? {}).some(p => p.disabledModels?.length);
  if (!requestedModel && hasSelection && !restoreSavedSelection) {
    const configured = Object.entries<any>(cfg.providers ?? {}).flatMap(([id, p]) => (p.models ?? []).map((m: any) => `${id}/${m.id}`));
    requestedModel = configured[0];
    if (!requestedModel) {
      const credentials = await modelRuntime.listCredentials();
      const available = modelRuntime.getModels().filter(m => isSubscriptionProvider(m.provider) && credentials.some(c => c.providerId === m.provider && c.type === 'oauth'));
      const m = available.find(m => {
        const selected = subscriptionModels?.[m.provider];
        const disabled = cfg.providers?.[m.provider]?.disabledModels ?? [];
        return (!selected || selected.includes(m.id)) && !disabled.some((d: any) => d.id === m.id);
      });
      if (m) requestedModel = `${m.provider}/${m.id}`;
    }
    if (!requestedModel) throw new Error("没有已启用的模型，请先在模型设置中启用");
  }
  // Apply the same Sable policy to the SDK-restored model and explicit picks.
  async function checkEnabled({ provider, id }: { provider: string; id: string }) {
    const disabled = cfg?.providers?.[provider]?.disabledModels;
    const enabled = subscriptionModels?.[provider];
    if ((Array.isArray(disabled) && disabled.some(m => m.id === id)) || (enabled && !enabled.includes(id))) {
      throw new Error("此模型已停用，请在模型设置中启用后再创建会话");
    }
    if (isSubscriptionProvider(provider) && !cfg?.providers?.[provider]) {
      const credentials = await modelRuntime.listCredentials();
      if (!credentials.some(c => c.providerId === provider && c.type === 'oauth')) throw new Error("此订阅尚未登录，请在模型设置中登录");
    }
  }
  const options: ResolvedSessionModel["options"] = {};
  let resolvedModel: string | undefined;
  if (requestedModel) {
    const resolved = resolveCliModel({ cliModel: requestedModel, modelRuntime });
    if (resolved.error || !resolved.model) {
      throw new Error(
        `unknown model "${requestedModel}": ${resolved.error ?? "not found"}`,
      );
    }
    await checkEnabled(resolved.model);
    options.model = resolved.model;
    resolvedModel = `${resolved.model.provider}/${resolved.model.id}`;
    if (resolved.thinkingLevel) options.thinkingLevel = resolved.thinkingLevel;
  }
  if (req.thinkingLevel) {
    options.thinkingLevel = req.thinkingLevel as never;
  }
  return { options, modelRuntime, resolvedModel, checkEnabled };
}

/** 测试 seam（仅 runtime/model.test.ts 使用，生产代码不得调用）：
 *  setRuntimeFactory 注入带计数的 fake 构造器；reset 恢复真实现并
 *  清缓存，避免测试间串扰。 */
export const __modelTestHooks = {
  setRuntimeFactory(
    fn: (options?: CreateModelRuntimeOptions) => Promise<ModelRuntime>,
  ): void {
    createRuntime = fn;
  },
  reset(): void {
    createRuntime = (options) => ModelRuntime.create(options);
    cache = undefined;
  },
};
