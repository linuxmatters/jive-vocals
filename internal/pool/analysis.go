package pool

import (
	"context"
	"path/filepath"
	"strings"
	"sync"

	"github.com/linuxmatters/jive-vocals/internal/audio"
	"github.com/linuxmatters/jive-vocals/internal/processor"
	"github.com/linuxmatters/jive-vocals/internal/report"
)

// AnalysisSlot is one file's analysis output. The pool pre-allocates a
// []AnalysisSlot of len(files) and each worker writes only its own index slot,
// so no slot is shared. Collapsing the former parallel results/metas/errs slices
// into one slot struct keeps the three values that always travel together (same
// length, same index) in one place. Ordered reads happen in the caller after the
// pool returns.
type AnalysisSlot struct {
	Result *processor.AnalysisResult
	Meta   *audio.Metadata
	Err    error
}

// AnalysisDeps injects the analysis-pool's two seams so tests can substitute
// fakes to observe concurrency without running real FFmpeg or mutating package
// state, mirroring workerPoolDeps in pool.go. analyse is the per-file analysis
// entry point; openMetadata reads source provenance. Production callers use
// DefaultAnalysisDeps().
type AnalysisDeps struct {
	Analyse      func(context.Context, string, *processor.BaseFilterConfig, processor.ProgressCallback) (*processor.AnalysisResult, error)
	OpenMetadata func(string) (*audio.Metadata, error)
}

func DefaultAnalysisDeps() AnalysisDeps {
	return AnalysisDeps{
		Analyse:      processor.AnalyseOnlyDetailed,
		OpenMetadata: openAudioMetadata,
	}
}

// RunAnalysis analyses files concurrently under a bounded worker pool
// reporting to one interface. It supplies its per-file body to the shared
// runBoundedPool skeleton (which owns the fixed worker queue, the WaitGroup, the
// queued-work ctx check, and the final AllCompleteMsg send). Each worker owns
// its file index, a per-file prefixed logger, and a per-worker config
// clone, mirroring runWorkerPool in pool.go. With env.Jobs == 1 the observable
// outcome matches the serial path.
//
// The caller pre-allocates slots to len(env.Files); each worker writes only its
// own slots[i], so no slot is shared. Ordered printing happens in the caller
// after this returns.
//
// When env.Send is nil the same body runs the no-TTY path with no Send calls:
// every Send is gated by a env.Send != nil check (runBoundedPool gates the final
// AllCompleteMsg the same way).
//
// On cancellation queued work is skipped by the ctx check before the body runs,
// while an in-flight worker aborts mid-frame because ctx is threaded into
// deps.Analyse. Either way wg.Done() fires so wg.Wait() returns and
// AllCompleteMsg is sent.
func RunAnalysis(env Env, slots []AnalysisSlot, deps AnalysisDeps) {
	runBoundedPool(env, nil, func(i int, inputPath string, wlog func(string, ...any)) {
		if env.Send != nil {
			wlog("[ANALYSIS-POOL] Sending AnalysisStartMsg for file %d: %s", i, inputPath)
			env.Send(AnalysisStartMsg{
				FileIndex: i,
				FileName:  inputPath,
				FilePath:  inputPath,
			})
		}

		meta, err := deps.OpenMetadata(inputPath)
		slots[i].Meta = meta
		if err != nil {
			wlog("[ANALYSIS-POOL] openMetadata failed: %v", err)
			slots[i].Err = err
			if env.Send != nil {
				env.Send(AnalysisCompleteMsg{
					FileIndex: i,
					Error:     err,
				})
			}
			return
		}

		clone := env.Base.CloneForWorker(wlog)

		var cb processor.ProgressCallback
		if env.Send != nil {
			cb = func(update processor.ProgressUpdate) {
				wlog("[ANALYSIS-POOL] Progress: Pass %d (%s), %.1f%%, Level %.1f dB", update.Pass, update.PassName, update.Progress*100, update.Level)
				env.Send(AnalysisProgressMsg{
					FileIndex: i,
					Progress:  update.Progress,
					Level:     update.Level,
					HasLevel:  update.HasLevel,
				})
			}
		}

		wlog("[ANALYSIS-POOL] Starting AnalyseOnlyDetailed for %s", inputPath)
		slots[i].Result, slots[i].Err = deps.Analyse(env.Ctx, inputPath, clone, cb)

		if env.Send != nil {
			wlog("[ANALYSIS-POOL] Sending AnalysisCompleteMsg for file %d", i)
			env.Send(AnalysisCompleteMsg{
				FileIndex: i,
				Result:    slots[i].Result,
				Error:     slots[i].Err,
			})
		}
	})
}

func openAudioMetadata(inputPath string) (*audio.Metadata, error) {
	reader, metadata, err := audio.OpenAudioFile(inputPath)
	if err != nil {
		return nil, err
	}
	reader.Close()
	return metadata, nil
}

// AnalysisWriters injects the artefact writers EmitAnalysisReport uses, so tests
// can capture artefacts without touching the filesystem. Production callers use
// DefaultAnalysisWriters().
type AnalysisWriters struct {
	Markdown func(*processor.RunRecord, report.Timings, string) error
	Record   func(*processor.RunRecord, string) error
	Sidecars func(*processor.AudioMeasurements, string) error
}

// DefaultAnalysisWriters returns the writers that put the artefacts on disk.
func DefaultAnalysisWriters() AnalysisWriters {
	return AnalysisWriters{
		Markdown: report.WriteMarkdownReport,
		Record:   processor.WriteRunRecord,
		Sidecars: processor.WriteRunRecordSidecars,
	}
}

// AnalysisRenders bundles the background spectrogram-render state shared
// across the report loop: the fresh specCtx (not the cancelled run ctx), the
// jobs-sized semaphore bounding concurrent renders, and the WaitGroup the caller
// drains before returning so every input-only PNG lands.
type AnalysisRenders struct {
	Ctx context.Context
	Sem chan struct{}
	WG  *sync.WaitGroup
	// ReportErr receives every artefact failure. Concurrent render goroutines
	// call it, so the caller must serialise it.
	ReportErr func(string)
}

// EmitAnalysisReport writes one file's analysis artefacts after a successful
// Pass-1 run: it builds the Pass-1-only run record, runs the shared
// artefact-emission spine (emitReportArtefacts: always-on .md/.json, opt-in
// .jsonl sidecars and input-only spectrogram PNGs under --diagnostics). It returns
// the report path and whether the Markdown report landed.
// Every write failure is non-fatal and isolated so the remaining artefacts still
// emit, matching the processing path in pool.go.
func EmitAnalysisReport(inputPath string, result *processor.AnalysisResult, meta *audio.Metadata, diagnostics bool, writers AnalysisWriters, render AnalysisRenders) (reportPath string, written bool) {
	// Emit the Pass-1-only run record beside the analysis report. The .json
	// path is derived from AnalysisReportPath by swapping the .md extension, so
	// both share the <stem>-<ext>-analysis basename. meta supplies provenance
	// (sample rate, channels) that the Pass-1 record cannot carry on its own.
	reportPath = report.AnalysisReportPath(inputPath)
	stem := strings.TrimSuffix(reportPath, filepath.Ext(reportPath))
	record := processor.NewAnalysisRunRecord(inputPath, result.Measurements)
	if meta != nil {
		record.Run.SampleRateHz = meta.SampleRate
		record.Run.Channels = meta.Channels
		if meta.Duration > 0 {
			record.Run.DurationS = meta.Duration
		}
	}

	// AnalysisSpectrogramStages is the single input stage (no output exists in
	// this mode, decision #5), so the derived list is whole-file + elected
	// regions, up to 3, all input-stage. The source is always the INPUT file;
	// outputPath is unused for the input stage, so "". Analysis and Adaptation
	// are the only timings available (no Pass 1-4); the Processing Summary
	// renders just those two non-zero rows.
	//
	// A Markdown write failure must NOT skip the other artefacts:
	// emitReportArtefacts keeps emitting the independent .json and sidecars on a
	// report-write failure. The caller learns about it from written.
	written = true
	emitReportArtefacts(reportArtefacts{
		rec:         record,
		stem:        stem,
		stages:      processor.AnalysisSpectrogramStages,
		sidecarMeas: result.Measurements,
		timings: report.Timings{
			Analysis:   result.AnalysisDuration,
			Adaptation: result.AdaptationDuration,
		},
		diagnostics: diagnostics,
		renderCtx:   render.Ctx,
		renderSem:   render.Sem,
		renderWG:    render.WG,
		render: func(ctx context.Context, img processor.SpectrogramImage) error {
			return processor.RenderSpectrogramImage(ctx, img, record, inputPath, "", filepath.Dir(reportPath))
		},
		reportErr: render.ReportErr,
		errMsgs: reportErrorMessages{
			inputPath:   inputPath,
			report:      "Failed to write analysis report for %s: %v",
			record:      "Failed to write analysis run record for %s: %v",
			sidecars:    "Failed to write analysis run record sidecars for %s: %v",
			spectrogram: "Failed to render analysis spectrogram %s for %s: %v",
		},
		writeMarkdown: writers.Markdown,
		writeRecord:   writers.Record,
		writeSidecars: writers.Sidecars,
		onReportFail:  func() { written = false },
	})

	return reportPath, written
}
