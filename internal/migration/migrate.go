// Package migration 是 Pilot 旧会话迁移（R-M4.1）：internal/sessions
// 读侧 → sidecar importSession（SDK SessionManager 权威落盘）。
package migration

import (
	"context"
	"fmt"

	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/sessions"
)

// Importer 是迁移依赖的 sidecar 能力（pi.Client 满足）。
type Importer interface {
	ImportSession(ctx context.Context, req protocol.ImportSessionRequest) (protocol.SessionResponse, error)
}

// Result 是一次迁移的汇总。
type Result struct {
	Imported int
	Skipped  int // 空会话（无消息）
	Failed   int
	Errors   []string
}

// MigrateAll 把 store 里的全部旧会话导入 projectRoot 下的会话区。
func MigrateAll(ctx context.Context, store *sessions.Store, pi Importer, projectRoot string) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	list, err := store.List()
	if err != nil {
		return Result{}, err
	}
	var res Result
	for _, s := range list {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		msgs, err := store.Read(s.ID)
		if err != nil {
			res.Failed++
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", s.Title, err))
			continue
		}
		if len(msgs) == 0 {
			res.Skipped++
			continue
		}
		imp := make([]protocol.ImportMessage, 0, len(msgs))
		for _, m := range msgs {
			imp = append(imp, protocol.ImportMessage{
				Role:     m.Role,
				Text:     m.Text,
				Thinking: m.Thinking,
				TS:       s.UpdatedAt.UnixMilli(),
			})
		}
		if _, err := pi.ImportSession(ctx, protocol.ImportSessionRequest{
			SourceID: s.ID, ProjectRoot: projectRoot,
			Messages: imp,
		}); err != nil {
			res.Failed++
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", s.Title, err))
			if ctx.Err() != nil {
				return res, ctx.Err()
			}
			continue
		}
		res.Imported++
	}
	return res, ctx.Err()
}
