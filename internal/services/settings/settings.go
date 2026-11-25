// Package settings 是应用设置持久化（R-M1.3/R-M1.6）：落 <数据根>/sable/
// settings.json，数据根按环境隔离（~/.sable-dev / ~/.sable-test / ~/.sable，见 appenv）。
// 读写均整体覆盖；无文件时零值默认。
package settings

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"mygo-pilot/internal/appenv"
	"mygo-pilot/internal/notification"
)

// SessionCharacter stores explicit choices, keyed by project root and session ID.
// Names and conversation text never infer a purpose.
type SessionCharacter struct {
	Shape   string `json:"shape,omitempty"`
	Color   string `json:"color,omitempty"`
	Purpose string `json:"purpose,omitempty"`
}

// AgentPreset defines a reusable session/Bot configuration template.
type AgentPreset struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Model          string `json:"model,omitempty"`
	ThinkingLevel  string `json:"thinkingLevel,omitempty"`
	Purpose        string `json:"purpose,omitempty"`
	Instructions   string `json:"instructions,omitempty"`
	ReadOnly       bool   `json:"readOnly,omitempty"`
	EfficiencyMode bool   `json:"efficiencyMode,omitempty"`
}

// Settings 是应用设置（按需扩字段；R-M1.3 先有默认模型）。
type Settings struct {
	TrustedProjects   []string                               `json:"trustedProjects,omitempty"`
	SessionCharacters map[string]map[string]SessionCharacter `json:"sessionCharacters,omitempty"`
	AgentPresets      []AgentPreset                          `json:"agentPresets,omitempty"`
	SearchHistory     []string                               `json:"searchHistory,omitempty"`
	CompletionSound   *notification.Preferences              `json:"completionSound,omitempty"`
	// ClickSounds enables subtle synthesized UI click feedback (default false; missing field falls back to off).
	ClickSounds         bool    `json:"clickSounds,omitempty"`
	ColorTheme          string  `json:"colorTheme,omitempty"`
	ContentFontSize     int     `json:"contentFontSize,omitempty"`
	CodeFontSize        int     `json:"codeFontSize,omitempty"`
	TerminalFontSize    int     `json:"terminalFontSize,omitempty"`
	FontFamily          string  `json:"fontFamily,omitempty"`
	CodeFontFamily      string  `json:"codeFontFamily,omitempty"`
	TerminalFontFamily  string  `json:"terminalFontFamily,omitempty"`
	AvatarShape         string  `json:"avatarShape,omitempty"`
	AvatarColor         string  `json:"avatarColor,omitempty"`
	BotMotion           string  `json:"botMotion,omitempty"`
	ShowThinking        bool    `json:"showThinking,omitempty"`
	EnterInsertsNewline bool    `json:"enterInsertsNewline,omitempty"`
	BubbleWidth         int     `json:"bubbleWidth,omitempty"`
	FlatWidth           int     `json:"flatWidth,omitempty"`
	MessageStyle        string  `json:"messageStyle,omitempty"`
	SidebarWidth        float32 `json:"sidebarWidth,omitempty"`
	// SidebarLayout 是保存 SidebarWidth 时的侧栏宽度方案版本；旧版本宽度不再沿用。
	SidebarLayout       int     `json:"sidebarLayout,omitempty"`
	SidebarRail         bool    `json:"sidebarRail,omitempty"`
	DetailPanelWidth    float32 `json:"detailPanelWidth,omitempty"`
	WorkspacePanelWidth float32 `json:"workspacePanelWidth,omitempty"`
	// DefaultModel 是新会话的默认模型（"provider/model"）。
	DefaultModel string `json:"defaultModel,omitempty"`
	// Appearance 是外观："system"（默认跟随）| "light" | "dark"。
	Appearance string `json:"appearance,omitempty"`
	// Accent is a preset's light hex or a custom #rrggbb; empty uses the theme.
	Accent string `json:"accent,omitempty"`
	// SidecarPath 覆盖 sidecar 二进制定位（空则自动发现）。
	SidecarPath string `json:"sidecarPath,omitempty"`
	// AttachedDirs 是 Agent 会话的附加授权目录（绝对路径；PP-04）。
	AttachedDirs []string `json:"attachedDirs,omitempty"`
	// VaultRoot 是 Obsidian Vault 根目录（只读；PP-13）。
	VaultRoot string `json:"vaultRoot,omitempty"`
	// ProjectRoots 是用户维护的多工作区项目根列表（PP-16）。
	ProjectRoots []string `json:"projectRoots,omitempty"`
	// ActiveProjectRoot restores the selected workspace on a desktop launch.
	ActiveProjectRoot string `json:"activeProjectRoot,omitempty"`
}

// NormalizeAttachedDirs 规范化附加目录：绝对化、去重、按序稳定；
// 非目录输入报错（UI 添加前校验）。
func NormalizeAttachedDirs(dirs []string, home string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, d := range dirs {
		if d == "" {
			continue
		}
		if !filepath.IsAbs(d) {
			if home != "" && len(d) >= 2 && d[:2] == "~/" {
				d = filepath.Join(home, d[2:])
			} else {
				return nil, fmt.Errorf("附加目录必须是绝对路径：%s", d)
			}
		}
		abs, err := filepath.Abs(d)
		if err != nil {
			return nil, err
		}
		if seen[abs] {
			continue
		}
		seen[abs] = true
		out = append(out, abs)
	}
	return out, nil
}

// Store 是设置的文件存取（并发安全）。
type Store struct {
	path          string
	fallbackPaths []string
	mu            sync.Mutex
}

// DataRoot returns the active user data root directory under home. The
// directory name depends on the running environment (see internal/appenv):
// ~/.sable-dev (dev), ~/.sable-test (test), ~/.sable (production).
// Production only: when "~/.sable" does not exist yet (or migration failed) and
// a non-symlink legacy "~/.mygo-pilot" directory exists, it returns the legacy
// directory so existing data remains reachable.
func DataRoot(home string) string {
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	root := filepath.Join(home, appenv.DataDirName())
	if appenv.Current() != appenv.Production {
		return root
	}
	if isRealDir(root) {
		return root
	}
	if legacy := filepath.Join(home, ".mygo-pilot"); isRealDir(legacy) {
		return legacy
	}
	return root
}

func isRealDir(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode()&os.ModeSymlink == 0 && info.IsDir()
}

// AppConfigDir returns the application settings/automations directory under the
// resolved data root ("<root>/sable" or legacy "~/.mygo-pilot/mygopilot").
func AppConfigDir(home string) string {
	root := DataRoot(home)
	if filepath.Base(root) == ".mygo-pilot" {
		return filepath.Join(root, "mygopilot")
	}
	sableCfg := filepath.Join(root, "sable")
	if info, err := os.Lstat(sableCfg); err == nil && info.IsDir() {
		return sableCfg
	}
	legacyCfg := filepath.Join(root, "mygopilot")
	if info, err := os.Lstat(legacyCfg); err == nil && info.IsDir() {
		return legacyCfg
	}
	return sableCfg
}

// EnsureDataRoot prepares the environment's data root on startup. In
// production it first migrates legacy "~/.mygo-pilot" into "~/.sable" when the
// latter does not exist yet. Migration is all-or-nothing: data is copied into a
// sibling temp directory and renamed into place only after every file copied,
// so a failed copy leaves "~/.sable" absent and DataRoot keeps using the legacy
// directory (and the next launch retries). Symlinks are never followed.
// It returns the data root that is active afterwards.
func EnsureDataRoot(home string) string {
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	root := filepath.Join(home, appenv.DataDirName())
	if _, err := os.Lstat(root); os.IsNotExist(err) && appenv.Current() == appenv.Production {
		if legacy := filepath.Join(home, ".mygo-pilot"); isRealDir(legacy) {
			if err := migrateLegacyRoot(legacy, root); err != nil {
				return DataRoot(home)
			}
		}
	}
	_ = os.MkdirAll(filepath.Join(root, "sable"), 0o700)
	return root
}

func migrateLegacyRoot(legacy, root string) error {
	tmp, err := os.MkdirTemp(filepath.Dir(root), filepath.Base(root)+".migrating-*")
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(tmp)
		}
	}()
	if err := copySafeDir(legacy, tmp); err != nil {
		return err
	}
	if oldSub := filepath.Join(tmp, "mygopilot"); isRealDir(oldSub) {
		if err := copySafeDir(oldSub, filepath.Join(tmp, "sable")); err != nil {
			return err
		}
	}
	if err := os.Chmod(tmp, 0o700); err != nil {
		return err
	}
	if err := os.Rename(tmp, root); err != nil {
		return err
	}
	ok = true
	return nil
}

// copySafeDir copies regular files and directories (never symlinks) and
// reports the first failure so callers can abandon a partial copy.
func copySafeDir(src, dst string) error {
	if err := os.MkdirAll(dst, 0o700); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		srcPath := filepath.Join(src, entry.Name())
		info, err := os.Lstat(srcPath)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		dstPath := filepath.Join(dst, entry.Name())
		if info.IsDir() {
			if err := copySafeDir(srcPath, dstPath); err != nil {
				return err
			}
			continue
		}
		if !info.Mode().IsRegular() {
			continue
		}
		data, err := os.ReadFile(srcPath)
		if err != nil {
			return err
		}
		if err := os.WriteFile(dstPath, data, info.Mode().Perm()); err != nil {
			return err
		}
	}
	return nil
}

// Default 返回默认位置的 Store（按运行环境隔离）。
func Default() (*Store, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	root := DataRoot(home)
	primary := filepath.Join(root, "sable", "settings.json")
	if filepath.Base(root) == ".mygo-pilot" {
		primary = filepath.Join(root, "mygopilot", "settings.json")
	}
	st := &Store{path: primary}
	if appenv.Current() == appenv.Production {
		// 只有生产环境回退读取旧版位置；开发/测试环境与生产数据完全隔离。
		st.fallbackPaths = []string{
			filepath.Join(home, ".sable", "mygopilot", "settings.json"),
			filepath.Join(home, ".mygo-pilot", "mygopilot", "settings.json"),
		}
	}
	return st, nil
}

// NewStore 以显式路径构造（测试/自定义数据目录用）。
func NewStore(path string) *Store { return &Store{path: path} }

// Load 读设置（无文件返回零值）。
func (s *Store) Load() (Settings, error) { return s.load(false) }

// LoadAtStartup recovers the saved snapshot before any live preferences exist.
// Subsequent edits fail on a corrupt file instead of silently reverting other preferences.
func (s *Store) LoadAtStartup() (Settings, error) { return s.load(true) }

func (s *Store) load(recover bool) (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out Settings
	readPath := s.path
	data, err := os.ReadFile(readPath)
	if err != nil {
		if os.IsNotExist(err) {
			for _, fb := range s.fallbackPaths {
				if fb == s.path {
					continue
				}
				if fbData, fbErr := os.ReadFile(fb); fbErr == nil {
					readPath, data, err = fb, fbData, nil
					break
				}
			}
		}
		if err != nil {
			if os.IsNotExist(err) {
				return out, nil
			}
			return out, err
		}
	}
	if err := os.Chmod(readPath, 0600); err != nil {
		return Settings{}, err
	}
	if err := json.Unmarshal(data, &out); err != nil {
		if !recover {
			return Settings{}, err
		}
		backup, readErr := os.ReadFile(readPath + ".bak")
		var recovered Settings
		if readErr != nil || json.Unmarshal(backup, &recovered) != nil {
			return Settings{}, err
		}
		if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
			return Settings{}, err
		}
		if err := replaceSettings(s.path, backup); err != nil {
			return Settings{}, err
		}
		return recovered, nil
	}
	return out, nil
}

// RepairCorrupt preserves the damaged file before resetting preferences. If a
// different process already repaired the file, keep its valid settings.
func (s *Store) RepairCorrupt() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := os.ReadFile(s.path)
	if os.IsNotExist(err) {
		// 主文件不存在时 Load 读的是旧版回退文件：把它的副本归档到主目录后，
		// 在主路径写入空设置（不改动旧版文件）。
		for _, fb := range s.fallbackPaths {
			if fbData, fbErr := os.ReadFile(fb); fbErr == nil {
				data, err = fbData, nil
				break
			}
		}
		if err != nil {
			return err
		}
		if mkErr := os.MkdirAll(filepath.Dir(s.path), 0o700); mkErr != nil {
			return mkErr
		}
	}
	if err != nil {
		return err
	}
	var current Settings
	if json.Unmarshal(data, &current) == nil {
		return nil
	}
	archive, err := os.CreateTemp(filepath.Dir(s.path), "settings-corrupt-*.json")
	if err != nil {
		return err
	}
	if _, err = archive.Write(data); err == nil {
		err = archive.Sync()
	}
	closeErr := archive.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return replaceSettings(s.path, []byte("{}\n"))
}

func replaceSettings(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".settings-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func (s *Store) Save(v Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(s.path), 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	old, err := os.ReadFile(s.path)
	if os.IsNotExist(err) {
		old = data
	} else if err != nil {
		return err
	}
	var previous Settings
	if err := json.Unmarshal(old, &previous); err != nil {
		return err
	}
	if err := replaceSettings(s.path+".bak", old); err != nil {
		return err
	}
	return replaceSettings(s.path, data)
}
