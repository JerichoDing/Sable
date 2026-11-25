package vault

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ServiceOptions configures a high-level vault Service.
type ServiceOptions struct {
	DataDir             string
	Discovery           DiscoveryOptions
	WatcherFactory      WatcherFactory
	WatchOptions        WatchOptions
	DisableAutoWatch    bool
	PresentationTimeout time.Duration
	WikiLinkIndexTTL    time.Duration
	DirectoryCacheCap   int
	DirectoryCacheTTL   time.Duration
}

// VaultStatus is a snapshot of the active vault's configuration and availability.
type VaultStatus struct {
	Configured bool           `json:"configured"`
	Available  bool           `json:"available"`
	Config     *VaultConfig   `json:"config,omitempty"`
	Identity   *VaultIdentity `json:"identity,omitempty"`
	Error      string         `json:"error,omitempty"`
}

// Service coordinates configuration, discovery, identity checks, directory
// listing, document CRUD, WikiLink resolution, media handling, file watching,
// and Agent-to-UI presentation for the active Obsidian Vault.
type Service struct {
	store        *ConfigStore
	discovery    DiscoveryOptions
	lister       *DirectoryLister
	wikilinks    *WikiLinkIndex
	watcher      *VaultWatcher
	presentation *PresentationCoordinator
	autoWatch    bool

	mu sync.RWMutex
}

// NewService constructs a vault Service. If a vault is already configured and
// reachable on disk (and DisableAutoWatch is false), recursive watching starts
// automatically.
func NewService(opts ServiceOptions) (*Service, error) {
	store, err := NewConfigStore(opts.DataDir)
	if err != nil {
		return nil, err
	}
	disc := opts.Discovery
	if strings.TrimSpace(disc.DataDir) == "" {
		disc.DataDir = store.DataDir()
	}

	lister := NewDirectoryLister(opts.DirectoryCacheCap, opts.DirectoryCacheTTL)
	wikilinks := NewWikiLinkIndex(opts.WikiLinkIndexTTL)
	pres := NewPresentationCoordinator(opts.PresentationTimeout)

	svc := &Service{
		store:        store,
		discovery:    disc,
		lister:       lister,
		wikilinks:    wikilinks,
		presentation: pres,
		autoWatch:    !opts.DisableAutoWatch,
	}
	svc.watcher = NewVaultWatcher(opts.WatcherFactory, opts.WatchOptions, func(_ []WatchEvent) {
		svc.invalidateCaches()
	})

	cfg, err := store.LoadConfig()
	if err != nil {
		return nil, err
	}
	if cfg != nil && svc.autoWatch {
		if _, rootErr := CanonicalRoot(cfg.RootPath); rootErr == nil {
			_ = svc.watcher.Start(cfg.RootPath)
		}
	}
	return svc, nil
}

// Close stops background watching, cancels in-flight WikiLink indexing, and
// cancels any pending UI presentation handshakes.
func (s *Service) Close() error {
	s.watcher.Stop()
	s.wikilinks.Close()
	s.lister.Invalidate("")
	s.presentation.CancelAll("vault service closed")
	return nil
}

// WikiLinks returns the underlying WikiLinkIndex for the service.
func (s *Service) WikiLinks() *WikiLinkIndex {
	return s.wikilinks
}

// Store returns the underlying ConfigStore.
func (s *Service) Store() *ConfigStore {
	return s.store
}

// Presentation returns the PresentationCoordinator used for vault_open handshakes.
func (s *Service) Presentation() *PresentationCoordinator {
	return s.presentation
}

// SubscribeWatch subscribes to debounced watch event batches for the active vault.
func (s *Service) SubscribeWatch() (<-chan []WatchEvent, func()) {
	return s.watcher.Subscribe()
}

// StartWatching begins watching the currently configured vault.
func (s *Service) StartWatching() error {
	root, err := s.activeCanonicalRoot()
	if err != nil {
		return err
	}
	return s.watcher.Start(root)
}

// StopWatching stops any active filesystem watch.
func (s *Service) StopWatching() {
	s.watcher.Stop()
}

// Config returns the active VaultConfig, or (nil, nil) if unconfigured.
func (s *Service) Config() (*VaultConfig, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.store.LoadConfig()
}

// Identity returns the active VaultIdentity or ErrVaultNotConfigured.
func (s *Service) Identity() (VaultIdentity, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.store.Identity()
}

// AssertIdentity verifies id matches the active vault's VaultID and ConfiguredAt.
func (s *Service) AssertIdentity(id VaultIdentity) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.store.AssertIdentity(id)
}

// Status returns a non-throwing status snapshot for the active vault.
func (s *Service) Status() VaultStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()

	cfg, err := s.store.LoadConfig()
	if err != nil {
		return VaultStatus{Error: err.Error()}
	}
	if cfg == nil {
		return VaultStatus{Configured: false, Available: false}
	}
	id, idErr := s.store.Identity()
	st := VaultStatus{
		Configured: true,
		Config:     cfg,
	}
	if idErr == nil {
		cp := id
		st.Identity = &cp
	}
	if _, rootErr := CanonicalRoot(cfg.RootPath); rootErr != nil {
		st.Available = false
		st.Error = rootErr.Error()
		return st
	}
	st.Available = true
	return st
}

// DiscoverCandidates returns deduplicated, sorted Obsidian and managed vault candidates.
func (s *Service) DiscoverCandidates() ([]VaultCandidate, error) {
	return DiscoverCandidates(s.discovery)
}

// SelectCandidate re-runs discovery to authorize rootPath, initializes the
// managed default directory if needed, saves the active VaultConfig, resets
// caches, and restarts watching.
func (s *Service) SelectCandidate(rootPath string) (VaultConfig, VaultIdentity, error) {
	cand, err := AuthorizeCandidate(rootPath, s.discovery)
	if err != nil {
		return VaultConfig{}, VaultIdentity{}, err
	}
	if cand.Source == CandidateSourceManaged && !cand.Exists {
		if mkErr := os.MkdirAll(cand.RootPath, 0o755); mkErr != nil {
			return VaultConfig{}, VaultIdentity{}, fmt.Errorf("create managed vault directory: %w", mkErr)
		}
	}

	s.mu.Lock()
	prevCfg, _ := s.store.LoadConfig()
	allowWrites := false
	inboxPath := ""
	if prevCfg != nil {
		if prevCanon, cerr := CanonicalRoot(prevCfg.RootPath); cerr == nil && prevCanon == cand.RootPath {
			allowWrites = prevCfg.AllowAgentWrites
			inboxPath = prevCfg.InboxPath
		}
	}
	cfg := VaultConfig{
		RootPath:         cand.RootPath,
		DisplayName:      cand.DisplayName,
		InboxPath:        inboxPath,
		AllowAgentWrites: allowWrites,
	}
	saved, id, err := s.store.SaveConfig(cfg)
	s.mu.Unlock()
	if err != nil {
		return VaultConfig{}, VaultIdentity{}, err
	}

	s.onVaultSwitched(saved.RootPath)
	return saved, id, nil
}

// Configure sets the active vault configuration directly (e.g. from a native
// folder picker or settings update). AllowAgentWrites defaults to false on the
// zero-value struct unless explicitly set to true.
func (s *Service) Configure(cfg VaultConfig) (VaultConfig, VaultIdentity, error) {
	s.mu.Lock()
	saved, id, err := s.store.SaveConfig(cfg)
	s.mu.Unlock()
	if err != nil {
		return VaultConfig{}, VaultIdentity{}, err
	}
	s.onVaultSwitched(saved.RootPath)
	return saved, id, nil
}

// SetAllowAgentWrites updates AllowAgentWrites on the active vault.
func (s *Service) SetAllowAgentWrites(allow bool) (VaultConfig, VaultIdentity, error) {
	s.mu.Lock()
	cfg, err := s.store.LoadConfig()
	if err != nil {
		s.mu.Unlock()
		return VaultConfig{}, VaultIdentity{}, err
	}
	if cfg == nil {
		s.mu.Unlock()
		return VaultConfig{}, VaultIdentity{}, ErrVaultNotConfigured
	}
	next := *cfg
	next.AllowAgentWrites = allow
	saved, id, err := s.store.SaveConfig(next)
	s.mu.Unlock()
	if err != nil {
		return VaultConfig{}, VaultIdentity{}, err
	}
	return saved, id, nil
}

// ClearVault unconfigures the active vault, stops watching, clears caches, and
// cancels any pending presentations.
func (s *Service) ClearVault() error {
	s.watcher.Stop()
	s.mu.Lock()
	err := s.store.ClearConfig()
	s.mu.Unlock()
	s.invalidateCaches()
	s.presentation.CancelAll("active vault cleared")
	return err
}

// LoadNavigation loads persisted NavigationState for the active vault.
func (s *Service) LoadNavigation() (NavigationState, error) {
	id, err := s.Identity()
	if err != nil {
		return NavigationState{}, err
	}
	return s.store.LoadNavigation(id.VaultID)
}

// SaveNavigation saves NavigationState for the active vault.
func (s *Service) SaveNavigation(state NavigationState) error {
	id, err := s.Identity()
	if err != nil {
		return err
	}
	return s.store.SaveNavigation(id.VaultID, state)
}

// LoadNavigationFor loads persisted NavigationState for a specific vaultId.
func (s *Service) LoadNavigationFor(vaultID string) (NavigationState, error) {
	return s.store.LoadNavigation(vaultID)
}

// SaveNavigationFor saves NavigationState for a specific vaultId.
func (s *Service) SaveNavigationFor(vaultID string, state NavigationState) error {
	return s.store.SaveNavigation(vaultID, state)
}

// ListDirectory lists visible folders and Markdown notes under rel in the active vault.
func (s *Service) ListDirectory(rel, cursor string, limit int) (DirectoryPage, error) {
	root, err := s.activeCanonicalRoot()
	if err != nil {
		return DirectoryPage{}, err
	}
	return s.lister.ListDirectory(root, rel, cursor, limit)
}

// ReadDocument reads a Markdown note in the active vault.
func (s *Service) ReadDocument(rel string) (Document, error) {
	root, err := s.activeCanonicalRoot()
	if err != nil {
		return Document{}, err
	}
	return ReadDocument(root, rel)
}

// WriteDocument writes a Markdown note in the active vault with SHA-256
// optimistic concurrency control and invalidates caches on success.
func (s *Service) WriteDocument(req WriteDocumentRequest) (WriteDocumentResult, error) {
	root, err := s.activeCanonicalRoot()
	if err != nil {
		return WriteDocumentResult{}, err
	}
	res, err := WriteDocument(root, req)
	if err == nil {
		s.invalidateCaches()
	}
	return res, err
}

// CreateUntitled creates an Untitled YYYY-MM-DD[ N].md note in dirRel inside the
// active vault and invalidates caches on success.
func (s *Service) CreateUntitled(dirRel string) (Document, error) {
	root, err := s.activeCanonicalRoot()
	if err != nil {
		return Document{}, err
	}
	doc, err := CreateUntitled(root, dirRel, time.Now())
	if err == nil {
		s.invalidateCaches()
	}
	return doc, err
}

// CreateFolder creates a subdirectory inside the active vault and invalidates caches.
func (s *Service) CreateFolder(rel string) (string, error) {
	root, err := s.activeCanonicalRoot()
	if err != nil {
		return "", err
	}
	created, err := CreateFolder(root, rel)
	if err == nil {
		s.invalidateCaches()
	}
	return created, err
}

// Rename renames or moves a note or folder inside the active vault and invalidates caches.
func (s *Service) Rename(oldRel, newRel string) (string, error) {
	root, err := s.activeCanonicalRoot()
	if err != nil {
		return "", err
	}
	moved, err := Rename(root, oldRel, newRel)
	if err == nil {
		s.invalidateCaches()
	}
	return moved, err
}

// Delete removes a note or folder inside the active vault and invalidates caches.
func (s *Service) Delete(rel string) error {
	root, err := s.activeCanonicalRoot()
	if err != nil {
		return err
	}
	err = Delete(root, rel)
	if err == nil {
		s.invalidateCaches()
	}
	return err
}

// ResolveWikiLink resolves a WikiLink target relative to sourcePath in the active vault.
func (s *Service) ResolveWikiLink(sourcePath, rawTarget string) (WikiLinkResolution, error) {
	root, err := s.activeCanonicalRoot()
	if err != nil {
		return WikiLinkResolution{}, err
	}
	return s.wikilinks.ResolveWikiLink(root, sourcePath, rawTarget)
}

// ResolveMedia safely loads a local vault image referenced from notePath.
func (s *Service) ResolveMedia(notePath, src string) (MediaAsset, error) {
	root, err := s.activeCanonicalRoot()
	if err != nil {
		return MediaAsset{}, err
	}
	return ResolveMedia(root, notePath, src)
}

// SavePastedImage validates and saves a pasted image into the active vault's
// configured attachment directory (or <noteDir>/assets/).
func (s *Service) SavePastedImage(notePath string, data []byte, mime string) (SavedMedia, error) {
	root, err := s.activeCanonicalRoot()
	if err != nil {
		return SavedMedia{}, err
	}
	saved, err := SavePastedImage(root, notePath, data, mime)
	if err == nil {
		s.lister.Invalidate(root)
	}
	return saved, err
}

// PresentDocument validates the active vault and target Markdown document, then
// dispatches a presentation handshake via PresentationCoordinator.
func (s *Service) PresentDocument(ctx context.Context, sessionID, runID, relPath, heading string) (PresentationAck, error) {
	return s.PresentTarget(ctx, sessionID, runID, "file", relPath, heading)
}

// PresentTarget validates the active vault and target ("file" or "folder"),
// then dispatches a presentation handshake via PresentationCoordinator.
func (s *Service) PresentTarget(ctx context.Context, sessionID, runID, kind, relPath, heading string) (PresentationAck, error) {
	root, id, err := s.activeRootAndIdentity()
	if err != nil {
		return PresentationAck{}, err
	}
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind == "" {
		kind = "file"
	}
	var normRel string
	switch kind {
	case "file":
		normRel, err = validatePresentableNote(root, relPath)
		if err != nil {
			return PresentationAck{}, err
		}
	case "folder":
		normRel, err = validatePresentableFolder(root, relPath)
		if err != nil {
			return PresentationAck{}, err
		}
		heading = ""
	default:
		return PresentationAck{}, fmt.Errorf("%w: unsupported vault.open kind %q", ErrInvalidPath, kind)
	}
	return s.presentation.Present(ctx, PresentationRequest{
		SessionID:    sessionID,
		RunID:        runID,
		VaultID:      id.VaultID,
		ConfiguredAt: id.ConfiguredAt,
		Kind:         kind,
		RelativePath: normRel,
		Heading:      strings.TrimSpace(heading),
	})
}

// WithIdentity returns a ScopedService that enforces AssertIdentity(id) on
// every operation to prevent stale UI or tool actions from operating across a
// vault switch.
func (s *Service) WithIdentity(id VaultIdentity) *ScopedService {
	return &ScopedService{svc: s, id: id}
}

// ScopedService executes Service operations guarded by a pinned VaultIdentity.
type ScopedService struct {
	svc *Service
	id  VaultIdentity
}

func (g *ScopedService) root() (string, error) {
	g.svc.mu.RLock()
	defer g.svc.mu.RUnlock()
	if err := g.svc.store.AssertIdentity(g.id); err != nil {
		return "", err
	}
	cfg, err := g.svc.store.LoadConfig()
	if err != nil {
		return "", err
	}
	if cfg == nil {
		return "", ErrVaultNotConfigured
	}
	return CanonicalRoot(cfg.RootPath)
}

func (g *ScopedService) ListDirectory(rel, cursor string, limit int) (DirectoryPage, error) {
	root, err := g.root()
	if err != nil {
		return DirectoryPage{}, err
	}
	return g.svc.lister.ListDirectory(root, rel, cursor, limit)
}

func (g *ScopedService) ReadDocument(rel string) (Document, error) {
	root, err := g.root()
	if err != nil {
		return Document{}, err
	}
	return ReadDocument(root, rel)
}

func (g *ScopedService) WriteDocument(req WriteDocumentRequest) (WriteDocumentResult, error) {
	root, err := g.root()
	if err != nil {
		return WriteDocumentResult{}, err
	}
	res, err := WriteDocument(root, req)
	if err == nil {
		g.svc.invalidateCaches()
	}
	return res, err
}

func (g *ScopedService) CreateUntitled(dirRel string) (Document, error) {
	root, err := g.root()
	if err != nil {
		return Document{}, err
	}
	doc, err := CreateUntitled(root, dirRel, time.Now())
	if err == nil {
		g.svc.invalidateCaches()
	}
	return doc, err
}

func (g *ScopedService) CreateFolder(rel string) (string, error) {
	root, err := g.root()
	if err != nil {
		return "", err
	}
	created, err := CreateFolder(root, rel)
	if err == nil {
		g.svc.invalidateCaches()
	}
	return created, err
}

func (g *ScopedService) Rename(oldRel, newRel string) (string, error) {
	root, err := g.root()
	if err != nil {
		return "", err
	}
	moved, err := Rename(root, oldRel, newRel)
	if err == nil {
		g.svc.invalidateCaches()
	}
	return moved, err
}

func (g *ScopedService) Delete(rel string) error {
	root, err := g.root()
	if err != nil {
		return err
	}
	err = Delete(root, rel)
	if err == nil {
		g.svc.invalidateCaches()
	}
	return err
}

func (g *ScopedService) ResolveWikiLink(sourcePath, rawTarget string) (WikiLinkResolution, error) {
	root, err := g.root()
	if err != nil {
		return WikiLinkResolution{}, err
	}
	return g.svc.wikilinks.ResolveWikiLink(root, sourcePath, rawTarget)
}

func (g *ScopedService) ResolveMedia(notePath, src string) (MediaAsset, error) {
	root, err := g.root()
	if err != nil {
		return MediaAsset{}, err
	}
	return ResolveMedia(root, notePath, src)
}

func (g *ScopedService) SavePastedImage(notePath string, data []byte, mime string) (SavedMedia, error) {
	root, err := g.root()
	if err != nil {
		return SavedMedia{}, err
	}
	saved, err := SavePastedImage(root, notePath, data, mime)
	if err == nil {
		g.svc.lister.Invalidate(root)
	}
	return saved, err
}

func (g *ScopedService) SaveNavigation(state NavigationState) error {
	if err := g.svc.AssertIdentity(g.id); err != nil {
		return err
	}
	return g.svc.store.SaveNavigation(g.id.VaultID, state)
}

func (s *Service) activeCanonicalRoot() (string, error) {
	root, _, err := s.activeRootAndIdentity()
	return root, err
}

func (s *Service) activeRootAndIdentity() (string, VaultIdentity, error) {
	s.mu.RLock()
	cfg, err := s.store.LoadConfig()
	id, idErr := s.store.Identity()
	s.mu.RUnlock()

	if err != nil {
		return "", VaultIdentity{}, err
	}
	if cfg == nil {
		return "", VaultIdentity{}, ErrVaultNotConfigured
	}
	if idErr != nil {
		return "", VaultIdentity{}, idErr
	}
	canonical, err := CanonicalRoot(cfg.RootPath)
	if err != nil {
		return "", VaultIdentity{}, err
	}
	return canonical, id, nil
}

func (s *Service) invalidateCaches() {
	s.lister.Invalidate("")
	s.wikilinks.Invalidate()
}

func (s *Service) onVaultSwitched(canonicalRoot string) {
	s.invalidateCaches()
	s.presentation.CancelAll("active vault switched")
	if s.autoWatch {
		if err := s.watcher.Start(canonicalRoot); err != nil {
			s.watcher.Stop()
		}
	}
}

func validatePresentableFolder(canonicalRoot, relPath string) (string, error) {
	absDir, normDir, _, err := SafeResolveDir(canonicalRoot, relPath)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(absDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("%w: %s", ErrNotFound, normDir)
		}
		if errors.Is(err, os.ErrPermission) {
			return "", fmt.Errorf("%w: %s", ErrPermissionDenied, normDir)
		}
		return "", err
	}
	if isSymlinkMode(info.Mode()) {
		return "", fmt.Errorf("%w: %s", ErrSymlinkRejected, normDir)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%w: %s is not a directory", ErrInvalidPath, normDir)
	}
	if err := VerifyNoSymlinkEscape(canonicalRoot, absDir); err != nil {
		return "", err
	}
	return normDir, nil
}

func validatePresentableNote(canonicalRoot, relPath string) (string, error) {
	absPath, normRel, _, info, err := SafeResolveExisting(canonicalRoot, relPath)
	if err != nil {
		return "", err
	}
	if !hasMarkdownExt(normRel) {
		return "", fmt.Errorf("%w: vault.open only supports .md notes", ErrInvalidPath)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%w: %s is not a regular file", ErrInvalidPath, normRel)
	}
	if info.Size() > MaxDocumentBytes {
		return "", fmt.Errorf("%w: %s exceeds %d bytes", ErrTooLarge, normRel, MaxDocumentBytes)
	}
	if err := VerifyNoSymlinkEscape(canonicalRoot, absPath); err != nil {
		return "", err
	}
	_ = filepath.Clean(absPath)
	return normRel, nil
}

// IsVaultError reports whether err matches one of the structured vault sentinel errors.
func IsVaultError(err error) bool {
	return errors.Is(err, ErrVaultNotConfigured) ||
		errors.Is(err, ErrVaultUnavailable) ||
		errors.Is(err, ErrPermissionDenied) ||
		errors.Is(err, ErrSymlinkRejected) ||
		errors.Is(err, ErrReadOnly) ||
		errors.Is(err, ErrConflict) ||
		errors.Is(err, ErrTooLarge) ||
		errors.Is(err, ErrInvalidPath) ||
		errors.Is(err, ErrNotFound) ||
		errors.Is(err, ErrAlreadyExists) ||
		errors.Is(err, ErrStaleIdentity) ||
		errors.Is(err, ErrCursorExpired) ||
		errors.Is(err, ErrInvalidMedia)
}
