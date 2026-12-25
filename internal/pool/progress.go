package pool

import (
	"time"

	"github.com/linuxmatters/jive-vocals/internal/processor"
	"github.com/linuxmatters/jive-vocals/internal/report"
)

// timings assembles the complete report.Timings for a processed file: the four
// per-pass durations plus the real-time factor (audio duration / total
// wall-clock from fileStart to now). The factor is omitted (left zero) when the
// input duration is unknown.
func (ph *progressHandler) timings(pass2Time time.Duration, fileStart time.Time, result *processor.ProcessingResult) report.Timings {
	t := report.Timings{
		Pass1: ph.passTime[processor.PassAnalysis-1],
		Pass2: pass2Time,
		Pass3: ph.passTime[processor.PassMeasuring-1],
		Pass4: ph.passTime[processor.PassNormalising-1],
	}
	if result.InputMetadata.DurationSecs > 0 {
		totalTime := time.Since(fileStart)
		audioDuration := time.Duration(result.InputMetadata.DurationSecs * float64(time.Second))
		t.RealTimeFactor = float64(audioDuration) / float64(totalTime)
	}
	return t
}

// progressHandler relays processor progress updates to the interface and records
// per-pass timings from the start/end progress boundaries.
type progressHandler struct {
	send      func(any)
	log       func(string, ...any)
	fileIndex int

	// passStart/passTime bracket the wall-clock of the four passes, indexed by
	// PassNumber-1 (PassAnalysis..PassNormalising).
	passStart [4]time.Time
	passTime  [4]time.Duration

	// summary is the filter-chain status view-model, built from the Pass-2 start
	// update (chain + analysis rows). The pool reads it back at completion to merge
	// the limiter ceiling before the final AdaptedSummaryMsg.
	summary AdaptedSummary
}

// passCompleteThreshold treats any progress at or above this value as a pass-end
// signal. The producer emits an explicit 1.0 end event, but a stray non-exact
// value (e.g. 0.999) must still close the pass rather than silently drop its
// duration, so we bracket on a threshold instead of exact float equality.
const passCompleteThreshold = 0.999

func (ph *progressHandler) callback(update processor.ProgressUpdate) {
	ph.log("[MAIN] Sending ProgressMsg: Pass %d (%s), Progress %.1f%%, Level %.1f dB", update.Pass, update.PassName, update.Progress*100, update.Level)

	// Bracket each pass to measure its wall-clock duration. The first update seen
	// for a pass marks its start (start time still zero); progress at or above
	// passCompleteThreshold marks its end. Keying the start off the first sighting
	// and the end off a threshold avoids exact float-equality on the progress value.
	if update.Pass >= processor.PassAnalysis && update.Pass <= processor.PassNormalising {
		idx := int(update.Pass) - 1
		if ph.passStart[idx].IsZero() {
			ph.passStart[idx] = time.Now()
		}
		if update.Progress >= passCompleteThreshold {
			ph.passTime[idx] = time.Since(ph.passStart[idx])
		}
	}

	ph.send(ProgressMsg{
		FileIndex:    ph.fileIndex,
		Pass:         update.Pass,
		PassName:     update.PassName,
		Progress:     update.Progress,
		Level:        update.Level,
		HasLevel:     update.HasLevel,
		Duration:     update.Duration,
		Measurements: update.Measurements,
	})

	// At Pass-2 start the update carries the post-AdaptConfig config + diagnostics.
	// Build the filter-chain status summary (chain + analysis rows; limiter pending)
	// and send it as a one-off state-change message. Retain it on the handler so the
	// pool can merge the limiter ceiling at completion. Off path (Config nil): no
	// summary, no message.
	if update.Config != nil {
		ph.summary = NewAdaptedSummary(update.Config, update.Diagnostics, update.Measurements)
		ph.send(AdaptedSummaryMsg{
			FileIndex: ph.fileIndex,
			Summary:   ph.summary,
		})
	}

	// At Pass-4 start the update carries the just-computed limiter ceiling. Merge it
	// into the retained summary and resend so the Limiter row lights to its ceiling
	// (or settles to OFF) WHILE the file is still processing, not only at completion.
	// Read-only surfacing: the ceiling is the same value the final NormResult reports.
	if update.Limiter != nil {
		ph.summary = ph.summary.WithLimiterProgress(update.Limiter)
		ph.send(AdaptedSummaryMsg{
			FileIndex: ph.fileIndex,
			Summary:   ph.summary,
		})
	}
}
