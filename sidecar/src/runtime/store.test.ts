// store 模块测试：cwd 编码、sessionDirFor 路径形状、openSessionManager
// 三分支（恢复命中 / 找不到以该 id 新建 / 全新建）。三分支用临时目录
// + 真实 SessionManager 驱动（SDK 支持 create/list/open）。
import { afterEach, describe, expect, it } from "bun:test";
import { mkdir, mkdtemp, readFile, rename, rm, symlink } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { SessionManager } from "@earendil-works/pi-coding-agent";
import { encodeCwd, openSessionManager, sessionDirFor } from "./store";

describe("encodeCwd", () => {
  it("Unix 绝对路径：去头斜杠、分隔符转短横线、首尾包 --", () => {
    expect(encodeCwd("/Users/foo/bar")).toBe("--Users-foo-bar--");
  });

  it("多级与含冒号路径：斜杠与冒号都转短横线", () => {
    expect(encodeCwd("/a/b:c")).toBe("--a-b-c--");
  });

  it("Windows 路径：盘符冒号与反斜杠各自转短横线（相邻保留）", () => {
    // C:\Users\foo 中 `:` 与 `\` 相邻替换为 `--`，与旧实现逐字一致。
    expect(encodeCwd("C:\\Users\\foo")).toBe("--C--Users-foo--");
  });

  it("根路径：仅去掉一个头斜杠", () => {
    expect(encodeCwd("/")).toBe("----"); // 去头斜杠后为空串
  });
});

describe("sessionDirFor", () => {
  it("落在 <root>/sessions/<encoded> 下（root 注入隔离真实 home）", () => {
    const root = join(tmpdir(), "fake-root");
    expect(sessionDirFor("/Users/foo/bar", root)).toBe(
      join(root, "sessions", "--Users-foo-bar--"),
    );
  });

  it("cwd 含特殊字符时目录名仍是合法文件名（无 / :）", () => {
    const dir = sessionDirFor("/proj/a:b", "/root");
    const name = dir.split("/").pop()!;
    expect(name).not.toMatch(/[/\\:]/);
    expect(name).toBe("--proj-a-b--");
  });
});

describe("openSessionManager", () => {
  let root: string;

  // 每个用例独立临时目录，结束时清理。
  afterEach(async () => {
    if (root) await rm(root, { recursive: true, force: true }).catch(() => {});
  });

  it("分支一：目录中存在该 id 的会话文件 → open 恢复", async () => {
    root = await mkdtemp(join(tmpdir(), "sc2-store-"));
    const cwd = join(root, "proj");
    // A completed turn is persisted under either SDK's first-flush policy.
    const seed = SessionManager.create(cwd, sessionDirFor(cwd, root), {
      id: "sess-restore-1",
    });
    seed.appendMessage({
      role: "user",
      content: "hello",
      timestamp: 1730000000000,
    } as never);
    seed.appendMessage({
      role: "assistant",
      content: [{ type: "text", text: "hi" }],
      timestamp: 1730000000001,
    } as never);
    const [manager, restored] = await openSessionManager(
      { projectRoot: cwd, sessionId: "sess-restore-1" },
      root,
    );
    expect(restored).toBe(true);
    expect(manager.getSessionId()).toBe("sess-restore-1");
    // 恢复的会话能读回历史 entry（确认真的 open 了落盘文件）。
    const messages = manager
      .getEntries()
      .filter((e) => e.type === "message");
    expect(messages.length).toBeGreaterThan(0);
  });

  it("opens only the matching cwd header when personal projects share both default directory and session ID", async () => {
    root = await mkdtemp(join(tmpdir(), "sc2-store-"));
    const previous = process.env.PI_CODING_AGENT_DIR;
    process.env.PI_CODING_AGENT_DIR = root; // production launcher layout, not an SDK custom dir
    try {
      const a = join(root, "a-b"), b = join(root, "a", "b"), sessionId = "shared-id";
      const dir = sessionDirFor(a, root);
      expect(sessionDirFor(b, root)).toBe(dir);
      const one = SessionManager.create(a, dir, { id: sessionId });
      const idA = one.appendMessage({ role: "user", content: "only A", timestamp: 1 });
      // Use a distinct old filename without relying on create()'s millisecond clock.
      const file = join(dir, "old.jsonl");
      await rename(one.getSessionFile()!, file);
      const bytes = await readFile(file);
      const [two, found] = await openSessionManager({ projectRoot: b, sessionId }, root);
      expect(found).toBe(false);
      expect(two.getEntries()).toHaveLength(0);
      const idB = two.appendMessage({ role: "user", content: "only B", timestamp: 2 });
      for (const [projectRoot, id, text] of [[a, idA, "only A"], [b, idB, "only B"]]) {
        const [sm, restored] = await openSessionManager({ projectRoot, sessionId }, root);
        expect(restored).toBe(true);
        expect(sm.getHeader()?.cwd).toBe(projectRoot);
        expect(sm.getEntries()).toMatchObject([{ id, message: { content: text } }]);
      }
      expect(await readFile(file)).toEqual(bytes);
    } finally {
      if (previous === undefined) delete process.env.PI_CODING_AGENT_DIR;
      else process.env.PI_CODING_AGENT_DIR = previous;
    }
  });

  it("does not resume a linked transcript for writing", async () => {
    root = await mkdtemp(join(tmpdir(), "sc2-store-"));
    const cwd = join(root, "project"), dir = sessionDirFor(cwd, root);
    const seed = SessionManager.create(cwd, join(root, "source"));
    seed.appendMessage({ role: "user", content: "frozen fixture", timestamp: 1 });
    const file = seed.getSessionFile()!, before = await readFile(file);
    await mkdir(dir, { recursive: true });
    await symlink(file, join(dir, "linked.jsonl"), "file");
    await expect(openSessionManager({ projectRoot: cwd, sessionId: seed.getSessionId() }, root)).rejects.toThrow("invalid session history file");
    expect(await readFile(file)).toEqual(before);
  });

  it("分支二：带 id 但目录中没有 → 以该 id 新建（restored=false）", async () => {
    root = await mkdtemp(join(tmpdir(), "sc2-store-"));
    const cwd = join(root, "proj");
    const [manager, restored] = await openSessionManager(
      { projectRoot: cwd, sessionId: "sess-missing-1" },
      root,
    );
    expect(restored).toBe(false);
    expect(manager.getSessionId()).toBe("sess-missing-1");
  });

  it("分支三：不带 id → 全新 id 新建（restored=false）", async () => {
    root = await mkdtemp(join(tmpdir(), "sc2-store-"));
    const cwd = join(root, "proj");
    const [manager, restored] = await openSessionManager(
      { projectRoot: cwd },
      root,
    );
    expect(restored).toBe(false);
    expect(manager.getSessionId()).toBeTruthy();
    expect(manager.getSessionId()).not.toBe("sess-missing-1");
  });

  it("同名 id 恢复时优先命中最早的落盘文件而非误建新会话", async () => {
    root = await mkdtemp(join(tmpdir(), "sc2-store-"));
    const cwd = join(root, "proj");
    const seed = SessionManager.create(cwd, sessionDirFor(cwd, root), {
      id: "sess-restore-2",
    });
    seed.appendMessage({
      role: "user",
      content: "persisted",
      timestamp: 1730000000001,
    } as never);
    seed.appendMessage({
      role: "assistant",
      content: [{ type: "text", text: "replied" }],
      timestamp: 1730000000002,
    } as never);
    // 目录里已有文件的情况下再次请求同一 id：必须走 open 而非 create，
    // 否则会出现同 id 双文件（list 命中不确定）。
    const [again, restored] = await openSessionManager(
      { projectRoot: cwd, sessionId: "sess-restore-2" },
      root,
    );
    expect(restored).toBe(true);
    expect(
      again.getEntries().filter((e) => e.type === "message").length,
    ).toBeGreaterThan(0);
  });
});
