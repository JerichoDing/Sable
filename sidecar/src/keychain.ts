import { createHash } from "node:crypto";
import { chmod, mkdir, readFile, rm, writeFile } from "node:fs/promises";
import { join, isAbsolute } from "node:path";

export interface SecretStore {
  setSecret(name: string, value: string): Promise<void>;
  getSecret(name: string): Promise<string | null>;
  deleteSecret(name: string): Promise<void>;
}

function secretFileName(name: string): string {
  return `${createHash("sha256").update(name, "utf8").digest("hex")}.secret`;
}

function isMissingFile(error: unknown): boolean {
  return typeof error === "object" && error !== null && "code" in error && error.code === "ENOENT";
}

export function createSecretStore(options: {secretDir?: string; native?: typeof Bun.secrets} = {}): SecretStore {
  const configuredDir = options.secretDir ?? process.env.PILOT_MCP_SECRET_DIR;
  if (!configuredDir) {
    const native = options.native ?? Bun.secrets;
    const key = (name: string) => ({service: "pilot-mcp/"+name, name: "oauth"});
    return {
      getSecret: name => native.get(key(name)),
      setSecret: (name,value) => native.set({...key(name), value}),
      deleteSecret: async name => { await native.delete(key(name)); },
    };
  }
  const fallbackDir: string = configuredDir;
  if (!isAbsolute(fallbackDir)) throw new Error("secret directory must be absolute");
  const fallbackPath = (name: string): string => join(fallbackDir, secretFileName(name));

  async function ensureFallbackDir(): Promise<void> {
    await mkdir(fallbackDir, { recursive: true, mode: 0o700 });
    // mkdir 的 mode 对已存在目录无效；尽力修正权限，Windows 等平台失败时不阻断功能。
    try {
      await chmod(fallbackDir, 0o700);
    } catch {
      // 文件系统不支持 POSIX 权限时忽略。
    }
  }

  async function writeFallback(name: string, value: string): Promise<void> {
    await ensureFallbackDir();
    const path = fallbackPath(name);
    await writeFile(path, value, { encoding: "utf8", mode: 0o600 });
    try {
      await chmod(path, 0o600);
    } catch {
      // 文件系统不支持 POSIX 权限时忽略。
    }
  }

  async function readFallback(name: string): Promise<string | null> {
    try {
      return await readFile(fallbackPath(name), "utf8");
    } catch (error) {
      if (isMissingFile(error)) return null;
      throw error;
    }
  }

  async function deleteFallback(name: string): Promise<void> {
    await rm(fallbackPath(name), { force: true });
  }

  return {setSecret:writeFallback,getSecret:readFallback,deleteSecret:deleteFallback};
}

export async function setSecret(name: string, value: string): Promise<void> {
  return createSecretStore().setSecret(name, value);
}

export async function getSecret(name: string): Promise<string | null> {
  return createSecretStore().getSecret(name);
}

export async function deleteSecret(name: string): Promise<void> {
  return createSecretStore().deleteSecret(name);
}
