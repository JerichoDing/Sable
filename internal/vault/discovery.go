package vault

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// CandidateSource indicates how a vault candidate was discovered.
const (
	CandidateSourceObsidian = "obsidian"
	CandidateSourceManaged  = "managed"
)

// VaultCandidate represents an auto-discovered Obsidian vault or Sable's
// managed default vault.
type VaultCandidate struct {
	RootPath    string `json:"rootPath"`
	DisplayName string `json:"displayName"`
	Source      string `json:"source"`
	HasObsidian bool   `json:"hasObsidian"`
	IsOpen      bool   `json:"isOpen,omitempty"`
	Timestamp   int64  `json:"timestamp,omitempty"`
	Exists      bool   `json:"exists"`
}

// DiscoveryOptions configures vault auto-discovery. Zero values resolve
// platform defaults.
type DiscoveryOptions struct {
	// DataDir is the Sable data directory used for the managed default vault
	// (<DataDir>/vault). If empty, DefaultDataDir() is used.
	DataDir string
	// ObsidianJSONPath overrides the platform obsidian.json path (useful in tests).
	ObsidianJSONPath string
	// GOOS overrides runtime.GOOS for platform path resolution (useful in tests).
	GOOS string
	// HomeDir overrides os.UserHomeDir for platform path resolution (useful in tests).
	HomeDir string
	// EnvLookup overrides os.Getenv for APPDATA / XDG_CONFIG_HOME (useful in tests).
	EnvLookup func(string) string
}

type obsidianRegistry struct {
	Vaults map[string]obsidianRegistryEntry `json:"vaults"`
}

type obsidianRegistryEntry struct {
	Path string `json:"path"`
	TS   int64  `json:"ts"`
	Open bool   `json:"open"`
}

// ObsidianConfigPath returns the platform default path to Obsidian's
// obsidian.json registry file.
func ObsidianConfigPath(opts DiscoveryOptions) (string, error) {
	if strings.TrimSpace(opts.ObsidianJSONPath) != "" {
		return filepath.Clean(opts.ObsidianJSONPath), nil
	}
	goos := opts.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	home := opts.HomeDir
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return "", err
		}
	}
	getenv := opts.EnvLookup
	if getenv == nil {
		getenv = os.Getenv
	}
	switch goos {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "obsidian", "obsidian.json"), nil
	case "windows":
		appData := strings.TrimSpace(getenv("APPDATA"))
		if appData == "" {
			appData = filepath.Join(home, "AppData", "Roaming")
		}
		return filepath.Join(appData, "obsidian", "obsidian.json"), nil
	default:
		xdg := strings.TrimSpace(getenv("XDG_CONFIG_HOME"))
		if xdg == "" {
			xdg = filepath.Join(home, ".config")
		}
		return filepath.Join(xdg, "obsidian", "obsidian.json"), nil
	}
}

// DiscoverCandidates parses Obsidian's obsidian.json registry, validates that
// each registered path is a real non-symlink directory, checks for .obsidian
// presence, merges Sable's managed default vault (<dataDir>/vault), and returns
// a deduplicated, deterministically sorted slice.
func DiscoverCandidates(opts DiscoveryOptions) ([]VaultCandidate, error) {
	byPath := make(map[string]VaultCandidate)

	obsPath, err := ObsidianConfigPath(opts)
	if err == nil && obsPath != "" {
		if raw, readErr := os.ReadFile(obsPath); readErr == nil {
			var reg obsidianRegistry
			if json.Unmarshal(raw, &reg) == nil && len(reg.Vaults) > 0 {
				for _, entry := range reg.Vaults {
					p := strings.TrimSpace(entry.Path)
					if p == "" {
						continue
					}
					canonical, err := CanonicalRoot(p)
					if err != nil {
						// Skip nonexistent, non-directory, or symlink roots.
						continue
					}
					cand := VaultCandidate{
						RootPath:    canonical,
						DisplayName: filepath.Base(canonical),
						Source:      CandidateSourceObsidian,
						HasObsidian: hasObsidianDir(canonical),
						IsOpen:      entry.Open,
						Timestamp:   entry.TS,
						Exists:      true,
					}
					if prev, ok := byPath[canonical]; ok {
						cand.IsOpen = cand.IsOpen || prev.IsOpen
						if prev.Timestamp > cand.Timestamp {
							cand.Timestamp = prev.Timestamp
						}
						cand.HasObsidian = cand.HasObsidian || prev.HasObsidian
					}
					byPath[canonical] = cand
				}
			}
		}
	}

	// Merge managed default vault (<dataDir>/vault).
	dataDir := strings.TrimSpace(opts.DataDir)
	if dataDir == "" {
		if d, derr := DefaultDataDir(); derr == nil {
			dataDir = d
		}
	}
	if dataDir != "" {
		managedPath, exists, ok := resolveManagedVaultPath(dataDir)
		if ok {
			if existing, dup := byPath[managedPath]; dup {
				// Keep Obsidian metadata if already registered, preserve managed availability.
				existing.Exists = exists
				byPath[managedPath] = existing
			} else {
				byPath[managedPath] = VaultCandidate{
					RootPath:    managedPath,
					DisplayName: "Sable Vault",
					Source:      CandidateSourceManaged,
					HasObsidian: exists && hasObsidianDir(managedPath),
					Exists:      exists,
				}
			}
		}
	}

	out := make([]VaultCandidate, 0, len(byPath))
	for _, c := range byPath {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.IsOpen != b.IsOpen {
			return a.IsOpen
		}
		if a.Timestamp != b.Timestamp {
			return a.Timestamp > b.Timestamp
		}
		if a.HasObsidian != b.HasObsidian {
			return a.HasObsidian
		}
		if a.Source != b.Source {
			// Prefer discovered Obsidian vaults over unconfigured managed default when tied.
			return a.Source == CandidateSourceObsidian
		}
		if cmp := compareNatural(a.DisplayName, b.DisplayName); cmp != 0 {
			return cmp < 0
		}
		return a.RootPath < b.RootPath
	})
	return out, nil
}

// AuthorizeCandidate re-runs discovery and verifies that rootPath corresponds
// to an authorized discovered candidate (preventing arbitrary path injection).
func AuthorizeCandidate(rootPath string, opts DiscoveryOptions) (*VaultCandidate, error) {
	if strings.TrimSpace(rootPath) == "" {
		return nil, fmt.Errorf("%w: empty vault candidate path", ErrPermissionDenied)
	}
	candidates, err := DiscoverCandidates(opts)
	if err != nil {
		return nil, err
	}
	target, err := canonicalizeCandidateQuery(rootPath)
	if err != nil {
		return nil, err
	}
	for _, c := range candidates {
		if c.RootPath == target {
			cp := c
			return &cp, nil
		}
	}
	return nil, fmt.Errorf("%w: %s is not a discovered vault candidate", ErrPermissionDenied, rootPath)
}

func resolveManagedVaultPath(dataDir string) (canonical string, exists bool, ok bool) {
	managed := ManagedVaultPath(dataDir)
	abs, err := filepath.Abs(managed)
	if err != nil {
		return "", false, false
	}
	abs = filepath.Clean(abs)
	info, err := os.Lstat(abs)
	if err == nil {
		if isSymlinkMode(info.Mode()) || !info.IsDir() {
			return "", false, false
		}
		resolved, evalErr := filepath.EvalSymlinks(abs)
		if evalErr != nil {
			return "", false, false
		}
		return filepath.Clean(resolved), true, true
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", false, false
	}
	// Directory does not exist yet; canonicalize its existing parent if possible
	// so macOS /var -> /private/var matches consistently.
	parent := filepath.Dir(abs)
	if evalParent, evalErr := filepath.EvalSymlinks(parent); evalErr == nil {
		return filepath.Join(filepath.Clean(evalParent), filepath.Base(abs)), false, true
	}
	return abs, false, true
}

func canonicalizeCandidateQuery(rootPath string) (string, error) {
	abs, err := filepath.Abs(rootPath)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalidPath, err)
	}
	clean := filepath.Clean(abs)
	info, err := os.Lstat(clean)
	if err == nil {
		if isSymlinkMode(info.Mode()) {
			return "", fmt.Errorf("%w: candidate root cannot be a symlink", ErrSymlinkRejected)
		}
		if !info.IsDir() {
			return "", fmt.Errorf("%w: candidate root is not a directory", ErrInvalidPath)
		}
		resolved, evalErr := filepath.EvalSymlinks(clean)
		if evalErr != nil {
			return "", fmt.Errorf("%w: %v", ErrVaultUnavailable, evalErr)
		}
		return filepath.Clean(resolved), nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("%w: %v", ErrVaultUnavailable, err)
	}
	// Allow matching an uncreated managed vault candidate.
	parent := filepath.Dir(clean)
	if evalParent, evalErr := filepath.EvalSymlinks(parent); evalErr == nil {
		return filepath.Join(filepath.Clean(evalParent), filepath.Base(clean)), nil
	}
	return clean, nil
}

func hasObsidianDir(root string) bool {
	p := filepath.Join(root, ".obsidian")
	info, err := os.Lstat(p)
	if err != nil || isSymlinkMode(info.Mode()) {
		return false
	}
	return info.IsDir()
}
