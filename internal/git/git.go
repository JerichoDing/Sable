// Package git 提供 Git 仓库的只读查询与 worktree 管理（PP-07）。
//
// 决策 D-PP7a：shell out 到 git 二进制（不引 go-git）——读多写少、
// 输出解析面窄（--porcelain/-z 机器可读）、目标平台 darwin/arm64
// 必有 git。每命令 5s 超时防御（大仓库 status 慢时快速失败）。
//
// 所有 API 的 root 参数：仓库内任意目录（git -C 语义自动向上找
// .git）；IsRepo 显式向上查找。
package git

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const cmdTimeout = 5 * time.Second

// FileStatus 是 porcelain v1 一条记录。
type FileStatus struct {
	// Path 相对仓库根（重命名时是新路径）。
	Path string
	// X/Y 是 porcelain 两列：X=暂存区列，Y=工作区列；'?'=未跟踪。
	X, Y string
	// Staged = X 非 ' ' 且非 '?'（已暂存改动）。
	Staged bool
}

// run 执行 git 子命令（-C root），返回 stdout。
func run(root string, args ...string) (string, error) {
	return runEnv(root, os.Environ(), args...)
}

// runEnv 同 run 但显式 env（写操作带 author）。
func runEnv(root string, env []string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), cmdTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", root}, args...)...)
	cmd.Env = append(env,
		// 隔离全局配置（测试环境无 user.name 也能读；写操作由调用方
		// 测试自带 env）。
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
	)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

// Status 列工作区状态（git status --porcelain=v1 -z）。
func Status(root string) ([]FileStatus, error) {
	out, err := run(root, "status", "--porcelain=v1", "-z")
	if err != nil {
		return nil, err
	}
	return parsePorcelainZ(out), nil
}

// parsePorcelainZ 解析 NUL 分隔条目（重命名 XY new\0old 两段）。
func parsePorcelainZ(out string) []FileStatus {
	var res []FileStatus
	fields := strings.Split(out, "\x00")
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		if len(f) < 4 {
			continue
		}
		x := string(f[0])
		y := string(f[1])
		// 3 位是空格分隔。
		path := f[3:]
		// -z emits raw paths: surrounding quotes are literal filename bytes.
		// 重命名 "R  new" 的下一段是旧路径（跳过）。
		if x == "R" && i+1 < len(fields) {
			i++
		}
		res = append(res, FileStatus{
			Path:   path,
			X:      x,
			Y:      y,
			Staged: x != " " && x != "?",
		})
	}
	return res
}

// Diff 返回文件的未暂存 diff（git diff -- path）。
func Diff(root, path string) (string, error) {
	return run(root, "diff", "--", path)
}

// DiffStaged 返回文件的已暂存 diff（git diff --cached -- path）。
func DiffStaged(root, path string) (string, error) {
	return run(root, "diff", "--cached", "--", path)
}

// StatLine 摘要行："N files · +A −D"。
func StatLine(root string) (string, error) {
	out, err := run(root, "diff", "--numstat")
	if err != nil {
		return "", err
	}
	add, del, files := 0, 0, 0
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		files++
		if fields[0] != "-" {
			fmt.Sscanf(fields[0], "%d", &add)
		}
		if fields[1] != "-" {
			fmt.Sscanf(fields[1], "%d", &del)
		}
	}
	// 未跟踪文件也计入 files（+1 each）。
	st, err := Status(root)
	if err == nil {
		for _, f := range st {
			if f.X == "?" && f.Y == "?" {
				files++
			}
		}
	}
	return fmt.Sprintf("%d files · +%d −%d", files, add, del), nil
}

// Branch 当前分支名（detached → "HEAD detached"）。
func Branch(root string) (string, error) {
	out, err := run(root, "branch", "--show-current")
	if err != nil {
		return "", err
	}
	b := strings.TrimSpace(out)
	if b == "" {
		return "HEAD detached", nil
	}
	return b, nil
}

// IsRepo 判断目录是否在 git 仓库内（向上查找 .git；含 worktree 的
// .git 文件）。
func IsRepo(root string) bool {
	dir, err := filepath.Abs(root)
	if err != nil {
		return false
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}
