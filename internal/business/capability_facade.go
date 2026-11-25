package business

import (
	"mygo-pilot/internal/business/domain/workspace"
	"mygo-pilot/internal/protocol"
)

type ModelQuery = workspace.ModelQuery
type MCPForm = workspace.MCPForm
type SharedMCPForm = workspace.SharedMCPForm
type ServerStatus = workspace.ServerStatus

func NewModelQuery(query string) ModelQuery { return workspace.NewModelQuery(query) }
func AvailableModels(catalog protocol.ListModelsResponse) []protocol.ModelInfo {
	return workspace.AvailableModels(catalog)
}
func MCPServerStatus(s protocol.McpServerInfo) ServerStatus { return workspace.MCPServerStatus(s) }
func ParseMCPArgs(text string) ([]string, error)            { return workspace.ParseMCPArgs(text) }
func ValidMCPURL(text string) bool                          { return workspace.ValidMCPURL(text) }
func ParseCapabilityMap(raw, title string) (map[string]string, error) {
	return workspace.ParseCapabilityMap(raw, title)
}
func ValidateSkillForm(req protocol.SaveSkillRequest) error { return workspace.ValidateSkillForm(req) }
func SkillImportRequest(root, source string, project bool) (protocol.InstallSkillRequest, error) {
	return workspace.SkillImportRequest(root, source, project)
}
