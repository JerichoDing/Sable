// Package connectors imports local MCP definitions without starting servers.
package connectors

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"sort"
	"strings"

	"sable/internal/protocol"
)

const maxConfigBytes = 4 << 20

type Source struct{ ID, Name, Path, Root string }
type Candidate struct {
	ID, Source, Name, Summary, Problem string
	Config                             protocol.McpServerConfig
}
type ScanResult struct {
	Items    []Candidate
	Warnings []string
}

func LocalSources(home, project string) []Source {
	support := filepath.Join(home, ".config")
	if runtime.GOOS == "darwin" {
		support = filepath.Join(home, "Library", "Application Support")
	}
	if runtime.GOOS == "windows" {
		support = os.Getenv("APPDATA")
		if support == "" {
			support = filepath.Join(home, "AppData", "Roaming")
		}
	}
	sources := []Source{
		{"claude", "Claude Desktop", filepath.Join(support, "Claude", "claude_desktop_config.json"), home},
		{"cursor", "Cursor", filepath.Join(home, ".cursor", "mcp.json"), home},
		{"vscode", "VS Code", filepath.Join(support, "Code", "User", "mcp.json"), home},
		{"vscode-settings", "VS Code", filepath.Join(support, "Code", "User", "settings.json"), home},
	}
	if project != "" {
		sources = append(sources, Source{"cursor-project", "Cursor · 当前项目", filepath.Join(project, ".cursor", "mcp.json"), project}, Source{"vscode-project", "VS Code · 当前项目", filepath.Join(project, ".vscode", "mcp.json"), project})
	}
	return sources
}

func Scan(sources []Source) ScanResult {
	var result ScanResult
	for _, source := range sources {
		file, err := os.Open(source.Path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			result.Warnings = append(result.Warnings, source.Name+"：无法读取配置")
			continue
		}
		stat, err := file.Stat()
		if err != nil || !stat.Mode().IsRegular() || stat.Size() > maxConfigBytes {
			file.Close()
			result.Warnings = append(result.Warnings, source.Name+"：配置不是可读取的普通文件或超过 4 MiB")
			continue
		}
		data, err := io.ReadAll(io.LimitReader(file, maxConfigBytes+1))
		file.Close()
		if err != nil || len(data) > maxConfigBytes {
			result.Warnings = append(result.Warnings, source.Name+"：无法读取完整配置")
			continue
		}
		items, err := Parse(source, data)
		if err != nil {
			result.Warnings = append(result.Warnings, source.Name+"：配置格式无效，未导入")
			continue
		}
		result.Items = append(result.Items, items...)
	}
	return result
}

// Parse accepts JSONC (comments/trailing commas) without evaluating client
// variables, shell fragments, commands, or env files. Unsupported definitions
// remain visible with a reason instead of silently losing configuration.
func Parse(source Source, data []byte) ([]Candidate, error) {
	clean, err := stripJSONC(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}))
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(clean)) == 0 {
		return nil, nil
	}
	if err := uniqueJSONKeys(clean); err != nil {
		return nil, err
	}
	var root map[string]json.RawMessage
	if err = json.Unmarshal(clean, &root); err != nil || root == nil {
		return nil, errors.New("invalid MCP document")
	}
	if raw, ok := root["mcp"]; ok {
		if err = json.Unmarshal(raw, &root); err != nil || root == nil {
			return nil, errors.New("invalid MCP settings")
		}
	}
	raw, ok := root["mcpServers"]
	if !ok {
		raw, ok = root["servers"]
	}
	if !ok {
		return nil, nil
	}
	var entries map[string]json.RawMessage
	if err = json.Unmarshal(raw, &entries); err != nil || entries == nil {
		return nil, errors.New("invalid MCP servers")
	}
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	sort.Strings(names)
	var items []Candidate
	for _, name := range names {
		item := Candidate{ID: source.ID + ":" + name, Source: source.Name, Name: name}
		cfg, err := parseConfig(name, entries[name], source.Root)
		if err != nil {
			item.Problem = err.Error()
		} else {
			item.Config = cfg
			item.Summary = cfg.Command
			if cfg.URL != "" {
				u, _ := url.Parse(cfg.URL)
				item.Summary = u.Scheme + "://" + u.Host
			}
		}
		items = append(items, item)
	}
	return items, nil
}

var headerName = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")

func parseConfig(name string, data []byte, root string) (protocol.McpServerConfig, error) {
	var cfg protocol.McpServerConfig
	var fields map[string]json.RawMessage
	fail := func(message string) (protocol.McpServerConfig, error) {
		return protocol.McpServerConfig{}, errors.New(message)
	}
	if json.Unmarshal(data, &fields) != nil || fields == nil || json.Unmarshal(data, &cfg) != nil {
		return fail("字段类型无效")
	}
	for key := range fields {
		switch key {
		case "type", "command", "args", "env", "url", "headers", "cwd", "oauth", "disabled":
		default:
			return fail("包含尚不支持的字段：" + key)
		}
	}
	cfg.Name = strings.TrimSpace(name)
	if cfg.Name == "" || strings.ContainsAny(cfg.Name, "\r\n\x00") {
		return fail("名字无效")
	}
	// Client-specific variable expansion must not become literal credentials or
	// commands in Pilot; users can fill the resolved value in the source app.
	encoded, _ := json.Marshal(cfg)
	if bytes.Contains(encoded, []byte("${")) {
		return fail("含应用变量，请先在来源配置中填写实际值")
	}
	if cfg.Type == "streamable-http" {
		cfg.Type = "http"
	}
	if cfg.Type == "" {
		if cfg.URL != "" {
			cfg.Type = "http"
		} else {
			cfg.Type = "stdio"
		}
	}
	switch cfg.Type {
	case "stdio":
		if strings.TrimSpace(cfg.Command) == "" || strings.ContainsRune(cfg.Command, 0) {
			return fail("缺少有效启动命令")
		}
		if cfg.URL != "" || len(cfg.Headers) > 0 || cfg.OAuth != nil {
			return fail("命令配置混入了远程连接字段")
		}
		if cfg.Cwd == "" {
			cfg.Cwd = root
		} else if !filepath.IsAbs(cfg.Cwd) {
			cfg.Cwd = filepath.Join(root, cfg.Cwd)
		}
	case "sse":
		return fail("不再支持已废弃的 SSE 传输协议，请改用 Streamable HTTP（http）")
	case "http":
		u, err := url.Parse(cfg.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
			return fail("服务器地址无效")
		}
		if cfg.Command != "" || len(cfg.Args) > 0 || cfg.Cwd != "" {
			return fail("地址配置混入了命令启动字段")
		}
		for key, value := range cfg.Headers {
			if !headerName.MatchString(key) || strings.ContainsAny(value, "\r\n\x00") {
				return fail("请求头格式无效")
			}
		}
		if cfg.OAuth == nil && len(cfg.Headers) == 0 {
			cfg.OAuth = &protocol.OAuthMeta{}
		}
	default:
		return fail("不支持此传输类型")
	}
	return cfg, nil
}

// Merge preserves existing entries. Exact matches are skipped; conflicting
// names receive a suffix so a multi-source import never overwrites a service.
func Merge(existing []protocol.McpServerConfig, items []Candidate, picked map[string]bool) ([]protocol.McpServerConfig, error) {
	next := append([]protocol.McpServerConfig(nil), existing...)
	for _, item := range items {
		if !picked[item.ID] {
			continue
		}
		if item.Problem != "" {
			return nil, errors.New("所选连接器包含无法导入的配置")
		}
		cfg := item.Config
		duplicate := false
		for _, previous := range next {
			a, b := previous, cfg
			a.Name = ""
			b.Name = ""
			if a.Type == "" {
				a.Type = "stdio"
			}
			if b.Type == "" {
				b.Type = "stdio"
			}
			if reflect.DeepEqual(a, b) {
				duplicate = true
				break
			}
		}
		if duplicate {
			continue
		}
		base := cfg.Name
		for suffix := 2; ; suffix++ {
			collision := false
			for _, previous := range next {
				if previous.Name == cfg.Name {
					collision = true
					break
				}
			}
			if !collision {
				break
			}
			cfg.Name = fmt.Sprintf("%s-%d", base, suffix)
		}
		next = append(next, cfg)
	}
	return next, nil
}

// Comments become whitespace; string contents (URLs, escaped quotes) are kept
// byte-for-byte. Trailing commas are removed only outside quoted strings.
func stripJSONC(data []byte) ([]byte, error) {
	out := append([]byte(nil), data...)
	quoted, escaped := false, false
	for i := 0; i < len(out); i++ {
		ch := out[i]
		if quoted {
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				quoted = false
			}
			continue
		}
		if ch == '"' {
			quoted = true
			continue
		}
		if ch != '/' || i+1 >= len(out) {
			continue
		}
		if out[i+1] == '/' {
			for i < len(out) && out[i] != '\n' {
				out[i] = ' '
				i++
			}
			continue
		}
		if out[i+1] == '*' {
			out[i], out[i+1] = ' ', ' '
			i += 2
			closed := false
			for i+1 < len(out) {
				if out[i] == '*' && out[i+1] == '/' {
					out[i], out[i+1] = ' ', ' '
					i++
					closed = true
					break
				}
				if out[i] != '\n' {
					out[i] = ' '
				}
				i++
			}
			if !closed {
				return nil, errors.New("unterminated comment")
			}
		}
	}
	quoted, escaped = false, false
	for i, ch := range out {
		if quoted {
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				quoted = false
			}
			continue
		}
		if ch == '"' {
			quoted = true
			continue
		}
		if ch != ',' {
			continue
		}
		j := i + 1
		for j < len(out) && bytes.ContainsRune([]byte(" \t\r\n"), rune(out[j])) {
			j++
		}
		if j < len(out) && (out[j] == ']' || out[j] == '}') {
			out[i] = ' '
		}
	}
	return out, nil
}

// Reject duplicate object keys before decoding maps; otherwise a later entry
// could silently replace the server or authentication field shown to the user.
func uniqueJSONKeys(data []byte) error {
	d := json.NewDecoder(bytes.NewReader(data))
	var walk func() error
	walk = func() error {
		token, err := d.Token()
		if err != nil {
			return err
		}
		delimiter, ok := token.(json.Delim)
		if !ok {
			return nil
		}
		switch delimiter {
		case '{':
			seen := map[string]bool{}
			for d.More() {
				key, err := d.Token()
				if err != nil {
					return err
				}
				name, ok := key.(string)
				if !ok || seen[name] {
					return errors.New("duplicate JSON key")
				}
				seen[name] = true
				if err := walk(); err != nil {
					return err
				}
			}
		case '[':
			for d.More() {
				if err := walk(); err != nil {
					return err
				}
			}
		default:
			return errors.New("unexpected JSON delimiter")
		}
		_, err = d.Token()
		return err
	}
	if err := walk(); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return errors.New("trailing JSON content")
	}
	return nil
}
