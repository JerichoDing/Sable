// Package appenv 解析 Sable 当前运行环境（开发 / 测试 / 生产），并据此给出
// 环境隔离的本地数据目录名：开发 ~/.sable-dev、测试 ~/.sable-test、生产 ~/.sable。
//
// 判定优先级（高 → 低）：
//  1. 环境变量 SABLE_ENV=dev|test|production（脚本/CI 显式指定）；
//  2. `go test` 进程（testing.Testing）→ 测试；
//  3. 构建期注入：MYGO_LDFLAGS="-X mygo-pilot/internal/appenv.buildEnv=test"
//     （scripts/build.sh --env test 会设置）；
//  4. MyGo：`mygo build` 产物为生产，其余（`mygo dev`、go run）为开发。
//
// 本包是叶子包：只依赖标准库与 MyGo 的 IsDev，不得依赖任何业务包。
package appenv

import (
	"os"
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

// DataDirName 返回 home 下的数据目录名。
func DataDirName() string { return DataDirNameFor(Current()) }

// DataDirNameFor 返回指定环境的数据目录名。
func DataDirNameFor(e Env) string {
	switch e {
	case Dev:
		return ".sable-dev"
	case Test:
		return ".sable-test"
	default:
		return ".sable"
	}
}

// IsDataDirName 报告 name 是否为任一环境的 Sable 数据目录名。
func IsDataDirName(name string) bool {
	switch name {
	case ".sable", ".sable-dev", ".sable-test":
		return true
	}
	return false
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
