export const subscriptionProviders = [
  { id: 'openai-codex', name: 'ChatGPT 订阅 (Codex)' },
  { id: 'github-copilot', name: 'GitHub Copilot 订阅' },
  { id: 'xai', name: 'xAI 订阅 (Grok)' },
] as const;
export const isSubscriptionProvider = (id: string) => subscriptionProviders.some(p => p.id === id);
