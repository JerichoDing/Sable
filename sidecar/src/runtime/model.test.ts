// model 模块测试：ModelRuntime 进程级缓存（同键不重建 / 失效后重建）、
// resolveCliModel 失败路径的异常消息格式、解析成功产物形状。
// ModelRuntime 真实例太重（读 home 目录+网络目录），经
// __modelTestHooks 注入 fake 构造器（带计数）驱动缓存断言。
import { afterEach, describe, expect, it } from "bun:test";
import type {
  CreateModelRuntimeOptions,
  ModelRuntime,
  ResolveCliModelResult,
} from "@earendil-works/pi-coding-agent";
import {
  __modelTestHooks,
  invalidateModelRuntimeCache,
  resolveSessionModel,
} from "./model";

/** fake 模型形状：Model 类型未从 SDK 根入口导出，用解析结果的
 *  model 字段反推（与 resolveCliModel 的输入同源）。 */
type FakeModel = NonNullable<ResolveCliModelResult["model"]>;

/** 最小 fake runtime：getModels/hasConfiguredAuth 是 resolveCliModel
 *  实际触碰的全部面（见 model-resolver.js）。 */
function fakeRuntime(models: FakeModel[]): ModelRuntime {
  return {
    getModels: () => models,
    hasConfiguredAuth: () => false,
  } as unknown as ModelRuntime;
}

/** 构造带计数的注入器：返回 [fake, 计数读取器]。 */
function countingFactory(models: FakeModel[]) {
  let calls = 0;
  const fn = async (_options?: CreateModelRuntimeOptions) => {
    calls++;
    return fakeRuntime(models);
  };
  return { fn, count: () => calls };
}

const M1 = {
  provider: "testprov",
  id: "model-a",
  name: "Model A",
} as unknown as FakeModel;

afterEach(() => {
  __modelTestHooks.reset(); // 恢复真实现 + 清缓存，避免测试间串扰
});

describe("resolveSessionModel 缓存", () => {
  it("同键二次调用不重建 runtime（工厂只调一次）", async () => {
    const { fn, count } = countingFactory([M1]);
    __modelTestHooks.setRuntimeFactory(fn);
    const first = await resolveSessionModel({ model: "testprov/model-a" });
    const second = await resolveSessionModel({ model: "testprov/model-a" });
    expect(count()).toBe(1);
    // 两次拿到同一 runtime 实例（缓存命中而非新建）。
    expect(second.modelRuntime).toBe(first.modelRuntime);
  });

  it("无 req.model 时也返回 runtime（SDK 默认模型路径）且走缓存", async () => {
    const { fn, count } = countingFactory([M1]);
    __modelTestHooks.setRuntimeFactory(fn);
    const r = await resolveSessionModel({});
    expect(r.options.model).toBeUndefined();
    expect(r.resolvedModel).toBeUndefined();
    expect(count()).toBe(1);
    await resolveSessionModel({});
    expect(count()).toBe(1);
  });

  it("invalidateModelRuntimeCache 后下次调用重建", async () => {
    const { fn, count } = countingFactory([M1]);
    __modelTestHooks.setRuntimeFactory(fn);
    await resolveSessionModel({});
    invalidateModelRuntimeCache();
    await resolveSessionModel({});
    expect(count()).toBe(2);
  });
});

describe("resolveSessionModel 解析", () => {
  it("provider/model 形式命中 → options.model + resolvedModel 全限定 id", async () => {
    const { fn } = countingFactory([M1]);
    __modelTestHooks.setRuntimeFactory(fn);
    const r = await resolveSessionModel({ model: "testprov/model-a" });
    expect(r.resolvedModel).toBe("testprov/model-a");
    expect(r.options.model).toBeDefined();
    expect(r.options.thinkingLevel).toBeUndefined();
  });

  it("未知模型 → 抛错且消息以 unknown model 开头、含原始输入与原因", async () => {
    const { fn } = countingFactory([M1]);
    __modelTestHooks.setRuntimeFactory(fn);
    // 用未知 provider 前缀形式：避开 SDK 的 fallback-model 构造路径。
    let err: Error | undefined;
    try {
      await resolveSessionModel({ model: "noprov/no-such-model" });
    } catch (e) {
      err = e instanceof Error ? e : new Error(String(e));
    }
    expect(err).toBeDefined();
    expect(err!.message).toMatch(/^unknown model "noprov\/no-such-model":/);
    expect(err!.message).toContain("not found");
  });

  it("裸模型名未命中 → 同样走 unknown model 异常封装", async () => {
    const { fn } = countingFactory([M1]);
    __modelTestHooks.setRuntimeFactory(fn);
    await expect(resolveSessionModel({ model: "zzz-void" })).rejects.toThrow(
      /^unknown model "zzz-void": /,
    );
  });
});
