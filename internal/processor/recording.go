package processor

import "math"

// ComputeRecordingScore grades the INPUT capture quality from Pass-1
// measurements, the counterpart to ComputeQualityScore (which grades the
// OUTPUT against spec). The output score saturates near 5 stars because the
// normaliser reliably hits the -16 LUFS contract; this score genuinely varies
// with how the source was recorded, so the pair tells the value story
// (Recording 2 stars -> Processed 5 stars = "your capture clipped, we caught
// it"). It reuses the QualityScore type, the qualityStarBands, and starsForScore
// so the two scores share one star/label vocabulary.
//
// Thresholds are grounded on a 51-file corpus sweep (2026-06-12): they spread
// the corpus 5x13 / 4x16 / 3x13 / 2x9 / 1x0, anchored corpus-top and
// absolute-bottom so the low bands populate honestly on bad captures the corpus
// lacks. Each constant cites whether its anchor is corpus-derived or an absolute
// red line. Like ComputeQualityScore it never returns a constant.
//
// The cleanliness axis was re-anchored onto the K-weighted momentary-LUFS axis
// after the VAD noise-seed axis unify: the SNR numerator moved from
// SpeechProfile.RMSLevel to SpeechProfile.MomentaryLUFS (same axis as the noise
// floor) and recordingSNRZero moved 12 -> 16. The resulting 55-stem spread is
// 12x5* / 14x4* / 18x3* / 11x2* / 0x1*.
const (
	recordingWeightCleanliness = 0.50 // SNR + noise floor
	recordingWeightHeadroom    = 0.30 // input true peak (the real discriminator)
	recordingWeightLevel       = 0.20 // level deficit + loudness range
)

// Cleanliness thresholds.
const (
	// SNR gap (SpeechMomentaryLUFS - NoiseFloor, dB). full=45 corpus-top (max
	// measured SNR ~46.7); zero=16 absolute red line below every real capture
	// (corpus SNR min ~20.4), so only worse-than-corpus captures score 0.
	// Numerator is SpeechProfile.MomentaryLUFS so the gap shares the
	// momentary-LUFS axis the noise floor uses.
	recordingSNRFull = 45.0
	recordingSNRZero = 16.0
	// Noise floor (K-weighted momentary-LUFS). full=-75 corpus/existing-rubric
	// clean anchor; zero=-45 absolute (audibly hissy).
	recordingFloorFull = -75.0
	recordingFloorZero = -45.0
	// Blend of SNR and floor when a SpeechProfile is elected.
	recordingSNRWeight   = 0.7
	recordingFloorWeight = 0.3
)

// Headroom thresholds (input true peak, dBTP). full=-6 corpus p25 (healthy
// headroom); zero=-1 absolute clipping / inter-sample red line. This axis does
// the real discriminating: hot captures score 0.
const (
	recordingHeadroomFull = -6.0
	recordingHeadroomZero = -1.0
)

// Level & consistency thresholds.
const (
	// Sane-capture loudness target (LUFS); only deficit below it is penalised,
	// louder captures are not docked on this axis.
	recordingLevelTarget = -23.0
	// Deficit (LU below target). full<=6 LU deficit (InputI>=-29); zero>=18 LU
	// (InputI<=-41, painfully quiet).
	recordingDeficitFull = 6.0
	recordingDeficitZero = 18.0
	// Loudness range (LU). full=13 corpus p25; zero=22 absolute sprawl.
	recordingLRAFull = 13.0
	recordingLRAZero = 22.0
	// Blend of deficit and LRA scores.
	recordingDeficitWeight = 0.6
	recordingLRAWeight     = 0.4
)

// linearScore maps v onto [0,1] along a direction-agnostic linear ramp: 1.0 at
// v==full, 0.0 at v==zero, linear between, clamped. It works whether full is
// greater or less than zero (e.g. a "more negative is better" dBFS axis).
func linearScore(v, full, zero float64) float64 {
	if full == zero {
		if v == full {
			return 1.0
		}
		return 0.0
	}
	t := (v - zero) / (full - zero)
	return min(1.0, max(0.0, t))
}

// ComputeRecordingScore derives the source-capture quality rating from Pass-1
// INPUT measurements. It takes *AudioMeasurements (not *ProcessingResult) so it
// serves both processing mode (result.Measurements) and analysis-only mode
// (which has measurements but no full ProcessingResult). A nil m yields the
// worst rating so the score stays honest.
func ComputeRecordingScore(m *AudioMeasurements) QualityScore {
	if m == nil {
		return QualityScore{Stars: 0, Label: "Poor"}
	}

	cleanliness := recordingCleanliness(m)
	headroom := linearScore(m.Loudness.InputTP, recordingHeadroomFull, recordingHeadroomZero)
	level := recordingLevel(m)

	composite := 100 * (recordingWeightCleanliness*cleanliness +
		recordingWeightHeadroom*headroom +
		recordingWeightLevel*level)

	stars, label := starsForScore(composite)
	return QualityScore{Score: composite, Stars: stars, Label: label}
}

// RecordingAdvice says what improves the next recording. The parts follow the
// axes of ComputeRecordingScore, so the advice and the stars agree.
type RecordingAdvice struct {
	Gain GainAdviceResult
	// Headroom: the gain is acceptable, but a louder moment can clip. HeadroomDB is
	// the signed change of the gain that reaches the target.
	Headroom   bool
	HeadroomDB float64
	// Closer: the voice is not far enough above the noise.
	Closer bool
	// Quieter: the room itself is too loud, and not only close to a quiet voice.
	Quieter bool
	// Steadier: the loudness range is too wide.
	Steadier bool
}

// AdviseRecording gives advice for each axis that alone rates below "Great". The
// floor of a loud recording is high too, so Quieter also needs a short distance
// between the voice and the noise. A value that Pass 1 did not measure gives no advice.
func AdviseRecording(m *AudioMeasurements) RecordingAdvice {
	if m == nil {
		return RecordingAdvice{}
	}
	great := qualityStarBands[1].min / 100
	short := func(v, full, zero float64) bool { return linearScore(v, full, zero) < great }

	advice := RecordingAdvice{
		Gain:     GainAdvice(m.Loudness.InputTP),
		Steadier: short(m.Loudness.InputLRA, recordingLRAFull, recordingLRAZero),
	}
	if advice.Gain.Kind == GainFine && short(m.Loudness.InputTP, recordingHeadroomFull, recordingHeadroomZero) {
		advice.Headroom, advice.HeadroomDB = true, math.Round(GainAdviceTargetTP-m.Loudness.InputTP)
	}
	floor := m.Regions.NoiseProfile.floorOrZero()
	if floor == 0 {
		return advice
	}
	speech := m.Regions.SpeechProfile
	advice.Closer = speech != nil && short(speech.MomentaryLUFS-floor, recordingSNRFull, recordingSNRZero)
	advice.Quieter = short(floor, recordingFloorFull, recordingFloorZero) && (speech == nil || advice.Closer)
	return advice
}

// recordingCleanliness blends SNR and noise floor when a SpeechProfile is
// elected. Without one, SNR is unavailable, so it falls back to the
// noise-floor-only score rather than awarding free credit.
func recordingCleanliness(m *AudioMeasurements) float64 {
	floorScore := linearScore(m.Regions.NoiseProfile.floorOrZero(), recordingFloorFull, recordingFloorZero)

	speech := m.Regions.SpeechProfile
	if speech == nil {
		return floorScore
	}
	snrGap := speech.MomentaryLUFS - m.Regions.NoiseProfile.floorOrZero()
	snrScore := linearScore(snrGap, recordingSNRFull, recordingSNRZero)
	return recordingSNRWeight*snrScore + recordingFloorWeight*floorScore
}

// recordingLevel blends the loudness deficit (quiet captures penalised, loud
// ones not) and the loudness range (sprawl penalised).
func recordingLevel(m *AudioMeasurements) float64 {
	deficit := max(0, recordingLevelTarget-m.Loudness.InputI)
	deficitScore := linearScore(deficit, recordingDeficitFull, recordingDeficitZero)
	lraScore := linearScore(m.Loudness.InputLRA, recordingLRAFull, recordingLRAZero)
	return recordingDeficitWeight*deficitScore + recordingLRAWeight*lraScore
}

// floorOrZero returns the elected room-tone noise floor on the K-weighted
// momentary-LUFS axis (overwritten by detectVoiceActivity), or 0 when no
// NoiseProfile was elected. Compare it only against momentary-LUFS values,
// never an astats-RMS dBFS level. A 0 floor scores as maximally dirty, keeping
// the fallback honest.
func (np *NoiseProfile) floorOrZero() float64 {
	if np == nil {
		return 0
	}
	return np.MeasuredNoiseFloor
}
