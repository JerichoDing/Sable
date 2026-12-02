// Provider response bodies can echo arbitrary request headers and credentials.
// Only transport categories may enter run receipts, exported diagnostics or UI.
export function providerErrorCategory(value: unknown): string {
  const text = String(value ?? "").toLowerCase();
  if (/insufficient.quota|quota.exceeded|credit.balance|billing|payment.required|\b402\b/.test(text)) return "quota exceeded";
  if (/context.length|context.window|too.many.tokens|maximum.context|prompt.is.too.long/.test(text)) return "context length exceeded";
  if (/enoent|enotdir|directory.unavailable|directory.access/.test(text)) return "directory unavailable";
  if (/\b50[0-9]\b|\b52[0-9]\b|service.unavailable|server.error/.test(text)) return "service unavailable";
  if (/401|unauthorized|authentication|api[ _-]?key/.test(text)) return "authentication failed";
  if (/403|permission denied|forbidden/.test(text)) return "forbidden";
  if (/429|rate limit/.test(text)) {
    const retry = /retry[ -]after[:= ]+(\d{1,6})\s*(?:s(?:econds?)?\b|sec\b)/i.exec(text);
    return retry ? `rate limit; retry after ${Number(retry[1])} seconds` : "rate limit";
  }
  if (/connection|timeout|network|econn/.test(text)) return "connection failed";
  if (/model/.test(text)) return "model unavailable";
  return "provider unavailable";
}
