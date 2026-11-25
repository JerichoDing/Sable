// Capability UI rules translate user input and sidecar snapshots; they do not
// access files, invoke tools, discover models, or authorize execution.
package workspace

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"slices"
	"strings"
	"unicode"

	"sable/internal/protocol"
)

// ModelQuery preserves catalog order and the identity of editable model rows.
type ModelQuery struct{ text string }

func NewModelQuery(query string) ModelQuery {
	return ModelQuery{strings.ToLower(strings.TrimSpace(query))}
}
func (q ModelQuery) Matches(fields ...string) bool {
	return q.text == "" || strings.Contains(strings.ToLower(strings.Join(fields, " ")), q.text)
}
func (q ModelQuery) Filter(models []protocol.ModelInfo) []protocol.ModelInfo {
	if q.text == "" {
		return models
	}
	var out []protocol.ModelInfo
	for _, m := range models {
		if q.Matches(m.Name, m.ID, m.Provider) {
			out = append(out, m)
		}
	}
	return out
}

// AvailableModels only narrows the advertised *available* list. Provider and
// subscription directories (and presets) are never a source of new choices.
// Older responses without directory metadata still work. A saved API provider
// takes precedence over a same-ID subscription, as in the sidecar catalog.
func AvailableModels(catalog protocol.ListModelsResponse) []protocol.ModelInfo {
	enabled := make(map[string]map[string]bool)
	entries := func(models []protocol.ConfiguredModel) map[string]bool {
		ids := make(map[string]bool, len(models))
		for _, m := range models {
			ids[m.ID] = m.Enabled
		}
		return ids
	}
	for _, sub := range catalog.Subscriptions {
		if sub.LoggedIn {
			enabled[sub.ID] = entries(sub.Models)
		} else {
			enabled[sub.ID] = nil
		}
	}
	for _, p := range catalog.Providers {
		if p.Models == nil {
			delete(enabled, p.ID)
		} else {
			enabled[p.ID] = entries(p.Models)
		}
	}
	out := make([]protocol.ModelInfo, 0, len(catalog.Models))
	for _, m := range catalog.Models {
		provider, id, qualified := strings.Cut(m.ID, "/")
		if !qualified {
			provider, id = m.Provider, m.ID
		}
		if ids, known := enabled[provider]; known && !ids[id] {
			continue
		}
		if m.ID != "" {
			out = append(out, m)
		}
	}
	return out
}

type ServerStatus struct {
	Detail, Action       string
	Reconnect, NeedsAuth bool
}

func MCPServerStatus(s protocol.McpServerInfo) ServerStatus {
	switch {
	case s.Status == "disabled" || (s.Config != nil && s.Config.Disabled):
		return ServerStatus{Detail: "已停用", Action: "管理"}
	case s.Status == "ok":
		return ServerStatus{Detail: fmt.Sprintf("已连接 · %d 个工具", len(s.Tools)), Action: "已连接"}
	case s.NeedsAuth:
		return ServerStatus{Detail: "待授权", Action: "待授权", Reconnect: true, NeedsAuth: true}
	case s.Status == "error":
		return ServerStatus{Detail: "连接失败", Action: "管理", Reconnect: true}
	default:
		return ServerStatus{Detail: "未连接", Action: "管理"}
	}
}

// MCPForm holds only editable fields. Config preserves unexposed metadata on
// edit; protocol validation/authorization and execution still belong to sidecar.
type MCPForm struct {
	Name, Command, Args, URL                              string
	ClientID, AuthorizeURL, TokenURL, RegisterURL, Scopes string
	Transport                                             int // 0=stdio, 1=http
	OAuthEnabled, ClientSecretRequired                    bool
}

func (d MCPForm) Incomplete() bool {
	return strings.TrimSpace(d.Name) == "" || (d.Transport == 0 && strings.TrimSpace(d.Command) == "") || (d.Transport != 0 && strings.TrimSpace(d.URL) == "")
}
func (d MCPForm) Config(editing string, configs []protocol.McpServerConfig) (protocol.McpServerConfig, error) {
	sc := protocol.McpServerConfig{}
	if editing != "" {
		found := false
		for _, existing := range configs {
			if existing.Name == editing {
				sc = existing
				found = true
				break
			}
		}
		if !found {
			return sc, errors.New("此连接器已移除，请返回列表重新添加")
		}
	}
	sc.Name = strings.TrimSpace(d.Name)
	if sc.Name == "" {
		return sc, errors.New("请填写连接器名字")
	}
	for _, existing := range configs {
		if existing.Name == sc.Name && existing.Name != editing {
			return sc, fmt.Errorf("已存在名为 %s 的连接器，请使用其他名字", sc.Name)
		}
	}
	if d.Transport == 2 {
		return sc, errors.New("不再支持已废弃的 SSE 传输协议，请改用 Streamable HTTP（http）")
	}
	if d.Transport < 0 || d.Transport > 1 {
		return sc, errors.New("请选择有效的连接方式")
	}
	originalURL := sc.URL
	sc.Type = []string{"stdio", "http"}[d.Transport]
	sc.Command, sc.URL, sc.Args, sc.OAuth = "", "", nil, nil
	if sc.Type == "stdio" {
		sc.Headers = nil
		sc.Command = strings.TrimSpace(d.Command)
		if sc.Command == "" {
			return sc, errors.New("请填写启动命令")
		}
		args, err := ParseMCPArgs(d.Args)
		if err != nil {
			return sc, err
		}
		sc.Args = args
	} else {
		sc.Cwd = ""
		sc.URL = strings.TrimSpace(d.URL)
		if len(sc.Headers) > 0 && !sameMCPOrigin(originalURL, sc.URL) {
			return sc, errors.New("此连接器包含已保存请求头，跨服务地址请新建连接器")
		}
		if !ValidMCPURL(sc.URL) {
			return sc, errors.New("请填写有效的 http:// 或 https:// 服务器地址")
		}
		if d.OAuthEnabled {
			meta := &protocol.OAuthMeta{ClientID: strings.TrimSpace(d.ClientID), AuthorizeURL: strings.TrimSpace(d.AuthorizeURL), TokenURL: strings.TrimSpace(d.TokenURL), RegisterURL: strings.TrimSpace(d.RegisterURL), Scopes: strings.Fields(d.Scopes), ClientSecretRequired: d.ClientSecretRequired}
			if (meta.AuthorizeURL == "") != (meta.TokenURL == "") {
				return sc, errors.New("授权地址和 Token 地址需同时填写，或同时留空自动发现")
			}
			for _, endpoint := range []string{meta.AuthorizeURL, meta.TokenURL, meta.RegisterURL} {
				if endpoint != "" && !ValidMCPURL(endpoint) {
					return sc, errors.New("OAuth 地址必须是有效的 http:// 或 https:// 地址")
				}
			}
			sc.OAuth = meta
		}
	}
	return sc, nil
}
func sameMCPOrigin(previous, next string) bool {
	a, aErr := url.Parse(previous)
	b, bErr := url.Parse(next)
	return aErr == nil && bErr == nil && a.Scheme == b.Scheme && a.Host == b.Host
}

// SharedMCPForm uses per-line arguments and explicit JSON editors rather than
// the connector editor's quoted argument and OAuth fields. Keep the UI's
// existing explicit Allow step for new/changed local commands.
type SharedMCPForm struct{ Name, Description, Transport, Command, Args, Env, URL, Headers string }

func (d SharedMCPForm) Config(original *protocol.McpServerConfig, configs []protocol.McpServerConfig) (protocol.McpServerConfig, error) {
	var sc protocol.McpServerConfig
	if original != nil {
		sc = *original
	}
	sc.Name, sc.Description = strings.TrimSpace(d.Name), d.Description
	if sc.Name == "" {
		return sc, errors.New("请输入能力名字")
	}
	if strings.ContainsAny(sc.Name, "\r\n\x00") {
		return sc, errors.New("能力名字不能包含换行或控制字符")
	}
	for _, current := range configs {
		if current.Name == sc.Name && (original == nil || current.Name != original.Name) {
			return sc, errors.New("已存在同名 MCP 服务，请使用其他名字")
		}
	}
	var err error
	if d.Transport == "本地命令" {
		sc.Type, sc.Command, sc.URL = "stdio", strings.TrimSpace(d.Command), ""
		sc.Headers, sc.OAuth = nil, nil
		if sc.Command == "" {
			return sc, errors.New("请填写启动命令")
		}
		sc.Args = capabilityArgs(d.Args)
		if original != nil && d.Args == strings.Join(original.Args, "\n") {
			sc.Args = original.Args
		}
		sc.Env, err = ParseCapabilityMap(d.Env, "环境变量")
		if err != nil {
			return sc, err
		}
		// Like the reference, saving a new/changed local command does not execute it.
		// The explicit Allow action enables it through the existing MCP write path.
		if original == nil || sc.Command != original.Command || !slices.Equal(sc.Args, original.Args) || !maps.Equal(sc.Env, original.Env) || (original.Type != "" && original.Type != "stdio") {
			sc.Disabled = true
		}
	} else if d.Transport == "SSE 服务器" {
		return sc, errors.New("不再支持已废弃的 SSE 传输协议，请改用 Streamable HTTP（http）")
	} else if d.Transport == "HTTP 服务" {
		sc.Type = "http"
		sc.Command, sc.Cwd, sc.Args = "", "", nil
		sc.URL = strings.TrimSpace(d.URL)
		if !ValidMCPURL(sc.URL) {
			return sc, errors.New("请填写有效的 http:// 或 https:// 服务器地址")
		}
		sc.Headers, err = ParseCapabilityMap(d.Headers, "请求头")
		if err != nil {
			return sc, err
		}
		if original != nil && original.URL != "" && (len(original.Headers) > 0 || original.OAuth != nil) && !sameMCPOrigin(original.URL, sc.URL) {
			return sc, errors.New("此能力包含已保存认证信息，跨服务地址请新建能力")
		}
		if original == nil && len(sc.Headers) == 0 {
			sc.OAuth = &protocol.OAuthMeta{}
		}
	} else {
		return sc, errors.New("请选择有效的连接方式")
	}
	return sc, nil
}
func ValidMCPURL(value string) bool {
	parsed, err := url.Parse(value)
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Hostname() != "" && parsed.User == nil && parsed.Fragment == ""
}

// ParseMCPArgs parses argument boundaries only. It never expands variables,
// substitutes commands, or invokes a shell. JSON arrays preserve exact values.
func ParseMCPArgs(value string) ([]string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	if strings.HasPrefix(value, "[") {
		var values []*string
		if err := json.Unmarshal([]byte(value), &values); err != nil {
			return nil, errors.New("参数 JSON 必须是字符串数组")
		}
		args := make([]string, len(values))
		for i, v := range values {
			if v == nil {
				return nil, errors.New("参数 JSON 必须是字符串数组")
			}
			args[i] = *v
		}
		return args, nil
	}
	var args []string
	var arg strings.Builder
	var quote rune
	started := false
	chars := []rune(value)
	for i := 0; i < len(chars); i++ {
		ch := chars[i]
		if ch == '\\' && quote != '\'' && i+1 < len(chars) {
			next := chars[i+1]
			if next == '\\' || next == '"' || (quote == 0 && (next == '\'' || unicode.IsSpace(next))) {
				arg.WriteRune(next)
				started = true
				i++
				continue
			}
		}
		if quote != 0 {
			if ch == quote {
				quote = 0
			} else {
				arg.WriteRune(ch)
			}
			started = true
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
			started = true
			continue
		}
		if unicode.IsSpace(ch) {
			if started {
				args = append(args, arg.String())
				arg.Reset()
				started = false
			}
			continue
		}
		arg.WriteRune(ch)
		started = true
	}
	if quote != 0 {
		return nil, errors.New("参数中的引号未闭合")
	}
	if started {
		args = append(args, arg.String())
	}
	return args, nil
}

// Parse JSON maps strictly: null/arrays/non-string values and duplicate keys
// are errors. Nothing is interpolated, executed, or expanded as a shell input.
func ParseCapabilityMap(raw, title string) (map[string]string, error) {
	decoder := json.NewDecoder(strings.NewReader(raw))
	bad := func() (map[string]string, error) {
		return nil, fmt.Errorf("%s必须是键和值均为字符串的 JSON 对象", title)
	}
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return bad()
	}
	out := map[string]string{}
	for decoder.More() {
		token, err = decoder.Token()
		if err != nil {
			return bad()
		}
		key, ok := token.(string)
		if !ok {
			return bad()
		}
		if _, exists := out[key]; exists {
			return nil, fmt.Errorf("%s包含重复的键", title)
		}
		var value any
		if err = decoder.Decode(&value); err != nil {
			return bad()
		}
		text, ok := value.(string)
		if !ok {
			return bad()
		}
		out[key] = text
	}
	if token, err = decoder.Token(); err != nil || token != json.Delim('}') {
		return bad()
	}
	if _, err = decoder.Token(); err != io.EOF {
		return bad()
	}
	return out, nil
}
func capabilityArgs(raw string) []string {
	var args []string
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		if line != "" {
			args = append(args, line)
		}
	}
	return args
}

// Skill validation is limited to form completeness. Paths, URLs, names and
// revision conflicts are authoritatively checked by the sidecar.
func ValidateSkillForm(req protocol.SaveSkillRequest) error {
	switch {
	case strings.TrimSpace(req.Name) == "":
		return errors.New("请输入技能名字")
	case strings.TrimSpace(req.Description) == "":
		return errors.New("请输入用途说明，否则 Agent 无法加载技能")
	case strings.TrimSpace(req.Content) == "":
		return errors.New("请输入技能说明")
	case req.ID != "" && req.Revision == "":
		return errors.New("请重新读取技能后保存")
	}
	return nil
}
func SkillImportRequest(root, source string, project bool) (protocol.InstallSkillRequest, error) {
	req := protocol.InstallSkillRequest{ProjectRoot: root, Source: strings.TrimSpace(source), Scope: "global"}
	if project {
		req.Scope = "project"
	}
	if req.Source == "" {
		return req, errors.New("请输入本地目录或 SKILL.md URL")
	}
	return req, nil
}
