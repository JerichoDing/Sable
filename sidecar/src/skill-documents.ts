// Skill file editing belongs to the sidecar resource layer. The Pi loader remains
// authoritative for execution; this module never interprets skill instructions.
import { getAgentDir } from "@earendil-works/pi-coding-agent";
import { createHash, randomUUID } from "node:crypto";
import { lstat, mkdir, readFile, rename, rm, rmdir, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { isMap, parseDocument } from "yaml";
import type { SaveSkillRequest, SkillDocument, SkillDocumentRequest, SkillInfo } from "./protocol";
import { isCoreSkill } from "./skills/core-skill-policy";
import { resolveDefaultSkillsDir } from "./skills/default-skills";

const maxBytes = 1024 * 1024;
const writes = new Map<string, Promise<unknown>>();
export function skillRoot(scope: "global" | "project" | "default", projectRoot: string): string {
  if (scope === "default") return resolveDefaultSkillsDir();
  if (!projectRoot || typeof projectRoot !== "string") throw new Error("请选择项目目录");
  if (scope !== "global" && scope !== "project") throw new Error("无效的技能范围");
  return scope === "global" ? join(getAgentDir(), "skills") : join(projectRoot, ".pi", "skills");
}
export function isSafeSkillID(id: string): boolean {
  return typeof id === "string" && /^[a-z0-9][a-z0-9._-]{0,79}$/i.test(id) && id !== "." && id !== "..";
}
export function skillID(name: string): string {
  if (/[\\/]/.test(name)) throw new Error("技能名字不能包含路径分隔符");
  const id = name.trim().toLowerCase().replace(/[^a-z0-9._-]+/g, "-").replace(/^-+|-+$/g, "");
  if (!isSafeSkillID(id)) throw new Error("技能名字需包含英文字母或数字，且不超过 80 个字符");
  return id;
}
export function withSkillWrite<T>(dir: string, action: () => Promise<T>): Promise<T> {
  const previous = writes.get(dir) ?? Promise.resolve();
  const next = previous.catch(() => {}).then(action);
  writes.set(dir, next);
  void next.finally(() => { if (writes.get(dir) === next) writes.delete(dir); }).catch(() => {});
  return next;
}
export function parseSkill(raw: string) {
  const normalized = raw.replace(/^\uFEFF/, "").replace(/\r\n?/g, "\n");
  const match = /^---\n([\s\S]*?)\n---(?:\n|$)/.exec(normalized);
  if (normalized.startsWith("---\n") && !match) throw new Error("技能 YAML 头部缺少结束分隔符");
  const document = parseDocument(match?.[1] ?? "{}");
  if (document.errors.length || !isMap(document.contents)) throw new Error("技能 YAML 头部格式无效");
  if (!match) document.contents.flow = false;
  const value = (key: string) => {
    const v = document.get(key);
    if (v !== undefined && typeof v !== "string") throw new Error(`技能 ${key} 必须是文本`);
    return v as string | undefined;
  };
  return { document, body: match ? normalized.slice(match[0].length) : normalized, name: value("name"), description: value("description") };
}
function revision(raw: string, path: string): string {
  return createHash("sha256").update(path).update("\0").update(raw).digest("hex");
}
async function checkedFile(path: string): Promise<boolean> {
  const info = await lstat(path).catch((err) => { if (err.code === "ENOENT") return null; throw err; });
  if (!info) return false;
  if (!info.isFile() || info.isSymbolicLink()) throw new Error("技能文件必须是普通文件");
  if (info.size > maxBytes) throw new Error("技能文件超过 1 MiB，无法在设置中编辑");
  return true;
}
export async function readSkillDocument(p: SkillDocumentRequest): Promise<SkillDocument> {
  if (!isSafeSkillID(p.id)) throw new Error("无效的技能标识");
  const dir = join(skillRoot(p.scope, p.projectRoot), p.id);
  const info = await lstat(dir);
  if (!info.isDirectory() || info.isSymbolicLink()) throw new Error("技能目录不能是符号链接");
  const active = join(dir, "SKILL.md"), disabled = join(dir, "SKILL.md.disabled");
  const hasActive = await checkedFile(active), hasDisabled = await checkedFile(disabled);
  if (hasActive && hasDisabled) throw new Error("存在两份技能文件，请先处理 SKILL.md 与禁用副本的冲突");
  if (!hasActive && !hasDisabled) throw new Error("技能文件不存在，请刷新列表");
  const path = hasActive ? active : disabled;
  const raw = await readFile(path, "utf8");
  if (Buffer.byteLength(raw) > maxBytes) throw new Error("技能文件超过 1 MiB");
  const parsed = parseSkill(raw);
  return {
    skill: {
      id: p.id,
      name: parsed.name ?? p.id,
      description: parsed.description ?? "",
      source: p.scope,
      path,
      enabled: hasActive,
      ...(p.scope === "default" ? { isDefault: true } : {}),
      ...(isCoreSkill(p.id) ? { isCore: true } : {}),
    },
    content: parsed.body,
    revision: revision(raw, path),
  };
}
export async function saveSkillDocument(p: SaveSkillRequest): Promise<SkillDocument> {
  if ((p.scope as string) === "default") throw new Error("内置默认技能只读，无法修改");
  if (typeof p.name !== "string" || !p.name.trim()) throw new Error("请输入技能名字");
  if (typeof p.description !== "string" || !p.description.trim()) throw new Error("请输入用途说明，否则 Agent 无法加载技能");
  if (typeof p.content !== "string" || !p.content.trim()) throw new Error("请输入技能说明");
  const root = skillRoot(p.scope, p.projectRoot);
  const id = p.id || skillID(p.name);
  if (!isSafeSkillID(id)) throw new Error("无效的技能标识");
  const dir = join(root, id);
  return withSkillWrite(dir, async () => {
    let original: SkillDocument | undefined;
    if (p.id) {
      original = await readSkillDocument(p);
      if (!p.revision || original.revision !== p.revision) throw new Error("技能已被修改，请重新打开后再保存；当前草稿已保留");
    }
    const path = original?.skill.path ?? join(dir, "SKILL.md");
    const raw = original ? await readFile(path, "utf8") : "";
    if (original && revision(raw, path) !== p.revision) throw new Error("技能已被修改，请重新打开后再保存");
    const parsed = parseSkill(raw);
    parsed.document.set("name", p.name.trim());
    parsed.document.set("description", p.description);
    const output = `---\n${parsed.document.toString()}---\n${p.content}`;
    if (Buffer.byteLength(output) > maxBytes) throw new Error("技能文件超过 1 MiB");
    if (!original) {
      await mkdir(root, { recursive: true });
      await mkdir(dir).catch((err) => { if (err.code === "EEXIST") throw new Error(`技能已存在：${id}`); throw err; });
      const temporary = join(dir, `.SKILL.${randomUUID()}.tmp`);
      try {
        await writeFile(temporary, output, { encoding: "utf8", flag: "wx", mode: 0o600 });
        await rename(temporary, path);
      } finally {
        await rm(temporary, { force: true });
        // Only an empty directory created by this request may be removed.
        await rmdir(dir).catch(() => {});
      }
    } else {
      const temporary = join(dir, `.SKILL.${randomUUID()}.tmp`);
      try {
        const mode = (await lstat(path)).mode & 0o777;
        await writeFile(temporary, output, { encoding: "utf8", flag: "wx", mode });
        const current = await readSkillDocument(p);
        if (current.revision !== p.revision) throw new Error("技能已被修改，请重新打开后再保存");
        await rename(temporary, path);
      } finally { await rm(temporary, { force: true }); }
    }
    return readSkillDocument({ projectRoot: p.projectRoot, scope: p.scope, id });
  });
}
export async function setSkillDocumentEnabled(p: SkillDocumentRequest & { enabled: boolean }): Promise<{ skill: SkillInfo }> {
  if ((p.scope as string) === "default") throw new Error("内置默认技能只读，无法修改");
  if (!isSafeSkillID(p.id)) throw new Error("无效的技能标识");
  if (typeof p.enabled !== "boolean") throw new Error("无效的技能启用状态");
  const dir = join(skillRoot(p.scope, p.projectRoot), p.id);
  return withSkillWrite(dir, async () => {
    const current = await readSkillDocument(p);
    if (current.skill.enabled !== p.enabled) await rename(current.skill.path, join(dir, p.enabled ? "SKILL.md" : "SKILL.md.disabled"));
    return { skill: (await readSkillDocument(p)).skill };
  });
}
