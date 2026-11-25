// Workspace resource watcher for `mcp.json`, `skills/`, and `skills-inactive/`.
// Debounces burst filesystem notifications (default 300ms) and emits structured
// `resources-changed` events with `{ kind, origin }`. Guarantees clean handle teardown on `close()`.
import { existsSync, watch, type FSWatcher } from "node:fs";
import { basename, dirname, resolve } from "node:path";

export type ResourceChangeKind = "mcp" | "skills";
export type ResourceChangeOrigin = "watcher" | "rpc";

export interface ResourceChangedNotification {
  type: "resources-changed";
  kind: ResourceChangeKind;
  origin: ResourceChangeOrigin;
  projectRoot?: string;
  resourceScope?: "global" | "project";
  resourceName?: string;
  paths?: string[];
}

export interface WorkspaceWatcherOptions {
  /** Absolute path to `mcp.json` (watched via parent dir to catch atomic renames). */
  mcpConfigPath?: string;
  /** Absolute path to active `skills/` directory. */
  skillsDir?: string;
  /** Absolute path to `skills-inactive/` directory. */
  inactiveSkillsDir?: string;
  /** Optional metadata included in emitted events. */
  projectRoot?: string;
  resourceScope?: "global" | "project";
  /** Debounce window in milliseconds (default 300). */
  debounceMs?: number;
  /** Listener invoked on debounced resource changes. */
  onChange: (event: ResourceChangedNotification) => void;
  /** Optional error callback (defaults to silently ignoring transient watch errors). */
  onError?: (error: Error) => void;
}

const DEFAULT_DEBOUNCE_MS = 300;

function isIgnoredTempFile(filename: string | null | undefined): boolean {
  if (!filename) return false;
  const base = basename(filename);
  return (
    base.endsWith(".tmp") ||
    base.startsWith(".stage-") ||
    base.startsWith(".import-") ||
    base.startsWith(".backup-") ||
    base.startsWith(".SKILL.") ||
    base === ".DS_Store"
  );
}

export class WorkspaceResourceWatcher {
  private readonly watchers = new Set<FSWatcher>();
  private readonly timers = new Map<ResourceChangeKind, ReturnType<typeof setTimeout>>();
  private readonly pendingPaths = new Map<ResourceChangeKind, Set<string>>();
  private readonly debounceMs: number;
  private closed = false;

  constructor(private readonly options: WorkspaceWatcherOptions) {
    this.debounceMs = Math.max(0, options.debounceMs ?? DEFAULT_DEBOUNCE_MS);
    this.start();
  }

  /** Number of active native FSWatcher handles currently held. */
  get activeWatcherCount(): number {
    return this.watchers.size;
  }

  get isClosed(): boolean {
    return this.closed;
  }

  private start(): void {
    const watchedParentDirs = new Map<string, Set<string>>();

    const watchParentForFile = (filePath: string, kind: ResourceChangeKind) => {
      const abs = resolve(filePath);
      const dir = dirname(abs);
      const name = basename(abs);
      if (!existsSync(dir)) return;

      let targets = watchedParentDirs.get(dir);
      if (!targets) {
        targets = new Set<string>();
        watchedParentDirs.set(dir, targets);
        this.attachWatcher(dir, false, (filename) => {
          if (!filename) {
            this.scheduleEmit(kind, name);
            return;
          }
          const base = basename(filename);
          if (isIgnoredTempFile(base)) return;
          if (targets!.has(base)) {
            this.scheduleEmit(kind, base);
          }
        });
      }
      targets.add(name);
    };

    if (this.options.mcpConfigPath) {
      watchParentForFile(this.options.mcpConfigPath, "mcp");
    }

    const watchSkillDir = (dirPath?: string) => {
      if (!dirPath) return;
      const abs = resolve(dirPath);
      if (existsSync(abs)) {
        this.attachWatcher(abs, true, (filename) => {
          if (isIgnoredTempFile(filename)) return;
          this.scheduleEmit("skills", filename ?? basename(abs));
        });
      } else {
        // Watch parent directory so creating `skills/` or `skills-inactive/` later still notifies.
        watchParentForFile(abs, "skills");
      }
    };

    watchSkillDir(this.options.skillsDir);
    watchSkillDir(this.options.inactiveSkillsDir);
  }

  private attachWatcher(
    targetDir: string,
    recursive: boolean,
    onEvent: (filename: string | null) => void,
  ): void {
    if (this.closed) return;
    let watcher: FSWatcher;
    try {
      watcher = watch(targetDir, { recursive, persistent: false }, (_eventType, filename) => {
        if (this.closed) return;
        onEvent(typeof filename === "string" ? filename : filename ? String(filename) : null);
      });
    } catch {
      // Fallback to non-recursive watch if recursive is unsupported on this OS/filesystem.
      if (!recursive) return;
      try {
        watcher = watch(targetDir, { recursive: false, persistent: false }, (_eventType, filename) => {
          if (this.closed) return;
          onEvent(typeof filename === "string" ? filename : filename ? String(filename) : null);
        });
      } catch (err) {
        this.options.onError?.(err instanceof Error ? err : new Error(String(err)));
        return;
      }
    }

    watcher.on("error", (err) => {
      if (!this.closed) {
        this.options.onError?.(err instanceof Error ? err : new Error(String(err)));
      }
    });

    this.watchers.add(watcher);
  }

  private scheduleEmit(kind: ResourceChangeKind, changedPath: string): void {
    if (this.closed) return;
    let bucket = this.pendingPaths.get(kind);
    if (!bucket) {
      bucket = new Set<string>();
      this.pendingPaths.set(kind, bucket);
    }
    bucket.add(changedPath);

    const existing = this.timers.get(kind);
    if (existing) clearTimeout(existing);

    const timer = setTimeout(() => {
      this.timers.delete(kind);
      const paths = [...(this.pendingPaths.get(kind) ?? [])].sort();
      this.pendingPaths.delete(kind);
      if (this.closed) return;
      this.options.onChange({
        type: "resources-changed",
        kind,
        origin: "watcher",
        ...(this.options.projectRoot ? { projectRoot: this.options.projectRoot } : {}),
        ...(this.options.resourceScope ? { resourceScope: this.options.resourceScope } : {}),
        ...(paths.length > 0 ? { paths } : {}),
      });
    }, this.debounceMs);

    if (typeof timer === "object" && "unref" in timer) {
      timer.unref();
    }
    this.timers.set(kind, timer);
  }

  /** Close all FSWatcher handles and clear all pending debounce timers without leaks. */
  close(): void {
    if (this.closed) return;
    this.closed = true;
    for (const timer of this.timers.values()) {
      clearTimeout(timer);
    }
    this.timers.clear();
    this.pendingPaths.clear();
    for (const watcher of this.watchers) {
      try {
        watcher.close();
      } catch {
        // ignore already closed
      }
    }
    this.watchers.clear();
  }
}
