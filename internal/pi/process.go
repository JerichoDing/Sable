// Package pi 的子进程管理：定位并启动 bun 编译的 sidecar 二进制，
// 解析其 stdout 的 READY 行取得 WebSocket 端口。
package pi

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"sable/internal/appenv"
)

// readyLine 是 sidecar 启动后写到 stdout 的第一行（见 sidecar/src/main.ts）。
type readyLine struct {
	Event          string `json:"event"` // 固定 "ready"
	Port           int    `json:"port"`
	Pid            int    `json:"pid"`
	SidecarVersion string `json:"sidecarVersion"`
	PiSdkVersion   string `json:"piSdkVersion"`
}

// sidecarBinPath 按 MYGO_PI_SIDECAR 环境变量 → app 资源目录
// （mygo build 把 mygo.config.ts resources 打进 Resources/）→ 可执行文件
// 旁 → 开发仓相对路径的顺序定位 sidecar 二进制。
func sidecarBinPath() (string, error) {
	if p := os.Getenv("MYGO_PI_SIDECAR"); p != "" {
		return p, nil
	}
	name := "pi-sidecar"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if dir, err := mygo.App.Path(mygo.PathResources); err == nil {
		p := filepath.Join(dir, name)
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	if exe, err := os.Executable(); err == nil {
		p := filepath.Join(filepath.Dir(exe), name)
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	// 开发态：仓库根下的 sidecar/dist/pi-sidecar。
	// 兼容 cwd 在仓库根与仓库内任意子目录两种跑法。
	for dir, err := os.Getwd(); err == nil; {
		p := filepath.Join(dir, "sidecar", "dist", name)
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", fmt.Errorf("pi: sidecar binary not found (set MYGO_PI_SIDECAR or build sidecar/dist/%s)", name)
}

// startSidecar 启动 sidecar 子进程并等待 READY 行，返回进程与端口。
// 进程生命周期由调用方经 Close() 管理：这里不受外部 ctx 影响，
// 启动超时内部兜底；启动阶段仍接受 ctx 取消，stderr 转发到本进程日志。
func startSidecar(ctx context.Context) (*exec.Cmd, int, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, "", err
	}
	bin, err := sidecarBinPath()
	if err != nil {
		return nil, 0, "", err
	}
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return nil, 0, "", err
	}
	token := hex.EncodeToString(secret[:])
	cmd := exec.Command(bin)
	for _, value := range os.Environ() {
		if !strings.HasPrefix(value, "MYGO_PI_AUTH_TOKEN=") {
			cmd.Env = append(cmd.Env, value)
		}
	}
	cmd.Env = append(cmd.Env, "MYGO_PI_AUTH_TOKEN="+token)
	// 所有 sidecar/SDK 数据都收敛到 Sable 自己的命名空间（~/.sable 等）。
	if home, err := os.UserHomeDir(); err == nil {
		root := appenv.DataRoot(home)
		cmd.Env = append(cmd.Env,
			"SABLE_ROOT="+root,
			"PI_CODING_AGENT_DIR="+filepath.Join(root, "agent"),
		)
	}
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, 0, "", err
	}
	if err := cmd.Start(); err != nil {
		return nil, 0, "", fmt.Errorf("pi: start sidecar: %w", err)
	}

	type result struct {
		port int
		err  error
	}
	readyCh := make(chan result, 1)
	go func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 0, 4096), 64*1024)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			var r readyLine
			if err := json.Unmarshal([]byte(line), &r); err != nil || r.Event != "ready" {
				// 不回显意外 stdout，避免第三方 SDK 意外输出认证信息。
				fmt.Fprintln(os.Stderr, "pi: unexpected sidecar stdout (omitted)")
				continue
			}
			if r.Port < 1 || r.Port > 65535 {
				readyCh <- result{err: fmt.Errorf("pi: invalid sidecar port")}
				return
			}
			readyCh <- result{port: r.Port}
			// 继续 drain stdout，防止 sidecar 写满管道阻塞（它不该再写）。
			go func() {
				for sc.Scan() {
				}
			}()
			return
		}
		if err := sc.Err(); err != nil {
			readyCh <- result{err: err}
		} else {
			readyCh <- result{err: fmt.Errorf("pi: sidecar exited before ready")}
		}
	}()

	select {
	case r := <-readyCh:
		if r.err != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			return nil, 0, "", r.err
		}
		return cmd, r.port, token, nil
	case <-ctx.Done():
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, 0, "", ctx.Err()
	case <-time.After(15 * time.Second):
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, 0, "", fmt.Errorf("pi: sidecar ready timeout")
	}
}
