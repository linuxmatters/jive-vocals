// Package processor handles audio analysis and processing
package processor

import (
	"math"
	"strconv"
	"strings"
)

// AdaptConfig tunes all filter parameters based on Pass 1 measurements.
// This is the main entry point for adaptive configuration.
// It returns per-file effective config and diagnostics without mutating the caller's base seed.
func AdaptConfig(config *BaseFilterConfig, measurements *AudioMeasurements) (*EffectiveFilterConfig, *AdaptiveDiagnostics) {
	effectiveConfig := deriveEffectiveFilterConfig(config)
	if effectiveConfig == nil {
		return nil, nil
	}
	diagnostics := &AdaptiveDiagnostics{}

	// Tune each filter adaptively based on measurements
	// Order matters: gate threshold calculated BEFORE denoise filters
	// The rumble highpass is fixed (80 Hz, 12 dB/oct) from defaultRumbleHighPassConfig; no tuning step.
	tuneBandlimitLowPass(effectiveConfig, diagnostics, measurements) // 20.5 kHz band-limit (guarded at source Nyquist)

	// NoiseReduction (anlmdn + afftdn): anlmdn is fixed from spike validation.
	// afftdn caps nr at 12 dB to avoid warble and adapts four behaviours: it is
	// dropped on voice-activated captures; otherwise its nf tracks the measured
	// noise floor with track_noise off; on a trustworthy room-tone region it runs
	// a measured custom band-noise shape instead of the flat white model; and on
	// low-separation white fallback it ramps nr down toward 6 dB.
	tuneNoiseReduction(effectiveConfig, diagnostics, measurements)

	tuneSpeechGate(effectiveConfig, diagnostics, measurements) // Soft expander gate cleaning inter-speech gaps
	tuneDeesser(effectiveConfig, measurements)
	tuneLevellingCompressor(effectiveConfig, measurements)
	tuneResample(effectiveConfig, measurements) // Preserve detected source sample rate
	// The limiter lives in Pass 4 and is tuned from Pass 3 measurements, not here.

	// Final safety checks
	sanitiseConfig(effectiveConfig)

	return effectiveConfig, diagnostics
}

// tuneResample preserves the detected source sample rate in the output format
// stage (Pass 2 and Pass 4) instead of resampling everything to 44.1 kHz. When
// measurements carry no positive sample rate (synthetic/unit-test calls), the
// base config's fallback rate stands (or defaults to 44.1 kHz if unset).
func tuneResample(config *EffectiveFilterConfig, measurements *AudioMeasurements) {
	if measurements != nil && measurements.SampleRate > 0 {
		config.Resample.SampleRate = measurements.SampleRate
	} else if config.Resample.SampleRate <= 0 {
		config.Resample.SampleRate = defaultResampleConfig().SampleRate
	}
}

// afftdn's nf parameter accepts a noise floor in [-80, -20] dB. The measured
// Noise.Floor (clamped to [-90, -30] in the analyser) is re-clamped to this range.
const (
	afftdnNoiseFloorMinDB = -80.0
	afftdnNoiseFloorMaxDB = -20.0
)

// Measured custom afftdn profile gates. The custom spectral shape (nt=custom:bn)
// is used only when the room-tone band measurement is trustworthy: a clear
// speech/noise gap so the elected room tone is genuine ambience, and a flat
// (noise-like) room-tone spectrum so the measured shape describes broadband
// noise rather than tonal bleed. Both thresholds are corpus-derived.
const (
	// afftdnCustomMinSeparationDB is the minimum gate separation (voiced p10 minus
	// noise p95) for the custom profile. Below it the room tone may be contaminated
	// by speech, so the measured shape is untrustworthy.
	afftdnCustomMinSeparationDB = 12.0
	// afftdnCustomMinFlatness is the minimum room-tone spectral flatness for the
	// custom profile. Below it the room tone is tonal (hum, resonance) rather than
	// broadband, so a measured shape risks over-fitting tonal peaks.
	afftdnCustomMinFlatness = 0.45
)

// afftdnMinNoiseReductionWhiteFallback is the nr floor used on the white-noise
// fallback path (nt=w) when GateSeparationDB is near zero. afftdn's flat noise
// model assumes equal noise energy at every frequency; real high-frequency
// content naturally carries less speech energy than low/mid, so under that
// assumption a fixed nr=12 subtracts real high-frequency signal along with
// noise, far more at high frequencies than low (issue #155: measured -0.3 dB
// at 80-250 Hz vs -7.9 dB at 9-12 kHz on a 0.88 dB-separation file). Below
// afftdnCustomMinSeparationDB the room tone is already too speech-contaminated
// to trust for the custom band-noise shape; in that same low-confidence band,
// full-strength flat-white suppression does more harm than good, so nr ramps
// down toward this floor as separation approaches 0.
const afftdnMinNoiseReductionWhiteFallback = 6.0

// scaleAfftdnNoiseReductionForSeparation ramps afftdn's nr linearly between
// afftdnMinNoiseReductionWhiteFallback (at 0 dB separation) and the default 12
// (at afftdnCustomMinSeparationDB and above) on the white-noise fallback path,
// rounded to 1 decimal place. Non-finite separation (NaN/Inf) or values at or
// above afftdnCustomMinSeparationDB return the unmodified 12, so well-separated
// files see no change in behaviour.
func scaleAfftdnNoiseReductionForSeparation(separationDB float64) float64 {
	const fullNR = 12.0
	if !isFinite(separationDB) || separationDB >= afftdnCustomMinSeparationDB {
		return fullNR
	}
	if separationDB < 0 {
		separationDB = 0
	}
	t := separationDB / afftdnCustomMinSeparationDB
	nr := afftdnMinNoiseReductionWhiteFallback + t*(fullNR-afftdnMinNoiseReductionWhiteFallback)
	return math.Round(nr*10) / 10
}

// afftdnBandShapeClipDB bounds each emitted bn value; afftdn clips bn to
// [-24, +24] dB internally, so the builder matches that range.
const afftdnBandShapeClipDB = 24.0

// buildAfftdnBandNoise turns a per-band RMS vector into the afftdn bn string: each
// band is expressed RELATIVE to the band mean (white noise = all zeros), clipped
// to afftdn's [-24, +24] dB range, formatted "%.1f" and joined by "|". Returns
// the empty string for an empty input so the caller falls back to the white path.
//
// The top band (centre 24000 Hz) sits above the 20.5 kHz band-limit and at or
// above Nyquist for 48 kHz audio, so it has no measurable noise and comes back
// non-finite (NaN/Inf). Such bands must not poison the mean or emit a NaN/Inf
// token (afftdn would reject it). The mean is taken over finite bands only, and a
// non-finite band is emitted as 0.0 (flat, the white reference for a band with no
// measurable noise). If no band is finite there is no shape to emit, so return
// empty and let the caller fall back to the white path.
func buildAfftdnBandNoise(bands []float64) string {
	if len(bands) == 0 {
		return ""
	}

	var sum float64
	var finite int
	for _, v := range bands {
		if isFinite(v) {
			sum += v
			finite++
		}
	}
	if finite == 0 {
		return ""
	}
	mean := sum / float64(finite)

	parts := make([]string, len(bands))
	for i, v := range bands {
		if !isFinite(v) {
			parts[i] = strconv.FormatFloat(0.0, 'f', 1, 64)
			continue
		}
		shape := v - mean
		shape = max(-afftdnBandShapeClipDB, min(afftdnBandShapeClipDB, shape))
		parts[i] = strconv.FormatFloat(shape, 'f', 1, 64)
	}
	return strings.Join(parts, "|")
}

// useCustomAfftdnProfile reports whether the measured room-tone spectrum is
// trustworthy enough to drive afftdn's custom noise model: a NoiseProfile with
// all bands measured, a wide enough speech/noise gap, and a flat enough (noise-
// like) room-tone spectrum.
func useCustomAfftdnProfile(measurements *AudioMeasurements) bool {
	profile := measurements.Regions.NoiseProfile
	if profile == nil || !profile.BandsMeasured {
		return false
	}
	if measurements.Regions.GateSeparationDB < afftdnCustomMinSeparationDB {
		return false
	}
	return profile.Spectral.Flatness >= afftdnCustomMinFlatness
}

// tuneNoiseReduction adapts the afftdn FFT denoise tail to Pass 1 measurements.
// Four behaviours: drop afftdn on voice-activated captures (the gated capture
// floor is already 0 dB silence, so spectral denoise has nothing useful to do and
// only risks warble); otherwise pin afftdn's nf to the measured noise floor with
// track_noise off so it holds a static floor rather than adapting frame to frame;
// on a trustworthy room-tone region (useCustomAfftdnProfile) swap the flat white
// noise model for the measured custom band-noise shape; and on low-separation
// white fallback with an elected SpeechProfile, scale nr down from its 12 dB
// default toward 6 dB (scaleAfftdnNoiseReductionForSeparation). anlmdn stays fixed.
func tuneNoiseReduction(config *EffectiveFilterConfig, diagnostics *AdaptiveDiagnostics, measurements *AudioMeasurements) {
	if measurements.Noise.VoiceActivated {
		config.NoiseReduction.AfftdnEnabled = false
		if diagnostics != nil {
			diagnostics.AfftdnEnabled = false
			diagnostics.AfftdnDisableReason = "voice_activated"
		}
		return
	}

	if diagnostics != nil {
		diagnostics.AfftdnEnabled = config.NoiseReduction.AfftdnEnabled
	}

	// Guard: a zero floor means unmeasured. Leave the defaults (afftdn on,
	// track_noise on, nf unset) as a safe fallback.
	if measurements.Noise.Floor == 0 {
		return
	}

	floor := max(afftdnNoiseFloorMinDB, min(afftdnNoiseFloorMaxDB, measurements.Noise.Floor))
	config.NoiseReduction.AfftdnNoiseFloor = floor
	config.NoiseReduction.AfftdnTrackNoise = false
	if diagnostics != nil {
		diagnostics.AfftdnNoiseFloorDB = floor
	}

	// Measured custom noise profile: when the room-tone band spectrum is
	// trustworthy, emit the measured spectral shape (nt=custom:bn) instead of
	// white. nf (the absolute level, set above) and nr (the depth) still stack on
	// top; bn carries only the shape. Otherwise the white path stands.
	config.NoiseReduction.AfftdnNoiseType = "w"
	if useCustomAfftdnProfile(measurements) {
		if bn := buildAfftdnBandNoise(measurements.Regions.NoiseProfile.BandNoise); bn != "" {
			config.NoiseReduction.AfftdnNoiseType = "custom"
			config.NoiseReduction.AfftdnBandNoise = bn
		}
	}
	// GateSeparationDB degrades to a non-informative value when no SpeechProfile
	// was elected (deriveGateStatistics' documented "no profile" case), so only
	// scale nr down on the white path when there is a real profile behind the
	// separation number.
	if config.NoiseReduction.AfftdnNoiseType == "w" && measurements.Regions.SpeechProfile != nil {
		config.NoiseReduction.AfftdnNoiseReduction = scaleAfftdnNoiseReductionForSeparation(measurements.Regions.GateSeparationDB)
	}
	if diagnostics != nil {
		diagnostics.AfftdnNoiseType = config.NoiseReduction.AfftdnNoiseType
	}
}

// sanitiseConfig ensures no NaN or Inf values remain after adaptive tuning.
func sanitiseConfig(config *EffectiveFilterConfig) {
	sanitiseBiquadConfig(&config.RumbleHighPass, rumbleHPDefaultFreq)
	sanitiseBiquadConfig(&config.BandlimitLowPass, bandlimitLPFreq)
	sanitiseNoiseReductionConfig(&config.NoiseReduction)
	sanitiseSpeechGateConfig(&config.SpeechGate)
	sanitiseLevellingCompressorConfig(&config.LevellingCompressor)
	sanitiseDeesserConfig(&config.Deesser)
}

func sanitiseBiquadConfig(config *BiquadFilterConfig, defaultFreq float64) {
	config.Frequency = sanitiseFloat(config.Frequency, defaultFreq)
	config.Width = sanitiseFloat(config.Width, 0.707)
	config.Mix = sanitiseFloat(config.Mix, 1.0)
}

func sanitiseNoiseReductionConfig(config *NoiseReductionConfig) {
	defaults := defaultNoiseReductionConfig()
	config.Strength = sanitiseFloat(config.Strength, defaults.Strength)
	config.PatchSec = sanitiseFloat(config.PatchSec, defaults.PatchSec)
	config.ResearchSec = sanitiseFloat(config.ResearchSec, defaults.ResearchSec)
	config.Smooth = sanitiseFloat(config.Smooth, defaults.Smooth)
	config.AfftdnNoiseReduction = sanitiseFloat(config.AfftdnNoiseReduction, defaults.AfftdnNoiseReduction)
	// AfftdnNoiseFloor must never carry NaN/Inf into the afftdn format string.
	// The default is the unset zero value, which omits nf=.
	config.AfftdnNoiseFloor = sanitiseFloat(config.AfftdnNoiseFloor, defaults.AfftdnNoiseFloor)
	// A "custom" noise type with no band shape would emit nt=custom with no bn,
	// which afftdn rejects; revert to white so the builder stays well-formed.
	if config.AfftdnNoiseType == "custom" && config.AfftdnBandNoise == "" {
		config.AfftdnNoiseType = "w"
	}
}

func sanitiseSpeechGateConfig(config *SpeechGateConfig) {
	defaults := defaultSpeechGateConfig()
	if math.IsNaN(config.Threshold) || math.IsInf(config.Threshold, 0) || config.Threshold <= 0 {
		config.Threshold = speechGateDefaultThreshold
	}
	config.Ratio = sanitiseFloat(config.Ratio, defaults.Ratio)
	config.Attack = sanitiseFloat(config.Attack, defaults.Attack)
	config.Release = sanitiseFloat(config.Release, defaults.Release)
	config.Range = sanitiseFloat(config.Range, defaults.Range)
	config.Knee = sanitiseFloat(config.Knee, defaults.Knee)
	config.Makeup = sanitiseFloat(config.Makeup, defaults.Makeup)
}

func sanitiseLevellingCompressorConfig(config *LevellingCompressorConfig) {
	defaults := defaultLevellingCompressorConfig()
	config.Ratio = sanitiseFloat(config.Ratio, defaults.Ratio)
	config.Threshold = sanitiseFloat(config.Threshold, defaultLevellingCompressorThreshold)
	config.Attack = sanitiseFloat(config.Attack, defaults.Attack)
	config.Release = sanitiseFloat(config.Release, defaults.Release)
	config.Makeup = sanitiseFloat(config.Makeup, defaults.Makeup)
	config.Knee = sanitiseFloat(config.Knee, defaults.Knee)
	config.Mix = sanitiseFloat(config.Mix, defaults.Mix)
}

func sanitiseDeesserConfig(config *DeesserConfig) {
	defaults := defaultDeesserConfig()
	config.Intensity = sanitiseFloat(config.Intensity, defaultDeessIntensity)
	config.Amount = sanitiseFloat(config.Amount, defaults.Amount)
	config.Frequency = sanitiseFloat(config.Frequency, defaults.Frequency)
}
