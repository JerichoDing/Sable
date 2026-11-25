package business

import (
	"sable/internal/business/domain/workspace"
	"sable/internal/planning"
	"sable/internal/protocol"
	"sable/internal/review"
)

type MemoryPolicy = workspace.MemoryPolicy
type MemorySummary = workspace.MemorySummary

func BudgetLimit(f protocol.MemoryFile) int   { return workspace.BudgetLimit(f) }
func IsBudgetOver(f protocol.MemoryFile) bool { return workspace.IsBudgetOver(f) }
func MemoryChars(s string) int                { return workspace.MemoryChars(s) }
func SummarizeMemory(files []protocol.MemoryFile) MemorySummary {
	return workspace.SummarizeMemory(files)
}
func BuildCreateTodoRequest(title, due string) (planning.CreateTodoInput, error) {
	return workspace.BuildCreateTodoRequest(title, due)
}
func SplitTodos(todos []planning.Todo) (open, done []planning.Todo) {
	return workspace.SplitTodos(todos)
}
func ParseDateRangeQuery(root, start, end string) (review.Query, error) {
	return workspace.ParseDateRangeQuery(root, start, end)
}
