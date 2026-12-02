package processor

const (
	// Band-limit low-pass filter tuning
	bandlimitLPFreq = 20500.0 // Hz - unconditional band-limit ceiling (above audibility; gives a consistent bandwidth into downstream AAC/Opus/MP3 encoders)
)

// tuneBandlimitLowPass sets the band-limit low-pass filter to a 20.5 kHz
// ceiling whenever the source Nyquist sits above it.
//
// The low-pass sits in circuit at a fixed 20.5 kHz ceiling (12 dB/oct) regardless
// of content or measurements. 20.5 kHz is at the top of human hearing, so the
// band-limit is audibly transparent on voice, music, and singing; it only removes
// inaudible ultrasonics that downstream lossy encoders discard anyway.
//
// Nyquist guard: a 20.5 kHz cutoff requires source Nyquist > 20.5 kHz (sample
// rate > 41 kHz). Standard 44.1/48 kHz+ recordings always stay enabled; lower
// source rates (such as 16, 22.05, or 32 kHz) disable the filter so FFmpeg
// never receives a cutoff at or above Nyquist.
func tuneBandlimitLowPass(config *EffectiveFilterConfig, diagnostics *AdaptiveDiagnostics, measurements *AudioMeasurements) {
	config.BandlimitLowPass.Frequency = bandlimitLPFreq
	config.BandlimitLowPass.Poles = 2 // 12dB/oct - a real ceiling that attenuates before Nyquist
	config.BandlimitLowPass.Mix = 1.0

	if measurements != nil && measurements.SampleRate > 0 && float64(measurements.SampleRate)/2.0 <= bandlimitLPFreq {
		config.BandlimitLowPass.Enabled = false
		if diagnostics != nil {
			diagnostics.BandlimitLPReason = "disabled (source Nyquist <= 20.5 kHz)"
		}
		return
	}

	config.BandlimitLowPass.Enabled = true
	if diagnostics != nil {
		diagnostics.BandlimitLPReason = "20.5 kHz band-limit (always on)"
	}
}
