// Read-only provider diagnostics for unsaved forms. No Agent/session is created.
import type { InspectProviderRequest, InspectProviderResponse, PresetModel } from '../protocol';
import { providerPresets } from '../provider-presets';

type SavedProvider = { baseUrl?: string; apiKey?: string; api?: string; headers?: unknown };
const record = (v: unknown): v is Record<string, any> => !!v && typeof v === 'object' && !Array.isArray(v);
export function providerURL(value: string): URL {
  let url: URL;
  try { url = new URL(value); } catch { throw new Error('请填写有效的 HTTP(S) URL'); }
  if (!['http:', 'https:'].includes(url.protocol) || url.username || url.password || url.search || url.hash)
    throw new Error('URL 必须为 HTTP(S) 地址，且不能包含凭据、查询参数或片段');
  return url;
}

export function teamCredential(value: string): { key: string; headers: Record<string, string> } {
  if (!value.startsWith('{')) return { key: value, headers: {} };
  let data: unknown;
  try { data = JSON.parse(value); } catch { throw new Error('团队凭据 JSON 格式无效'); }
  if (!record(data) || typeof data.apiKey !== 'string' || !data.apiKey.trim()) throw new Error('团队凭据需要 apiKey');
  const headers: Record<string, string> = {};
  for (const [field, header] of [['organization', 'Bigmodel-Organization'], ['project', 'Bigmodel-Project']] as const) {
    const v = data[field];
    if (v !== undefined && typeof v !== 'string') throw new Error('团队凭据字段格式无效');
    if (v?.trim()) headers[header] = v.trim();
  }
  return { key: data.apiKey.trim(), headers };
}

// Resolve only literals and environment references; never execute !shell values.
function storedValue(value: string): string {
  if (value.startsWith('!')) throw new Error('测试不执行命令型凭据，请输入 API Key');
  return value.replace(/\$\$|\$!|\$\{([A-Za-z_][A-Za-z0-9_]*)\}|\$([A-Za-z_][A-Za-z0-9_]*)/g,
    (match, braced, bare) => match === '$$' ? '$' : match === '$!' ? '!' : process.env[braced || bare] ?? '');
}

function endpoint(base: URL, api: string, preset: string, messages = false): URL {
  const url = new URL(base);
  let path = url.pathname.replace(/\/+$/, '').replace(/\/(messages|chat\/completions|responses|models)$/, '');
  if (!messages && preset === 'deepseek') path = '';
  else if (!messages && preset === 'kimi-api') path = '/v1';
  else if (api === 'google-generative-ai') {
    if (!/\/v1(?:beta)?$/.test(path)) path += '/v1beta';
  } else if (api === 'anthropic-messages' && !/\/v1$/.test(path)) path += '/v1';
  url.pathname = `${path}/${messages ? 'messages' : 'models'}`;
  return url;
}

function httpError(status: number): Error {
  const hint = status === 401 ? 'API Key 无效或已过期' : status === 403 ? '无访问权限，请检查密钥、套餐或组织配置' :
    status === 404 || status === 405 ? '接口不存在或不支持，请检查 URL；可手动配置模型' :
    status === 429 ? '请求过多或额度不足，请稍后重试' : status >= 500 ? '厂商服务暂时不可用' : '厂商拒绝了请求，请检查配置';
  return new Error(`${hint}（HTTP ${status}）`);
}

export async function inspectProvider(req: InspectProviderRequest, saved: SavedProvider = {}, signal: AbortSignal = AbortSignal.timeout(20_000)): Promise<InspectProviderResponse> {
  if (req.operation !== 'test' && req.operation !== 'fetch') throw new Error('未知模型检查操作');
  const url = providerURL(req.baseUrl);
  const preset = providerPresets.find(p => p.id === req.presetId);
  if (req.presetId && !preset) throw new Error('厂商预设不存在，请刷新后重试');
  const api = preset?.api || req.api || saved.api || 'anthropic-messages';
  if (!['anthropic-messages', 'openai-completions', 'openai-responses', 'google-generative-ai'].includes(api)) throw new Error('不支持此 API 协议');
  if (req.apiKey !== undefined && typeof req.apiKey !== 'string') throw new Error('API Key 格式无效');
  let key = req.apiKey?.trim() || '';
  let extra: Record<string, string> = {};
  if (!key && req.apiKeyEnv) {
    if (!/^[A-Z_][A-Z0-9_]*$/.test(req.apiKeyEnv)) throw new Error('API Key 环境变量名无效');
    key = process.env[req.apiKeyEnv] || '';
  }
  const sameOrigin = saved.baseUrl && providerURL(saved.baseUrl).origin === url.origin;
  if (!key && saved.apiKey) {
    if (!sameOrigin) throw new Error('URL 已更换站点，请重新输入 API Key 后测试或拉取');
    key = storedValue(saved.apiKey);
  }
  if (sameOrigin && record(saved.headers)) {
    for (const [name, value] of Object.entries(saved.headers)) if (typeof value === 'string') extra[name] = storedValue(value);
  }
  if (preset?.id === 'zhipu-coding-team') {
    const parsed = teamCredential(key);
    key = parsed.key;
    extra = { ...extra, ...parsed.headers };
  }
  if (!key) throw new Error('请填写 API Key，或检查已保存的密钥环境变量');
  const headers: Record<string, string> = { ...extra, Accept: 'application/json' };
  if (api === 'google-generative-ai') headers['x-goog-api-key'] = key;
  else {
    headers.Authorization = `Bearer ${key}`;
    if (api === 'anthropic-messages') {
      headers['anthropic-version'] = '2023-06-01';
      if (preset?.id === 'xiaomi') headers['api-key'] = key;
      else headers['x-api-key'] = key;
    }
  }
  // These plans verify actual message access because catalog access differs.
  const messages = req.operation === 'test' && ['deepseek', 'kimi-api', 'xiaomi', 'xiaomi-token-plan', 'ark-coding-plan'].includes(preset?.id || '');
  let body: string | undefined;
  if (messages) {
    headers['content-type'] = 'application/json';
    body = JSON.stringify({ model: req.modelId || preset?.models[0]?.id, max_tokens: 8, messages: [{ role: 'user', content: 'ping' }] });
  }
  if (preset?.id.includes('coding') || preset?.id.includes('token-plan')) headers['User-Agent'] = 'mygo-pilot/1.0';
  const target = endpoint(url, api, preset?.id || '', messages);
  const models = new Map<string, PresetModel>();
  const cursors = new Set<string>();
  try {
    for (let page = 0; page < 100; page++) {
      // Do not follow redirects carrying provider credentials to another host.
      const response = await fetch(target, { method: messages ? 'POST' : 'GET', headers, body, signal, redirect: 'error' });
      if (!response.ok) { await response.body?.cancel(); throw httpError(response.status); }
      let data: any;
      try { data = await response.json(); } catch { throw new Error('厂商返回的内容不是有效 JSON，请检查 URL'); }
      if (!record(data) || data.error) throw new Error('厂商返回了无效响应，请检查 URL 和密钥');
      if (messages) {
        if (data.type !== 'message' || !Array.isArray(data.content)) throw new Error('厂商未返回有效的消息响应');
        return { message: '连接成功：测试模型已响应。' };
      }
      const items = api === 'google-generative-ai' ? data.models : data.data;
      if (!Array.isArray(items)) throw new Error('厂商未返回模型列表，请检查 URL 或手动配置模型');
      for (const item of items) {
        if (!record(item)) throw new Error('厂商模型列表格式无效');
        if (api === 'google-generative-ai' && !item.supportedGenerationMethods?.includes('generateContent')) continue;
        const id = api === 'google-generative-ai' ? item.name?.replace(/^models\//, '') : item.id;
        if (typeof id !== 'string' || !/^[a-zA-Z0-9][a-zA-Z0-9._:/-]*$/.test(id)) throw new Error('厂商模型 ID 格式无效');
        const name = item.display_name || item.displayName || item.name || id;
        models.set(id, { id, name: typeof name === 'string' ? name : id });
      }
      let cursor: unknown;
      let param = '';
      if (api === 'google-generative-ai') { cursor = data.nextPageToken; param = 'pageToken'; }
      else if (data.has_more) { cursor = data.last_id || items.at(-1)?.id; param = 'after_id'; }
      if (!cursor && !data.has_more) return req.operation === 'test'
        ? { message: '连接成功：鉴权及模型列表接口可用；具体模型调用权限以实际请求为准。' }
        : { message: models.size ? `已拉取 ${models.size} 个模型，请选择要启用的模型后保存。` : '此 API Key 返回的可用模型为空。', models: [...models.values()].sort((a, b) => a.id.localeCompare(b.id)) };
      if (typeof cursor !== 'string' || !cursor || cursors.has(cursor)) throw new Error('厂商分页信息无效，未应用不完整列表');
      cursors.add(cursor);
      target.searchParams.set(param, cursor);
    }
    throw new Error('模型列表超过分页上限，未应用不完整列表');
  } catch (error) {
    if (signal.aborted) throw new Error('请求超时（20 秒），请检查网络或稍后重试');
    // Never expose network exception URLs, upstream bodies, or echoed secrets.
    if (error instanceof Error && /^(API Key|无访问权限|接口不存在|请求过多|厂商|模型列表)/.test(error.message)) throw error;
    throw new Error('无法连接厂商，请检查网络、URL 和代理设置');
  }
}
