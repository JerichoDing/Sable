package pi

import "fmt"

// RPCError 是 sidecar 返回的 JSON-RPC 错误（透传 code；调用方可用
// errors.As 按码判定，如 memory 的 -32001 冲突）。Error 文本保持与
// 旧扁平化格式一致（含方法名与 code），日志可读性不变。
type RPCError struct {
	Method  string
	Code    int
	Message string
}

func (e *RPCError) Error() string {
	return fmt.Sprintf("pi: rpc %s: %s (code %d)", e.Method, e.Message, e.Code)
}
