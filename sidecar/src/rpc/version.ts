// 版本常量：hello handler 与 main.ts 的 READY 行共用一份。
// why: 拆分前内联在 main.ts；拆分后两个消费点分处 rpc/ 与进程壳，
// 放独立小模块避免 rpc 域文件反向 import main.ts（依赖方向保持
// main → rpc 单向）。
export const SIDECAR_VERSION = "0.2.0";

/** 构建期由 build.ts --define 注入（避免 SDK 版本读取路径进二进制）；
 * 未注入时（如 bun test 直接跑源码）退化为 "dev"。 */
declare const PI_SDK_VERSION: string | undefined;
export const sdkVersion = typeof PI_SDK_VERSION === "string" ? PI_SDK_VERSION : "dev";
