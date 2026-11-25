import { parseSessionEntries, SessionManager, type FileEntry, type SessionInfo } from "@earendil-works/pi-coding-agent";
import { constants } from "node:fs";
import { open } from "node:fs/promises";
import { createInterface } from "node:readline";

// SessionManager.open is a writable resume in Pi 1.6: e.g. it repairs a missing
// final LF. History, side questions and run receipts must not modify the evidence
// they read. Use Pi's parser and in-memory migration/projection, not a second codec.
export async function readSessionSnapshot(info: Pick<SessionInfo, "path" | "id" | "cwd">): Promise<SessionManager> {
  const file = await open(info.path, constants.O_RDONLY | (constants.O_NOFOLLOW ?? 0));
  const entries: FileEntry[] = [];
  try {
    const before = await file.stat();
    if (!before.isFile()) throw new Error("invalid session history file");
    const input = file.createReadStream({ encoding: "utf8", autoClose: false });
    try {
      for await (const line of createInterface({ input, crlfDelay: Infinity })) {
        entries.push(...parseSessionEntries(line));
      }
      const after = await file.stat();
      if (before.size !== after.size || before.mtimeMs !== after.mtimeMs) throw new Error("session history changed");
    } finally { input.destroy(); }
  } finally { await file.close(); }
  const header = entries[0];
  if (header?.type !== "session" || header.id !== info.id || header.cwd !== info.cwd) throw new Error("session history changed");
  return SessionManager.inMemory(info.cwd, undefined, entries);
}
