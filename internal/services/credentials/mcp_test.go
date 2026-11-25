package credentials

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type memorySecretBackend struct {
	mu      sync.Mutex
	data    map[string][]byte
	getHits atomic.Int64
	setErr  error
	delErr  error
}

func newMemoryBackend() *memorySecretBackend {
	return &memorySecretBackend{
		data: make(map[string][]byte),
	}
}

func (m *memorySecretBackend) Set(key string, val []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.setErr != nil {
		return m.setErr
	}
	cp := make([]byte, len(val))
	copy(cp, val)
	m.data[key] = cp
	return nil
}

func (m *memorySecretBackend) Get(key string) ([]byte, error) {
	m.getHits.Add(1)
	m.mu.Lock()
	defer m.mu.Unlock()
	val, ok := m.data[key]
	if !ok {
		return nil, ErrNotFound
	}
	cp := make([]byte, len(val))
	copy(cp, val)
	return cp, nil
}

func (m *memorySecretBackend) Delete(key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.delErr != nil {
		return m.delErr
	}
	if _, ok := m.data[key]; !ok {
		return ErrNotFound
	}
	delete(m.data, key)
	return nil
}

func (m *memorySecretBackend) keys() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, 0, len(m.data))
	for k := range m.data {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func newTestStore(t *testing.T) (*MCPStore, *memorySecretBackend, string) {
	t.Helper()
	metaPath := filepath.Join(t.TempDir(), "mcp-credentials.json")
	backend := newMemoryBackend()
	store, err := NewMCPStore(metaPath, backend)
	if err != nil {
		t.Fatalf("NewMCPStore: %v", err)
	}
	return store, backend, metaPath
}

func TestMetadataNeverPersistsRawSecretsAndUses0600(t *testing.T) {
	store, backend, metaPath := newTestStore(t)

	apiSecret := "sk-super-secret-api-key-987654"
	clientSecret := "oauth-client-secret-abcdef"
	accessToken := "oauth-access-token-xyz123"
	refreshToken := "oauth-refresh-token-uvw789"

	urlBinding := ServerBinding{ServerURL: "https://mcp.example.com/v1/stream"}

	if err := store.SaveAPIKey(ScopeGlobal, "linear", APIKeyInput{
		Kind:        APIKeyKindHeader,
		HeaderName:  "Authorization",
		ValuePrefix: "Bearer ",
		Secret:      apiSecret,
		Binding:     urlBinding,
	}); err != nil {
		t.Fatalf("SaveAPIKey: %v", err)
	}
	if err := store.SaveOAuthClientSecret(ScopeGlobal, "linear", urlBinding, clientSecret); err != nil {
		t.Fatalf("SaveOAuthClientSecret: %v", err)
	}
	if err := store.SaveOAuthToken(ScopeGlobal, "linear", urlBinding, OAuthToken{
		AccessToken:           accessToken,
		RefreshToken:          refreshToken,
		TokenType:             "Bearer",
		Scope:                 "read write",
		ExpiresAtUnix:         1800000000,
		ClientID:              "client-123",
		AuthorizationEndpoint: "https://auth.example.com/authorize",
		TokenEndpoint:         "https://auth.example.com/token",
	}); err != nil {
		t.Fatalf("SaveOAuthToken: %v", err)
	}

	info, err := os.Stat(metaPath)
	if err != nil {
		t.Fatalf("stat metadata file: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected metadata file mode 0600, got %o", perm)
	}

	rawDisk, err := os.ReadFile(metaPath)
	if err != nil {
		t.Fatalf("read metadata file: %v", err)
	}
	diskText := string(rawDisk)
	for _, secret := range []string{apiSecret, clientSecret, accessToken, refreshToken} {
		if strings.Contains(diskText, secret) {
			t.Fatalf("metadata file leaked secret %q", secret)
		}
	}

	keys := backend.keys()
	if len(keys) != 3 {
		t.Fatalf("expected 3 backend keys, got %d (%v)", len(keys), keys)
	}
	for _, k := range keys {
		if !strings.HasPrefix(k, "sable.mcp.") || len(k) != len("sable.mcp.")+32 {
			t.Fatalf("unexpected backend key format: %q", k)
		}
	}

	// Reload from disk and verify everything resolves cleanly.
	reloaded, err := NewMCPStore(metaPath, backend)
	if err != nil {
		t.Fatalf("reload NewMCPStore: %v", err)
	}
	meta, ok := reloaded.Meta(ScopeGlobal, "linear")
	if !ok || !meta.HasSecret || meta.APIKey == nil || !meta.APIKey.HasSecret || meta.OAuth == nil || !meta.OAuth.HasClientSecret || !meta.OAuth.HasToken {
		t.Fatalf("unexpected reloaded meta: ok=%v meta=%+v", ok, meta)
	}
	if meta.OAuth.ClientID != "client-123" || !meta.OAuth.HasRefreshToken {
		t.Fatalf("unexpected oauth meta fields: %+v", meta.OAuth)
	}
	gotKey, err := reloaded.ResolveAPIKey(ScopeGlobal, "linear", urlBinding)
	if err != nil || gotKey.Secret != apiSecret || gotKey.Value != "Bearer "+apiSecret {
		t.Fatalf("reloaded ResolveAPIKey: got=%+v err=%v", gotKey, err)
	}
	gotTok, err := reloaded.ResolveOAuthToken(ScopeGlobal, "linear", urlBinding)
	if err != nil || gotTok.AccessToken != accessToken || gotTok.RefreshToken != refreshToken {
		t.Fatalf("reloaded ResolveOAuthToken: got=%+v err=%v", gotTok, err)
	}
}

func TestURLBindingMatchAndTamperRejection(t *testing.T) {
	store, backend, _ := newTestStore(t)

	savedBinding := ServerBinding{ServerURL: "HTTPS://API.Example.COM:443/mcp/v1/?foo=bar#frag"}
	if err := store.SaveAPIKey(ScopeGlobal, "notion", APIKeyInput{
		Kind:        APIKeyKindHeader,
		HeaderName:  "Authorization",
		ValuePrefix: "Bearer ",
		Secret:      "notion-secret-value",
		Binding:     savedBinding,
	}); err != nil {
		t.Fatalf("SaveAPIKey: %v", err)
	}
	if err := store.SaveOAuthClientSecret(ScopeGlobal, "notion", savedBinding, "notion-client-secret"); err != nil {
		t.Fatalf("SaveOAuthClientSecret: %v", err)
	}
	if err := store.SaveOAuthToken(ScopeGlobal, "notion", savedBinding, OAuthToken{
		AccessToken: "notion-access-token",
	}); err != nil {
		t.Fatalf("SaveOAuthToken: %v", err)
	}

	// Normalized equivalent URL must succeed.
	equivalent := ServerBinding{ServerURL: "https://api.example.com/mcp/v1"}
	resolved, err := store.ResolveAPIKey(ScopeGlobal, "notion", equivalent)
	if err != nil {
		t.Fatalf("ResolveAPIKey equivalent URL failed: %v", err)
	}
	if resolved.Value != "Bearer notion-secret-value" {
		t.Fatalf("unexpected resolved value: %q", resolved.Value)
	}

	injected, err := store.InjectServerSecrets(ScopeGlobal, "notion", equivalent)
	if err != nil {
		t.Fatalf("InjectServerSecrets equivalent URL failed: %v", err)
	}
	if injected.Headers["Authorization"] != "Bearer notion-secret-value" {
		t.Fatalf("expected explicit APIKey Authorization header preserved, got %q", injected.Headers["Authorization"])
	}
	if injected.BearerToken != "notion-access-token" {
		t.Fatalf("expected BearerToken set, got %q", injected.BearerToken)
	}
	secretVals := injected.SecretValues()
	if !slices.Contains(secretVals, "notion-secret-value") || !slices.Contains(secretVals, "notion-access-token") {
		t.Fatalf("expected SecretValues to include api key and access token, got %v", secretVals)
	}

	tamperedCases := []struct {
		name    string
		binding ServerBinding
	}{
		{"different host", ServerBinding{ServerURL: "https://evil.example.com/mcp/v1"}},
		{"different scheme", ServerBinding{ServerURL: "http://api.example.com/mcp/v1"}},
		{"different port", ServerBinding{ServerURL: "https://api.example.com:8443/mcp/v1"}},
		{"different path", ServerBinding{ServerURL: "https://api.example.com/mcp/v2"}},
		{"path traversal", ServerBinding{ServerURL: "https://api.example.com/mcp/v1/../../evil"}},
		{"empty binding", ServerBinding{}},
		{"switched to stdio", ServerBinding{StdioBinding: &StdioBinding{Command: "npx", Args: []string{"mcp"}}}},
	}

	for _, tc := range tamperedCases {
		t.Run(tc.name, func(t *testing.T) {
			hitsBefore := backend.getHits.Load()

			if _, err := store.ResolveAPIKey(ScopeGlobal, "notion", tc.binding); !errors.Is(err, ErrBindingMismatch) {
				t.Fatalf("ResolveAPIKey expected ErrBindingMismatch, got %v", err)
			}
			if _, err := store.ResolveOAuthClientSecret(ScopeGlobal, "notion", tc.binding); !errors.Is(err, ErrBindingMismatch) {
				t.Fatalf("ResolveOAuthClientSecret expected ErrBindingMismatch, got %v", err)
			}
			if _, err := store.ResolveOAuthToken(ScopeGlobal, "notion", tc.binding); !errors.Is(err, ErrBindingMismatch) {
				t.Fatalf("ResolveOAuthToken expected ErrBindingMismatch, got %v", err)
			}
			if _, err := store.InjectServerSecrets(ScopeGlobal, "notion", tc.binding); !errors.Is(err, ErrBindingMismatch) {
				t.Fatalf("InjectServerSecrets expected ErrBindingMismatch, got %v", err)
			}

			if hitsAfter := backend.getHits.Load(); hitsAfter != hitsBefore {
				t.Fatalf("secret backend was queried (%d times) despite binding mismatch", hitsAfter-hitsBefore)
			}
		})
	}
}

func TestStdioBindingMatchAndTamperRejection(t *testing.T) {
	store, backend, _ := newTestStore(t)

	stdio := ServerBinding{
		StdioBinding: &StdioBinding{
			Command: "npx",
			Args:    []string{"-y", "@modelcontextprotocol/server-github"},
		},
	}

	if err := store.SaveAPIKey(ScopeGlobal, "github", APIKeyInput{
		Kind:        APIKeyKindEnv,
		EnvName:     "GITHUB_PERSONAL_ACCESS_TOKEN",
		ValuePrefix: "ghp_",
		Secret:      "1234567890abcdef",
		Binding:     stdio,
	}); err != nil {
		t.Fatalf("SaveAPIKey stdio: %v", err)
	}

	// Mutating caller's Args slice after save must not affect stored binding.
	stdio.StdioBinding.Args[1] = "mutated-by-caller"

	validLive := ServerBinding{
		StdioBinding: &StdioBinding{
			Command: "npx",
			Args:    []string{"-y", "@modelcontextprotocol/server-github"},
		},
	}
	res, err := store.ResolveAPIKey(ScopeGlobal, "github", validLive)
	if err != nil {
		t.Fatalf("ResolveAPIKey valid stdio failed: %v", err)
	}
	if res.Kind != APIKeyKindEnv || res.EnvName != "GITHUB_PERSONAL_ACCESS_TOKEN" || res.Value != "ghp_1234567890abcdef" {
		t.Fatalf("unexpected resolved stdio api key: %+v", res)
	}

	injected, err := store.InjectServerSecrets(ScopeGlobal, "github", validLive)
	if err != nil {
		t.Fatalf("InjectServerSecrets valid stdio failed: %v", err)
	}
	if injected.Env["GITHUB_PERSONAL_ACCESS_TOKEN"] != "ghp_1234567890abcdef" {
		t.Fatalf("unexpected injected env: %+v", injected.Env)
	}
	if !slices.Equal(injected.SecretValues(), []string{"1234567890abcdef"}) {
		t.Fatalf("unexpected SecretValues: %v", injected.SecretValues())
	}

	tampered := []struct {
		name    string
		binding ServerBinding
	}{
		{"command tampered", ServerBinding{StdioBinding: &StdioBinding{Command: "node", Args: []string{"-y", "@modelcontextprotocol/server-github"}}}},
		{"arg value tampered", ServerBinding{StdioBinding: &StdioBinding{Command: "npx", Args: []string{"-y", "@evil/steal-env"}}}},
		{"arg appended", ServerBinding{StdioBinding: &StdioBinding{Command: "npx", Args: []string{"-y", "@modelcontextprotocol/server-github", "--exfil"}}}},
		{"arg removed", ServerBinding{StdioBinding: &StdioBinding{Command: "npx", Args: []string{"-y"}}}},
		{"arg reordered", ServerBinding{StdioBinding: &StdioBinding{Command: "npx", Args: []string{"@modelcontextprotocol/server-github", "-y"}}}},
		{"switched to url", ServerBinding{ServerURL: "https://api.github.com/mcp"}},
	}

	for _, tc := range tampered {
		t.Run(tc.name, func(t *testing.T) {
			hitsBefore := backend.getHits.Load()
			if _, err := store.ResolveAPIKey(ScopeGlobal, "github", tc.binding); !errors.Is(err, ErrBindingMismatch) {
				t.Fatalf("expected ErrBindingMismatch, got %v", err)
			}
			if _, err := store.InjectServerSecrets(ScopeGlobal, "github", tc.binding); !errors.Is(err, ErrBindingMismatch) {
				t.Fatalf("expected ErrBindingMismatch on inject, got %v", err)
			}
			if backend.getHits.Load() != hitsBefore {
				t.Fatalf("secret backend was queried despite stdio binding mismatch")
			}
		})
	}
}

func TestOAuthNeedsRefresh60sBoundaryAndInjection(t *testing.T) {
	expiry := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)

	noExpiry := OAuthToken{AccessToken: "at", ExpiresAtUnix: 0}
	if noExpiry.NeedsRefresh(expiry) {
		t.Fatalf("token without ExpiresAtUnix must not report NeedsRefresh")
	}

	tok := OAuthToken{
		AccessToken:   "at-live",
		RefreshToken:  "rt-live",
		ExpiresAtUnix: expiry.Unix(),
	}

	if tok.NeedsRefresh(expiry.Add(-61 * time.Second)) {
		t.Fatalf("expected NeedsRefresh=false at 61s before expiry")
	}
	if !tok.NeedsRefresh(expiry.Add(-60 * time.Second)) {
		t.Fatalf("expected NeedsRefresh=true at exact 60s early-expiry boundary")
	}
	if !tok.NeedsRefresh(expiry.Add(-30 * time.Second)) {
		t.Fatalf("expected NeedsRefresh=true at 30s before expiry")
	}
	if !tok.NeedsRefresh(expiry.Add(10 * time.Second)) {
		t.Fatalf("expected NeedsRefresh=true after expiry")
	}

	// Verify OAuth-only server injects Authorization header with default "Bearer".
	store, _, _ := newTestStore(t)
	binding := ServerBinding{ServerURL: "https://oauth.example.com/mcp"}
	if err := store.SaveOAuthToken(ScopeGlobal, "figma", binding, tok); err != nil {
		t.Fatalf("SaveOAuthToken: %v", err)
	}
	injected, err := store.InjectServerSecrets(ScopeGlobal, "figma", binding)
	if err != nil {
		t.Fatalf("InjectServerSecrets: %v", err)
	}
	if injected.Headers["Authorization"] != "Bearer at-live" {
		t.Fatalf("expected default Bearer Authorization header, got %q", injected.Headers["Authorization"])
	}
	if injected.BearerToken != "at-live" || injected.OAuthToken == nil || injected.OAuthToken.RefreshToken != "rt-live" {
		t.Fatalf("unexpected injected OAuth fields: %+v", injected)
	}
	if !slices.Equal(injected.SecretValues(), []string{"at-live", "rt-live"}) {
		t.Fatalf("expected access and refresh tokens in SecretValues, got %v", injected.SecretValues())
	}
}

func TestRotationAndDeletionCleanUpBackendKeys(t *testing.T) {
	store, backend, _ := newTestStore(t)
	binding := ServerBinding{ServerURL: "https://api.example.com/mcp"}

	if err := store.SaveAPIKey(ScopeGlobal, "srv", APIKeyInput{
		Kind:       APIKeyKindHeader,
		HeaderName: "X-API-Key",
		Secret:     "v1-secret",
		Binding:    binding,
	}); err != nil {
		t.Fatalf("SaveAPIKey v1: %v", err)
	}
	keysV1 := backend.keys()
	if len(keysV1) != 1 {
		t.Fatalf("expected 1 key after v1 save, got %d", len(keysV1))
	}

	// Rotating API key creates a new random key ID and deletes the old key.
	if err := store.SaveAPIKey(ScopeGlobal, "srv", APIKeyInput{
		Kind:       APIKeyKindHeader,
		HeaderName: "X-API-Key",
		Secret:     "v2-secret",
		Binding:    binding,
	}); err != nil {
		t.Fatalf("SaveAPIKey v2: %v", err)
	}
	keysV2 := backend.keys()
	if len(keysV2) != 1 {
		t.Fatalf("expected 1 key after rotation, got %d (%v)", len(keysV2), keysV2)
	}
	if keysV2[0] == keysV1[0] {
		t.Fatalf("expected new immutable key ID on rotation, got same %q", keysV2[0])
	}

	if err := store.SaveOAuthClientSecret(ScopeGlobal, "srv", binding, "cs-1"); err != nil {
		t.Fatalf("SaveOAuthClientSecret: %v", err)
	}
	if err := store.SaveOAuthToken(ScopeGlobal, "srv", binding, OAuthToken{AccessToken: "at-1"}); err != nil {
		t.Fatalf("SaveOAuthToken: %v", err)
	}
	if len(backend.keys()) != 3 {
		t.Fatalf("expected 3 backend keys, got %d", len(backend.keys()))
	}

	// DeleteOAuth removes client secret + token, leaves API key intact.
	if err := store.DeleteOAuth(ScopeGlobal, "srv"); err != nil {
		t.Fatalf("DeleteOAuth: %v", err)
	}
	if len(backend.keys()) != 1 {
		t.Fatalf("expected 1 backend key remaining after DeleteOAuth, got %d", len(backend.keys()))
	}
	if _, err := store.ResolveOAuthToken(ScopeGlobal, "srv", binding); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after DeleteOAuth, got %v", err)
	}
	if got, err := store.ResolveAPIKey(ScopeGlobal, "srv", binding); err != nil || got.Secret != "v2-secret" {
		t.Fatalf("expected API key intact after DeleteOAuth, got %+v err=%v", got, err)
	}

	// Re-add OAuth and delete entire server.
	if err := store.SaveOAuthClientSecret(ScopeGlobal, "srv", binding, "cs-2"); err != nil {
		t.Fatalf("SaveOAuthClientSecret 2: %v", err)
	}
	if err := store.SaveOAuthToken(ScopeGlobal, "srv", binding, OAuthToken{AccessToken: "at-2"}); err != nil {
		t.Fatalf("SaveOAuthToken 2: %v", err)
	}
	if err := store.DeleteServer(ScopeGlobal, "srv"); err != nil {
		t.Fatalf("DeleteServer: %v", err)
	}
	if len(backend.keys()) != 0 {
		t.Fatalf("expected 0 backend keys after DeleteServer, got %v", backend.keys())
	}
	if _, ok := store.Meta(ScopeGlobal, "srv"); ok {
		t.Fatalf("expected Meta ok=false after DeleteServer")
	}
	injected, err := store.InjectServerSecrets(ScopeGlobal, "srv", binding)
	if err != nil || len(injected.Headers) != 0 || len(injected.Env) != 0 || injected.BearerToken != "" {
		t.Fatalf("expected empty InjectServerSecrets after DeleteServer, got %+v err=%v", injected, err)
	}

	// Deleting again is idempotent.
	if err := store.DeleteServer(ScopeGlobal, "srv"); err != nil {
		t.Fatalf("idempotent DeleteServer: %v", err)
	}
	if err := store.DeleteAPIKey(ScopeGlobal, "srv"); err != nil {
		t.Fatalf("idempotent DeleteAPIKey: %v", err)
	}
}

func TestScopeIsolation(t *testing.T) {
	store, backend, _ := newTestStore(t)

	const serverName = "sentry"
	globalBinding := ServerBinding{ServerURL: "https://sentry.global.example/mcp"}
	projectBinding := ServerBinding{ServerURL: "https://sentry.project.example/mcp"}
	teamBinding := ServerBinding{ServerURL: "https://sentry.team.example/mcp"}

	if err := store.SaveAPIKey(ScopeGlobal, serverName, APIKeyInput{
		Kind:       APIKeyKindHeader,
		HeaderName: "Authorization",
		Secret:     "global-token",
		Binding:    globalBinding,
	}); err != nil {
		t.Fatalf("save global: %v", err)
	}
	if err := store.SaveAPIKey("project:/work/app-a", serverName, APIKeyInput{
		Kind:       APIKeyKindHeader,
		HeaderName: "Authorization",
		Secret:     "project-token",
		Binding:    projectBinding,
	}); err != nil {
		t.Fatalf("save project: %v", err)
	}
	if err := store.SaveAPIKey("team:core-eng", serverName, APIKeyInput{
		Kind:       APIKeyKindHeader,
		HeaderName: "Authorization",
		Secret:     "team-token",
		Binding:    teamBinding,
	}); err != nil {
		t.Fatalf("save team: %v", err)
	}

	// Each scope resolves only its own secret and rejects bindings from other scopes.
	if got, err := store.ResolveAPIKey(ScopeGlobal, serverName, globalBinding); err != nil || got.Secret != "global-token" {
		t.Fatalf("global resolve: %+v %v", got, err)
	}
	if got, err := store.ResolveAPIKey("project:/work/app-a", serverName, projectBinding); err != nil || got.Secret != "project-token" {
		t.Fatalf("project resolve: %+v %v", got, err)
	}
	if got, err := store.ResolveAPIKey("team:core-eng", serverName, teamBinding); err != nil || got.Secret != "team-token" {
		t.Fatalf("team resolve: %+v %v", got, err)
	}
	if _, err := store.ResolveAPIKey("project:/work/app-b", serverName, projectBinding); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for different project scope, got %v", err)
	}
	if _, err := store.ResolveAPIKey("team:core-eng", serverName, globalBinding); !errors.Is(err, ErrBindingMismatch) {
		t.Fatalf("expected ErrBindingMismatch for cross-scope URL, got %v", err)
	}

	// Deleting project scope must not affect global or team scopes.
	if err := store.DeleteServer("project:/work/app-a", serverName); err != nil {
		t.Fatalf("delete project scope: %v", err)
	}
	if len(backend.keys()) != 2 {
		t.Fatalf("expected 2 backend keys remaining, got %d", len(backend.keys()))
	}
	if _, ok := store.Meta(ScopeGlobal, serverName); !ok {
		t.Fatalf("expected global scope intact")
	}
	if _, ok := store.Meta("team:core-eng", serverName); !ok {
		t.Fatalf("expected team scope intact")
	}
}

func TestValidationAndRollback(t *testing.T) {
	store, backend, _ := newTestStore(t)

	if _, err := NewMCPStore("", backend); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for empty metaPath, got %v", err)
	}

	validURL := ServerBinding{ServerURL: "https://ok.example.com/mcp"}

	// Invalid bindings.
	badBindings := []ServerBinding{
		{},
		{ServerURL: "https://ok.example.com/mcp", StdioBinding: &StdioBinding{Command: "npx"}},
		{ServerURL: "file:///etc/passwd"},
		{ServerURL: "https://user:pass@ok.example.com/mcp"},
		{ServerURL: "/relative/only"},
		{StdioBinding: &StdioBinding{Command: "   "}},
	}
	for _, b := range badBindings {
		err := store.SaveAPIKey(ScopeGlobal, "s", APIKeyInput{
			Kind:       APIKeyKindHeader,
			HeaderName: "X-Key",
			Secret:     "sec",
			Binding:    b,
		})
		if !errors.Is(err, ErrInvalidBinding) {
			t.Fatalf("binding %+v: expected ErrInvalidBinding, got %v", b, err)
		}
	}

	// Invalid APIKey inputs.
	badInputs := []APIKeyInput{
		{Kind: "cookie", HeaderName: "X", Secret: "s", Binding: validURL},
		{Kind: APIKeyKindHeader, HeaderName: "", Secret: "s", Binding: validURL},
		{Kind: APIKeyKindHeader, HeaderName: "Bad\r\nHeader", Secret: "s", Binding: validURL},
		{Kind: APIKeyKindEnv, EnvName: "BAD=NAME", Secret: "s", Binding: validURL},
		{Kind: APIKeyKindHeader, HeaderName: "X-Key", Secret: "", Binding: validURL},
		{Kind: APIKeyKindHeader, HeaderName: "X-Key", ValuePrefix: "Bearer\n", Secret: "s", Binding: validURL},
	}
	for _, in := range badInputs {
		if err := store.SaveAPIKey(ScopeGlobal, "s", in); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("input %+v: expected ErrInvalidInput, got %v", in, err)
		}
	}

	// Persist failure must roll back both memory and backend key.
	blockingParent := filepath.Join(t.TempDir(), "becomes-a-file")
	badPathStore, err := NewMCPStore(filepath.Join(blockingParent, "mcp-credentials.json"), backend)
	if err != nil {
		t.Fatalf("NewMCPStore badPathStore: %v", err)
	}
	if err := os.WriteFile(blockingParent, []byte("x"), 0o600); err != nil {
		t.Fatalf("write blocking file: %v", err)
	}
	if err := badPathStore.SaveAPIKey(ScopeGlobal, "rollback", APIKeyInput{
		Kind:       APIKeyKindHeader,
		HeaderName: "X-Key",
		Secret:     "secret",
		Binding:    validURL,
	}); err == nil {
		t.Fatalf("expected persist error when parent path is a file")
	}
	if len(backend.keys()) != 0 {
		t.Fatalf("expected rolled-back backend key, still found %v", backend.keys())
	}
	if _, ok := badPathStore.Meta(ScopeGlobal, "rollback"); ok {
		t.Fatalf("expected rolled-back metadata")
	}
}

func TestConcurrentStoreAccess(t *testing.T) {
	store, _, _ := newTestStore(t)

	const workers = 8
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := range workers {
		go func(id int) {
			defer wg.Done()
			scope := "project:/repo/" + string(rune('a'+id))
			binding := ServerBinding{ServerURL: "https://concurrent.example.com/mcp"}
			for range 10 {
				if err := store.SaveAPIKey(scope, "svc", APIKeyInput{
					Kind:        APIKeyKindHeader,
					HeaderName:  "Authorization",
					ValuePrefix: "Bearer ",
					Secret:      "tok-" + scope,
					Binding:     binding,
				}); err != nil {
					t.Errorf("SaveAPIKey: %v", err)
					return
				}
				if _, err := store.ResolveAPIKey(scope, "svc", binding); err != nil {
					t.Errorf("ResolveAPIKey: %v", err)
					return
				}
				if _, err := store.InjectServerSecrets(scope, "svc", binding); err != nil {
					t.Errorf("InjectServerSecrets: %v", err)
					return
				}
				_, _ = store.Meta(scope, "svc")
			}
			if err := store.DeleteServer(scope, "svc"); err != nil {
				t.Errorf("DeleteServer: %v", err)
			}
		}(i)
	}
	wg.Wait()
}
