import { expect, test } from 'bun:test';
import { SubscriptionAuth, subscriptionCatalog } from './subscriptions';
import type { ModelRuntime } from '@earendil-works/pi-coding-agent';
import type { SubscriptionAuthResponse } from '../protocol';
type Interaction = Parameters<ModelRuntime['login']>[2];
function fixture(login: (i: Interaction) => Promise<void>) {
  let loggedIn = false;
  const runtime = {
    async login(_id: string, _type: string, i: Interaction) { await login(i); loggedIn = true; return {type:'oauth',access:'secret-access',refresh:'secret-refresh',expires:123}; },
    async logout() { loggedIn = false; },
    async listCredentials() { return loggedIn ? [{ providerId: 'openai-codex', type: 'oauth' }] : []; },
    getModels: () => [{ id: 'test-model', name: 'Test Model' }],
  } as unknown as ModelRuntime;
  return { auth: new SubscriptionAuth(async () => runtime), runtime };
}
async function status(auth: SubscriptionAuth, flow: SubscriptionAuthResponse) {
  for (let i=0; i<16; i++) await Promise.resolve();
  return auth.handle({ action: 'status', providerId: flow.providerId, flowId: flow.flowId });
}
test('prompt, device code, login/logout catalog and credential redaction', async () => {
  let finish!: () => void;
  const gate = new Promise<void>(r => { finish = r; });
  const {auth,runtime} = fixture(async i => {
    expect(await i.prompt({type:'select',message:'method',options:[{id:'device',label:'Device'}]})).toBe('device');
    i.notify({type:'device_code',userCode:'ABCD',verificationUri:'https://example.com/activate'});
    await gate;
  });
  const flow = await auth.handle({action:'start',providerId:'openai-codex'});
  let state = await status(auth,flow);
  await expect(auth.handle({action:'answer',providerId:flow.providerId,flowId:flow.flowId,promptId:'stale',answer:'device'})).rejects.toThrow();
  await expect(auth.handle({action:'answer',providerId:flow.providerId,flowId:flow.flowId,promptId:state.promptId,answer:'invalid'})).rejects.toThrow();
  await auth.handle({action:'answer',providerId:flow.providerId,flowId:flow.flowId,promptId:state.promptId,answer:'device'});
  state = await status(auth,flow);
  expect(state.userCode).toBe('ABCD');
  expect(state.promptId).toBeUndefined();
  finish();
  state = await status(auth,flow);
  expect(state.status).toBe('success');
  expect(JSON.stringify(state)).not.toContain('secret-');
  expect(state.url).toBeUndefined();
  expect((await subscriptionCatalog(runtime))[0]!.models[0]!.enabled).toBe(true);
  expect((await subscriptionCatalog(runtime, {'openai-codex':[]}))[0]!.models[0]!.enabled).toBe(false);
  await auth.handle({action:'logout',providerId:'openai-codex'});
  expect((await subscriptionCatalog(runtime))[0]!.models).toEqual([]);
});
test('cancel/disconnect release pending prompt and reject concurrent login', async () => {
  const {auth} = fixture(async i => { await i.prompt({type:'manual_code',message:'code'}); });
  const flow = await auth.handle({action:'start',providerId:'openai-codex'});
  await status(auth,flow);
  await expect(auth.handle({action:'start',providerId:'xai'})).rejects.toThrow();
  expect((await auth.handle({action:'cancel',providerId:flow.providerId,flowId:flow.flowId})).status).toBe('cancelled');
  const controller = new AbortController();
  const next = await auth.handle({action:'start',providerId:'xai'},controller.signal);
  await status(auth,next);
  controller.abort();
  expect((await status(auth,next)).status).toBe('cancelled');
});
test('SDK browser callback aborts manual prompt and still succeeds', async () => {
  const {auth} = fixture(async i => {
    const controller = new AbortController();
    const input = i.prompt({type:'manual_code',message:'callback',signal:controller.signal});
    controller.abort();
    await input.catch(() => {});
  });
  const flow = await auth.handle({action:'start',providerId:'openai-codex'});
  const state = await status(auth,flow);
  expect(state.status).toBe('success');
  expect(state.promptId).toBeUndefined();
});
test('unknown provider and endpoint errors do not expose secrets', async () => {
  const {auth} = fixture(async () => { throw new Error('access_token=secret-access'); });
  await expect(auth.handle({action:'start',providerId:'custom'})).rejects.toThrow();
  const flow = await auth.handle({action:'start',providerId:'xai'});
  const state = await status(auth,flow);
  expect(state.status).toBe('error');
  expect(JSON.stringify(state)).not.toContain('secret-access');
});

test('dropdown browser flow automatically selects default method and can replace an in-flight flow', async () => {
  const answers: string[] = [];
  const {auth} = fixture(async i => {
    answers.push(await i.prompt({type:'select',message:'method',options:[{id:'browser',label:'Browser'},{id:'device_code',label:'Device'}]}));
    i.notify({type:'auth_url',url:'https://auth.example.test/authorize'});
    await i.prompt({type:'manual_code',message:'callback'});
  });
  const first=await auth.handle({action:'start',providerId:'openai-codex',loginMethod:'browser'});
  const waiting=await status(auth,first);
  expect(answers).toEqual(['browser']);
  expect(waiting.url).toBe('https://auth.example.test/authorize');
  expect(waiting.promptType).toBe('manual_code');
  const second=await auth.handle({action:'start',providerId:'openai-codex',loginMethod:'device_code'});
  expect(second.flowId).not.toBe(first.flowId);
  await status(auth,second);
  expect(answers).toEqual(['browser','device_code']);
  await auth.handle({action:'cancel',providerId:second.providerId,flowId:second.flowId});
});

test('Copilot dropdown uses github.com and interactive fallback preserves enterprise prompt', async () => {
  const domains:string[]=[];
  const {auth}=fixture(async i=>{
    domains.push(await i.prompt({type:'text',message:'Enterprise domain'}));
    await i.prompt({type:'manual_code',message:'waiting'});
  });
  const first=await auth.handle({action:'start',providerId:'github-copilot',loginMethod:'browser'});
  await status(auth,first);
  expect(domains).toEqual(['']);
  const second=await auth.handle({action:'start',providerId:'github-copilot',loginMethod:'interactive'});
  expect((await status(auth,second)).promptType).toBe('text');
  await auth.handle({action:'cancel',providerId:second.providerId,flowId:second.flowId});
});
