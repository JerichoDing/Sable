// Package appenv 解析 Sable 当前运行环境（开发 / 测试 / 生产），并据此给出
// 环境隔离的本地数据目录名：开发 ~/.sable-dev、测试 ~/.sable-test、生产 ~/.sable。
//
// 判定优先级（高 → 低）：
//  1. 环境变量 SABLE_ENV=dev|test|production（脚本/CI 显式指定）；
//  2. `go test` 进程（testing.Testing）→ 测试；
//  3. 构建期注入：MYGO_LDFLAGS="-X sable/internal/appenv.buildEnv=test"
//     （scripts/build.sh --env test 会设置）；
//  4. MyGo：`mygo build` 产物为生产，其余（`mygo dev`、go run）为开发。
//
// 本包是叶子包：只依赖标准库与 MyGo 的 IsDev，不得依赖任何业务包。
package appenv

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo"
)

// Env 是运行环境。
type Env string

const (
	Dev        Env = "dev"
	Test       Env = "test"
	Production Env = "production"
)

// buildEnv 由构建脚本经 -ldflags -X 注入（空表示交给 MyGo 判定）。
var buildEnv string

var (
	mu       sync.RWMutex
	override Env
)

// Parse 把外部字符串规范化为 Env；不认识的值返回 ""。
func Parse(s string) Env {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "dev", "development", "develop":
		return Dev
	case "test", "testing", "qa", "staging":
		return Test
	case "prod", "production", "release":
		return Production
	}
	return ""
}

// Current 返回当前运行环境。
func Current() Env {
	mu.RLock()
	o := override
	mu.RUnlock()
	if o != "" {
		return o
	}
	if e := Parse(os.Getenv("SABLE_ENV")); e != "" {
		return e
	}
	if testing.Testing() {
		return Test
	}
	if e := Parse(buildEnv); e != "" {
		return e
	}
	if mygo.IsDev() {
		return Dev
	}
	return Production
}

// DataRoot 返回当前环境的数据根目录。home 为空时沿用系统用户目录。
// 需要报告 home 解析错误的调用方应先调用 os.UserHomeDir，再传入结果。
func DataRoot(home string) string {
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	return filepath.Join(home, dataDirNameFor(Current()))
}

// DataDirNames 返回所有环境的数据目录名，供工作目录保护使用。
func DataDirNames() [3]string {
	return [3]string{dataDirNameFor(Production), dataDirNameFor(Dev), dataDirNameFor(Test)}
}

func dataDirNameFor(e Env) string {
	switch e {
	case Dev:
		return ".sable-dev"
	case Test:
		return ".sable-test"
	default:
		return ".sable"
	}
}

// SetForTesting 临时覆盖当前环境，返回恢复函数；仅供测试使用。
func SetForTesting(e Env) (restore func()) {
	mu.Lock()
	prev := override
	override = e
	mu.Unlock()
	return func() {
		mu.Lock()
		override = prev
		mu.Unlock()
	}
}
