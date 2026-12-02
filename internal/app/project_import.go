package app

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"sable/internal/theme"
)

type repositoryForm struct {
	name, remote, parent, branch string
	cancel                       context.CancelFunc
}

func repositoryURL(value string) error {
	u, err := url.Parse(value)
	if err != nil || u.Host == "" || u.Path == "" || (u.Scheme != "https" && u.Scheme != "ssh") || u.RawQuery != "" || u.Fragment != "" || (u.Scheme == "https" && u.User != nil) {
		return errors.New("请输入 HTTPS 或 SSH 仓库地址，使用本机 Git 凭据")
	}
	if u.User != nil {
		if _, set := u.User.Password(); set {
			return errors.New("仓库地址不能包含密码")
		}
	}
	return nil
}

// Clone into a private staging directory. The final destination is claimed by
// an exclusive rename only after Git exits successfully. A cancelled import has no project row.
func cloneProject(ctx context.Context, repo repositoryForm) (string, error) {
	if err := repositoryURL(repo.remote); err != nil {
		return "", err
	}
	if err := os.MkdirAll(repo.parent, 0700); err != nil {
		return "", err
	}
	temp, err := os.MkdirTemp(repo.parent, ".sable-import-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(temp)
	args := []string{"-c", "protocol.allow=never", "-c", "protocol.https.allow=always", "-c", "protocol.ssh.allow=always", "clone", "--no-recurse-submodules"}
	if repo.branch != "" {
		args = append(args, "--branch", repo.branch)
	}
	args = append(args, "--", repo.remote, temp)
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.WaitDelay = time.Second
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_SSH_COMMAND=ssh -o BatchMode=yes")
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		msg := strings.ToLower(string(output))
		switch {
		case errors.Is(err, exec.ErrNotFound):
			return "", errors.New("未找到 Git，请安装 Git 后重试")
		case strings.Contains(msg, "authentication") || strings.Contains(msg, "permission denied") || strings.Contains(msg, "username"):
			return "", errors.New("仓库访问未获授权，请配置本机 Git 凭据后重试")
		case strings.Contains(msg, "branch") && strings.Contains(msg, "not found"):
			return "", errors.New("未找到指定分支，请检查分支名")
		default:
			return "", errors.New("无法导入仓库，请检查地址、网络及读取权限")
		}
	}
	target := filepath.Join(repo.parent, strings.TrimSpace(repo.name))
	if err := publishProjectCheckout(temp, target); err != nil {
		return "", fmt.Errorf("无法创建目标目录：%w", err)
	}
	return target, nil
}

func (a *App) checkRepoForm(f *projectCreateForm) {
	r := &f.repo
	check := projectCreateForm{name: r.name, base: r.parent}
	a.checkProjectForm(&check)
	f.problem, f.bound = check.problem, check.bound
	if f.problem != "" {
		return
	}
	if !filepath.IsAbs(r.parent) {
		f.problem = "目标父目录须为绝对路径"
		return
	}
	if err := repositoryURL(r.remote); err != nil {
		f.problem = err.Error()
	}
}

func (a *App) repositoryFields(c *ui.Context, f *projectCreateForm) {
	for _, field := range []struct {
		title string
		value *string
	}{{"仓库地址", &f.repo.remote}, {"导入项目名称", &f.repo.name}, {"目标父目录", &f.repo.parent}, {"分支（可选）", &f.repo.branch}} {
		ui.Text(c, field.title).FontSize(theme.FontCaption).TextColor(a.pal.Muted)
		input := ui.TextInput(c.Key(field.title), field.value).FillWidth().Label("填写" + field.title).Disabled(f.busy)
		protectIMEEscape(input)
		if f.focus {
			input.Focus()
			f.focus = false
		}
		if input.Submitted() && !input.Composing() && !f.busy && !f.confirm {
			a.importProject(f)
		}
		if input.Changed() {
			f.notice = ""
			a.checkRepoForm(f)
		}
	}
	if f.busy {
		ui.Text(c, "正在导入 Git 仓库…").TextColor(a.pal.Muted)
		if a.settingsAction(c, "cancel-import", "取消导入", settingsNeutral, false).Clicked() && f.repo.cancel != nil {
			f.repo.cancel()
		}
	}
}

func (a *App) importProject(f *projectCreateForm) {
	if f.busy {
		return
	}
	a.checkRepoForm(f)
	if f.problem != "" {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	f.repo.cancel = cancel
	f.busy = true
	repo := f.repo
	a.launchWorkspaceIO(func() func() {
		target, err := cloneProject(ctx, repo)
		return func() {
			cancelled := ctx.Err() != nil
			cancel()
			f.repo.cancel = nil
			f.busy = false
			if cancelled && target != "" {
				// This is an already finished working copy. Leave the user's files in place.
				f.notice = "导入已结束，未添加项目。工作副本位于 " + target
				return
			}
			if errors.Is(err, context.Canceled) {
				f.notice = "导入已取消"
				return
			}
			if err != nil {
				f.notice = err.Error()
				return
			}
			imported := &projectCreateForm{source: f, owner: f.owner, name: repo.name, dirs: []string{target}, base: repo.parent}
			a.projectCreate = imported
			a.saveProjectForm(imported)
			if a.projectCreate == imported && !imported.busy {
				f.notice = "工作副本已保存在 " + target + "。" + imported.notice + imported.problem
				a.projectCreate = f
			}
		}
	})
}
