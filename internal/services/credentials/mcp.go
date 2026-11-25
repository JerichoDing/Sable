package credentials

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	// ScopeGlobal is the default credential scope for user-wide personal MCP servers.
	ScopeGlobal = "global"

	// OAuthRefreshLeeway is the early-expiry window before an OAuth access token
	// is considered due for proactive refresh.
	OAuthRefreshLeeway = 60 * time.Second

	keyIDPrefix        = "sable.mcp."
	indexFormatVersion = 1
)

var (
	// ErrBindingMismatch is returned when a live MCP server's URL or stdio
	// command/args do not match the binding recorded when the credential was saved.
	ErrBindingMismatch = errors.New("mcp credential binding mismatch")

	// ErrInvalidBinding is returned when a credential binding is empty, malformed,
	// or specifies both URL and stdio bindings simultaneously.
	ErrInvalidBinding = errors.New("invalid mcp credential binding")

	// ErrInvalidInput is returned when required credential parameters are missing
	// or malformed.
	ErrInvalidInput = errors.New("invalid mcp credential input")
)

// APIKeyKind specifies how an API key secret is injected into an MCP server.
type APIKeyKind string

const (
	APIKeyKindHeader APIKeyKind = "header"
	APIKeyKindEnv    APIKeyKind = "env"
)

// StdioBinding binds a credential to an exact stdio MCP command and argument list.
type StdioBinding struct {
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
}

// ServerBinding binds a credential to either a normalized HTTP/SSE/StreamableHTTP
// MCP server URL or an exact stdio command/args tuple.
type ServerBinding struct {
	ServerURL    string        `json:"serverUrl,omitempty"`
	StdioBinding *StdioBinding `json:"stdioBinding,omitempty"`
}

// APIKeyInput carries the parameters required to save an MCP API key credential.
type APIKeyInput struct {
	Kind        APIKeyKind
	HeaderName  string
	EnvName     string
	ValuePrefix string
	Secret      string
	Binding     ServerBinding
}

// APIKeyMeta is safe, non-secret metadata describing a stored API key credential.
type APIKeyMeta struct {
	Kind        APIKeyKind    `json:"kind"`
	HeaderName  string        `json:"headerName,omitempty"`
	EnvName     string        `json:"envName,omitempty"`
	ValuePrefix string        `json:"valuePrefix,omitempty"`
	HasSecret   bool          `json:"hasSecret"`
	Binding     ServerBinding `json:"binding"`
	UpdatedAt   time.Time     `json:"updatedAt"`
}

// ResolvedAPIKey is a verified API key ready for runtime injection.
type ResolvedAPIKey struct {
	Kind        APIKeyKind
	HeaderName  string
	EnvName     string
	ValuePrefix string
	Secret      string
	Value       string
}

// OAuthToken holds an MCP server's OAuth token bundle. Sensitive token fields
// are persisted exclusively in SecretBackend and never written to the JSON index.
type OAuthToken struct {
	AccessToken           string `json:"accessToken"`
	RefreshToken          string `json:"refreshToken,omitempty"`
	TokenType             string `json:"tokenType,omitempty"`
	Scope                 string `json:"scope,omitempty"`
	ExpiresAtUnix         int64  `json:"expiresAtUnix,omitempty"`
	ClientID              string `json:"clientId,omitempty"`
	AuthorizationEndpoint string `json:"authorizationEndpoint,omitempty"`
	TokenEndpoint         string `json:"tokenEndpoint,omitempty"`
}

// NeedsRefresh reports whether the token has expired or will expire within
// OAuthRefreshLeeway (60 seconds). Tokens with ExpiresAtUnix <= 0 never trigger
// proactive expiry refresh.
func (t OAuthToken) NeedsRefresh(now time.Time) bool {
	return t.ExpiresAtUnix > 0 && now.Add(OAuthRefreshLeeway).Unix() >= t.ExpiresAtUnix
}

// OAuthCredentialMeta is safe, non-secret metadata describing stored OAuth
// credentials for an MCP server.
type OAuthCredentialMeta struct {
	HasClientSecret       bool           `json:"hasClientSecret"`
	HasToken              bool           `json:"hasToken"`
	HasRefreshToken       bool           `json:"hasRefreshToken,omitempty"`
	TokenType             string         `json:"tokenType,omitempty"`
	Scope                 string         `json:"scope,omitempty"`
	ExpiresAtUnix         int64          `json:"expiresAtUnix,omitempty"`
	ClientID              string         `json:"clientId,omitempty"`
	AuthorizationEndpoint string         `json:"authorizationEndpoint,omitempty"`
	TokenEndpoint         string         `json:"tokenEndpoint,omitempty"`
	ClientSecretBinding   *ServerBinding `json:"clientSecretBinding,omitempty"`
	TokenBinding          *ServerBinding `json:"tokenBinding,omitempty"`
	UpdatedAt             time.Time      `json:"updatedAt,omitempty"`
}

// ServerCredentialMeta aggregates safe, non-secret metadata for an MCP server's
// stored credentials, suitable for config responses and UI display.
type ServerCredentialMeta struct {
	Scope      string               `json:"scope"`
	ServerName string               `json:"serverName"`
	APIKey     *APIKeyMeta          `json:"apiKey,omitempty"`
	OAuth      *OAuthCredentialMeta `json:"oauth,omitempty"`
	HasSecret  bool                 `json:"hasSecret"`
}

// InjectedSecrets holds runtime credentials resolved for an MCP server after
// binding verification, along with the raw secret values for output redaction.
type InjectedSecrets struct {
	Headers     map[string]string
	Env         map[string]string
	BearerToken string
	OAuthToken  *OAuthToken

	secrets []string
}

// SecretValues returns a defensive copy of all raw secret strings resolved for
// this server so callers can redact them from logs and tool output.
func (s InjectedSecrets) SecretValues() []string {
	if len(s.secrets) == 0 {
		return nil
	}
	out := make([]string, len(s.secrets))
	copy(out, s.secrets)
	return out
}

type indexFile struct {
	Version int                                 `json:"version"`
	Scopes  map[string]map[string]*serverRecord `json:"scopes"`
}

type serverRecord struct {
	APIKey            *apiKeyRecord            `json:"apiKey,omitempty"`
	OAuthClientSecret *oauthClientSecretRecord `json:"oauthClientSecret,omitempty"`
	OAuthToken        *oauthTokenRecord        `json:"oauthToken,omitempty"`
}

type apiKeyRecord struct {
	KeyID       string        `json:"keyId"`
	Kind        APIKeyKind    `json:"kind"`
	HeaderName  string        `json:"headerName,omitempty"`
	EnvName     string        `json:"envName,omitempty"`
	ValuePrefix string        `json:"valuePrefix,omitempty"`
	Binding     ServerBinding `json:"binding"`
	UpdatedAt   time.Time     `json:"updatedAt"`
}

type oauthClientSecretRecord struct {
	KeyID     string        `json:"keyId"`
	Binding   ServerBinding `json:"binding"`
	UpdatedAt time.Time     `json:"updatedAt"`
}

type oauthTokenRecord struct {
	KeyID                 string        `json:"keyId"`
	TokenType             string        `json:"tokenType,omitempty"`
	Scope                 string        `json:"scope,omitempty"`
	ExpiresAtUnix         int64         `json:"expiresAtUnix,omitempty"`
	ClientID              string        `json:"clientId,omitempty"`
	AuthorizationEndpoint string        `json:"authorizationEndpoint,omitempty"`
	TokenEndpoint         string        `json:"tokenEndpoint,omitempty"`
	HasRefreshToken       bool          `json:"hasRefreshToken,omitempty"`
	Binding               ServerBinding `json:"binding"`
	UpdatedAt             time.Time     `json:"updatedAt"`
}

// MCPStore manages MCP API keys, OAuth client secrets, and OAuth tokens.
//
// Secret payloads are stored solely in SecretBackend under random immutable key
// IDs ("sable.mcp.<randomHex>"). Non-secret metadata and anti-hijack server
// bindings are persisted atomically to a mode-0600 JSON index file.
type MCPStore struct {
	mu       sync.RWMutex
	metaPath string
	backend  SecretBackend
	index    indexFile
}

// NewMCPStore opens or initializes an MCPStore backed by metaPath and backend.
// When backend is nil, SystemSecrets() (mygo.Secrets) is used.
func NewMCPStore(metaPath string, backend SecretBackend) (*MCPStore, error) {
	metaPath = strings.TrimSpace(metaPath)
	if metaPath == "" {
		return nil, fmt.Errorf("%w: metaPath is required", ErrInvalidInput)
	}
	if backend == nil {
		backend = SystemSecrets()
	}

	idx := indexFile{
		Version: indexFormatVersion,
		Scopes:  make(map[string]map[string]*serverRecord),
	}

	data, err := os.ReadFile(metaPath)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("read mcp credential index: %w", err)
		}
	} else if len(strings.TrimSpace(string(data))) > 0 {
		if err := json.Unmarshal(data, &idx); err != nil {
			return nil, fmt.Errorf("parse mcp credential index: %w", err)
		}
		if idx.Version == 0 {
			idx.Version = indexFormatVersion
		}
		if idx.Scopes == nil {
			idx.Scopes = make(map[string]map[string]*serverRecord)
		}
	}

	return &MCPStore{
		metaPath: metaPath,
		backend:  backend,
		index:    idx,
	}, nil
}

// NormalizeServerURL canonicalizes an HTTP/HTTPS MCP server URL to
// scheme + lowercase host (without default port) + cleaned path, stripping
// query parameters and fragments.
func NormalizeServerURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("%w: empty server url", ErrInvalidBinding)
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("%w: parse server url: %v", ErrInvalidBinding, err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("%w: unsupported url scheme %q", ErrInvalidBinding, u.Scheme)
	}
	if u.User != nil {
		return "", fmt.Errorf("%w: server url must not contain userinfo", ErrInvalidBinding)
	}
	hostname := strings.ToLower(u.Hostname())
	if hostname == "" {
		return "", fmt.Errorf("%w: server url missing host", ErrInvalidBinding)
	}
	port := u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	var host string
	if port != "" {
		host = net.JoinHostPort(hostname, port)
	} else if strings.Contains(hostname, ":") {
		host = "[" + hostname + "]"
	} else {
		host = hostname
	}

	cleanedPath := "/"
	if u.Path != "" {
		cleanedPath = path.Clean(u.Path)
		if !strings.HasPrefix(cleanedPath, "/") {
			cleanedPath = "/" + cleanedPath
		}
	}

	return scheme + "://" + host + cleanedPath, nil
}

func normalizeBinding(b ServerBinding) (ServerBinding, error) {
	hasURL := strings.TrimSpace(b.ServerURL) != ""
	hasStdio := b.StdioBinding != nil
	if hasURL == hasStdio {
		return ServerBinding{}, fmt.Errorf("%w: exactly one of serverUrl or stdioBinding must be set", ErrInvalidBinding)
	}
	if hasURL {
		normURL, err := NormalizeServerURL(b.ServerURL)
		if err != nil {
			return ServerBinding{}, err
		}
		return ServerBinding{ServerURL: normURL}, nil
	}
	if strings.TrimSpace(b.StdioBinding.Command) == "" {
		return ServerBinding{}, fmt.Errorf("%w: stdio command is required", ErrInvalidBinding)
	}
	return ServerBinding{
		StdioBinding: &StdioBinding{
			Command: b.StdioBinding.Command,
			Args:    cloneStrings(b.StdioBinding.Args),
		},
	}, nil
}

func bindingsEqual(stored, live ServerBinding) bool {
	normStored, err := normalizeBinding(stored)
	if err != nil {
		return false
	}
	normLive, err := normalizeBinding(live)
	if err != nil {
		return false
	}
	if normStored.ServerURL != "" || normLive.ServerURL != "" {
		return normStored.ServerURL != "" && normStored.ServerURL == normLive.ServerURL
	}
	if normStored.StdioBinding == nil || normLive.StdioBinding == nil {
		return false
	}
	return normStored.StdioBinding.Command == normLive.StdioBinding.Command &&
		slices.Equal(normStored.StdioBinding.Args, normLive.StdioBinding.Args)
}

func verifyBinding(stored, live ServerBinding) error {
	if !bindingsEqual(stored, live) {
		return ErrBindingMismatch
	}
	return nil
}

func validateScopeServer(scope, serverName string) (string, string, error) {
	scope = strings.TrimSpace(scope)
	serverName = strings.TrimSpace(serverName)
	if scope == "" {
		return "", "", fmt.Errorf("%w: scope is required", ErrInvalidInput)
	}
	if serverName == "" {
		return "", "", fmt.Errorf("%w: serverName is required", ErrInvalidInput)
	}
	return scope, serverName, nil
}

func validateAPIKeyInput(in APIKeyInput) (APIKeyInput, ServerBinding, error) {
	binding, err := normalizeBinding(in.Binding)
	if err != nil {
		return APIKeyInput{}, ServerBinding{}, err
	}
	if in.Secret == "" {
		return APIKeyInput{}, ServerBinding{}, fmt.Errorf("%w: api key secret is required", ErrInvalidInput)
	}
	if containsControl(in.ValuePrefix) {
		return APIKeyInput{}, ServerBinding{}, fmt.Errorf("%w: valuePrefix contains control characters", ErrInvalidInput)
	}

	out := APIKeyInput{
		Kind:        in.Kind,
		ValuePrefix: in.ValuePrefix,
		Secret:      in.Secret,
		Binding:     binding,
	}

	switch in.Kind {
	case APIKeyKindHeader:
		h := strings.TrimSpace(in.HeaderName)
		if h == "" || containsControl(h) || strings.ContainsRune(h, ':') {
			return APIKeyInput{}, ServerBinding{}, fmt.Errorf("%w: invalid headerName", ErrInvalidInput)
		}
		out.HeaderName = h
	case APIKeyKindEnv:
		e := strings.TrimSpace(in.EnvName)
		if e == "" || containsControl(e) || strings.ContainsRune(e, '=') {
			return APIKeyInput{}, ServerBinding{}, fmt.Errorf("%w: invalid envName", ErrInvalidInput)
		}
		out.EnvName = e
	default:
		return APIKeyInput{}, ServerBinding{}, fmt.Errorf("%w: unsupported api key kind %q", ErrInvalidInput, in.Kind)
	}

	return out, binding, nil
}

func containsControl(s string) bool {
	return strings.ContainsAny(s, "\r\n\x00")
}

// SaveAPIKey stores an API key secret in SecretBackend and records its binding
// and non-secret metadata in the index file.
func (s *MCPStore) SaveAPIKey(scope, serverName string, input APIKeyInput) error {
	scope, serverName, err := validateScopeServer(scope, serverName)
	if err != nil {
		return err
	}
	clean, binding, err := validateAPIKeyInput(input)
	if err != nil {
		return err
	}

	keyID, err := newKeyID()
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.backend.Set(keyID, []byte(clean.Secret)); err != nil {
		return fmt.Errorf("store api key secret: %w", err)
	}

	rec, createdScope, createdServer := s.ensureRecordLocked(scope, serverName)
	prev := rec.APIKey
	rec.APIKey = &apiKeyRecord{
		KeyID:       keyID,
		Kind:        clean.Kind,
		HeaderName:  clean.HeaderName,
		EnvName:     clean.EnvName,
		ValuePrefix: clean.ValuePrefix,
		Binding:     cloneBinding(binding),
		UpdatedAt:   time.Now().UTC(),
	}

	if err := s.persistLocked(); err != nil {
		rec.APIKey = prev
		s.cleanupEmptyLocked(scope, serverName, createdScope, createdServer)
		_ = s.deleteBackendKey(keyID)
		return err
	}

	if prev != nil && prev.KeyID != "" {
		_ = s.deleteBackendKey(prev.KeyID)
	}
	return nil
}

// ResolveAPIKey verifies binding against the stored API key record and returns
// the resolved secret and formatted value. Returns ErrBindingMismatch if the
// live server URL or stdio command/args were tampered with.
func (s *MCPStore) ResolveAPIKey(scope, serverName string, binding ServerBinding) (ResolvedAPIKey, error) {
	scope, serverName, err := validateScopeServer(scope, serverName)
	if err != nil {
		return ResolvedAPIKey{}, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	rec := s.getRecordLocked(scope, serverName)
	if rec == nil || rec.APIKey == nil {
		return ResolvedAPIKey{}, ErrNotFound
	}
	if err := verifyBinding(rec.APIKey.Binding, binding); err != nil {
		return ResolvedAPIKey{}, err
	}

	raw, err := s.backend.Get(rec.APIKey.KeyID)
	if err != nil {
		return ResolvedAPIKey{}, err
	}
	secret := string(raw)
	return ResolvedAPIKey{
		Kind:        rec.APIKey.Kind,
		HeaderName:  rec.APIKey.HeaderName,
		EnvName:     rec.APIKey.EnvName,
		ValuePrefix: rec.APIKey.ValuePrefix,
		Secret:      secret,
		Value:       rec.APIKey.ValuePrefix + secret,
	}, nil
}

// DeleteAPIKey removes the stored API key secret and metadata for a server.
func (s *MCPStore) DeleteAPIKey(scope, serverName string) error {
	scope, serverName, err := validateScopeServer(scope, serverName)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	rec := s.getRecordLocked(scope, serverName)
	if rec == nil || rec.APIKey == nil {
		return nil
	}
	if err := s.deleteBackendKey(rec.APIKey.KeyID); err != nil {
		return err
	}
	rec.APIKey = nil
	s.pruneRecordLocked(scope, serverName)
	return s.persistLocked()
}

// SaveOAuthClientSecret stores an OAuth client secret in SecretBackend bound to
// the specified MCP server endpoint.
func (s *MCPStore) SaveOAuthClientSecret(scope, serverName string, binding ServerBinding, clientSecret string) error {
	scope, serverName, err := validateScopeServer(scope, serverName)
	if err != nil {
		return err
	}
	normBinding, err := normalizeBinding(binding)
	if err != nil {
		return err
	}
	if clientSecret == "" {
		return fmt.Errorf("%w: oauth client secret is required", ErrInvalidInput)
	}

	keyID, err := newKeyID()
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.backend.Set(keyID, []byte(clientSecret)); err != nil {
		return fmt.Errorf("store oauth client secret: %w", err)
	}

	rec, createdScope, createdServer := s.ensureRecordLocked(scope, serverName)
	prev := rec.OAuthClientSecret
	rec.OAuthClientSecret = &oauthClientSecretRecord{
		KeyID:     keyID,
		Binding:   cloneBinding(normBinding),
		UpdatedAt: time.Now().UTC(),
	}

	if err := s.persistLocked(); err != nil {
		rec.OAuthClientSecret = prev
		s.cleanupEmptyLocked(scope, serverName, createdScope, createdServer)
		_ = s.deleteBackendKey(keyID)
		return err
	}

	if prev != nil && prev.KeyID != "" {
		_ = s.deleteBackendKey(prev.KeyID)
	}
	return nil
}

// ResolveOAuthClientSecret verifies binding and returns the stored OAuth client
// secret. Returns ErrBindingMismatch if binding does not match.
func (s *MCPStore) ResolveOAuthClientSecret(scope, serverName string, binding ServerBinding) (string, error) {
	scope, serverName, err := validateScopeServer(scope, serverName)
	if err != nil {
		return "", err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	rec := s.getRecordLocked(scope, serverName)
	if rec == nil || rec.OAuthClientSecret == nil {
		return "", ErrNotFound
	}
	if err := verifyBinding(rec.OAuthClientSecret.Binding, binding); err != nil {
		return "", err
	}
	raw, err := s.backend.Get(rec.OAuthClientSecret.KeyID)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// SaveOAuthToken stores an OAuth token bundle in SecretBackend and records
// non-secret OAuth metadata and server binding in the index file.
func (s *MCPStore) SaveOAuthToken(scope, serverName string, binding ServerBinding, token OAuthToken) error {
	scope, serverName, err := validateScopeServer(scope, serverName)
	if err != nil {
		return err
	}
	normBinding, err := normalizeBinding(binding)
	if err != nil {
		return err
	}
	if token.AccessToken == "" {
		return fmt.Errorf("%w: oauth access token is required", ErrInvalidInput)
	}

	payload, err := json.Marshal(token)
	if err != nil {
		return fmt.Errorf("encode oauth token: %w", err)
	}
	keyID, err := newKeyID()
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.backend.Set(keyID, payload); err != nil {
		return fmt.Errorf("store oauth token: %w", err)
	}

	rec, createdScope, createdServer := s.ensureRecordLocked(scope, serverName)
	prev := rec.OAuthToken
	rec.OAuthToken = &oauthTokenRecord{
		KeyID:                 keyID,
		TokenType:             token.TokenType,
		Scope:                 token.Scope,
		ExpiresAtUnix:         token.ExpiresAtUnix,
		ClientID:              token.ClientID,
		AuthorizationEndpoint: token.AuthorizationEndpoint,
		TokenEndpoint:         token.TokenEndpoint,
		HasRefreshToken:       token.RefreshToken != "",
		Binding:               cloneBinding(normBinding),
		UpdatedAt:             time.Now().UTC(),
	}

	if err := s.persistLocked(); err != nil {
		rec.OAuthToken = prev
		s.cleanupEmptyLocked(scope, serverName, createdScope, createdServer)
		_ = s.deleteBackendKey(keyID)
		return err
	}

	if prev != nil && prev.KeyID != "" {
		_ = s.deleteBackendKey(prev.KeyID)
	}
	return nil
}

// ResolveOAuthToken verifies binding and returns the stored OAuth token bundle.
// Returns ErrBindingMismatch if binding does not match.
func (s *MCPStore) ResolveOAuthToken(scope, serverName string, binding ServerBinding) (OAuthToken, error) {
	scope, serverName, err := validateScopeServer(scope, serverName)
	if err != nil {
		return OAuthToken{}, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	rec := s.getRecordLocked(scope, serverName)
	if rec == nil || rec.OAuthToken == nil {
		return OAuthToken{}, ErrNotFound
	}
	if err := verifyBinding(rec.OAuthToken.Binding, binding); err != nil {
		return OAuthToken{}, err
	}

	raw, err := s.backend.Get(rec.OAuthToken.KeyID)
	if err != nil {
		return OAuthToken{}, err
	}
	var token OAuthToken
	if err := json.Unmarshal(raw, &token); err != nil {
		return OAuthToken{}, fmt.Errorf("decode oauth token: %w", err)
	}
	return token, nil
}

// DeleteOAuth removes both the OAuth client secret and OAuth token bundle for
// the specified server from SecretBackend and the metadata index.
func (s *MCPStore) DeleteOAuth(scope, serverName string) error {
	scope, serverName, err := validateScopeServer(scope, serverName)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	rec := s.getRecordLocked(scope, serverName)
	if rec == nil || (rec.OAuthClientSecret == nil && rec.OAuthToken == nil) {
		return nil
	}

	var errs []error
	changed := false
	if rec.OAuthClientSecret != nil {
		if err := s.deleteBackendKey(rec.OAuthClientSecret.KeyID); err != nil {
			errs = append(errs, err)
		} else {
			rec.OAuthClientSecret = nil
			changed = true
		}
	}
	if rec.OAuthToken != nil {
		if err := s.deleteBackendKey(rec.OAuthToken.KeyID); err != nil {
			errs = append(errs, err)
		} else {
			rec.OAuthToken = nil
			changed = true
		}
	}
	if changed {
		s.pruneRecordLocked(scope, serverName)
		if err := s.persistLocked(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// DeleteServer removes all credentials (API key, OAuth client secret, and OAuth
// token) and metadata associated with (scope, serverName).
func (s *MCPStore) DeleteServer(scope, serverName string) error {
	scope, serverName, err := validateScopeServer(scope, serverName)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	rec := s.getRecordLocked(scope, serverName)
	if rec == nil {
		return nil
	}

	var errs []error
	changed := false
	if rec.APIKey != nil {
		if err := s.deleteBackendKey(rec.APIKey.KeyID); err != nil {
			errs = append(errs, err)
		} else {
			rec.APIKey = nil
			changed = true
		}
	}
	if rec.OAuthClientSecret != nil {
		if err := s.deleteBackendKey(rec.OAuthClientSecret.KeyID); err != nil {
			errs = append(errs, err)
		} else {
			rec.OAuthClientSecret = nil
			changed = true
		}
	}
	if rec.OAuthToken != nil {
		if err := s.deleteBackendKey(rec.OAuthToken.KeyID); err != nil {
			errs = append(errs, err)
		} else {
			rec.OAuthToken = nil
			changed = true
		}
	}
	if changed {
		s.pruneRecordLocked(scope, serverName)
		if err := s.persistLocked(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Meta returns safe, non-secret credential metadata for (scope, serverName).
// The boolean result is false if no credentials are stored for that server.
func (s *MCPStore) Meta(scope, serverName string) (ServerCredentialMeta, bool) {
	scope = strings.TrimSpace(scope)
	serverName = strings.TrimSpace(serverName)
	if scope == "" || serverName == "" {
		return ServerCredentialMeta{}, false
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	rec := s.getRecordLocked(scope, serverName)
	if rec == nil {
		return ServerCredentialMeta{}, false
	}

	meta := ServerCredentialMeta{
		Scope:      scope,
		ServerName: serverName,
	}

	if rec.APIKey != nil {
		meta.APIKey = &APIKeyMeta{
			Kind:        rec.APIKey.Kind,
			HeaderName:  rec.APIKey.HeaderName,
			EnvName:     rec.APIKey.EnvName,
			ValuePrefix: rec.APIKey.ValuePrefix,
			HasSecret:   rec.APIKey.KeyID != "",
			Binding:     cloneBinding(rec.APIKey.Binding),
			UpdatedAt:   rec.APIKey.UpdatedAt,
		}
		if meta.APIKey.HasSecret {
			meta.HasSecret = true
		}
	}

	if rec.OAuthClientSecret != nil || rec.OAuthToken != nil {
		om := &OAuthCredentialMeta{}
		if rec.OAuthClientSecret != nil {
			om.HasClientSecret = rec.OAuthClientSecret.KeyID != ""
			b := cloneBinding(rec.OAuthClientSecret.Binding)
			om.ClientSecretBinding = &b
			om.UpdatedAt = rec.OAuthClientSecret.UpdatedAt
			if om.HasClientSecret {
				meta.HasSecret = true
			}
		}
		if rec.OAuthToken != nil {
			om.HasToken = rec.OAuthToken.KeyID != ""
			om.HasRefreshToken = rec.OAuthToken.HasRefreshToken
			om.TokenType = rec.OAuthToken.TokenType
			om.Scope = rec.OAuthToken.Scope
			om.ExpiresAtUnix = rec.OAuthToken.ExpiresAtUnix
			om.ClientID = rec.OAuthToken.ClientID
			om.AuthorizationEndpoint = rec.OAuthToken.AuthorizationEndpoint
			om.TokenEndpoint = rec.OAuthToken.TokenEndpoint
			b := cloneBinding(rec.OAuthToken.Binding)
			om.TokenBinding = &b
			if rec.OAuthToken.UpdatedAt.After(om.UpdatedAt) {
				om.UpdatedAt = rec.OAuthToken.UpdatedAt
			}
			if om.HasToken {
				meta.HasSecret = true
			}
		}
		meta.OAuth = om
	}

	return meta, true
}

// InjectServerSecrets verifies the live server binding against all stored
// credentials for (scope, serverName) and resolves runtime headers, env vars,
// bearer token, and redaction secret values for Sidecar injection.
//
// If no credentials exist for the server, it returns an empty InjectedSecrets
// and nil error. If any stored credential's binding does not match the live
// binding, it fails closed with ErrBindingMismatch without reading secrets.
func (s *MCPStore) InjectServerSecrets(scope, serverName string, binding ServerBinding) (InjectedSecrets, error) {
	scope, serverName, err := validateScopeServer(scope, serverName)
	if err != nil {
		return InjectedSecrets{}, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	rec := s.getRecordLocked(scope, serverName)
	if rec == nil {
		return InjectedSecrets{}, nil
	}

	// Verify all bindings up front before touching the secret backend.
	if rec.APIKey != nil {
		if err := verifyBinding(rec.APIKey.Binding, binding); err != nil {
			return InjectedSecrets{}, err
		}
	}
	if rec.OAuthClientSecret != nil {
		if err := verifyBinding(rec.OAuthClientSecret.Binding, binding); err != nil {
			return InjectedSecrets{}, err
		}
	}
	if rec.OAuthToken != nil {
		if err := verifyBinding(rec.OAuthToken.Binding, binding); err != nil {
			return InjectedSecrets{}, err
		}
	}

	var out InjectedSecrets
	addSecret := func(val string) {
		if val == "" || slices.Contains(out.secrets, val) {
			return
		}
		out.secrets = append(out.secrets, val)
	}

	if rec.APIKey != nil {
		raw, err := s.backend.Get(rec.APIKey.KeyID)
		if err != nil {
			return InjectedSecrets{}, err
		}
		secret := string(raw)
		formatted := rec.APIKey.ValuePrefix + secret
		switch rec.APIKey.Kind {
		case APIKeyKindHeader:
			if out.Headers == nil {
				out.Headers = make(map[string]string)
			}
			out.Headers[rec.APIKey.HeaderName] = formatted
		case APIKeyKindEnv:
			if out.Env == nil {
				out.Env = make(map[string]string)
			}
			out.Env[rec.APIKey.EnvName] = formatted
		}
		addSecret(secret)
	}

	if rec.OAuthToken != nil {
		raw, err := s.backend.Get(rec.OAuthToken.KeyID)
		if err != nil {
			return InjectedSecrets{}, err
		}
		var tok OAuthToken
		if err := json.Unmarshal(raw, &tok); err != nil {
			return InjectedSecrets{}, fmt.Errorf("decode oauth token: %w", err)
		}
		tokCopy := tok
		out.OAuthToken = &tokCopy
		out.BearerToken = tok.AccessToken
		if tok.AccessToken != "" && !hasHeaderCaseInsensitive(out.Headers, "Authorization") {
			if out.Headers == nil {
				out.Headers = make(map[string]string)
			}
			scheme := strings.TrimSpace(tok.TokenType)
			if scheme == "" {
				scheme = "Bearer"
			}
			out.Headers["Authorization"] = scheme + " " + tok.AccessToken
		}
		addSecret(tok.AccessToken)
		addSecret(tok.RefreshToken)
	}

	return out, nil
}

func hasHeaderCaseInsensitive(headers map[string]string, target string) bool {
	for k := range headers {
		if strings.EqualFold(k, target) {
			return true
		}
	}
	return false
}

func (s *MCPStore) getRecordLocked(scope, serverName string) *serverRecord {
	servers := s.index.Scopes[scope]
	if servers == nil {
		return nil
	}
	return servers[serverName]
}

func (s *MCPStore) ensureRecordLocked(scope, serverName string) (rec *serverRecord, createdScope, createdServer bool) {
	servers := s.index.Scopes[scope]
	if servers == nil {
		servers = make(map[string]*serverRecord)
		s.index.Scopes[scope] = servers
		createdScope = true
	}
	rec = servers[serverName]
	if rec == nil {
		rec = &serverRecord{}
		servers[serverName] = rec
		createdServer = true
	}
	return rec, createdScope, createdServer
}

func (s *MCPStore) cleanupEmptyLocked(scope, serverName string, createdScope, createdServer bool) {
	if createdServer {
		if servers := s.index.Scopes[scope]; servers != nil {
			delete(servers, serverName)
		}
	}
	if createdScope {
		if servers := s.index.Scopes[scope]; len(servers) == 0 {
			delete(s.index.Scopes, scope)
		}
	}
}

func (s *MCPStore) pruneRecordLocked(scope, serverName string) {
	servers := s.index.Scopes[scope]
	if servers == nil {
		return
	}
	rec := servers[serverName]
	if rec == nil {
		return
	}
	if rec.APIKey == nil && rec.OAuthClientSecret == nil && rec.OAuthToken == nil {
		delete(servers, serverName)
	}
	if len(servers) == 0 {
		delete(s.index.Scopes, scope)
	}
}

func (s *MCPStore) deleteBackendKey(keyID string) error {
	if keyID == "" {
		return nil
	}
	err := s.backend.Delete(keyID)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

func (s *MCPStore) persistLocked() error {
	dir := filepath.Dir(s.metaPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create credential metadata directory: %w", err)
	}
	data, err := json.MarshalIndent(s.index, "", "  ")
	if err != nil {
		return fmt.Errorf("encode credential metadata: %w", err)
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, ".mcp-credentials-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp credential metadata: %w", err)
	}
	tmpName := tmp.Name()
	success := false
	defer func() {
		if !success {
			_ = os.Remove(tmpName)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod credential metadata: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write credential metadata: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync credential metadata: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close credential metadata: %w", err)
	}
	if err := os.Rename(tmpName, s.metaPath); err != nil {
		return fmt.Errorf("commit credential metadata: %w", err)
	}
	success = true
	return nil
}

func newKeyID() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("generate credential key id: %w", err)
	}
	return keyIDPrefix + hex.EncodeToString(buf[:]), nil
}

func cloneBinding(b ServerBinding) ServerBinding {
	out := ServerBinding{ServerURL: b.ServerURL}
	if b.StdioBinding != nil {
		out.StdioBinding = &StdioBinding{
			Command: b.StdioBinding.Command,
			Args:    cloneStrings(b.StdioBinding.Args),
		}
	}
	return out
}

func cloneStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}
