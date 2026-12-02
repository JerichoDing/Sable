// Presentation metadata is recorded directly before the SDK user message. The
// model still receives the expanded text; replay validates it before using the
// metadata so ordinary messages are never interpreted as attachments.
import type { AttemptSnapshot, MessagePresentation, VaultUserContext } from "../protocol";

export const quoteEntryType = "sable.quoted-message";
export interface QuotedMessage {
  retryEntryId?: string;
  text: string;
  quote?: string;
  presentation?: MessagePresentation;
  attempt?: AttemptSnapshot;
  context?: { planning?: string; vault?: VaultUserContext };
}

export function quotedPayload(text: string, quote: string): string {
  const escaped = quote.replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;");
  return `<quoted_message>\n${escaped}\n</quoted_message>\n\n${text}`;
}

export function validPresentation(p: unknown, text: string, imageCount = 0): p is MessagePresentation {
  if (!p || typeof p !== "object") return false;
  const value = p as Partial<MessagePresentation>;
  if (typeof value.text !== "string" || !Array.isArray(value.attachments)) return false;
  const names = value.imageNames ?? [];
  if (!Array.isArray(names) || (value.imageNames !== undefined && names.length !== imageCount) ||
      (value.automationSource !== true && value.attachments.length + names.length < 1) || value.attachments.length + names.length > 8) return false;
  if (value.imageWorkspace !== undefined && (!Array.isArray(value.imageWorkspace) || value.imageWorkspace.length !== names.length ||
      !value.imageWorkspace.every(workspace => typeof workspace === "boolean"))) return false;
  const validName = (name: unknown): name is string => typeof name === "string" && !!name && !name.includes("\0") &&
    !name.split("/").some(part => !part || part === "." || part === "..");
  if (!names.every(validName)) return false;
  let expanded = value.text, bytes = 0;
  for (const item of value.attachments) {
    if (!item || !validName(item.name) || typeof item.content !== "string" ||
        (item.workspace !== undefined && typeof item.workspace !== "boolean")) return false;
    bytes += Buffer.byteLength(item.content);
    if (bytes > 2 * 1024 * 1024) return false;
    const basename = item.name.slice(item.name.lastIndexOf("/") + 1);
    const dot = basename.lastIndexOf(".");
    const extension = dot < 0 ? "" : basename.slice(dot + 1);
    expanded += `\n\n**附件：${item.name}**\n\n\`\`\`${extension}\n${item.content}\n\`\`\``;
  }
  return expanded === text;
}

export function quotedMessage(data: unknown, wire: string, imageCount = 0): QuotedMessage | undefined {
  if (!data || typeof data !== "object") return undefined;
  const { text, quote, presentation, retryEntryId, attempt, context } = data as Partial<QuotedMessage>;
  if (typeof text !== "string" || (quote !== undefined && typeof quote !== "string") || (!quote && !presentation && !retryEntryId && !attempt)) return undefined;
  if ((quote ? quotedPayload(text, quote) : text) !== wire) return undefined;
  if (presentation !== undefined && !validPresentation(presentation, text, imageCount)) return undefined;
  return { text, attempt, context, ...(typeof retryEntryId === "string" ? {retryEntryId} : {}), ...(quote ? { quote } : {}), ...(presentation ? { presentation } : {}) };
}
