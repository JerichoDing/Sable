package business

import (
	"mygo-pilot/internal/business/domain/workspace"
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/review"
)

type MemoryPolicy = workspace.MemoryPolicy
type MemorySummary = workspace.MemorySummary

func BudgetLimit(f protocol.MemoryFile) int   { return workspace.BudgetLimit(f) }
func IsBudgetOver(f protocol.MemoryFile) bool { return workspace.IsBudgetOver(f) }
func MemoryChars(s string) int                { return workspace.MemoryChars(s) }
func SummarizeMemory(files []protocol.MemoryFile) MemorySummary {
	return workspace.SummarizeMemory(files)
}
func BuildCreateTodoRequest(title, due string) (protocol.CreateTodoRequest, error) {
	return workspace.BuildCreateTodoRequest(title, due)
}
func SplitTodos(todos []protocol.Todo) (open, done []protocol.Todo) {
	return workspace.SplitTodos(todos)
}
func ParseDateRangeQuery(root, start, end string) (review.Query, error) {
	return workspace.ParseDateRangeQuery(root, start, end)
}
