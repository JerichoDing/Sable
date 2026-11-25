// worktree 管理（PP-07 Task 2）：list/add/remove 薄封装。
// porcelain -z 解析：NUL 分隔字段，保留路径中的换行及回车。
package git

import (
	"os"
	"strings"
)

// Worktree 是一条 worktree 记录。
type Worktree struct {
	// Path 绝对路径（git 输出原样）。
	Path string
	// HEAD 提交 id（短）。
	HEAD string
	// Branch 检出分支名（detached 为空）。
	Branch string
	// Bare 裸仓库标记。
	Bare bool
}

// WorktreeList 列全部 worktree（含主仓）。
func WorktreeList(root string) ([]Worktree, error) {
	out, err := run(root, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, err
	}
	var res []Worktree
	var cur *Worktree
	for _, line := range strings.Split(out, "\x00") {
		switch {
		case strings.HasPrefix(line, "worktree "):
			if cur != nil {
				res = append(res, *cur)
			}
			cur = &Worktree{Path: strings.TrimPrefix(line, "worktree ")}
		case cur == nil:
			continue
		case strings.HasPrefix(line, "HEAD "):
			cur.HEAD = strings.TrimPrefix(line, "HEAD ")
		case strings.HasPrefix(line, "branch "):
			// refs/heads/main → main。
			ref := strings.TrimPrefix(line, "branch ")
			cur.Branch = strings.TrimPrefix(ref, "refs/heads/")
		case line == "bare":
			cur.Bare = true
		case line == "detached":
			cur.Branch = ""
		}
	}
	if cur != nil {
		res = append(res, *cur)
	}
	return res, nil
}

// WorktreeAdd 新建 worktree（新分支 branch）。
func WorktreeAdd(root, path, branch string) error {
	_, err := runWrite(root, "worktree", "add", "-b", branch, path)
	return err
}

// WorktreeAddDetached 新建 detached worktree（不建分支）。
func WorktreeAddDetached(root, path string) error {
	_, err := runWrite(root, "worktree", "add", "--detach", path)
	return err
}

// WorktreeRemove 删除 worktree（force=true 容忍未跟踪/修改文件）。
func WorktreeRemove(root, path string, force bool) error {
	args := []string{"worktree", "remove"}
	if force {
		args = append(args, "--force")
	}
	args = append(args, path)
	_, err := runWrite(root, args...)
	return err
}

// runWrite 与 run 相同但带 author env（worktree add 建分支引用需要）。
func runWrite(root string, args ...string) (string, error) {
	return runEnv(root, append(os.Environ(),
		"GIT_AUTHOR_NAME=pilot", "GIT_AUTHOR_EMAIL=pilot@local",
		"GIT_COMMITTER_NAME=pilot", "GIT_COMMITTER_EMAIL=pilot@local",
	), args...)
}
