// Package audio provides the application-level semantic UI click sound service
// decoupled from domain and view code.
//
// Synthesis parameters approximate Beautiful UI's WebAudio InteractionSounds
// (press, tick, release, page, pulse) using local 44.1 kHz mono PCM buffers
// played via github.com/egoist/mygo/audio. No external audio files or remote
// assets are required. Click sounds default to OFF (disabled) until explicitly
// enabled by the user.
package audio

import (
	"math"
	"sync"
	"time"

	mygoaudio "github.com/egoist/mygo/audio"
)

// Event identifies a semantic user-initiated UI interaction sound.
type Event string

const (
	EventPress   Event = "press"   // Standard button click / activation
	EventTick    Event = "tick"    // Switch, checkbox, radio, tab, segmented change
	EventRelease Event = "release" // Close, dismiss, cancel, delete, collapse
	EventPage    Event = "page"    // Navigation / route change
	EventPulse   Event = "pulse"   // Primary commit: send, save, submit, create
)

// Valid reports whether e is a known semantic UI sound event.
func (e Event) Valid() bool {
	switch e {
	case EventPress, EventTick, EventRelease, EventPage, EventPulse:
		return true
	default:
		return false
	}
}

// Player is the injectable playback backend decoupled from UI components.
type Player interface {
	Play(event Event) error
	Close() error
}

// Options configures a Service instance.
type Options struct {
	Enabled     bool          // Default false (off) unless explicitly enabled.
	MinInterval time.Duration // Deduplication window; defaults to 35ms.
	Now         func() time.Time
}

// Service coordinates enabled state, per-action deduplication, non-blocking
// playback, and safe teardown. All methods are goroutine-safe.
type Service struct {
	mu          sync.Mutex
	player      Player
	enabled     bool
	closed      bool
	minInterval time.Duration
	now         func() time.Time
	lastAt      time.Time
	lastEvent   Event
	lastErr     error
}

// New constructs a Service with the provided Player (or the native MyGo
// synthesizer when player is nil). Click sounds start disabled unless
// opts.Enabled is explicitly true.
func New(player Player, opts Options) *Service {
	if player == nil {
		player = NewNativePlayer()
	}
	interval := opts.MinInterval
	if interval <= 0 {
		interval = 35 * time.Millisecond
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	return &Service{
		player:      player,
		enabled:     opts.Enabled,
		minInterval: interval,
		now:         now,
	}
}

// SetEnabled turns click sounds on or off immediately. Turning off suppresses
// all subsequent Play calls immediately.
func (s *Service) SetEnabled(enabled bool) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.enabled = enabled
	s.mu.Unlock()
}

// Enabled reports whether click sounds are currently enabled.
func (s *Service) Enabled() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.enabled && !s.closed
}

// Play emits a semantic click sound when enabled, valid, open, and outside the
// deduplication window. It never blocks UI input and never errors on disabled
// state. Unknown events are ignored.
func (s *Service) Play(event Event) error {
	if s == nil || !event.Valid() {
		return nil
	}
	s.mu.Lock()
	if s.closed || !s.enabled {
		s.mu.Unlock()
		return nil
	}
	now := s.now()
	if !s.lastAt.IsZero() && now.Sub(s.lastAt) < s.minInterval {
		s.mu.Unlock()
		return nil
	}
	s.lastAt = now
	s.lastEvent = event
	player := s.player
	s.mu.Unlock()

	err := player.Play(event)
	s.mu.Lock()
	s.lastErr = err
	s.mu.Unlock()
	return err
}

// Audition plays an explicit user-triggered preview sound (for example, the
// settings audition button). It still respects Close() and valid events, and
// updates LastError without blocking.
func (s *Service) Audition(event Event) error {
	if s == nil || !event.Valid() {
		return nil
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	player := s.player
	s.mu.Unlock()

	err := player.Play(event)
	s.mu.Lock()
	s.lastErr = err
	s.mu.Unlock()
	return err
}

// LastError returns the most recent playback error (for example, audio device
// unavailable), or nil when healthy.
func (s *Service) LastError() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastErr
}

// Close releases playback resources and suppresses all subsequent sounds.
func (s *Service) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	s.enabled = false
	player := s.player
	s.mu.Unlock()
	if player != nil {
		return player.Close()
	}
	return nil
}

// activeService lets reusable components emit semantic sounds without importing
// internal/app or requiring callers to thread an extra pointer on every button
// call. Callers may also pass an explicit *Service in component Options to
// override or isolate in tests.
var (
	activeMu      sync.RWMutex
	activeService *Service
)

// Bind sets the process-active UI sound service (or nil to unbind).
func Bind(s *Service) {
	activeMu.Lock()
	activeService = s
	activeMu.Unlock()
}

// Emit plays event on explicit if non-nil, otherwise on the currently bound
// active service (no-op when unbound or disabled).
func Emit(explicit *Service, event Event) {
	if explicit != nil {
		_ = explicit.Play(event)
		return
	}
	activeMu.RLock()
	s := activeService
	activeMu.RUnlock()
	if s != nil {
		_ = s.Play(event)
	}
}

// NativePlayer synthesizes short tactile PCM clips locally and plays them via
// github.com/egoist/mygo/audio. Synthesis is lazy (preloaded on first Play) and
// cached in memory.
type NativePlayer struct {
	mu     sync.Mutex
	closed bool
	once   sync.Once
	clips  map[Event]*mygoaudio.Sound
}

// NewNativePlayer returns a Player backed by MyGo's native mixer.
func NewNativePlayer() *NativePlayer { return &NativePlayer{} }

func (p *NativePlayer) initClips() {
	p.once.Do(func() {
		p.clips = map[Event]*mygoaudio.Sound{
			EventPress:   synthPress(),
			EventTick:    synthTick(),
			EventRelease: synthRelease(),
			EventPage:    synthPage(),
			EventPulse:   synthPulse(),
		}
	})
}

func (p *NativePlayer) Play(event Event) error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.mu.Unlock()

	p.initClips()
	clip := p.clips[event]
	if clip == nil {
		return nil
	}
	// Master gain ~0.32 matches the restrained tactile volume of Beautiful UI.
	clip.NewPlayer().SetVolume(0.32).Play()
	return mygoaudio.Err()
}

func (p *NativePlayer) Close() error {
	p.mu.Lock()
	p.closed = true
	p.clips = nil
	p.mu.Unlock()
	return nil
}

const sampleRate = 44100

// deterministicNoise returns repeatable [-1, 1] white noise (no rand global lock).
func deterministicNoise(n int, seed uint32) []float64 {
	out := make([]float64, n)
	x := seed
	if x == 0 {
		x = 0x9e3779b9
	}
	for i := range out {
		x ^= x << 13
		x ^= x >> 17
		x ^= x << 5
		out[i] = (float64(x)/float64(math.MaxUint32))*2 - 1
	}
	return out
}

func envAD(t, attack, decay float64) float64 {
	if t < 0 {
		return 0
	}
	if attack > 0 && t < attack {
		return t / attack
	}
	d := t - attack
	if decay <= 0 {
		return 0
	}
	return math.Exp(-5.0 * d / decay)
}

func synthPress() *mygoaudio.Sound {
	// High-passed short noise click + 680Hz sine body (~32ms).
	n := sampleRate * 32 / 1000
	noise := deterministicNoise(n, 0x51a3f21)
	samples := make([]float32, n)
	var prevIn, prevOut float64
	rc := 1.0 / (2 * math.Pi * 2400)
	dt := 1.0 / sampleRate
	alpha := rc / (rc + dt)
	for i := 0; i < n; i++ {
		t := float64(i) / sampleRate
		hp := alpha * (prevOut + noise[i] - prevIn)
		prevIn, prevOut = noise[i], hp
		layer1 := 0.13 * envAD(t, 0.0003, 0.009) * hp
		layer2 := 0.24 * envAD(t, 0.0006, 0.022) * math.Sin(2*math.Pi*680*t)
		samples[i] = float32(layer1 + layer2)
	}
	return mygoaudio.NewSound(sampleRate, 1, samples)
}

func synthTick() *mygoaudio.Sound {
	// Softened crisp switch/tab tick centered near 2100Hz (~28ms).
	n := int(sampleRate * 0.030)
	samples := make([]float32, n)
	for i := 0; i < n; i++ {
		t := float64(i) / sampleRate
		sq := math.Sin(2*math.Pi*2100*t) + 0.33*math.Sin(2*math.Pi*6300*t)
		samples[i] = float32(0.22 * envAD(t, 0.0004, 0.028) * sq)
	}
	return mygoaudio.NewSound(sampleRate, 1, samples)
}

func synthRelease() *mygoaudio.Sound {
	// Low-passed soft air release (~58ms).
	n := int(sampleRate * 0.060)
	noise := deterministicNoise(n, 0x7c2b911)
	samples := make([]float32, n)
	var lp float64
	rc := 1.0 / (2 * math.Pi * 1600)
	dt := 1.0 / sampleRate
	alpha := dt / (rc + dt)
	for i := 0; i < n; i++ {
		t := float64(i) / sampleRate
		lp += alpha * (noise[i] - lp)
		samples[i] = float32(0.32 * envAD(t, 0.001, 0.055) * lp)
	}
	return mygoaudio.NewSound(sampleRate, 1, samples)
}

func synthPage() *mygoaudio.Sound {
	// Gentle upward sine sweep 430 -> 640Hz (~125ms).
	n := int(sampleRate * 0.130)
	samples := make([]float32, n)
	phase := 0.0
	for i := 0; i < n; i++ {
		t := float64(i) / sampleRate
		frac := min(1.0, t/0.110)
		freq := 430 + (640-430)*frac
		phase += 2 * math.Pi * freq / sampleRate
		samples[i] = float32(0.36 * envAD(t, 0.002, 0.110) * math.Sin(phase))
	}
	return mygoaudio.NewSound(sampleRate, 1, samples)
}

func synthPulse() *mygoaudio.Sound {
	// Warm primary commit tone at 330Hz (~145ms).
	n := sampleRate * 145 / 1000
	samples := make([]float32, n)
	for i := 0; i < n; i++ {
		t := float64(i) / sampleRate
		wave := math.Sin(2*math.Pi*330*t) + 0.12*math.Sin(2*math.Pi*660*t)
		samples[i] = float32(0.42 * envAD(t, 0.002, 0.130) * wave)
	}
	return mygoaudio.NewSound(sampleRate, 1, samples)
}
