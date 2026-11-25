// 渠道桥接（R-M0.2 雏形，R-M1.3 渠道管理页正式化）：
// Pilot 桌面环境会向子进程注入 ANTHROPIC_* 兼容环境变量（智谱等
// Anthropic 兼容网关）。Pi SDK 的内置 anthropic provider 不支持
// baseUrl 重定向，故生成一个自定义 provider 定义到
// ~/.mygo-pilot/agent/models.json；apiKey 用 "${ENV}" 模板，运行时从
// 环境变量解析，凭据不落盘。
import { existsSync } from "node:fs";
import { pilotDataContainer, pilotHome } from "./home";
import { join } from "node:path";

const PILOT_AGENT_ROOT = join(pilotHome(), pilotDataContainer(), "agent");

/**
 * 返回用户明确配置的 models.json 路径。
 *
 * 不再根据环境变量自动生成 provider/model 假数据；模型列表只能来自
 * 用户实际配置的 models.json 或 SDK 当前可解析的真实 runtime。
 */
export function ensurePilotModelsJson(): string {
  return join(PILOT_AGENT_ROOT, "models.json");
}
