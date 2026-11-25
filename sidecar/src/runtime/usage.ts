import type { UsageEvidence } from "../protocol";

/** SDK counters lack a provider-reported flag. Never interpret all-zero defaults
 * as free usage, nor the SDK's configured-price estimate as a verified bill. */
export function usageEvidence(value: unknown, fallbackModel = ""): UsageEvidence {
  const m = value as Record<string, any> | undefined;
  const u = m?.usage;
  const keys = ["input", "output", "cacheRead", "cacheWrite", "totalTokens"] as const;
  const valid = keys.every(k => Number.isSafeInteger(u?.[k]) && u[k] >= 0);
  const counters = Object.fromEntries(keys.map(k => [k, valid ? u[k] : 0])) as Pick<UsageEvidence, typeof keys[number]>;
  const sdkCost = u?.cost?.total;
  return {
    model: typeof m?.provider === "string" && typeof m.model === "string" ? `${m.provider}/${m.model}` : fallbackModel,
    ...(typeof m?.responseModel === "string" ? {responseModel:m.responseModel} : {}),
    status: valid && keys.some(k => u[k] > 0) ? "sdk" : "unknown",
    ...counters,
    ...(valid && typeof sdkCost === "number" && Number.isFinite(sdkCost) && sdkCost >= 0 ? {sdkCostUSD:sdkCost} : {}),
    ...(typeof m?.stopReason === "string" ? {stopReason:m.stopReason} : {}),
  };
}

export function validUsage(u: UsageEvidence): boolean {
  return !!u && typeof u.model === "string" && ["sdk","unknown"].includes(u.status)
    && [u.input,u.output,u.cacheRead,u.cacheWrite,u.totalTokens].every(n=>Number.isSafeInteger(n)&&n>=0)
    && (u.status!=="sdk" || [u.input,u.output,u.cacheRead,u.cacheWrite,u.totalTokens].some(n=>n>0))
    && (u.sdkCostUSD===undefined || (Number.isFinite(u.sdkCostUSD)&&u.sdkCostUSD>=0));
}
