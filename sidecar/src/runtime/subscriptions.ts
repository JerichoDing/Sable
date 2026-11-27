// Official account login stays in Pi. Only public progress crosses the Go boundary.
import { ModelRuntime } from '@earendil-works/pi-coding-agent';
import { registerBunOAuthFlows } from '@earendil-works/pi-ai/bun-oauth';
import { randomUUID } from 'node:crypto';
import { invalidateModelRuntimeCache } from './model';
import type { SubscriptionAuthRequest, SubscriptionAuthResponse, SubscriptionInfo } from '../protocol';

import { modelAuthPath } from "../channel";
import { subscriptionProviders, isSubscriptionProvider } from "../subscription-providers";
// Bun --compile cannot load Pi's on-disk dynamic OAuth imports. Use the SDK's
// supported static registration for both login and later token refresh.
registerBunOAuthFlows();
// No custom endpoint overrides in an account login runtime.
export const createSubscriptionRuntime = () => ModelRuntime.create({ modelsPath: null, authPath: modelAuthPath });
type Runtime = Pick<ModelRuntime, 'login' | 'logout' | 'listCredentials' | 'getModels'>;
export async function subscriptionCatalog(runtime: Runtime, selected: Record<string, string[]> = {}): Promise<SubscriptionInfo[]> {
  const credentials = await runtime.listCredentials();
  return subscriptionProviders.map(p => {
    const loggedIn = credentials.some(c => c.providerId === p.id && c.type === 'oauth');
    return { ...p, loggedIn, models: loggedIn ? runtime.getModels(p.id).map(m => ({
      id: m.id, name: m.name, enabled: !selected[p.id] || selected[p.id]!.includes(m.id),
    })) : [] };
  });
}

type Prompt = Parameters<Parameters<ModelRuntime['login']>[2]['prompt']>[0];
type Flow = {
  state: SubscriptionAuthResponse; controller: AbortController; loginMethod?: string;
  answer?: (value: string) => void; task?: Promise<void>;
};

// One flow per connection; disconnect/cancel aborts provider polling and callbacks.
export class SubscriptionAuth {
  private flow?: Flow;
  constructor(private runtime: () => Promise<Runtime> = createSubscriptionRuntime) {}
  close(): void { this.flow?.controller.abort(); }
  async handle(req: SubscriptionAuthRequest, signal?: AbortSignal): Promise<SubscriptionAuthResponse> {
    if (!isSubscriptionProvider(req.providerId)) throw new Error('不支持此订阅厂商');
    if (req.loginMethod !== undefined && !['browser','device_code','interactive'].includes(req.loginMethod)) throw new Error('未知登录方式');
    if (req.action === 'start' && req.loginMethod && this.flow?.state.status === 'pending') {
      this.flow.controller.abort();
      await this.flow.task;
    }
    if (req.action === 'start' || req.action === 'logout') {
      if (this.flow?.state.status === 'pending') throw new Error('请先完成或取消当前登录');
      if (req.action === 'logout') {
        const runtime = await this.runtime();
        try { await runtime.logout(req.providerId, { signal }); }
        catch { throw new Error('退出登录失败，请重试'); }
        invalidateModelRuntimeCache();
        return { providerId: req.providerId, status: 'logged-out', message: '已退出本机订阅登录' };
      }
      const flow: Flow = { state: { providerId: req.providerId, flowId: randomUUID(), status: 'pending', message: '正在准备登录…' }, controller: new AbortController(), loginMethod: req.loginMethod };
      this.flow = flow;
      const abort = () => flow.controller.abort();
      signal?.addEventListener('abort', abort, { once: true });
      if (signal?.aborted) abort();
      const timeout = setTimeout(abort, 10 * 60 * 1000);
      timeout.unref?.();
      flow.task = this.run(flow).finally(() => { clearTimeout(timeout); signal?.removeEventListener('abort', abort); });
      return { ...flow.state };
    }
    const flow = this.flow;
    if (!flow || req.flowId !== flow.state.flowId || req.providerId !== flow.state.providerId) throw new Error('登录流程已失效，请重新登录');
    switch (req.action) {
      case 'cancel':
        flow.controller.abort();
        await flow.task;
        break;
      case 'answer':
        if (!flow.answer || req.promptId !== flow.state.promptId || typeof req.answer !== 'string' || req.answer.length > 16384) throw new Error('登录步骤已更新，请重试');
        if (flow.state.options && !flow.state.options.some(o => o.id === req.answer)) throw new Error('请选择有效的登录方式');
        flow.answer(req.answer);
        break;
      case 'status': break;
      default: throw new Error('未知订阅操作');
    }
    return { ...flow.state };
  }
  private async run(flow: Flow): Promise<void> {
    const signal = flow.controller.signal;
    try {
      const runtime = await this.runtime();
      signal.throwIfAborted();
      await runtime.login(flow.state.providerId, 'oauth', {
        signal,
        notify: event => {
          if (signal.aborted) return;
          if (event.type === 'auth_url') Object.assign(flow.state, { url: event.url, message: '请打开浏览器完成登录。' });
          if (event.type === 'device_code') Object.assign(flow.state, { url: event.verificationUri, userCode: event.userCode, message: '打开授权页面，输入设备码并完成登录。' });
          if (event.type === 'progress') flow.state.message = '正在完成授权…';
          if (event.type === 'info') flow.state.message = event.message;
        },
        prompt: prompt => this.prompt(flow, prompt),
      });
      flow.state = { providerId: flow.state.providerId, flowId: flow.state.flowId, status: 'success', message: '订阅登录成功；模型已加入可用列表。' };
    } catch {
      // Provider errors may contain token endpoint response bodies. Never forward them.
      flow.state = { providerId: flow.state.providerId, flowId: flow.state.flowId,
        status: signal.aborted ? 'cancelled' : 'error', message: signal.aborted ? '登录已取消或超时。' : '登录未完成，请检查网络、账号订阅和授权权限后重试。ChatGPT 设备码登录需在账号安全设置中启用。' };
    } finally {
      flow.answer = undefined;
      invalidateModelRuntimeCache();
    }
  }
  private prompt(flow: Flow, prompt: Prompt): Promise<string> {
    if (flow.loginMethod && flow.state.providerId === 'openai-codex' && prompt.type === 'select') {
      const method = flow.loginMethod;
      if (prompt.options.some(o => o.id === method)) return Promise.resolve(method);
    }
    if (flow.loginMethod && flow.loginMethod !== 'interactive' && flow.state.providerId === 'github-copilot' && prompt.type === 'text') return Promise.resolve('');
    return new Promise((resolve, reject) => {
      const id = randomUUID();
      const signal = flow.controller.signal;
      const clean = () => {
        signal.removeEventListener('abort', abort);
        prompt.signal?.removeEventListener('abort', abort);
        if (flow.state.promptId === id) {
          delete flow.state.promptId; delete flow.state.promptType; delete flow.state.promptMessage; delete flow.state.options;
          flow.answer = undefined;
        }
      };
      const abort = () => { clean(); reject(new Error('cancelled')); };
      if (prompt.type === 'select' || prompt.type === 'text') flow.state.message = '请选择登录方式或填写授权信息。';
      Object.assign(flow.state, { promptId: id, promptType: prompt.type, promptMessage: prompt.message,
        options: prompt.type === 'select' ? prompt.options.map(o => ({ id: o.id, name: o.label })) : undefined });
      flow.answer = value => { clean(); resolve(value); };
      signal.addEventListener('abort', abort, { once: true });
      prompt.signal?.addEventListener('abort', abort, { once: true });
      if (signal.aborted || prompt.signal?.aborted) abort();
    });
  }
}
