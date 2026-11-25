package protocol

import (
	"encoding/json"
	"testing"
)

// TestMcpConfigTransportRoundtrip 新字段 roundtrip + 旧配置兼容（PP-10）。
func TestMcpConfigTransportRoundtrip(t *testing.T) {
	// 旧 stdio 配置（无 type/url）。
	old := `{"name":"fs","command":"npx","args":["-y","@modelcontextprotocol/server-filesystem","/tmp"]}`
	var c McpServerConfig
	if err := json.Unmarshal([]byte(old), &c); err != nil {
		t.Fatal(err)
	}
	if c.Type != "" || c.URL != "" || c.OAuth != nil {
		t.Fatalf("旧配置字段应零值：%+v", c)
	}

	// http + OAuth 元数据。
	c2 := McpServerConfig{
		Name: "github",
		Type: "http",
		URL:  "https://mcp.github.com/mcp",
		OAuth: &McpOAuthMeta{
			ClientID:      "Iv1.example",
			AuthorizeURL:  "https://github.com/login/oauth/authorize",
			TokenURL:      "https://github.com/login/oauth/access_token",
			Scopes:        []string{"repo"},
		},
	}
	b, err := json.Marshal(c2)
	if err != nil {
		t.Fatal(err)
	}
	var back McpServerConfig
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if back.Type != "http" || back.OAuth.ClientID != "Iv1.example" || len(back.OAuth.Scopes) != 1 {
		t.Fatalf("roundtrip：%+v", back)
	}
	// secret 不在配置面。
	if string(b) == "" || jsonHas(b, "clientSecret") {
		t.Fatal("配置不应含 secret 字段")
	}
}

func jsonHas(b []byte, key string) bool {
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	_, ok := m[key]
	return ok
}
