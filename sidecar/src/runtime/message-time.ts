// Never substitute replay/transport time for an absent historical date.
export function messageTime(timestamp: unknown, entryTime?: string): {messageTs?: number} {
  const value=typeof timestamp==="number" ? timestamp : entryTime ? Date.parse(entryTime) : NaN;
  return Number.isSafeInteger(value) && value>0 ? {messageTs:value} : {};
}
