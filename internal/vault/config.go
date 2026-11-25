package vault

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"sable/internal/appenv"
)

const (
	vaultConfigFileName     = "vault.json"
	vaultNavigationFileName = "vault-navigation.json"
	managedVaultDirName     = "vault"
)

// VaultConfig is persisted in <dataDir>/vault.json (0600, atomic rename).
type VaultConfig struct {
	RootPath         string `json:"rootPath"`
	DisplayName      string `json:"displayName"`
	InboxPath        string `json:"inboxPath,omitempty"`
	AllowAgentWrites bool   `json:"allowAgentWrites"`
	ConfiguredAt     int64  `json:"configuredAt"`
}

// VaultIdentity uniquely identifies an active vault configuration generation
// to prevent stale UI or tool operations from acting on a switched vault.
type VaultIdentity struct {
	VaultID      string `json:"vaultId"`
	ConfiguredAt int64  `json:"configuredAt"`
}

// NavigationState stores per-vault tree expansion and reading focus in
// <dataDir>/vault-navigation.json keyed by VaultID.
type NavigationState struct {
	ExpandedDirs   []string `json:"expandedDirs,omitempty"`
	ActiveNotePath string   `json:"activeNotePath,omitempty"`
	ActiveKind     string   `json:"activeKind,omitempty"` // "file" | "folder"
	ScrollOffset   float64  `json:"scrollOffset,omitempty"`
	UpdatedAt      int64    `json:"updatedAt,omitempty"`
}

// DefaultDataDir returns the environment-isolated Sable data directory
// (~/.sable, ~/.sable-dev, or ~/.sable-test).
func DefaultDataDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, appenv.DataDirName()), nil
}

// ManagedVaultPath returns the default managed vault path under dataDir.
func ManagedVaultPath(dataDir string) string {
	return filepath.Join(dataDir, managedVaultDirName)
}

// ComputeVaultID returns the canonical SHA-256 hex identity for a canonical root.
func ComputeVaultID(canonicalRoot string) string {
	sum := sha256.Sum256([]byte(filepath.Clean(canonicalRoot)))
	return hex.EncodeToString(sum[:])
}

// ConfigStore manages atomic persistence of vault.json and vault-navigation.json
// and enforces monotonic configuredAt generations and identity checks.
type ConfigStore struct {
	dataDir string

	mu               sync.RWMutex
	lastConfiguredAt int64
	cachedCfg        *VaultConfig
	cachedIdentity   *VaultIdentity
	loaded           bool
}

// NewConfigStore creates a ConfigStore rooted at dataDir.
// If dataDir is empty, DefaultDataDir() is resolved.
func NewConfigStore(dataDir string) (*ConfigStore, error) {
	if strings.TrimSpace(dataDir) == "" {
		var err error
		dataDir, err = DefaultDataDir()
		if err != nil {
			return nil, err
		}
	}
	return &ConfigStore{dataDir: filepath.Clean(dataDir)}, nil
}

// DataDir returns the store's data directory.
func (s *ConfigStore) DataDir() string {
	return s.dataDir
}

func (s *ConfigStore) configPath() string {
	return filepath.Join(s.dataDir, vaultConfigFileName)
}

func (s *ConfigStore) navigationPath() string {
	return filepath.Join(s.dataDir, vaultNavigationFileName)
}

// LoadConfig reads vault.json. Returns (nil, nil) when no vault is configured.
func (s *ConfigStore) LoadConfig() (*VaultConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadConfigLocked()
}

func (s *ConfigStore) loadConfigLocked() (*VaultConfig, error) {
	data, err := os.ReadFile(s.configPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.cachedCfg = nil
			s.cachedIdentity = nil
			s.loaded = true
			return nil, nil
		}
		return nil, err
	}
	var cfg VaultConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse %s: %w", vaultConfigFileName, err)
	}
	if cfg.ConfiguredAt > s.lastConfiguredAt {
		s.lastConfiguredAt = cfg.ConfiguredAt
	}
	if strings.TrimSpace(cfg.RootPath) == "" {
		s.cachedCfg = nil
		s.cachedIdentity = nil
		s.loaded = true
		return nil, nil
	}
	cp := cfg
	s.cachedCfg = &cp
	s.cachedIdentity = identityFromConfig(cfg)
	s.loaded = true
	return &cp, nil
}

func identityFromConfig(cfg VaultConfig) *VaultIdentity {
	if strings.TrimSpace(cfg.RootPath) == "" {
		return nil
	}
	canonical := cfg.RootPath
	if resolved, err := CanonicalRoot(cfg.RootPath); err == nil {
		canonical = resolved
	} else if abs, err := filepath.Abs(cfg.RootPath); err == nil {
		canonical = filepath.Clean(abs)
	}
	return &VaultIdentity{
		VaultID:      ComputeVaultID(canonical),
		ConfiguredAt: cfg.ConfiguredAt,
	}
}

// SaveConfig validates and persists cfg atomically (0600), assigning a strictly
// monotonic ConfiguredAt timestamp.
func (s *ConfigStore) SaveConfig(cfg VaultConfig) (VaultConfig, VaultIdentity, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.loaded {
		_, _ = s.loadConfigLocked()
	}

	canonical, err := CanonicalRoot(cfg.RootPath)
	if err != nil {
		return VaultConfig{}, VaultIdentity{}, err
	}
	cfg.RootPath = canonical
	if strings.TrimSpace(cfg.DisplayName) == "" {
		cfg.DisplayName = filepath.Base(canonical)
	}
	if cfg.InboxPath != "" {
		normInbox, err := NormalizeRelativePath(cfg.InboxPath)
		if err != nil {
			return VaultConfig{}, VaultIdentity{}, fmt.Errorf("invalid inboxPath: %w", err)
		}
		cfg.InboxPath = normInbox
	}

	now := time.Now().UnixMilli()
	if now <= s.lastConfiguredAt {
		now = s.lastConfiguredAt + 1
	}
	cfg.ConfiguredAt = now

	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return VaultConfig{}, VaultIdentity{}, err
	}
	raw = append(raw, '\n')
	if err := atomicWriteFile(s.configPath(), raw, 0o600); err != nil {
		return VaultConfig{}, VaultIdentity{}, err
	}

	s.lastConfiguredAt = cfg.ConfiguredAt
	cp := cfg
	id := VaultIdentity{
		VaultID:      ComputeVaultID(canonical),
		ConfiguredAt: cfg.ConfiguredAt,
	}
	s.cachedCfg = &cp
	s.cachedIdentity = &id
	s.loaded = true
	return cp, id, nil
}

// ClearConfig removes vault.json and clears the active configuration while
// preserving the monotonic generation counter in memory.
func (s *ConfigStore) ClearConfig() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.Remove(s.configPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	s.lastConfiguredAt++
	s.cachedCfg = nil
	s.cachedIdentity = nil
	s.loaded = true
	return nil
}

// Identity returns the active VaultIdentity or ErrVaultNotConfigured.
func (s *ConfigStore) Identity() (VaultIdentity, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.loaded {
		if _, err := s.loadConfigLocked(); err != nil {
			return VaultIdentity{}, err
		}
	}
	if s.cachedIdentity == nil {
		return VaultIdentity{}, ErrVaultNotConfigured
	}
	return *s.cachedIdentity, nil
}

// AssertIdentity verifies that id matches the active vault's VaultID and
// ConfiguredAt generation.
func (s *ConfigStore) AssertIdentity(id VaultIdentity) error {
	current, err := s.Identity()
	if err != nil {
		return err
	}
	if id.VaultID == "" || id.ConfiguredAt <= 0 {
		return fmt.Errorf("%w: empty vault identity", ErrStaleIdentity)
	}
	if id.VaultID != current.VaultID || id.ConfiguredAt != current.ConfiguredAt {
		return fmt.Errorf("%w: expected (%s, %d), got (%s, %d)",
			ErrStaleIdentity, current.VaultID, current.ConfiguredAt, id.VaultID, id.ConfiguredAt)
	}
	return nil
}

// LoadNavigation loads persisted navigation state for a specific vaultId.
func (s *ConfigStore) LoadNavigation(vaultID string) (NavigationState, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	all, err := s.readNavigationMapLocked()
	if err != nil {
		return NavigationState{}, err
	}
	st := all[vaultID]
	st.ExpandedDirs = slices.Clone(st.ExpandedDirs)
	return st, nil
}

// LoadAllNavigation returns all persisted per-vault navigation states.
func (s *ConfigStore) LoadAllNavigation() (map[string]NavigationState, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	all, err := s.readNavigationMapLocked()
	if err != nil {
		return nil, err
	}
	out := make(map[string]NavigationState, len(all))
	for k, v := range all {
		v.ExpandedDirs = slices.Clone(v.ExpandedDirs)
		out[k] = v
	}
	return out, nil
}

// SaveNavigation persists navigation state for vaultID into vault-navigation.json.
func (s *ConfigStore) SaveNavigation(vaultID string, state NavigationState) error {
	if strings.TrimSpace(vaultID) == "" {
		return fmt.Errorf("%w: vaultId is required", ErrInvalidPath)
	}
	cleanDirs := make([]string, 0, len(state.ExpandedDirs))
	seen := make(map[string]struct{}, len(state.ExpandedDirs))
	for _, d := range state.ExpandedDirs {
		norm, err := NormalizeRelativePath(d)
		if err != nil {
			continue
		}
		if _, dup := seen[norm]; dup {
			continue
		}
		seen[norm] = struct{}{}
		cleanDirs = append(cleanDirs, norm)
	}
	slices.Sort(cleanDirs)
	state.ExpandedDirs = cleanDirs

	if state.ActiveNotePath != "" {
		norm, err := NormalizeRelativePath(state.ActiveNotePath)
		if err != nil {
			return fmt.Errorf("invalid activeNotePath: %w", err)
		}
		state.ActiveNotePath = norm
	}
	if state.ActiveKind != "" && state.ActiveKind != "file" && state.ActiveKind != "folder" {
		return fmt.Errorf("%w: activeKind must be file or folder", ErrInvalidPath)
	}
	if state.UpdatedAt == 0 {
		state.UpdatedAt = time.Now().UnixMilli()
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	all, err := s.readNavigationMapLocked()
	if err != nil {
		return err
	}
	all[vaultID] = state
	raw, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	return atomicWriteFile(s.navigationPath(), raw, 0o600)
}

func (s *ConfigStore) readNavigationMapLocked() (map[string]NavigationState, error) {
	data, err := os.ReadFile(s.navigationPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]NavigationState{}, nil
		}
		return nil, err
	}
	var all map[string]NavigationState
	if err := json.Unmarshal(data, &all); err != nil {
		return nil, fmt.Errorf("parse %s: %w", vaultNavigationFileName, err)
	}
	if all == nil {
		all = map[string]NavigationState{}
	}
	return all, nil
}

// atomicWriteFile writes data to a temporary file in the same directory,
// sets permissions, syncs, and atomically renames over target.
func atomicWriteFile(target string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".sable-vault-cfg-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := f.Chmod(perm); err != nil {
		_ = f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, target); err != nil {
		return err
	}
	cleanup = false
	return nil
}
