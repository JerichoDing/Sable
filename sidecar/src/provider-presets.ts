// Pilot 3b909e2a: ChannelForm presets and PROVIDER_DEFAULT_URLS.
// Built-in Anthropic/OpenAI/Google catalogs come from the locked Pi SDK.
// These are configuration suggestions, never runnable entries until saved.
import { ANTHROPIC_MODELS } from '@earendil-works/pi-ai/providers/anthropic.models';
import { OPENAI_MODELS } from '@earendil-works/pi-ai/providers/openai.models';
import { GOOGLE_MODELS } from '@earendil-works/pi-ai/providers/google.models';
import type { ProviderPreset, PresetModel } from './protocol';

const named = (...ids: string[]): PresetModel[] => ids.map(id => ({ id, name: id }));
const sdk = (catalog: Record<string, { id: string; name: string }>): PresetModel[] =>
  Object.values(catalog).map(({ id, name }) => ({ id, name }));
const glm = named('glm-5.3', 'glm-5.3-flash', 'glm-5.2');
const mimo = named('mimo-v2.5-pro', 'mimo-v2-pro', 'mimo-v2.5', 'mimo-v2-omni', 'mimo-v2-flash');
const qwen = named('qwen3.7-max', 'qwen3.7-plus');
const preset = (id: string, name: string, baseUrl: string, api: string, models: PresetModel[]): ProviderPreset =>
  ({ id, name, baseUrl, api, models });
const anthropic = 'anthropic-messages';
const openai = 'openai-completions';
export const providerPresets: ProviderPreset[] = [
  preset('anthropic', 'Anthropic', 'https://api.anthropic.com', anthropic, sdk(ANTHROPIC_MODELS)),
  preset('openai', 'OpenAI', 'https://api.openai.com/v1', 'openai-responses', sdk(OPENAI_MODELS)),
  preset('google', 'Google Gemini', 'https://generativelanguage.googleapis.com', 'google-generative-ai', sdk(GOOGLE_MODELS)),
  preset('deepseek', 'DeepSeek', 'https://api.deepseek.com/anthropic', anthropic, [
    { id: 'deepseek-v4-pro', name: 'DeepSeek V4 Pro' }, { id: 'deepseek-v4-flash', name: 'DeepSeek V4 Flash' },
  ]),
  preset('kimi-api', 'Kimi API', 'https://api.moonshot.cn/anthropic', anthropic, named('k3', 'kimi-k2.6')),
  preset('kimi-coding', 'Kimi Coding Plan', 'https://api.kimi.com/coding/v1', anthropic, named('k3', 'kimi-for-coding')),
  preset('zhipu', '智谱 AI', 'https://open.bigmodel.cn/api/paas/v4', openai, glm),
  preset('zhipu-coding', '智谱 Coding Plan', 'https://open.bigmodel.cn/api/anthropic', anthropic, glm),
  preset('zhipu-coding-team', '智谱 Coding Plan 团队版', 'https://open.bigmodel.cn/api/anthropic', anthropic, glm),
  preset('minimax', 'MiniMax', 'https://api.minimaxi.com/anthropic', anthropic, named('MiniMax-M3', 'MiniMax-M2.7')),
  preset('ark-coding-plan', '火山方舟 Coding Plan', 'https://ark.cn-beijing.volces.com/api/plan', anthropic,
    named('doubao-seed-2.1-pro', 'doubao-seed-2.1-turbo', 'doubao-seed-2.0-code', 'doubao-seed-2.0-pro', 'doubao-seed-2.0-lite', 'glm-5.3', 'glm-5.2', 'k3', 'kimi-k2.7-code', 'minimax-m3', 'deepseek-v4-flash', 'deepseek-v4-pro')),
  preset('doubao', '豆包', 'https://ark.cn-beijing.volces.com/api/v3', openai, named('doubao-seed-2.1-pro', 'doubao-seed-2.1-turbo', 'doubao-seed-2.0-code')),
  preset('qwen', '通义千问', 'https://dashscope.aliyuncs.com/compatible-mode/v1', openai, qwen),
  preset('qwen-anthropic', '通义千问（Anthropic）', 'https://dashscope.aliyuncs.com/apps/anthropic', anthropic, qwen),
  // Pi appends /v1/messages; Pilot's full messages URL is reduced to its base.
  preset('qwen-token-plan', '通义千问 Token Plan', 'https://token-plan.cn-beijing.maas.aliyuncs.com/apps/anthropic', anthropic,
    named('qwen3.8-max-preview', 'qwen3.7-max', 'qwen3.6-flash')),
  preset('xiaomi', '小米 MiMo', 'https://api.xiaomimimo.com/anthropic', anthropic, mimo),
  preset('xiaomi-token-plan', '小米 MiMo Token Plan', 'https://token-plan-cn.xiaomimimo.com/anthropic', anthropic, mimo),
  preset('opencode-go-openai', 'OpenCode Go', 'https://opencode.ai/zen/go/v1', openai,
    named('grok-4.5', 'glm-5.3', 'glm-5.2', 'glm-5.1', 'kimi-k3', 'kimi-k2.7-code', 'kimi-k2.6', 'deepseek-v4-pro', 'deepseek-v4-flash', 'mimo-v2.5', 'mimo-v2.5-pro')),
  preset('custom', 'OpenAI 自定义地址', '', openai, sdk(OPENAI_MODELS)),
  preset('anthropic-compatible', 'Anthropic 兼容', '', anthropic, sdk(ANTHROPIC_MODELS)),
  preset('openai-responses', 'OpenAI Responses 兼容', '', 'openai-responses', sdk(OPENAI_MODELS)),
];

// Use known SDK capabilities where present, otherwise leave unknown metadata to
// the SDK's defaults instead of declaring every model vision/reasoning capable.
export function presetModelDefinition(model: PresetModel, api: string) {
  const known = [...Object.values(ANTHROPIC_MODELS), ...Object.values(OPENAI_MODELS), ...Object.values(GOOGLE_MODELS)]
    .find(m => m.id === model.id && m.api === api);
  return known ? { id: model.id, name: model.name, input: known.input, reasoning: known.reasoning,
    contextWindow: known.contextWindow, maxTokens: known.maxTokens, cost: known.cost, compat: known.compat, thinkingLevelMap: known.thinkingLevelMap } : { ...model };
}
