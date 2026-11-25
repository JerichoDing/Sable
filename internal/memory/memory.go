// Package memory 是主进程侧的记忆服务薄层：错误分类（冲突/未找到）
// 与 UI 友好的预算信息；RPC 由 pi.Client 承担。
package memory

import (
	"errors"
	"fmt"

	"mygo-pilot/internal/pi"
)

// 与 sidecar/src/rpc/memory.ts 的错误码约定一致（双侧同 PR 变更）。
const (
	codeConflict  = -32001
	codeNotFound  = -32002
	ProfileBudget = 5000
	IndexBudget   = 3500
)

// ErrRevConflict：写入时的乐观锁冲突（UI 提供覆盖选项）。
var ErrRevConflict = errors.New("memory: 内容冲突（文件已被修改）")

// ErrNotFound：记忆文件不存在。
var ErrNotFound = errors.New("memory: 文件不存在")

// Classify 把 RPC 错误归类为哨兵错误（非 RPC 错误原样返回）。
func Classify(err error) error {
	var rpcErr *pi.RPCError
	if errors.As(err, &rpcErr) {
		switch rpcErr.Code {
		case codeConflict:
			return fmt.Errorf("%w: %s", ErrRevConflict, rpcErr.Message)
		case codeNotFound:
			return fmt.Errorf("%w: %s", ErrNotFound, rpcErr.Message)
		}
	}
	return err
}

// IsRevConflict 报告 err 是否为冲突错误（含包装）。
func IsRevConflict(err error) bool { return errors.Is(err, ErrRevConflict) }

// IsNotFound 报告 err 是否为文件不存在。
func IsNotFound(err error) bool { return errors.Is(err, ErrNotFound) }
