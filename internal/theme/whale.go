// Adapted from DS Bot styles.js at 8e0013e0 (Apache-2.0).
// Copyright 2026 Fei2411 and the DS Bot contributors.
// Modified: CSS keyframes expressed as native motion tokens.
package theme

import "time"

// WhalePose translations are fractions of the SVG fill-box, not the viewport.
type WhalePose struct{ X, Y, Rotate, SX, SY float64 }
type WhaleKeyframe struct {
	At   float64
	Pose WhalePose
}
type WhaleCurve uint8

const (
	WhaleLinear WhaleCurve = iota
	WhaleEaseInOut
	WhaleStandard
	WhaleHopCurve
)

type WhaleTrack struct {
	Duration time.Duration
	Curve    WhaleCurve
	Frames   []WhaleKeyframe
}

const (
	WhaleShadeOpacity               = .07
	WhaleFrameInterval              = time.Second / 60
	WhaleGazeDistance       float32 = 160
	WhaleSettle                     = 1800 * time.Millisecond
	WhalePetDelay                   = 320 * time.Millisecond
	WhalePetCycle                   = 780 * time.Millisecond
	WhaleGazeTransition             = 180 * time.Millisecond
	WhalePetTransition              = 500 * time.Millisecond
	WhaleHappyTransition            = 140 * time.Millisecond
	WhaleHappyDelay                 = 100 * time.Millisecond
	WhaleHappyFade                  = 120 * time.Millisecond
	WhalePetScaleTransition         = 300 * time.Millisecond
	WhaleGazeBodyX                  = .05
	WhaleGazeBodyY                  = .04
	WhaleGazeEyesX                  = .12
	WhaleGazeEyesY                  = .11
)

var WhalePetRest = WhalePose{X: .05, Y: -.01, Rotate: 8, SX: 1, SY: 1}
var WhalePetNuzzle = WhalePose{X: .08, Y: -.03, Rotate: 14, SX: 1.03, SY: .97}
var WhaleEaseOut = [4]float64{0, 0, .58, 1}
var WhaleEaseIn = [4]float64{.42, 0, 1, 1}
var WhalePetEase = [4]float64{.34, 1.56, .64, 1}

var WhaleBob = WhaleTrack{1600 * time.Millisecond, WhaleEaseInOut, []WhaleKeyframe{
	{0, WhalePose{0, 0, 0, 1, 1}},
	{0.3, WhalePose{0, -0.04, -5, 1, 1}},
	{0.65, WhalePose{0, 0, 4, 1, 1}},
	{1, WhalePose{0, 0, 0, 1, 1}},
}}
var WhalePonder = WhaleTrack{2200 * time.Millisecond, WhaleEaseInOut, []WhaleKeyframe{
	{0, WhalePose{0, 0, 4, 1, 1}},
	{0.5, WhalePose{0, -0.03, 7, 1, 1}},
	{1, WhalePose{0, 0, 4, 1, 1}},
}}
var WhaleSquint = WhaleTrack{2200 * time.Millisecond, WhaleEaseInOut, []WhaleKeyframe{
	{0, WhalePose{0, -0.04, 0, 1, 0.7}},
	{0.5, WhalePose{0.05, -0.05, 0, 1, 0.78}},
	{1, WhalePose{0, -0.04, 0, 1, 0.7}},
}}
var WhaleSeek = WhaleTrack{1000 * time.Millisecond, WhaleEaseInOut, []WhaleKeyframe{
	{0, WhalePose{0, 0, -4, 1, 1}},
	{0.5, WhalePose{0, -0.05, -1, 1, 1}},
	{1, WhalePose{0, 0, -4, 1, 1}},
}}
var WhaleScan = WhaleTrack{1600 * time.Millisecond, WhaleEaseInOut, []WhaleKeyframe{
	{0, WhalePose{-0.12, 0, 0, 1, 1}},
	{0.5, WhalePose{0.12, 0, 0, 1, 1}},
	{1, WhalePose{-0.12, 0, 0, 1, 1}},
}}
var WhaleDash = WhaleTrack{1100 * time.Millisecond, WhaleStandard, []WhaleKeyframe{
	{0, WhalePose{0, 0, 0, 1, 1}},
	{0.35, WhalePose{0.09, 0, 7, 1, 1}},
	{0.55, WhalePose{-0.02, 0, -3, 1, 1}},
	{1, WhalePose{0, 0, 0, 1, 1}},
}}
var WhaleSway = WhaleTrack{2600 * time.Millisecond, WhaleEaseInOut, []WhaleKeyframe{
	{0, WhalePose{0, 0, -10, 1, 1}},
	{0.5, WhalePose{0, 0, 10, 1, 1}},
	{1, WhalePose{0, 0, -10, 1, 1}},
}}
var WhaleRoll = WhaleTrack{2600 * time.Millisecond, WhaleLinear, []WhaleKeyframe{
	{0, WhalePose{0.12, 0, 0, 1, 1}},
	{0.25, WhalePose{0, 0.09, 0, 1, 1}},
	{0.5, WhalePose{-0.12, 0, 0, 1, 1}},
	{0.75, WhalePose{0, -0.09, 0, 1, 1}},
	{1, WhalePose{0.12, 0, 0, 1, 1}},
}}
var WhaleHop = WhaleTrack{1300 * time.Millisecond, WhaleHopCurve, []WhaleKeyframe{
	{0, WhalePose{0, 0, 0, 1, 1}},
	{0.2, WhalePose{0, -0.14, 0, 0.96, 1.05}},
	{0.4, WhalePose{0, 0, 0, 1.06, 0.94}},
	{0.55, WhalePose{0, 0, 0, 1, 1}},
	{1, WhalePose{0, 0, 0, 1, 1}},
}}
var WhaleDone = WhaleTrack{1800 * time.Millisecond, WhaleStandard, []WhaleKeyframe{
	{0, WhalePose{0, 0, 0, 1, 1}},
	{0.133, WhalePose{0, 0, 0, 1.12, 0.88}},
	{0.256, WhalePose{0, 0, 0, 0.93, 1.09}},
	{0.378, WhalePose{0, 0, 0, 1.04, 0.97}},
	{0.511, WhalePose{0, 0, 0, 1, 1}},
	{1, WhalePose{0, 0, 0, 1, 1}},
}}
var WhalePoke = WhaleTrack{800 * time.Millisecond, WhaleHopCurve, []WhaleKeyframe{
	{0, WhalePose{0, 0, 0, 1, 1}},
	{0.55, WhalePose{0, -0.16, 360, 1, 1}},
	{0.78, WhalePose{0, 0, 360, 1.08, 0.92}},
	{1, WhalePose{0, 0, 360, 1, 1}},
}}
var WhaleBlink = WhaleTrack{2400 * time.Millisecond, WhaleEaseInOut, []WhaleKeyframe{
	{0, WhalePose{0, 0, 0, 1, 1}},
	{0.42, WhalePose{0, 0, 0, 1, 1}},
	{0.46, WhalePose{0, 0, 0, 1, 0.03}},
	{0.48, WhalePose{0, 0, 0, 1, 1.06}},
	{0.5, WhalePose{0, 0, 0, 1, 1}},
	{1, WhalePose{0, 0, 0, 1, 1}},
}}
var WhaleBlinkIdle = WhaleTrack{5000 * time.Millisecond, WhaleLinear, []WhaleKeyframe{
	{0, WhalePose{0, 0, 0, 1, 1}},
	{0.296, WhalePose{0, 0, 0, 1, 1}},
	{0.322, WhalePose{0, 0, 0, 1, 0.03}},
	{0.338, WhalePose{0, 0, 0, 1, 1.06}},
	{0.35, WhalePose{0, 0, 0, 1, 1}},
	{0.692, WhalePose{0, 0, 0, 1, 1}},
	{0.718, WhalePose{0, 0, 0, 1, 0.03}},
	{0.734, WhalePose{0, 0, 0, 1, 1.06}},
	{0.746, WhalePose{0, 0, 0, 1, 1}},
	{1, WhalePose{0, 0, 0, 1, 1}},
}}
var WhaleFidgetHop = WhaleTrack{9000 * time.Millisecond, WhaleEaseInOut, []WhaleKeyframe{
	{0, WhalePose{0, 0, 0, 1, 1}},
	{0.03, WhalePose{0, -0.1, 0, 0.97, 1.04}},
	{0.055, WhalePose{0, 0, 0, 1.05, 0.95}},
	{0.08, WhalePose{0, 0, 0, 1, 1}},
	{1, WhalePose{0, 0, 0, 1, 1}},
}}
var WhaleFidgetSway = WhaleTrack{9000 * time.Millisecond, WhaleEaseInOut, []WhaleKeyframe{
	{0, WhalePose{0, 0, 0, 1, 1}},
	{0.025, WhalePose{0, 0, -8, 1, 1}},
	{0.05, WhalePose{0, 0, 7, 1, 1}},
	{0.075, WhalePose{0, 0, -3, 1, 1}},
	{0.1, WhalePose{0, 0, 0, 1, 1}},
	{1, WhalePose{0, 0, 0, 1, 1}},
}}
var WhaleFidgetStretch = WhaleTrack{9000 * time.Millisecond, WhaleEaseInOut, []WhaleKeyframe{
	{0, WhalePose{0, 0, 0, 1, 1}},
	{0.04, WhalePose{0, 0, 0, 0.94, 1.08}},
	{0.07, WhalePose{0, 0, 0, 1.03, 0.97}},
	{0.09, WhalePose{0, 0, 0, 1, 1}},
	{1, WhalePose{0, 0, 0, 1, 1}},
}}
var WhaleFidgetLook = WhaleTrack{9000 * time.Millisecond, WhaleEaseInOut, []WhaleKeyframe{
	{0, WhalePose{0, 0, 0, 1, 1}},
	{0.03, WhalePose{-0.14, 0, 0, 1, 1}},
	{0.09, WhalePose{-0.14, 0, 0, 1, 1}},
	{0.12, WhalePose{0.14, 0, 0, 1, 1}},
	{0.19, WhalePose{0.14, 0, 0, 1, 1}},
	{0.22, WhalePose{0, 0, 0, 1, 1}},
	{1, WhalePose{0, 0, 0, 1, 1}},
}}
