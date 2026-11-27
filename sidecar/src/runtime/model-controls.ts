import { getSupportedThinkingLevels, type Api, type Model, type ModelThinkingLevel } from "@earendil-works/pi-ai";
import type { ModelControls } from "../protocol";

// Confirmed model IDs from the OpenAI priority-processing table and Codex speed catalog.
// Scope by the actual API and endpoint: an arbitrary Responses-compatible server
// can use the same model IDs without implementing OpenAI's service tiers.
const codexFast = new Set([
  "gpt-5.6-luna", "gpt-5.6-sol", "gpt-5.6-terra", "gpt-6-astra", "gpt-6-luna", "gpt-6-sol",
  "gpt-6.1-sol", "gpt-6.1-terra", "gpt-6.2-astra", "gpt-6.2-sol",
]);
const openAIFast = new Set([...codexFast,
  "gpt-5.5", "gpt-5.4", "gpt-5.4-mini", "gpt-5.2", "gpt-5.1", "gpt-5", "gpt-5-mini",
  "gpt-5.1-codex", "gpt-5-codex", "gpt-4.1", "gpt-4.1-mini", "gpt-4.1-nano", "gpt-4o",
  "gpt-4o-2024-05-13", "gpt-4o-2024-08-06", "gpt-4o-2024-11-20", "gpt-4o-mini", "o3", "o4-mini",
]);

const openAIFlex = new Set([
  "gpt-6-astra", "gpt-6.1-sol", "gpt-6.1-terra", "gpt-6-luna", "gpt-6-sol", "gpt-5.6-sol", "gpt-5.6-terra", "gpt-5.6-luna",
  "gpt-5.5", "gpt-5.5-pro", "gpt-5.4", "gpt-5.4-mini", "gpt-5.4-nano", "gpt-5.4-pro", "gpt-5.2", "gpt-5.1", "gpt-5", "gpt-5-mini", "gpt-5-nano", "o3",
]);

export function serviceTiers(model: Model<Api>): string[] | undefined {
  const url = model.baseUrl.replace(/\/+$/, "");
  if (model.api === "openai-codex-responses" && url === "https://chatgpt.com/backend-api" && codexFast.has(model.id)) return ["default", "priority"];
  if (model.api !== "openai-responses" || url !== "https://api.openai.com/v1") return;
  const tiers = ["default"];
  if (openAIFast.has(model.id)) tiers.push("priority");
  if (openAIFlex.has(model.id)) tiers.push("flex");
  return tiers.length > 1 ? tiers : undefined;
}

export function modelControls(model: Model<Api> | undefined, current: ModelThinkingLevel): ModelControls {
  if (!model) return {};
  const levels = getSupportedThinkingLevels(model);
  const compat = model.compat;
  // Some Completions adapters offer just a boolean, or ignore reasoning
  // altogether. Require a declared wire format/effort capability for them.
  if (model.api === "openai-completions") {
    const cc = (model as Model<"openai-completions">).compat;
    if (cc?.thinkingFormat === "qwen-chat-template" || (cc?.supportsReasoningEffort !== true &&
      ["qwen", "zai", "together"].some(format => format === cc?.thinkingFormat))) {
      const enabled = levels.find(level => level === "high") ?? levels.find(level => level !== "off");
      const options = levels.includes("off") && enabled ? ["off", enabled] : [];
      return { thinkingToggle: true, thinkingLevels: options, thinkingLevel: current === "off" ? "off" : enabled };
    }
    if (!cc?.supportsReasoningEffort && !(cc?.thinkingFormat === "openrouter" || cc?.thinkingFormat === "string-thinking" ||
      (cc?.thinkingFormat === "deepseek" && cc.supportsReasoningEffort !== false))) return {};
  }
  const wireLevel = (level: ModelThinkingLevel) => model.thinkingLevelMap?.[level] ??
    (level === "minimal" && compat && "forceAdaptiveThinking" in compat && compat.forceAdaptiveThinking ? "low" : level);
  const choices = levels.filter(level => !levels.some(other => other !== level && other === wireLevel(level)));
  const distinct = choices.filter((level, i) => choices.findIndex(other => wireLevel(other) === wireLevel(level)) === i);
  return {
    thinkingLevel: distinct.find(level => wireLevel(level) === wireLevel(current)),
    thinkingLevels: distinct,
    serviceTiers: serviceTiers(model),
  };
}
