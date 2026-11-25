// Package notification owns completion sound policy and native MyGo playback.
package notification

import (
	"github.com/egoist/mygo/audio"
	"math"
	"sync"
)

type Preferences struct {
	Enabled bool    `json:"enabled"`
	Success bool    `json:"success"`
	Failure bool    `json:"failure"`
	Volume  float64 `json:"volume"`
}

func Defaults() Preferences {
	return Preferences{Enabled: true, Success: true, Failure: true, Volume: 0.65}
}
func (p Preferences) Normalized() Preferences {
	if math.IsNaN(p.Volume) || math.IsInf(p.Volume, 0) {
		p.Volume = Defaults().Volume
	}
	p.Volume = max(0, min(1, p.Volume))
	return p
}

type Sounds struct{ play func(string, float64) error }

func New(play func(string, float64) error) *Sounds {
	if play == nil {
		play = playNative
	}
	return &Sounds{play: play}
}

// Manager is the single terminal-event deduplicator. Only final success/failure
// reach the audio sink; cancellation, interruption and replay remain silent.
func (s *Sounds) Completed(outcome string, p Preferences) error {
	p = p.Normalized()
	if !p.Enabled || p.Volume == 0 || (outcome != "succeeded" && outcome != "failed") {
		return nil
	}
	if (outcome == "succeeded" && !p.Success) || (outcome == "failed" && !p.Failure) {
		return nil
	}
	return s.play(outcome, p.Volume)
}
func (s *Sounds) Preview(outcome string, p Preferences) error {
	if outcome != "succeeded" && outcome != "failed" {
		return nil
	}
	return s.play(outcome, p.Normalized().Volume)
}

var once sync.Once
var successSound, failureSound *audio.Sound

func playNative(outcome string, volume float64) error {
	once.Do(func() { successSound = chime([]float64{660, 880}); failureSound = chime([]float64{440, 330}) })
	sound := successSound
	if outcome == "failed" {
		sound = failureSound
	}
	player := sound.NewPlayer().SetVolume(volume)
	player.Play()
	// MyGo opens the device asynchronously. Device faults stay in audio.Err and
	// never enter the conversation's run state or block subsequent tasks.
	return audio.Err()
}

func chime(notes []float64) *audio.Sound {
	const rate = 44100
	const noteFrames = rate / 5
	samples := make([]float32, len(notes)*noteFrames)
	for n, hz := range notes {
		for i := 0; i < noteFrames; i++ {
			t := float64(i) / rate
			attack := min(1, float64(i)/(rate*0.012))
			release := min(1, float64(noteFrames-i)/(rate*0.045))
			envelope := attack * release * math.Exp(-7*t)
			samples[n*noteFrames+i] = float32(0.25 * envelope * math.Sin(2*math.Pi*hz*t))
		}
	}
	return audio.NewSound(rate, 1, samples)
}
