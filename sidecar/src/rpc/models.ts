// Atomic, serialized provider configuration. Responses never contain secrets.
import { mkdir, readFile, writeFile, rename, unlink } from 'node:fs/promises';
import { dirname } from 'node:path';
import { randomUUID } from 'node:crypto';
import type { ListModelsResponse, SetModelsConfigRequest, InspectProviderRequest } from '../protocol';
import { ensurePilotModelsJson } from '../channel';
import { providerPresets, presetModelDefinition } from '../provider-presets';
import { invalidateModelRuntimeCache } from '../runtime/model';
import { isSubscriptionProvider } from '../subscription-providers';
import { createSubscriptionRuntime, subscriptionCatalog } from '../runtime/subscriptions';
import type { RpcHandler } from './index';
import { inspectProvider, providerURL, teamCredential } from './provider-access';

type ModelDefinition = { id: string; name?: string; source?: 'preset' | 'fetched' | 'manual'; [key: string]: unknown };
type Provider = {
  name?: string; baseUrl?: string; api?: string; apiKey?: string; presetId?: string;
  models?: ModelDefinition[];
  disabledModels?: ModelDefinition[];
  [key: string]: unknown;
};
type Config = { providers: Record<string, Provider>; [key: string]: unknown };
const object = (v: unknown): v is Record<string, any> => !!v && typeof v === 'object' && !Array.isArray(v);
async function readConfig(): Promise<Config> {
  let text: string;
  try { text = await readFile(ensurePilotModelsJson(), 'utf8'); }
  catch (e: any) { if (e.code === 'ENOENT') return { providers: {} }; throw new Error('无法读取模型配置文件'); }
  try {
    const cfg = JSON.parse(text);
    if (!object(cfg) || (cfg.providers !== undefined && !object(cfg.providers))) throw new Error();
    cfg.providers ??= {};
    if (cfg.subscriptionModels !== undefined && (!object(cfg.subscriptionModels) || Object.entries(cfg.subscriptionModels).some(([id, ids]) => !isSubscriptionProvider(id) || !Array.isArray(ids) || ids.some(x => typeof x !== 'string')))) throw new Error();
    for (const p of Object.values<any>(cfg.providers)) {
      if (!object(p) || ['name', 'baseUrl', 'api', 'apiKey', 'presetId'].some(k => p[k] !== undefined && typeof p[k] !== 'string') || ['models', 'disabledModels'].some(k => p[k] !== undefined && (!Array.isArray(p[k]) ||
        p[k].some((m: any) => !object(m) || typeof m.id !== 'string' || (m.name !== undefined && typeof m.name !== 'string'))))) throw new Error();
    }
    return cfg as Config;
  } catch { throw new Error('模型配置文件格式错误；请修复原文件后重试，未覆盖任何配置'); }
}
async function response(cfg: Config): Promise<ListModelsResponse> {
  const subscriptions = await subscriptionCatalog(await createSubscriptionRuntime(), cfg.subscriptionModels as Record<string, string[]> | undefined);
  const result: ListModelsResponse = {
    subscriptions,
    presets: providerPresets,
    providers: Object.entries(cfg.providers).map(([id, p]) => ({
      id, name: p.name || id, baseUrl: p.baseUrl || '', api: p.api || '',
      presetId: p.presetId, hasApiKey: !!p.apiKey,
      models: [...(p.models ?? []).map(m => ({id:m.id,name:m.name || m.id,enabled:true,source:m.source ?? (p.presetId ? 'preset' : 'manual')})),
        ...(p.disabledModels ?? []).map(m => ({id:m.id,name:m.name || m.id,enabled:false,source:m.source ?? (p.presetId ? 'preset' : 'manual')}))],
    })),
    models: Object.entries(cfg.providers).flatMap(([id, p]) => (p.models ?? []).map(m => ({
      id: `${id}/${m.id}`, provider: id, name: m.name || m.id, source: 'channel' as const,
    }))),
  };
  for (const p of subscriptions) {
    if (Object.hasOwn(cfg.providers, p.id)) continue; // Legacy custom configuration must not be silently shadowed.
    for (const m of p.models.filter(m => m.enabled)) result.models.push({ id: `${p.id}/${m.id}`, provider: p.id, name: m.name, source: 'channel' });
  }
  return result;
}

// Pi values support !shell and $ENV; escape keys as literals, never commands.
export function literalApiKey(value: string): string {
  const escaped = value.replaceAll('$', () => '$$');
  return escaped.startsWith('!') ? '$!' + escaped.slice(1) : escaped;
}
let writing: Promise<unknown> = Promise.resolve();
async function save(p: SetModelsConfigRequest): Promise<ListModelsResponse> {
  if (typeof p.providerId !== 'string' || !/^[a-zA-Z0-9._-]+$/.test(p.providerId) ||
      ['__proto__', 'constructor', 'prototype'].includes(p.providerId)) throw new Error('Provider ID 无效');
  if (isSubscriptionProvider(p.providerId) && p.action === 'select-models') {
    const cfg = await readConfig();
    if (!Object.hasOwn(cfg.providers, p.providerId)) {
      const catalog = await subscriptionCatalog(await createSubscriptionRuntime());
      const provider = catalog.find(x => x.id === p.providerId)!;
      if (!provider.loggedIn) throw new Error('请先登录此订阅');
      if (!Array.isArray(p.enabledModelIds) || p.enabledModelIds.some(id => !provider.models.some(m => m.id === id))) throw new Error('模型选择无效');
      cfg.subscriptionModels = { ...(cfg.subscriptionModels as object ?? {}), [p.providerId]: [...new Set(p.enabledModelIds)] };
      return commitConfig(cfg);
    }
  }
  if (!p.action && isSubscriptionProvider(p.providerId)) throw new Error('此 ID 保留给官方订阅，请为 API Key 厂商使用其他 ID');
  if (p.action) {
    if (p.action !== 'select-models' && p.action !== 'delete-provider') throw new Error('未知模型配置操作');
    const cfg = await readConfig();
    if (!Object.hasOwn(cfg.providers, p.providerId)) throw new Error('厂商配置已不存在，请刷新');
    const provider = cfg.providers[p.providerId]!;
    if (p.action === 'delete-provider') delete cfg.providers[p.providerId];
    else {
      if (!Array.isArray(p.enabledModelIds) || p.enabledModelIds.some(id => typeof id !== 'string')) throw new Error('模型选择无效');
      const selected = new Set(p.enabledModelIds);
      const models = [...(provider.models ?? []), ...(provider.disabledModels ?? [])];
      if ([...selected].some(id => !models.some(m => m.id === id))) throw new Error('选择的模型不在此厂商目录中');
      provider.models = models.filter(m => selected.has(m.id));
      provider.disabledModels = models.filter(m => !selected.has(m.id));
    }
    return commitConfig(cfg);
  }
  providerURL(p.baseUrl);
  if (p.apiKey !== undefined && typeof p.apiKey !== 'string') throw new Error('API Key 格式无效');
  if (p.apiKey && p.apiKeyEnv) throw new Error('API Key 与环境变量不能同时填写');
  if (p.apiKeyEnv && !/^[A-Z_][A-Z0-9_]*$/.test(p.apiKeyEnv)) throw new Error('API Key 环境变量名无效');
  const preset = p.presetId ? providerPresets.find(x => x.id === p.presetId) : undefined;
  if (p.presetId && !preset) throw new Error('厂商预设不存在，请刷新后重试');
  if (!preset && p.models === undefined && (typeof p.modelId !== 'string' || !/^[a-zA-Z0-9][a-zA-Z0-9._:/-]*$/.test(p.modelId)))
    throw new Error('请填写有效的 Model ID');
  const cfg = await readConfig();
  const previous = Object.hasOwn(cfg.providers, p.providerId) ? cfg.providers[p.providerId]! : {};
  const provider: Provider = { ...previous };
  provider.name = p.providerName?.trim() || preset?.name || previous.name || p.providerId;
  provider.baseUrl = p.baseUrl.trim().replace(/\/+$/, '');
  provider.api = preset?.api || p.api || previous.api || 'anthropic-messages';
  if (provider.api === 'anthropic-messages') provider.baseUrl = provider.baseUrl.replace(/\/(?:messages|models)$/, '').replace(/\/v1$/, '');
  else if (provider.api === 'google-generative-ai') {
    provider.baseUrl = provider.baseUrl.replace(/\/models$/, '');
    if (!/\/v1(?:beta)?$/.test(provider.baseUrl)) provider.baseUrl += '/v1beta';
  } else provider.baseUrl = provider.baseUrl.replace(/\/(?:chat\/completions|responses|models)$/, '');
  if (!['anthropic-messages', 'openai-completions', 'openai-responses', 'google-generative-ai'].includes(provider.api))
    throw new Error('不支持此 API 协议');
  if (p.apiKey?.trim()) {
    let key = p.apiKey.trim();
    if (preset?.id === 'zhipu-coding-team' && key.startsWith('{')) {
      const secret = teamCredential(key);
      key = secret.key;
      provider.headers = { ...(object(provider.headers) ? provider.headers : {}),
        ...Object.fromEntries(Object.entries(secret.headers).map(([k,v]) => [k, literalApiKey(v)])) };
    }
    provider.apiKey = literalApiKey(key);
  }
  else if (p.apiKeyEnv) provider.apiKey = `\${${p.apiKeyEnv}}`;
  if (preset && !provider.apiKey) throw new Error('请填写 API Key');
  if (preset) provider.presetId = preset.id;
  provider.models = [...(previous.models ?? [])];
  const models = p.models ?? (preset ? (previous.catalogManaged ? [] : preset.models) : [{ id: p.modelId!, name: p.modelName || p.modelId! }]);
  if (p.models !== undefined) {
    if (!Array.isArray(p.models) || p.models.some(m => !object(m) || typeof m.id !== 'string' ||
        !/^[a-zA-Z0-9][a-zA-Z0-9._:/-]*$/.test(m.id) || typeof m.name !== 'string' || typeof m.enabled !== 'boolean' ||
        (m.source !== undefined && !['preset', 'fetched', 'manual'].includes(m.source))) ||
        new Set(p.models.map(m => m.id)).size !== p.models.length) throw new Error('模型清单格式无效');
    provider.catalogManaged = true;
    const old = [...(previous.models ?? []), ...(previous.disabledModels ?? [])];
    const definition = (m: NonNullable<SetModelsConfigRequest['models']>[number]) => ({
      ...presetModelDefinition({ id: m.id, name: m.name }, provider.api!), ...old.find(x => x.id === m.id),
      id: m.id, name: m.name, source: m.source || 'fetched',
    });
    provider.models = p.models.filter(m => m.enabled).map(definition);
    provider.disabledModels = p.models.filter(m => !m.enabled).map(definition);
  } else for (const model of models) {
    // Editing URL/key preserves custom models and user capability overrides.
    if (!provider.models.some(m => m.id === model.id) && !provider.disabledModels?.some(m => m.id === model.id))
      provider.models.push({ ...presetModelDefinition(model, provider.api), source: preset ? 'preset' : 'manual' });
    else if (!preset && p.modelName) provider.models = provider.models.map(m => m.id === model.id ? { ...m, name: p.modelName } : m);
  }
  cfg.providers[p.providerId] = provider;
  return commitConfig(cfg);
}

async function commitConfig(cfg: Config): Promise<ListModelsResponse> {
  const path = ensurePilotModelsJson();
  const temporary = `${path}.${randomUUID()}.tmp`;
  try {
    await mkdir(dirname(path), { recursive: true, mode: 0o700 });
    await writeFile(temporary, JSON.stringify(cfg, null, 2) + '\n', { mode: 0o600, flag: 'wx' });
    await rename(temporary, path);
  } catch { throw new Error('模型配置保存失败；原配置已保留，请检查目录权限'); }
  finally { await unlink(temporary).catch(() => {}); }
  invalidateModelRuntimeCache();
  return response(cfg);
}
export async function assertSubscriptionNoOverride(id: string): Promise<void> {
  if (Object.hasOwn((await readConfig()).providers, id)) throw new Error('同名自定义厂商占用了订阅 ID，请先移除该厂商配置');
}
export const modelRoutes: Record<string, RpcHandler> = {
  async inspectProvider(params) {
    const req = (params ?? {}) as InspectProviderRequest;
    const cfg = await readConfig();
    const saved = Object.hasOwn(cfg.providers, req.providerId) ? cfg.providers[req.providerId] : undefined;
    return inspectProvider(req, saved);
  },
  async listModels() { return response(await readConfig()); },
  async setModelsConfig(params) {
    const pending = writing.then(() => save((params ?? {}) as SetModelsConfigRequest));
    writing = pending.catch(() => {});
    return pending;
  },
};
