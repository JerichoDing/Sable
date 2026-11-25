import { test, expect } from 'bun:test';
import { inspectProvider } from './provider-access';
import type { InspectProviderRequest } from '../protocol';
async function serve(handler: (req: Request) => Response | Promise<Response>, run: (base: string) => Promise<void>) {
 const server = Bun.serve({hostname:'127.0.0.1',port:0,fetch:handler});
 try { await run(`http://127.0.0.1:${server.port}`); } finally { server.stop(true); }
}
const draft=(baseUrl:string, more:Partial<InspectProviderRequest>={}):InspectProviderRequest=>
 ({operation:'fetch',providerId:'fixture',api:'openai-completions',baseUrl,apiKey:'fixture-key',...more});

test('OpenAI uses draft key, normalizes completion URL, deduplicates catalog and distinguishes test semantics',async()=>{
 await serve(req=>{
  expect(new URL(req.url).pathname).toBe('/v1/models');
  expect(req.headers.get('authorization')).toBe('Bearer fixture-key');
  return Response.json({data:[{id:'z'},{id:'a'},{id:'z'}]});
 },async base=>{
  expect((await inspectProvider(draft(base+'/v1/chat/completions'))).models?.map(m=>m.id)).toEqual(['a','z']);
  expect((await inspectProvider(draft(base+'/v1/responses',{operation:'test',api:'openai-responses'}))).message).toContain('具体模型调用权限');
 });
});
test('Anthropic pagination carries authentication and names without duplicate v1',async()=>{
 let count=0;
 await serve(req=>{
  const url=new URL(req.url);count++;
  expect(url.pathname).toBe('/proxy/v1/models');
  expect(req.headers.get('x-api-key')).toBe('fixture-key');
  expect(req.headers.get('anthropic-version')).toBe('2023-06-01');
  return Response.json(url.searchParams.has('after_id')?{data:[{id:'b',display_name:'Beta'}],has_more:false}:{data:[{id:'a'}],has_more:true,last_id:'a'});
 },async base=>{
  expect((await inspectProvider(draft(base+'/proxy/v1/messages',{api:'anthropic-messages'}))).models).toEqual([{id:'a',name:'a'},{id:'b',name:'Beta'}]);
  expect(count).toBe(2);
 });
});
test('Google paginates, keeps key out of URL, excludes embedding-only models',async()=>{
 await serve(req=>{
  const url=new URL(req.url);
  expect(url.pathname).toBe('/v1beta/models');expect(url.searchParams.has('key')).toBe(false);
  expect(req.headers.get('x-goog-api-key')).toBe('fixture-key');
  return Response.json(url.searchParams.has('pageToken')?{models:[{name:'models/gemini-b',supportedGenerationMethods:['generateContent']}]}:
   {models:[{name:'models/embedding',supportedGenerationMethods:['embedContent']},{name:'models/gemini-a',supportedGenerationMethods:['generateContent']}],nextPageToken:'next'});
 },async base=>{expect((await inspectProvider(draft(base+'/v1beta',{presetId:'google'}))).models?.map(m=>m.id)).toEqual(['gemini-a','gemini-b']);});
});
test('DeepSeek/Kimi use native catalogs and selected model for message tests',async()=>{
 const paths:string[]=[];
 await serve(async req=>{
  paths.push(new URL(req.url).pathname);
  if(req.method==='POST') {expect(await req.json()).toMatchObject({model:'selected',max_tokens:8});return Response.json({type:'message',content:[]});}
  return Response.json({data:[{id:'selected'}]});
 },async base=>{
  for(const presetId of ['deepseek','kimi-api']) {
   await inspectProvider(draft(base+'/anthropic',{presetId}));
   expect((await inspectProvider(draft(base+'/anthropic',{presetId,operation:'test',modelId:'selected'}))).message).toContain('测试模型');
  }
  expect(paths).toEqual(['/models','/anthropic/v1/messages','/v1/models','/anthropic/v1/messages']);
 });
});
test('saved literal credentials and team JSON resolve without echoing secrets',async()=>{
 await serve(req=>{
  expect(req.headers.get('authorization')).toBe('Bearer !literal-${SECRET}-$');
  expect(req.headers.get('Bigmodel-Organization')).toBe('org');return Response.json({data:[]});
 },async base=>{
  const result=await inspectProvider(draft(base,{apiKey:'',presetId:'zhipu-coding-team'}),{baseUrl:base,apiKey:'$!literal-$${SECRET}-$$',headers:{'Bigmodel-Organization':'org'}});
  expect(result.models).toEqual([]);expect(JSON.stringify(result)).not.toContain('literal');
 });
 await serve(req=>{
  expect(req.headers.get('authorization')).toBe('Bearer team-key');expect(req.headers.get('Bigmodel-Project')).toBe('project');return Response.json({data:[]});
 },async base=>{await inspectProvider(draft(base,{presetId:'zhipu-coding-team',apiKey:JSON.stringify({apiKey:'team-key',project:'project'})}));});
});
test('saved credentials cannot cross origins or execute shell',async()=>{
 await expect(inspectProvider(draft('https://changed.test',{apiKey:''}),{baseUrl:'https://original.test',apiKey:'private'})).rejects.toThrow('重新输入');
 await expect(inspectProvider(draft('https://original.test',{apiKey:''}),{baseUrl:'https://original.test',apiKey:'!echo secret'})).rejects.toThrow('不执行');
 await serve(()=>Response.json({data:[]}),async base=>{
  await expect(inspectProvider(draft(base),{baseUrl:'https://original.test',apiKey:'old'})).resolves.toMatchObject({models:[]});
 });
});
test('HTTP failures redact upstream bodies; malformed lists differ from empty lists',async()=>{
 for(const status of [401,403,404,429,500]) {
  await serve(()=>new Response('fixture-key echoed',{status}),async base=>{
   let message='';try{await inspectProvider(draft(base));}catch(e){message=(e as Error).message;}
   expect(message).toContain(`HTTP ${status}`);expect(message).not.toContain('fixture-key');
  });
 }
 for(const response of [()=>new Response('<html>login</html>'),()=>Response.json({ok:true}),()=>Response.json({data:[{id:42}]})]) {
  await serve(response,async base=>{await expect(inspectProvider(draft(base))).rejects.toThrow('厂商');});
 }
 await serve(()=>Response.json({data:[]}),async base=>{expect((await inspectProvider(draft(base))).models).toEqual([]);});
});
test('redirects never send keys to redirect targets; repeated cursors reject partial catalogs',async()=>{
 let redirected=false;
 await serve(()=>{redirected=true;return Response.json({data:[]});},async destination=>{
  await serve(()=>Response.redirect(destination),async base=>{await expect(inspectProvider(draft(base))).rejects.toThrow('无法连接');});
 });
 expect(redirected).toBe(false);
 await serve(()=>Response.json({data:[{id:'a'}],has_more:true,last_id:'a'}),async base=>{
  await expect(inspectProvider(draft(base,{api:'anthropic-messages'}))).rejects.toThrow('分页');
 });
});

test('aborted requests never apply partial results or expose the abort reason',async()=>{
 const controller=new AbortController();
 await serve(()=>{controller.abort(new Error('fixture-key'));return Response.json({data:[{id:'partial'}]});},async base=>{
  await expect(inspectProvider(draft(base),{},controller.signal)).rejects.toThrow('请求超时');
 });
});
