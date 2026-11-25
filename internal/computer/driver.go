package computer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"sable/internal/appenv"
)

// DriverErrorCode classifies Cua Driver failures into 8 canonical categories.
type DriverErrorCode string

const (
	ErrCodeNotInstalled      DriverErrorCode = "not_installed"
	ErrCodePermissionDenied  DriverErrorCode = "permission_denied"
	ErrCodeTimeout           DriverErrorCode = "timeout"
	ErrCodeCanceled          DriverErrorCode = "canceled"
	ErrCodeWindowUnavailable DriverErrorCode = "window_unavailable"
	ErrCodeActionNotLanded   DriverErrorCode = "action_not_landed"
	ErrCodeInvalidArgs       DriverErrorCode = "invalid_args"
	ErrCodeExecutionFailed   DriverErrorCode = "execution_failed"
)

// DriverError is a structured error returned by Cua Driver operations.
type DriverError struct {
	Code      DriverErrorCode
	Tool      string
	Message   string
	ExitCode  int
	RawStderr string
	Err       error
}

func (e *DriverError) Error() string {
	if e == nil {
		return ""
	}
	if e.Tool != "" {
		return fmt.Sprintf("cua-driver [%s] (%s): %s", e.Code, e.Tool, e.Message)
	}
	return fmt.Sprintf("cua-driver [%s]: %s", e.Code, e.Message)
}

func (e *DriverError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// CommandResult captures stdout, stderr, and exit code from running a CLI binary.
type CommandResult struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
}

// CommandRunner abstracts subprocess execution so all driver logic is unit-testable.
type CommandRunner interface {
	Run(ctx context.Context, bin string, args []string, stdin []byte) (CommandResult, error)
}

type execRunner struct{}

func (execRunner) Run(ctx context.Context, bin string, args []string, stdin []byte) (CommandResult, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	if len(stdin) > 0 {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr limitedBuffer
	stdout.limit = 32 * 1024 * 1024
	stderr.limit = 1 * 1024 * 1024
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	res := CommandResult{
		Stdout: stdout.Bytes(),
		Stderr: stderr.Bytes(),
	}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			res.ExitCode = exitErr.ExitCode()
		} else {
			res.ExitCode = -1
		}
		return res, err
	}
	return res, nil
}

type limitedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.limit <= 0 {
		return b.buf.Write(p)
	}
	rem := b.limit - b.buf.Len()
	if rem <= 0 {
		return len(p), nil
	}
	if len(p) > rem {
		_, _ = b.buf.Write(p[:rem])
		return len(p), nil
	}
	return b.buf.Write(p)
}

func (b *limitedBuffer) Bytes() []byte { return b.buf.Bytes() }

// DriverOptions configures a Driver instance. Zero values use production OS defaults.
type DriverOptions struct {
	Runner               CommandRunner
	DataDir              string
	GOOS                 string
	EnvLookup            func(string) string
	LookPath             func(string) (string, error)
	Stat                 func(string) (os.FileInfo, error)
	ReadFile             func(string) ([]byte, error)
	DefaultPaths         []string
	Self                 *SelfIdentity
	SablePermissionProbe func(context.Context) SablePermissions
}

type binaryCache struct {
	envVal            string
	configFingerprint string
	binaryFingerprint string
	path              string
	source            string
	valid             bool
}

// Driver manages Cua Driver binary discovery, version/update checks, dual-identity
// permissions, managed tool calls, and emergency revocation.
type Driver struct {
	runner         CommandRunner
	dataDir        string
	goos           string
	envLookup      func(string) string
	lookPath       func(string) (string, error)
	stat           func(string) (os.FileInfo, error)
	readFile       func(string) ([]byte, error)
	defaultPaths   []string
	self           SelfIdentity
	sablePermProbe func(context.Context) SablePermissions

	mu    sync.Mutex
	cache binaryCache
}

var (
	cuaVersionRe  = regexp.MustCompile(`(?i)^cua-driver\s+(\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.-]+)?)`)
	cuaToolNameRe = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
)

// NewDriver creates a managed Cua Driver client with the supplied options.
func NewDriver(opts DriverOptions) *Driver {
	goos := opts.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	runner := opts.Runner
	if runner == nil {
		runner = execRunner{}
	}
	envLookup := opts.EnvLookup
	if envLookup == nil {
		envLookup = os.Getenv
	}
	lookPath := opts.LookPath
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	statFn := opts.Stat
	if statFn == nil {
		statFn = os.Stat
	}
	readFile := opts.ReadFile
	if readFile == nil {
		readFile = os.ReadFile
	}
	dataDir := opts.DataDir
	if dataDir == "" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			dataDir = filepath.Join(home, appenv.DataDirName())
		}
	}
	self := DefaultSelfIdentity()
	if opts.Self != nil {
		self = *opts.Self
	}
	probe := opts.SablePermissionProbe
	if probe == nil {
		probe = probeSablePermissions
	}
	return &Driver{
		runner:         runner,
		dataDir:        dataDir,
		goos:           goos,
		envLookup:      envLookup,
		lookPath:       lookPath,
		stat:           statFn,
		readFile:       readFile,
		defaultPaths:   opts.DefaultPaths,
		self:           self,
		sablePermProbe: probe,
	}
}

// Self returns the process identity guarded against self-targeting.
func (d *Driver) Self() SelfIdentity {
	return d.self
}

// InvalidateCache clears any cached cua-driver binary resolution.
func (d *Driver) InvalidateCache() {
	d.mu.Lock()
	d.cache = binaryCache{}
	d.mu.Unlock()
}

func (d *Driver) configFilePath() string {
	if d.dataDir == "" {
		return ""
	}
	return filepath.Join(d.dataDir, "computer-use.md")
}

func (d *Driver) expectedBinaryName() string {
	if d.goos == "windows" {
		return "cua-driver.exe"
	}
	return "cua-driver"
}

func (d *Driver) isValidDriverPath(p string) bool {
	p = strings.TrimSpace(p)
	if p == "" || strings.ContainsRune(p, 0) {
		return false
	}
	if !isAbsForOS(p, d.goos) {
		return false
	}
	base := baseNameForOS(p, d.goos)
	if d.goos == "windows" {
		return strings.EqualFold(base, "cua-driver.exe")
	}
	return base == "cua-driver"
}

func isAbsForOS(p, goos string) bool {
	if goos == "windows" {
		if len(p) >= 3 && ((p[0] >= 'A' && p[0] <= 'Z') || (p[0] >= 'a' && p[0] <= 'z')) && p[1] == ':' && (p[2] == '\\' || p[2] == '/') {
			return true
		}
		return strings.HasPrefix(p, `\\`)
	}
	return strings.HasPrefix(p, "/")
}

func baseNameForOS(p, goos string) string {
	if goos == "windows" {
		p = strings.ReplaceAll(p, `\`, "/")
	}
	p = strings.TrimRight(p, "/")
	if idx := strings.LastIndex(p, "/"); idx >= 0 {
		return p[idx+1:]
	}
	return p
}

// parseDriverPathFromMarkdown extracts `driver_path: <value>` from ~/.sable/computer-use.md.
func parseDriverPathFromMarkdown(content []byte) string {
	for _, rawLine := range strings.Split(string(content), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") || line == "---" {
			continue
		}
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		if strings.TrimSpace(key) != "driver_path" {
			continue
		}
		val = strings.TrimSpace(val)
		val = strings.Trim(val, `"'`+"`")
		return strings.TrimSpace(val)
	}
	return ""
}

func (d *Driver) platformDefaultPaths() []string {
	if len(d.defaultPaths) > 0 {
		return d.defaultPaths
	}
	home, _ := os.UserHomeDir()
	switch d.goos {
	case "darwin":
		paths := []string{
			"/Applications/CuaDriver.app/Contents/MacOS/cua-driver",
		}
		if home != "" {
			paths = append(paths,
				filepath.Join(home, "Applications", "CuaDriver.app", "Contents", "MacOS", "cua-driver"),
				filepath.Join(home, ".local", "bin", "cua-driver"),
			)
		}
		paths = append(paths,
			"/opt/homebrew/bin/cua-driver",
			"/usr/local/bin/cua-driver",
		)
		return paths
	case "windows":
		var paths []string
		if localAppData := d.envLookup("LOCALAPPDATA"); localAppData != "" {
			paths = append(paths,
				localAppData+`\Programs\Cua\cua-driver.exe`,
				localAppData+`\Programs\CuaDriver\cua-driver.exe`,
			)
		}
		if home != "" {
			paths = append(paths, filepath.Join(home, ".local", "bin", "cua-driver.exe"))
		}
		return paths
	default:
		var paths []string
		if home != "" {
			paths = append(paths, filepath.Join(home, ".local", "bin", "cua-driver"))
		}
		paths = append(paths, "/usr/local/bin/cua-driver", "/usr/bin/cua-driver")
		return paths
	}
}

func (d *Driver) currentEnvOverride() string {
	if v := strings.TrimSpace(d.envLookup("SABLE_CUA_DRIVER_PATH")); v != "" {
		return v
	}
	return strings.TrimSpace(d.envLookup("CUA_DRIVER_PATH"))
}

func (d *Driver) statFile(path string) (os.FileInfo, bool) {
	info, err := d.stat(path)
	if err != nil || info == nil || info.IsDir() {
		return nil, false
	}
	return info, true
}

// ResolveBinary finds the cua-driver executable using mtime:ctime:size caching.
// Priority: env override -> ~/.sable(-dev|-test)/computer-use.md -> platform defaults -> PATH.
func (d *Driver) ResolveBinary() (path string, source string, err error) {
	envVal := d.currentEnvOverride()
	cfgPath := d.configFilePath()
	var cfgFP string
	if cfgPath != "" {
		if info, ok := d.statFile(cfgPath); ok {
			cfgFP = fileFingerprint(info)
		}
	}

	d.mu.Lock()
	c := d.cache
	d.mu.Unlock()

	if c.valid && c.envVal == envVal && c.configFingerprint == cfgFP {
		if info, ok := d.statFile(c.path); ok && fileFingerprint(info) == c.binaryFingerprint {
			return c.path, c.source, nil
		}
	}

	var resolvedPath, resolvedSource, binFP string

	// 1. Explicit environment override (strictly validated).
	if envVal != "" {
		if !d.isValidDriverPath(envVal) {
			return "", "", &DriverError{
				Code:    ErrCodeInvalidArgs,
				Message: fmt.Sprintf("invalid cua-driver env path %q (must be absolute and named %s)", envVal, d.expectedBinaryName()),
			}
		}
		if info, ok := d.statFile(envVal); ok {
			resolvedPath, resolvedSource, binFP = envVal, "env", fileFingerprint(info)
		} else {
			return "", "", &DriverError{
				Code:    ErrCodeNotInstalled,
				Message: fmt.Sprintf("cua-driver env path does not exist: %s", envVal),
				Err:     os.ErrNotExist,
			}
		}
	}

	// 2. ~/.sable(-dev|-test)/computer-use.md `driver_path:` field.
	if resolvedPath == "" && cfgPath != "" && cfgFP != "" {
		if raw, rerr := d.readFile(cfgPath); rerr == nil {
			if candidate := parseDriverPathFromMarkdown(raw); candidate != "" && d.isValidDriverPath(candidate) {
				if info, ok := d.statFile(candidate); ok {
					resolvedPath, resolvedSource, binFP = candidate, "config", fileFingerprint(info)
				}
			}
		}
	}

	// 3. Platform default paths.
	if resolvedPath == "" {
		for _, candidate := range d.platformDefaultPaths() {
			if !d.isValidDriverPath(candidate) {
				continue
			}
			if info, ok := d.statFile(candidate); ok {
				resolvedPath, resolvedSource, binFP = candidate, "default", fileFingerprint(info)
				break
			}
		}
	}

	// 4. Scan PATH.
	if resolvedPath == "" {
		if found, lerr := d.lookPath(d.expectedBinaryName()); lerr == nil && found != "" {
			if abs, aerr := filepath.Abs(found); aerr == nil {
				found = abs
			}
			if d.isValidDriverPath(found) {
				if info, ok := d.statFile(found); ok {
					resolvedPath, resolvedSource, binFP = found, "path", fileFingerprint(info)
				}
			}
		}
	}

	if resolvedPath == "" {
		d.InvalidateCache()
		return "", "", &DriverError{
			Code:    ErrCodeNotInstalled,
			Message: "cua-driver executable not found in env, computer-use.md, default paths, or PATH",
			Err:     os.ErrNotExist,
		}
	}

	d.mu.Lock()
	d.cache = binaryCache{
		envVal:            envVal,
		configFingerprint: cfgFP,
		binaryFingerprint: binFP,
		path:              resolvedPath,
		source:            resolvedSource,
		valid:             true,
	}
	d.mu.Unlock()
	return resolvedPath, resolvedSource, nil
}

// deriveBundlePath resolves `/Applications/CuaDriver.app` from `/Applications/CuaDriver.app/Contents/MacOS/cua-driver`.
func deriveBundlePath(binaryPath string) string {
	norm := filepath.Clean(binaryPath)
	suffix := filepath.Join("Contents", "MacOS", "cua-driver")
	if strings.HasSuffix(norm, suffix) {
		bundle := strings.TrimSuffix(norm, string(filepath.Separator)+suffix)
		if strings.HasSuffix(bundle, ".app") {
			return bundle
		}
	}
	return ""
}

// DetectInstallation locates cua-driver and verifies `cua-driver --version` within 5s.
func (d *Driver) DetectInstallation(ctx context.Context) DriverInstallation {
	if d.goos != "darwin" && d.goos != "windows" && d.goos != "linux" {
		return DriverInstallation{
			Status: InstallStatusUnsupported,
			Error:  fmt.Sprintf("platform %s is not supported by cua-driver", d.goos),
		}
	}
	bin, source, err := d.ResolveBinary()
	if err != nil {
		var derr *DriverError
		if errors.As(err, &derr) && derr.Code == ErrCodeNotInstalled {
			return DriverInstallation{Status: InstallStatusNotInstalled}
		}
		return DriverInstallation{Status: InstallStatusNeedsAttention, Error: err.Error()}
	}
	bundlePath := deriveBundlePath(bin)
	vctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	res, err := d.runner.Run(vctx, bin, []string{"--version"}, nil)
	if err != nil {
		if isENOENT(err) {
			d.InvalidateCache()
			return DriverInstallation{Status: InstallStatusNotInstalled}
		}
		msg := strings.TrimSpace(string(res.Stderr))
		if msg == "" {
			msg = err.Error()
		}
		return DriverInstallation{
			Status:     InstallStatusNeedsAttention,
			BinaryPath: bin,
			BundlePath: bundlePath,
			Source:     source,
			Error:      fmt.Sprintf("version probe failed: %s", msg),
		}
	}
	out := strings.TrimSpace(string(res.Stdout))
	firstLine, _, _ := strings.Cut(out, "\n")
	m := cuaVersionRe.FindStringSubmatch(strings.TrimSpace(firstLine))
	if len(m) < 2 {
		return DriverInstallation{
			Status:     InstallStatusNeedsAttention,
			BinaryPath: bin,
			BundlePath: bundlePath,
			Source:     source,
			Error:      fmt.Sprintf("unexpected --version output: %q", firstLine),
		}
	}
	return DriverInstallation{
		Status:     InstallStatusInstalled,
		BinaryPath: bin,
		BundlePath: bundlePath,
		Source:     source,
		Version:    m[1],
	}
}

// CheckUpdate runs `cua-driver check-update --json [--no-cache]` against Cua's GitHub Releases.
func (d *Driver) CheckUpdate(ctx context.Context, noCache bool) (DriverUpdateInfo, error) {
	bin, _, err := d.ResolveBinary()
	if err != nil {
		return DriverUpdateInfo{Error: err.Error()}, err
	}
	args := []string{"check-update", "--json"}
	if noCache {
		args = append(args, "--no-cache")
	}
	uctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	res, err := d.runner.Run(uctx, bin, args, nil)
	if err != nil && len(bytes.TrimSpace(res.Stdout)) == 0 {
		derr := classifyRunError("check-update", uctx, res, err)
		return DriverUpdateInfo{Error: derr.Error()}, derr
	}
	payload, perr := extractJSONObject(res.Stdout)
	if perr != nil {
		derr := &DriverError{
			Code:      ErrCodeExecutionFailed,
			Tool:      "check-update",
			Message:   fmt.Sprintf("invalid check-update JSON: %v", perr),
			ExitCode:  res.ExitCode,
			RawStderr: strings.TrimSpace(string(res.Stderr)),
			Err:       perr,
		}
		return DriverUpdateInfo{Error: derr.Error()}, derr
	}
	var raw struct {
		CurrentVersion  string  `json:"current_version"`
		LatestVersion   string  `json:"latest_version"`
		UpdateAvailable bool    `json:"update_available"`
		ReleaseNotesURL string  `json:"release_notes_url"`
		InstallCommand  string  `json:"install_command"`
		CheckedAt       string  `json:"checked_at"`
		CacheHit        bool    `json:"cache_hit"`
		Source          string  `json:"source"`
		Error           *string `json:"error"`
	}
	if uerr := json.Unmarshal(payload, &raw); uerr != nil {
		derr := &DriverError{
			Code:    ErrCodeExecutionFailed,
			Tool:    "check-update",
			Message: fmt.Sprintf("decode check-update JSON: %v", uerr),
			Err:     uerr,
		}
		return DriverUpdateInfo{Error: derr.Error()}, derr
	}
	info := DriverUpdateInfo{
		CurrentVersion:  raw.CurrentVersion,
		LatestVersion:   raw.LatestVersion,
		UpdateAvailable: raw.UpdateAvailable,
		ReleaseNotesURL: raw.ReleaseNotesURL,
		InstallCommand:  raw.InstallCommand,
		CheckedAt:       raw.CheckedAt,
		CacheHit:        raw.CacheHit,
		Source:          raw.Source,
	}
	if raw.Error != nil {
		info.Error = *raw.Error
	}
	return info, nil
}

// NextDailyUpdateDelay computes a 24h ± 2h jittered delay for background update checks.
// unitRandom should be in [0, 1); out-of-range values are clamped.
func NextDailyUpdateDelay(unitRandom float64) time.Duration {
	if unitRandom < 0 {
		unitRandom = 0
	}
	if unitRandom > 1 {
		unitRandom = 1
	}
	const base = 24 * time.Hour
	const jitterSpan = 4 * time.Hour // -2h .. +2h
	offset := time.Duration(unitRandom*float64(jitterSpan)) - 2*time.Hour
	return base + offset
}

// DriverPermissions queries CuaDriver.app's own TCC status via `cua-driver permissions status --json`.
func (d *Driver) DriverPermissions(ctx context.Context) DriverPermissions {
	bin, _, err := d.ResolveBinary()
	if err != nil {
		return DriverPermissions{
			Installed:       false,
			Accessibility:   PermUnknown,
			ScreenRecording: PermUnknown,
			Error:           err.Error(),
		}
	}
	dp := DriverPermissions{
		Installed:       true,
		BundlePath:      deriveBundlePath(bin),
		Accessibility:   PermUnknown,
		ScreenRecording: PermUnknown,
	}
	pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	res, runErr := d.runner.Run(pctx, bin, []string{"permissions", "status", "--json"}, nil)
	if runErr != nil && len(bytes.TrimSpace(res.Stdout)) == 0 {
		if isENOENT(runErr) {
			d.InvalidateCache()
			dp.Installed = false
		}
		dp.Error = classifyRunError("permissions", pctx, res, runErr).Error()
		return dp
	}
	payload, perr := extractJSONObject(res.Stdout)
	if perr != nil {
		dp.Error = fmt.Sprintf("invalid permissions JSON: %v", perr)
		return dp
	}
	var raw struct {
		Accessibility       any     `json:"accessibility"`
		ScreenRecording     any     `json:"screen_recording"`
		DirectCaptureStatus string  `json:"direct_capture_status"`
		DirectCaptureError  *string `json:"direct_capture_error"`
		Source              struct {
			Attribution string `json:"attribution"`
			BundleID    string `json:"bundle_id"`
			Executable  string `json:"executable"`
		} `json:"source"`
	}
	if uerr := json.Unmarshal(payload, &raw); uerr != nil {
		dp.Error = fmt.Sprintf("decode permissions JSON: %v", uerr)
		return dp
	}
	dp.Accessibility = parsePermissionState(raw.Accessibility)
	dp.ScreenRecording = parsePermissionState(raw.ScreenRecording)
	dp.DirectCaptureStatus = raw.DirectCaptureStatus
	if raw.DirectCaptureError != nil {
		dp.DirectCaptureError = *raw.DirectCaptureError
	}
	dp.Attribution = raw.Source.Attribution
	dp.BundleID = raw.Source.BundleID
	if dp.BundlePath == "" && raw.Source.Executable != "" {
		dp.BundlePath = deriveBundlePath(raw.Source.Executable)
	}
	return dp
}

// DualPermissions reports both Sable app permissions (Screen Recording only, NEVER Accessibility)
// and CuaDriver.app permissions (Accessibility + Screen Recording) separately.
func (d *Driver) DualPermissions(ctx context.Context) DualPermissions {
	return DualPermissions{
		Platform: d.goos,
		Sable:    d.sablePermProbe(ctx),
		Driver:   d.DriverPermissions(ctx),
	}
}

func parsePermissionState(v any) PermissionState {
	switch x := v.(type) {
	case bool:
		if x {
			return PermGranted
		}
		return PermDenied
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "granted", "true", "yes", "allowed":
			return PermGranted
		case "denied", "false", "no", "not_granted":
			return PermDenied
		default:
			return PermUnknown
		}
	default:
		return PermUnknown
	}
}

// Call executes `cua-driver call <tool> <json>` with self-targeting guard,
// ENOENT cache invalidation + single retry, and 8-category error classification.
func (d *Driver) Call(ctx context.Context, tool string, args map[string]any) (CuaCallResult, error) {
	tool = strings.TrimSpace(tool)
	if !cuaToolNameRe.MatchString(tool) {
		return CuaCallResult{}, &DriverError{
			Code:    ErrCodeInvalidArgs,
			Tool:    tool,
			Message: fmt.Sprintf("invalid cua-driver tool name %q", tool),
		}
	}
	if err := d.self.ValidateCuaArgsNotSelf(tool, args); err != nil {
		var derr *DriverError
		if errors.As(err, &derr) {
			derr.Tool = tool
		}
		return CuaCallResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return CuaCallResult{}, classifyContextError(tool, err)
	}

	payloadObj := args
	if payloadObj == nil {
		payloadObj = map[string]any{}
	}
	argsJSON, err := json.Marshal(payloadObj)
	if err != nil {
		return CuaCallResult{}, &DriverError{
			Code:    ErrCodeInvalidArgs,
			Tool:    tool,
			Message: fmt.Sprintf("marshal args: %v", err),
			Err:     err,
		}
	}

	var res CommandResult
	var runErr error
	for attempt := 0; attempt < 2; attempt++ {
		bin, _, rerr := d.ResolveBinary()
		if rerr != nil {
			return CuaCallResult{}, rerr
		}
		var cmdArgs []string
		var stdin []byte
		if d.goos == "windows" {
			// Pass JSON via UTF-8 stdin pipe on Windows to avoid cmd/PowerShell escaping bugs.
			cmdArgs = []string{"call", tool, "-"}
			stdin = argsJSON
		} else {
			cmdArgs = []string{"call", tool, string(argsJSON)}
		}
		res, runErr = d.runner.Run(ctx, bin, cmdArgs, stdin)
		if runErr != nil && isENOENT(runErr) && attempt == 0 {
			d.InvalidateCache()
			continue
		}
		break
	}

	if runErr != nil && len(bytes.TrimSpace(res.Stdout)) == 0 {
		return CuaCallResult{}, classifyRunError(tool, ctx, res, runErr)
	}

	return parseCuaCallOutput(tool, ctx, res, runErr)
}

func parseCuaCallOutput(tool string, ctx context.Context, res CommandResult, runErr error) (CuaCallResult, error) {
	out := CuaCallResult{Tool: tool}
	trimmed := bytes.TrimSpace(res.Stdout)
	if len(trimmed) == 0 {
		if runErr != nil {
			return out, classifyRunError(tool, ctx, res, runErr)
		}
		return out, nil
	}

	jsonBytes, jerr := extractJSONObject(trimmed)
	if jerr != nil {
		out.RawText = string(trimmed)
		if runErr != nil {
			return out, classifyRunError(tool, ctx, res, runErr)
		}
		return out, nil
	}

	var obj map[string]any
	if err := json.Unmarshal(jsonBytes, &obj); err != nil {
		out.RawText = string(trimmed)
		if runErr != nil {
			return out, classifyRunError(tool, ctx, res, runErr)
		}
		return out, nil
	}

	// Unwrap MCP tool response envelope `{ isError, content: [{type:"text", text:"{...}"}] }` if present.
	isError, _ := obj["isError"].(bool)
	if contentArr, ok := obj["content"].([]any); ok && len(contentArr) > 0 {
		var textParts []string
		for _, item := range contentArr {
			if m, ok := item.(map[string]any); ok {
				if t, _ := m["type"].(string); t == "text" {
					if s, ok := m["text"].(string); ok {
						textParts = append(textParts, s)
					}
				}
			}
		}
		joined := strings.TrimSpace(strings.Join(textParts, "\n"))
		out.RawText = joined
		if innerBytes, err := extractJSONObject([]byte(joined)); err == nil {
			var inner map[string]any
			if json.Unmarshal(innerBytes, &inner) == nil {
				obj = inner
			}
		}
	}

	out.Data = obj
	if cid, ok := stringField(obj, "capture_id", "captureId"); ok {
		out.CaptureID = cid
	}
	if dr, ok := stringField(obj, "degraded_reason", "degradedReason"); ok {
		out.DegradedReason = dr
	}
	if landed, ok := obj["landed_on_target"].(bool); ok {
		out.LandedOnTarget = &landed
		if !landed {
			msg := firstNonEmpty(
				extractErrorText(obj),
				out.RawText,
				"action did not land on target window",
			)
			return out, &DriverError{
				Code:      ErrCodeActionNotLanded,
				Tool:      tool,
				Message:   msg,
				ExitCode:  res.ExitCode,
				RawStderr: strings.TrimSpace(string(res.Stderr)),
			}
		}
	}

	successExplicitFalse := false
	if succ, ok := obj["success"].(bool); ok && !succ {
		successExplicitFalse = true
	}

	if isError || successExplicitFalse || runErr != nil {
		msg := firstNonEmpty(
			extractErrorText(obj),
			out.RawText,
			strings.TrimSpace(string(res.Stderr)),
		)
		if msg == "" && runErr != nil {
			msg = runErr.Error()
		}
		code := classifyErrorMessage(ctx, msg, obj, runErr)
		return out, &DriverError{
			Code:      code,
			Tool:      tool,
			Message:   msg,
			ExitCode:  res.ExitCode,
			RawStderr: strings.TrimSpace(string(res.Stderr)),
			Err:       runErr,
		}
	}

	return out, nil
}

// RevokeAll executes `cua-driver revoke --all` to hard-stop all active driver sessions.
// Uses a fresh 5s timeout context so cancellation of an in-flight call never skips revocation.
func (d *Driver) RevokeAll(ctx context.Context) error {
	bin, _, err := d.ResolveBinary()
	if err != nil {
		var derr *DriverError
		if errors.As(err, &derr) && derr.Code == ErrCodeNotInstalled {
			// Nothing installed to revoke.
			return nil
		}
		return err
	}
	base := context.Background()
	if ctx != nil && ctx.Err() == nil {
		base = ctx
	}
	rctx, cancel := context.WithTimeout(base, 5*time.Second)
	defer cancel()
	res, runErr := d.runner.Run(rctx, bin, []string{"revoke", "--all"}, nil)
	if runErr != nil {
		return classifyRunError("revoke", rctx, res, runErr)
	}
	return nil
}

// RevokeSession executes `cua-driver revoke --session <sessionID>`.
func (d *Driver) RevokeSession(ctx context.Context, sessionID string) error {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return nil
	}
	bin, _, err := d.ResolveBinary()
	if err != nil {
		var derr *DriverError
		if errors.As(err, &derr) && derr.Code == ErrCodeNotInstalled {
			return nil
		}
		return err
	}
	rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	res, runErr := d.runner.Run(rctx, bin, []string{"revoke", "--session", sessionID}, nil)
	if runErr != nil {
		return classifyRunError("revoke", rctx, res, runErr)
	}
	return nil
}

func classifyContextError(tool string, err error) *DriverError {
	if errors.Is(err, context.DeadlineExceeded) {
		return &DriverError{Code: ErrCodeTimeout, Tool: tool, Message: "operation timed out", Err: err}
	}
	return &DriverError{Code: ErrCodeCanceled, Tool: tool, Message: "operation canceled", Err: err}
}

func classifyRunError(tool string, ctx context.Context, res CommandResult, err error) *DriverError {
	if ctx != nil && ctx.Err() != nil {
		return classifyContextError(tool, ctx.Err())
	}
	if isENOENT(err) {
		return &DriverError{
			Code:    ErrCodeNotInstalled,
			Tool:    tool,
			Message: "cua-driver binary not found",
			Err:     err,
		}
	}
	msg := firstNonEmpty(strings.TrimSpace(string(res.Stderr)), strings.TrimSpace(string(res.Stdout)), err.Error())
	code := classifyErrorMessage(ctx, msg, nil, err)
	return &DriverError{
		Code:      code,
		Tool:      tool,
		Message:   msg,
		ExitCode:  res.ExitCode,
		RawStderr: strings.TrimSpace(string(res.Stderr)),
		Err:       err,
	}
}

func classifyErrorMessage(ctx context.Context, msg string, obj map[string]any, err error) DriverErrorCode {
	if ctx != nil && ctx.Err() != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return ErrCodeTimeout
		}
		return ErrCodeCanceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return ErrCodeTimeout
	}
	if errors.Is(err, context.Canceled) {
		return ErrCodeCanceled
	}
	if isENOENT(err) {
		return ErrCodeNotInstalled
	}

	var combined strings.Builder
	combined.WriteString(strings.ToLower(msg))
	if obj != nil {
		for _, k := range []string{"code", "error_code", "errorCode", "reason", "degraded_reason"} {
			if s, ok := obj[k].(string); ok {
				combined.WriteByte(' ')
				combined.WriteString(strings.ToLower(s))
			}
		}
	}
	text := combined.String()

	switch {
	case strings.Contains(text, "not_installed") || strings.Contains(text, "no such file") || strings.Contains(text, "executable file not found"):
		return ErrCodeNotInstalled
	case strings.Contains(text, "permission") || strings.Contains(text, "accessibility") ||
		strings.Contains(text, "screen_recording") || strings.Contains(text, "screen recording") ||
		strings.Contains(text, "tcc") || strings.Contains(text, "direct_capture") ||
		strings.Contains(text, "not trusted") || strings.Contains(text, "unauthorized"):
		return ErrCodePermissionDenied
	case strings.Contains(text, "timeout") || strings.Contains(text, "timed out") || strings.Contains(text, "deadline exceeded"):
		return ErrCodeTimeout
	case strings.Contains(text, "cancel") || strings.Contains(text, "aborted") || strings.Contains(text, "revoked"):
		return ErrCodeCanceled
	case strings.Contains(text, "window_id_not_found") || strings.Contains(text, "window_owner_pid_mismatch") ||
		strings.Contains(text, "window_unavailable") || strings.Contains(text, "window not found") ||
		strings.Contains(text, "no such window") || strings.Contains(text, "target closed") ||
		strings.Contains(text, "process not found"):
		return ErrCodeWindowUnavailable
	case strings.Contains(text, "landed_on_target") || strings.Contains(text, "action_not_landed") ||
		strings.Contains(text, "did not land"):
		return ErrCodeActionNotLanded
	case strings.Contains(text, "invalid_arg") || strings.Contains(text, "invalid param") ||
		strings.Contains(text, "unknown field") || strings.Contains(text, "missing required") ||
		strings.Contains(text, "schema") || strings.Contains(text, "self"):
		return ErrCodeInvalidArgs
	default:
		return ErrCodeExecutionFailed
	}
}

func isENOENT(err error) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, os.ErrNotExist) || errors.Is(err, exec.ErrNotFound) || errors.Is(err, syscall.ENOENT)
}

func extractJSONObject(raw []byte) ([]byte, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, io.ErrUnexpectedEOF
	}
	if json.Valid(trimmed) && trimmed[0] == '{' {
		return trimmed, nil
	}
	// Handle log lines emitted before the JSON object (e.g. tracing warnings).
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] != '{' {
			continue
		}
		candidate := trimmed[i:]
		var probe json.RawMessage
		dec := json.NewDecoder(bytes.NewReader(candidate))
		if err := dec.Decode(&probe); err == nil && len(probe) > 0 && probe[0] == '{' {
			return probe, nil
		}
	}
	return nil, fmt.Errorf("no JSON object found in output")
}

func stringField(m map[string]any, keys ...string) (string, bool) {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && v != "" {
			return v, true
		}
	}
	return "", false
}

func extractErrorText(m map[string]any) string {
	for _, k := range []string{"error", "message", "detail", "reason"} {
		switch v := m[k].(type) {
		case string:
			if strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		case map[string]any:
			if sub, ok := v["message"].(string); ok && strings.TrimSpace(sub) != "" {
				return strings.TrimSpace(sub)
			}
		}
	}
	return ""
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
