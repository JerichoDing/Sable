// 模型域 handler 测试：listModels。
// 模型配置路径在模块加载时确定，因此在隔离 HOME 的子进程中运行 handler。
import { afterAll, describe, expect, test } from "bun:test";
import { spawnSync } from "node:child_process";
import { mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";

const RUNNER = join(import.meta.dir, "child-runner.ts");

interface ModelItem {
  id: string;
  provider: string;
  name: string;
  source: string;
}

/** 在隔离 HOME 子进程里执行一个 handler（stdout 单行 JSON）。
 * 并剥离 ANTHROPIC_*：模型列表不应受环境变量推断出假模型。 */
type ChildReply = { result?: { models: ModelItem[] }; error?: string };
type ChildEnv = Record<string, string>;
function runInChild(method: "modelEdits" | "sequence", params: unknown[], env: ChildEnv): ChildReply[];
function runInChild(method: string, params: unknown, env: ChildEnv): ChildReply;
function runInChild(method: string, params: unknown, env: ChildEnv): ChildReply | ChildReply[] {
  const childEnv = { ...process.env, ...env };
  delete childEnv.ANTHROPIC_BASE_URL;
  delete childEnv.ANTHROPIC_AUTH_TOKEN;
  delete childEnv.ANTHROPIC_API_KEY;
  delete childEnv.PI_MODEL;
  const p = spawnSync(
    process.execPath,
    [RUNNER, method, params === undefined ? "" : JSON.stringify(params)],
    { env: childEnv, encoding: "utf-8" },
  );
  if (p.status !== 0) throw new Error(`child runner failed: ${p.stderr.slice(-500)}`);
  const line = p.stdout.trim().split("\n").pop()!;
  return JSON.parse(line) as { result?: { models: ModelItem[] }; error?: string };
}

/** 造一个隔离 HOME 并预置自定义渠道夹具（合法 schema，照 channel.ts 格式）。 */
async function homeWithChannel(): Promise<string> {
  const home = await mkdtemp(join(tmpdir(), "sc3-models-home-"));
  const modelsJson = join(home, ".sable", "agent", "models.json");
  await mkdir(dirname(modelsJson), { recursive: true });
  await writeFile(
    modelsJson,
    JSON.stringify({
      providers: {
        testprov: {
          name: "Test Provider",
          baseUrl: "http://127.0.0.1:9",
          api: "anthropic-messages",
          apiKey: "${TEST_KEY}",
          models: [{ id: "m1", name: "Model One" }],
        },
      },
    }),
    "utf-8",
  );
  return home;
}

// 保留夹具 HOME 供最后一个用例读文件比对。
let fixtureHome: string | undefined;
afterAll(() => {
  fixtureHome = undefined;
});

describe("listModels", () => {
  test("models.json 渠道项：id 全限定、name 取定义、source=channel", async () => {
    const home = await homeWithChannel();
    const { result, error } = runInChild("listModels", undefined, { HOME: home });
    expect(error).toBeUndefined();
    const hit = result!.models.find((m) => m.id === "testprov/m1");
    expect(hit).toEqual({ id: "testprov/m1", provider: "testprov", name: "Model One", source: "channel" });
  });

  test("id 全表唯一", async () => {
    const home = await homeWithChannel();
    const { result } = runInChild("listModels", undefined, { HOME: home });
    const ids = result!.models.map((m) => m.id);
    expect(new Set(ids).size).toBe(ids.length);
  });

  test("无 models.json：返回空列表，不生成假模型", async () => {
    const home = await mkdtemp(join(tmpdir(), "sc3-models-bare-"));
    const { result, error } = runInChild("listModels", undefined, { HOME: home });
    expect(error).toBeUndefined();
    expect(result!.models).toEqual([]);
  });

  test("setModelsConfig：新增真实 provider/model 并保留配置结构", async () => {
    const home = await mkdtemp(join(tmpdir(), "sc3-models-write-"));
    const { result, error } = runInChild("setModelsConfig", {
      providerId: "newprov",
      providerName: "New Provider",
      baseUrl: "https://api.example.test/v1",
      api: "anthropic-messages",
      apiKeyEnv: "NEW_PROVIDER_KEY",
      modelId: "model-1",
      modelName: "Model One",
    }, { HOME: home });
    expect(error).toBeUndefined();
    expect(result!.models).toEqual([
      { id: "newprov/model-1", provider: "newprov", name: "Model One", source: "channel" },
    ]);
    const raw = JSON.parse(await readFile(join(home, ".sable", "agent", "models.json"), "utf-8"));
    expect(raw.providers.newprov.apiKey).toBe("${NEW_PROVIDER_KEY}");
  });

  test.each([".sable-dev", ".sable-test"])('model and MCP edits use the %s agent directory', async (container) => {
    const home = await mkdtemp(join(tmpdir(), "sable-config-"));
    const dataRoot = join(home, container);
    try {
      const replies = runInChild("sequence", [
        { method: "setModelsConfig", params: { providerId: "fixture", modelId: "one", baseUrl: "https://example.test/v1" } },
        { method: "setMCPConfig", params: { servers: [{ name: "fixture", command: "fixture-command", disabled: true }] } },
      ], { HOME: home, USERPROFILE: home, SABLE_ROOT: dataRoot });
      for (const reply of replies) expect(reply.error).toBeUndefined();
      const agent = join(dataRoot, "agent");
      const models = JSON.parse(await readFile(join(agent, "models.json"), "utf8"));
      const mcp = JSON.parse(await readFile(join(agent, "mcp.json"), "utf8"));
      expect(models.providers.fixture.models[0].id).toBe("one");
      expect(mcp.servers.fixture.disabled).toBe(true);
    } finally {
      await rm(home, { recursive: true, force: true });
    }
  });

  test("渠道文件内容与夹具一致（handler 只读不写）", async () => {
    fixtureHome = await homeWithChannel();
    runInChild("listModels", undefined, { HOME: fixtureHome });
    const raw = JSON.parse(await readFile(join(fixtureHome, ".sable", "agent", "models.json"), "utf-8"));
    expect(raw.providers.testprov.models[0].id).toBe("m1");
  });
});

describe('provider presets', () => {
  test('catalog is separate; save imports presets and redacts credentials', async () => {
    const home = await mkdtemp(join(tmpdir(), 'provider-preset-'));
    const params = { providerId: 'deepseek', presetId: 'deepseek', baseUrl: 'https://example.test/anthropic', apiKey: 'test-private-key' };
    const [catalog, saved] = runInChild('sequence', [{ method: 'listModels' }, { method: 'setModelsConfig', params }], { HOME: home });
    const empty = catalog!.result as any;
    expect(empty.models).toEqual([]);
    expect(empty.presets.find((p: any) => p.id === 'deepseek').models.length).toBeGreaterThan(0);
    expect(saved.error).toBeUndefined();
    expect(saved.result!.models.map(m => m.id)).toContain('deepseek/deepseek-v4-pro');
    expect(JSON.stringify(saved)).not.toContain(params.apiKey);
    const path = join(home, '.sable', 'agent', 'models.json');
    const { stat } = await import('node:fs/promises');
    expect((await stat(path)).mode & 0o777).toBe(0o600);
    const before = JSON.parse(await readFile(path, 'utf8'));
    before.providers.deepseek.models[0].contextWindow = 77777;
    await writeFile(path, JSON.stringify(before));
    const updated = runInChild('setModelsConfig', { ...params, apiKey: undefined, baseUrl: 'https://changed.test' }, { HOME: home });
    expect(updated.error).toBeUndefined();
    const after = JSON.parse(await readFile(path, 'utf8'));
    expect(after.providers.deepseek.apiKey).toBe(params.apiKey);
    expect(after.providers.deepseek.models[0].contextWindow).toBe(77777);
    expect(after.providers.deepseek.models.length).toBe(before.providers.deepseek.models.length);
  });

  test('corrupt files, unsafe URLs and missing credentials preserve the file', async () => {
    const home = await homeWithChannel();
    const path = join(home, '.sable', 'agent', 'models.json');
    const broken = '{ "apiKey": "must-not-appear-in-errors"';
    await writeFile(path, broken);
    const params = { providerId: 'deepseek', presetId: 'deepseek', baseUrl: 'https://example.test', apiKey: 'dummy' };
    const [result, listed] = runInChild('sequence', [{ method: 'setModelsConfig', params }, { method: 'listModels' }], { HOME: home });
    expect(result.error).toContain('格式错误');
    expect(result.error).not.toContain('must-not-appear');
    expect(await readFile(path, 'utf8')).toBe(broken);
    expect(listed.error).toContain('格式错误');
    await writeFile(path, '{"providers":{}}');
    const [missing, invalid] = runInChild('modelEdits', [{ ...params, apiKey: '' }, { ...params, baseUrl: 'https://user:secret@example.test' }], { HOME: home });
    expect(missing.error).toContain('API Key');
    expect(invalid.error).toContain('URL');
    expect(await readFile(path, 'utf8')).toBe('{"providers":{}}');
  });

  test('presets resolve offline; literal secrets stay literal; save invalidates runtime', async () => {
    const home = await mkdtemp(join(tmpdir(), 'provider-runtime-'));
    const child = spawnSync(process.execPath, ['-e', `
      import { modelRoutes } from './models';
      import { providerPresets } from '../provider-presets';
      import { resolveSessionModel } from '../runtime/model';
      globalThis.fetch = async () => { throw new Error('network forbidden in fixture'); };
      const secret = '!not-a-command-$' + '{ENV}-$$';
      for (const preset of providerPresets) {
        await modelRoutes.setModelsConfig({providerId: preset.id, presetId: preset.id, baseUrl: 'https://fixture.test', apiKey: secret});
      }
      let count = 0;
      for (const preset of providerPresets) {
        for (const model of preset.models) {
          const resolved = await resolveSessionModel({ model: preset.id + '/' + model.id });
          if (resolved.options.model?.api !== preset.api) throw new Error('wrong API: ' + preset.id);
          const auth = await resolved.modelRuntime.getAuth(resolved.options.model);
          if (auth?.auth.apiKey !== secret) throw new Error('literal credential mismatch');
          count++;
        }
      }
      const first = await resolveSessionModel({ model: 'deepseek/deepseek-v4-pro' });
      await modelRoutes.setModelsConfig({providerId: 'deepseek', presetId: 'deepseek', baseUrl: 'https://updated.test'});
      const next = await resolveSessionModel({ model: 'deepseek/deepseek-v4-pro' });
      if (next.modelRuntime === first.modelRuntime || next.options.model?.baseUrl !== 'https://updated.test') throw new Error('stale runtime');
      console.log(JSON.stringify({count}));
    `], { cwd: import.meta.dir, env: { ...process.env, HOME: home }, encoding: 'utf8', timeout: 30000 });
    if (child.status !== 0) throw new Error(child.stderr);
    expect(child.status).toBe(0);
    expect(JSON.parse(child.stdout.trim()).count).toBeGreaterThan(30);
  });
});

describe('configured model selection', () => {
 test('disabled models stay disabled after editing, retain metadata, and can be restored',async()=>{
  const home=await mkdtemp(join(tmpdir(),'provider-selection-'));
  const params={providerId:'deepseek',presetId:'deepseek',baseUrl:'https://fixture.test',apiKey:'test-key'};
  const [created, changed, edited] = runInChild("modelEdits", [
    params,
    {providerId:"deepseek",action:"select-models",enabledModelIds:["deepseek-v4-flash"]},
    {...params,apiKey:undefined,baseUrl:"https://edited.test"},
  ], {HOME:home});
  expect(created.error).toBeUndefined();
  expect(changed.error).toBeUndefined();
  expect(changed.result!.models.map(m=>m.id)).toEqual(['deepseek/deepseek-v4-flash']);
  const providers=(changed.result as any).providers;
  expect(providers[0].models.find((m:any)=>m.id==='deepseek-v4-pro').enabled).toBe(false);
  expect(edited.result!.models.map(m=>m.id)).toEqual(['deepseek/deepseek-v4-flash']);
  const path=join(home,'.sable','agent','models.json');
  const before=await readFile(path,'utf8');
  expect(runInChild('setModelsConfig',{providerId:'deepseek',action:'select-models',enabledModelIds:['not-in-catalog']},{HOME:home}).error).toContain('不在');
  expect(await readFile(path,'utf8')).toBe(before);
  const [restored, removed] = runInChild("modelEdits", [
    {providerId:"deepseek",action:"select-models",enabledModelIds:["deepseek-v4-pro","deepseek-v4-flash"]},
    {providerId:"deepseek",action:"delete-provider"},
  ], {HOME:home});
  expect(restored.result!.models.length).toBe(2);
  expect(removed.result!.models).toEqual([]);
  expect(await readFile(path,'utf8')).not.toContain('test-key');
 });

 test('disabled built-ins cannot resolve for new sessions, including default fallback',async()=>{
  const home=await mkdtemp(join(tmpdir(),'provider-disabled-runtime-'));
  const child=spawnSync(process.execPath,['-e',`
   import {modelRoutes} from './models';
   import {providerPresets} from '../provider-presets';
   import {resolveSessionModel} from '../runtime/model';
   globalThis.fetch=async()=>{throw new Error('network forbidden')};
   const id=providerPresets.find(p=>p.id==='anthropic').models[0].id;
   await modelRoutes.setModelsConfig({providerId:'anthropic',presetId:'anthropic',baseUrl:'https://fixture.test',apiKey:'test-key'});
   const existing=await resolveSessionModel({model:'anthropic/'+id});
   await modelRoutes.setModelsConfig({providerId:'anthropic',action:'select-models',enabledModelIds:[]});
   let blocked=0;
   for(const req of [{model:'anthropic/'+id},{}]) {
    try{await resolveSessionModel(req)}catch{blocked++}
   }
   if(!existing.options.model) throw new Error('existing session model lost');
   await modelRoutes.setModelsConfig({providerId:'anthropic',action:'select-models',enabledModelIds:[id]});
   const restored=await resolveSessionModel({model:'anthropic/'+id});
   console.log(JSON.stringify({blocked,restored:!!restored.options.model}));
  `],{cwd:import.meta.dir,env:{...process.env,HOME:home},encoding:'utf8',timeout:30000});
  if(child.status!==0)throw new Error(child.stderr);
  expect(JSON.parse(child.stdout.trim())).toEqual({blocked:2,restored:true});
 });
});

test('fetched catalog saves only selected models, preserves metadata, and stays authoritative on later edits',async()=>{
 const home=await homeWithChannel();
 const path=join(home,'.sable','agent','models.json');
 const cfg=JSON.parse(await readFile(path,'utf8'));cfg.providers.testprov.models[0].contextWindow=77777;
 await writeFile(path,JSON.stringify(cfg));
 const params={providerId:'testprov',presetId:'deepseek',baseUrl:'https://fixture.test',apiKey:'private-key',models:[
  {id:'m1',name:'Renamed',enabled:true,source:'fetched'},{id:'new',name:'New',enabled:false,source:'fetched'}]};
 const saved=runInChild('setModelsConfig',params,{HOME:home});
 expect(saved.error).toBeUndefined();expect(saved.result!.models.map(m=>m.id)).toEqual(['testprov/m1']);
 const raw=JSON.parse(await readFile(path,'utf8'));expect(raw.providers.testprov.models[0].contextWindow).toBe(77777);
 expect(raw.providers.testprov.disabledModels[0].id).toBe('new');
 const edited=runInChild('setModelsConfig',{...params,models:undefined,apiKey:undefined},{HOME:home});
 expect(edited.result!.models.map(m=>m.id)).toEqual(['testprov/m1']);
 const before=await readFile(path,'utf8');
 expect(runInChild('setModelsConfig',{...params,models:[params.models[0],params.models[0]]},{HOME:home}).error).toContain('清单');
 expect(await readFile(path,'utf8')).toBe(before);
 expect(runInChild('setModelsConfig',{...params,models:[]},{HOME:home}).result!.models).toEqual([]);
});

test('inspect route uses stored environment key, returns only remote models, and never writes config',async()=>{
 const home=await homeWithChannel();
 const path=join(home,'.sable','agent','models.json');const before=await readFile(path,'utf8');
 const child=spawnSync(process.execPath,['-e',`
  import {modelRoutes} from './models';
  globalThis.fetch=async (url,init)=>{
   if(init.headers.Authorization!=='Bearer env-private-key')throw new Error('wrong credential');
   return Response.json({data:[{id:'remote-only'}]});
  };
  const result=await modelRoutes.inspectProvider({operation:'fetch',providerId:'testprov',baseUrl:'http://127.0.0.1:9',api:'openai-completions'});
  console.log(JSON.stringify(result));
 `],{cwd:import.meta.dir,env:{...process.env,HOME:home,TEST_KEY:'env-private-key'},encoding:'utf8'});
 expect(child.status).toBe(0);expect(JSON.parse(child.stdout).models).toEqual([{id:'remote-only',name:'remote-only'}]);
 expect(child.stdout).not.toContain('env-private-key');expect(await readFile(path,'utf8')).toBe(before);
});

test('saved endpoint roots match inspection and Pi runtime URL conventions',async()=>{
 const home=await mkdtemp(join(tmpdir(),'provider-url-'));
 for(const [api,baseUrl,expected] of [
  ['openai-completions','https://fixture.test/v1/chat/completions','https://fixture.test/v1'],
  ['openai-responses','https://fixture.test/v1/responses','https://fixture.test/v1'],
  ['anthropic-messages','https://fixture.test/proxy/v1/messages','https://fixture.test/proxy'],
  ['google-generative-ai','https://fixture.test','https://fixture.test/v1beta'],
 ]) {
  const result=runInChild('setModelsConfig',{providerId:'fixture',baseUrl,api,apiKey:'key',modelId:'model'},{HOME:home});
  expect(result.error).toBeUndefined();
  expect((result.result as any).providers[0].baseUrl).toBe(expected);
 }
});

test('official subscriptions use SDK catalogs, preserve selection and reject disabled/logged-out sessions', async () => {
  const home = await mkdtemp(join(tmpdir(), 'pilot-subscription-home-'));
  const script = `
    globalThis.fetch=async()=>{throw new Error('network forbidden in subscription fixture')};
    const { modelRoutes } = await import('./src/rpc/models');
    const { resolveSessionModel } = await import('./src/runtime/model');
    const { createSubscriptionRuntime } = await import('./src/runtime/subscriptions');
    const { mkdir, writeFile, readFile } = await import('node:fs/promises');
    const { pilotHome } = await import('./src/home');
    const root = pilotHome() + '/.sable/agent';
    await mkdir(root, {recursive:true});
    const auth = {'openai-codex':{type:'oauth',access:'fixture-access',refresh:'fixture-refresh',expires:4102444800000}};
    await writeFile(root+'/auth.json', JSON.stringify(auth));
    const first = await modelRoutes.listModels();
    if (first.subscriptions.find(p => p.id==='openai-codex').models.length===0) throw Error('SDK catalog missing');
    const model=first.models.find(m=>m.provider==='openai-codex');
    if (!model) throw Error('logged-in model not selectable');
    await resolveSessionModel({model:model.id});
    const id=model.id.slice('openai-codex/'.length);
    const off=await modelRoutes.setModelsConfig({action:'select-models',providerId:'openai-codex',enabledModelIds:[]});
    if (off.models.some(m=>m.provider==='openai-codex')) throw Error('disabled models leaked');
    try { await resolveSessionModel({model:model.id}); throw Error('disabled accepted'); } catch(e) { if (!e.message.includes('停用')) throw e; }
    const on=await modelRoutes.setModelsConfig({action:'select-models',providerId:'openai-codex',enabledModelIds:[id]});
    if (on.models.filter(m=>m.provider==='openai-codex').length!==1) throw Error('selection not restored');
    const selected=await resolveSessionModel({});
    if (selected.resolvedModel!==model.id) throw Error('default bypassed selection');
    if ((await readFile(root+'/models.json','utf8')).includes('fixture-access')) throw Error('credential leaked into models');
    await (await createSubscriptionRuntime()).logout('openai-codex');
    // A config save invalidates session runtime, just as logout RPC does.
    const { invalidateModelRuntimeCache } = await import('./src/runtime/model');
    invalidateModelRuntimeCache();
    const out=await modelRoutes.listModels();
    if (out.models.some(m=>m.provider==='openai-codex')) throw Error('logout left models enabled');
    try { await resolveSessionModel({model:model.id}); throw Error('logged-out accepted'); } catch(e) { if (!e.message.includes('登录')) throw e; }
    console.log('ok');
  `;
  const child=spawnSync(process.execPath,['-e',script],{cwd:join(import.meta.dir,'../..'),env:{...process.env,HOME:home},encoding:'utf8'});
  expect(child.stderr).toBe('');
  expect(child.status).toBe(0);
  expect(child.stdout.trim()).toBe('ok');
});

// Keep the on-disk provider ID and API type separate across the Pi 1.0.3 Azure rename.
test("restored chats do not send history to another configured provider without an explicit choice", async () => {
  const home = await mkdtemp(join(tmpdir(), "sable-restore-model-"));
  const data = join(home, ".sable-test"), agent = join(data, "agent"), project = join(home, "project");
  const fixture = { providers: { "local-alternative": { api: "openai-completions", baseUrl: "http://127.0.0.1:9/v1", apiKey: "fixture", models: [{ id: "available", name: "Available" }], disabledModels: [{ id: "another" }] } } };
  try {
    await mkdir(agent, { recursive: true }); await mkdir(project);
    await writeFile(join(agent, "models.json"), JSON.stringify(fixture));
    await writeFile(join(agent, "auth.json"), "{}");
    const child = spawnSync(process.execPath, ["-e", `
      import assert from 'node:assert/strict';
      import { SessionManager } from '@earendil-works/pi-coding-agent';
      import { fauxAssistantMessage } from '@earendil-works/pi-ai';
      import { PiSession } from './src/session';
      import { sessionDirFor } from './src/runtime/store';
      const projectRoot = process.argv[1], sessionId = 'restored-azure';
      const sm = SessionManager.create(projectRoot, sessionDirFor(projectRoot), {id:sessionId});
      sm.appendModelChange('azure-openai-responses','old-deployment');
      sm.appendMessage({role:'user',content:'saved evidence',timestamp:1});
      sm.appendMessage({...fauxAssistantMessage('historical answer'),provider:'azure-openai-responses',model:'old-deployment'});
      const req = {projectRoot,sessionId,readOnly:true};
      await assert.rejects(PiSession.create(req,()=>{}), /无法恢复原会话模型/);
      const selected = await PiSession.create({...req,model:'local-alternative/available'},()=>{});
      assert.equal(selected.resolvedModel,'local-alternative/available');
      assert(selected.session.sideSnapshot().messages.some(m=>m.content?.[0]?.text === 'historical answer'));
      await selected.session.close();
      // Legacy imported answers lack an SDK model identity; do not reject them as lost models.
      const { importRoutes } = await import('./src/rpc/import');
      const imported = await importRoutes.importSession({ projectRoot, messages: [{role:'user', text:'legacy question'},{role:'assistant',text:'legacy answer'}] });
      const legacy = await PiSession.create({...req, sessionId:imported.sessionId},()=>{});
      assert.equal(legacy.resolvedModel,'local-alternative/available');
      await legacy.session.close();
    `, project], {cwd:join(import.meta.dir, "../.."), env:{ PATH:process.env.PATH, HOME:home, USERPROFILE:home, SABLE_ROOT:data, PI_CODING_AGENT_DIR:agent }, encoding:"utf8", timeout:20000});
    if (child.status !== 0) throw new Error(child.stderr || String(child.error));
    expect(JSON.parse(await readFile(join(agent, "models.json"), "utf8"))).toEqual(fixture);
    expect(await readFile(join(agent, "auth.json"), "utf8")).toBe("{}");
  } finally { await rm(home, {recursive:true, force:true}); }
});
