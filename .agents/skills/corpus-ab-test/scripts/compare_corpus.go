//go:build ignore

package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
)

const (
	modeNeutral = "neutral"
	modeDSP     = "dsp"

	maxTruePeakDBTP      = -1.0
	truePeakWorseningTol = 0.05
	tolEpsilon           = 1e-9
)

// =============================================================================
// RunRecord JSON schema (mirrors internal/processor/runrecord_json.go & _units.go)
// =============================================================================

type runRecord struct {
	SchemaVersion int                 `json:"schema_version"`
	Run           runProvenance       `json:"run"`
	Loudness      loudnessDomain      `json:"loudness"`
	Dynamics      dynamicsDomain      `json:"dynamics"`
	Spectral      spectralDomain      `json:"spectral"`
	Noise         *noiseBlock         `json:"noise"`
	Regions       *regionsBlock       `json:"regions"`
	Filters       *filtersBlock       `json:"filters"`
	Normalisation *normalisationBlock `json:"normalisation"`
}

type runProvenance struct {
	InputFile string   `json:"input_file"`
	Version   string   `json:"version"`
	DurationS *float64 `json:"duration_s"`
}

type loudnessDomain struct {
	Stages loudnessStages `json:"stages"`
}

type loudnessStages struct {
	Final *loudnessMetrics `json:"final"`
}

type loudnessMetrics struct {
	IntegratedLUFS *float64 `json:"integrated_lufs"`
	TruePeakDBTP   *float64 `json:"true_peak_dbtp"`
	LRALU          *float64 `json:"lra_lu"`
}

type dynamicsDomain struct {
	Stages dynamicsStages `json:"stages"`
}

type dynamicsStages struct {
	Final *dynamicsMetrics `json:"final"`
}

type dynamicsMetrics struct {
	RMSLevelDBFS *float64 `json:"rms_level_dbfs"`
}

type spectralDomain struct {
	Stages spectralStages `json:"stages"`
}

type spectralStages struct {
	Final *spectralMetrics `json:"final"`
}

type spectralMetrics struct {
	CentroidHz *float64 `json:"centroid_hz"`
	Flatness   *float64 `json:"flatness"`
	RolloffHz  *float64 `json:"rolloff_hz"`
}

type noiseBlock struct {
	FloorDBFS      *float64 `json:"floor_dbfs"`
	VoiceActivated bool     `json:"voice_activated"`
}

type regionsBlock struct {
	RoomTone       roomToneRegion  `json:"room_tone"`
	Speech         speechRegionRec `json:"speech"`
	GateStatistics *gateStatistics `json:"gate_statistics"`
}

type roomToneRegion struct {
	Elected *roomToneElected `json:"elected"`
}

type roomToneElected struct {
	StartS    *float64 `json:"start_s"`
	DurationS *float64 `json:"duration_s"`
}

type speechRegionRec struct {
	Elected *speechElected `json:"elected"`
}

type speechElected struct {
	Region speechBounds `json:"region"`
}

type speechBounds struct {
	StartS    *float64 `json:"start_s"`
	EndS      *float64 `json:"end_s"`
	DurationS *float64 `json:"duration_s"`
}

type gateStatistics struct {
	GateSeparationDB *float64 `json:"gate_separation_db"`
}

type filtersBlock struct {
	NoiseReduction      *noiseReductionConfig `json:"noise_reduction"`
	SpeechGate          *thresholdConfig      `json:"speech_gate"`
	LevellingCompressor *thresholdConfig      `json:"levelling_compressor"`
	Deesser             *deesserConfig        `json:"deesser"`
	Diagnostics         *adaptiveDiagnostics  `json:"diagnostics"`
}

type noiseReductionConfig struct {
	AfftdnEnabled   bool   `json:"afftdn_enabled"`
	AfftdnNoiseType string `json:"afftdn_noise_type"`
}

type thresholdConfig struct {
	ThresholdDB *float64 `json:"threshold_db"`
}

type deesserConfig struct {
	Intensity *float64 `json:"intensity"`
}

type adaptiveDiagnostics struct {
	NarrowGap bool `json:"narrow_gap"`
}

type normalisationBlock struct {
	WithinTarget      bool     `json:"within_target"`
	OutputDBTP        *float64 `json:"output_dbtp"`
	ActualNormDynamic bool     `json:"actual_norm_dynamic"`
	LimiterEnabled    bool     `json:"limiter_enabled"`
	LimiterClamped    bool     `json:"limiter_clamped"`
}

// =============================================================================
// Discovery & Parsing Types
// =============================================================================

type stemArtifacts struct {
	Stem           string
	LUFSSlug       string
	SlugConflict   bool
	JSONPath       string
	MDPath         string
	AudioPath      string
	IntervalsPath  string
	CandidatesPath string
	Spectrograms   map[string]string // "<kind>-<stage>" -> full path
}

type tuiLogReport struct {
	Path       string
	Found      bool
	MaxFailed  int
	ErrorLines []string
}

type discreteDiff struct {
	Stem  string
	Field string
	Base  string
	Cand  string
}

type metricSpec struct {
	Name       string
	Unit       string
	Tolerance  float64
	IsRelative bool
	Extract    func(*runRecord) *float64
}

type metricOutlier struct {
	Stem     string
	Base     *float64
	Cand     *float64
	AbsDelta float64
	RelDelta float64
	Reason   string
}

type metricSummary struct {
	Spec        metricSpec
	Compared    int
	MaxAbsDelta float64
	MaxAbsStem  string
	SumAbsDelta float64
	MaxRelDelta float64
	MaxRelStem  string
	SumRelDelta float64
	Outliers    []metricOutlier
}

type electionDiff struct {
	Stem   string
	Region string
	Base   string
	Cand   string
}

type audioStatus string

const (
	audioExact        audioStatus = "exact"
	audioPCMIdentical audioStatus = "pcm_identical"
	audioPCMDiff      audioStatus = "pcm_diff"
	audioMissing      audioStatus = "missing"
	audioSkipped      audioStatus = "skipped"
	audioError        audioStatus = "error"
)

type audioResult struct {
	Stem       string
	Status     audioStatus
	BaseSHA256 string
	CandSHA256 string
	BasePCMMD5 string
	CandPCMMD5 string
	Err        string
}

type timingEntry struct {
	Pass1      float64
	Pass2      float64
	Pass3      float64
	Pass4      float64
	Analysis   float64
	Adaptation float64
	Total      float64
	RTF        float64
	HasRTF     bool
	Found      bool
}

type timingDelta struct {
	Stem      string
	BaseTotal float64
	CandTotal float64
	RelChange float64
}

type batchTiming struct {
	Found       bool
	WallSeconds float64
	HasWall     bool
	Files       int
	HasFiles    bool
	Flags       string
	HasFlags    bool
}

type specStatus string

const (
	specExact            specStatus = "sha256_identical"
	specLosslessMetadata specStatus = "lossless_metadata"
	specPixelDiff        specStatus = "pixel_diff"
	specError            specStatus = "error"
)

type specResult struct {
	Stem     string
	Key      string
	BasePath string
	CandPath string
	Status   specStatus
	SSIM     float64
	PSNR     float64
	PSNRInf  bool
	DiffPath string
	Err      string
}

type diagPresenceDiff struct {
	Stem   string
	Detail string
}

// =============================================================================
// Compiled Regexes
// =============================================================================

var (
	reProcessedFile = regexp.MustCompile(`^(.+)-LUFS-(\d+)-processed(\..+)$`)
	reSpectrogram   = regexp.MustCompile(`^\.spectrogram-([a-z0-9]+-[a-z0-9]+)\.png$`)
	reANSI          = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)
	reTUIFailed     = regexp.MustCompile(`(?i)\b(\d+)\s+failed\b`)
	reDurationHMS   = regexp.MustCompile(`^(\d+)h\s+(\d+)m\s+(\d+(?:\.\d+)?)s$`)
	reDurationMS    = regexp.MustCompile(`^(\d+)m\s+(\d+(?:\.\d+)?)s$`)
	reDurationS     = regexp.MustCompile(`^(\d+(?:\.\d+)?)s$`)
	reRTF           = regexp.MustCompile(`^(\d+(?:\.\d+)?)x$`)
	reFFmpegMD5     = regexp.MustCompile(`(?i)MD5=([0-9a-f]+)`)
	reFFmpegSSIM    = regexp.MustCompile(`All:([0-9]+(?:\.[0-9]+)?)`)
	reFFmpegPSNR    = regexp.MustCompile(`average:([0-9]+(?:\.[0-9]+)?|inf)`)
)

// =============================================================================
// Main
// =============================================================================

func main() {
	os.Exit(run())
}

func run() int {
	var (
		mode             string
		reportPath       string
		diffDir          string
		workers          int
		maxSlowdownPct   float64
		skipAudio        bool
		skipSpectrograms bool
	)

	flag.StringVar(&mode, "mode", modeNeutral, "comparison mode: neutral or dsp")
	flag.StringVar(&reportPath, "report", "", "optional path to write full Markdown report")
	flag.StringVar(&diffDir, "diff-dir", "", "optional directory for amplified spectrogram diff PNGs")
	flag.IntVar(&workers, "workers", runtime.NumCPU(), "parallel worker count for hashing and ffmpeg checks")
	flag.Float64Var(&maxSlowdownPct, "max-slowdown-pct", 0, "optional max allowed slowdown percentage (> 0 gates batch wall-clock and corpus total per-file duration)")
	flag.BoolVar(&skipAudio, "skip-audio", false, "skip FLAC SHA-256 and PCM MD5 checks")
	flag.BoolVar(&skipSpectrograms, "skip-spectrograms", false, "skip diagnostics and spectrogram checks")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: go run compare_corpus.go [flags] <baseline-out-dir> <candidate-out-dir>\n\nFlags:\n")
		flag.PrintDefaults()
	}
	flag.Parse()

	if flag.NArg() != 2 {
		flag.Usage()
		return 2
	}
	if mode != modeNeutral && mode != modeDSP {
		fmt.Fprintf(os.Stderr, "error: invalid --mode %q (expected %q or %q)\n", mode, modeNeutral, modeDSP)
		return 2
	}
	if math.IsNaN(maxSlowdownPct) || math.IsInf(maxSlowdownPct, 0) || maxSlowdownPct < 0 {
		fmt.Fprintf(os.Stderr, "error: invalid --max-slowdown-pct %v (must be >= 0)\n", maxSlowdownPct)
		return 2
	}
	if workers < 1 {
		workers = 1
	}

	baseDir := filepath.Clean(flag.Arg(0))
	candDir := filepath.Clean(flag.Arg(1))
	if diffDir == "" {
		diffDir = filepath.Join(filepath.Dir(candDir), "ab-diffs")
	}

	baseStems, err := scanOutputDir(baseDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: reading baseline dir %s: %v\n", baseDir, err)
		return 2
	}
	candStems, err := scanOutputDir(candDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: reading candidate dir %s: %v\n", candDir, err)
		return 2
	}

	baseVersion := readVersionLabel(baseDir)
	candVersion := readVersionLabel(candDir)
	baseBatchTiming := readTimingFile(baseDir)
	candBatchTiming := readTimingFile(candDir)
	baseTUI := inspectTUILog(baseDir)
	candTUI := inspectTUILog(candDir)

	// Pair stems
	var pairedStems, missingInCand, extraInCand []string
	allStemSet := make(map[string]struct{}, len(baseStems)+len(candStems))
	for s := range baseStems {
		allStemSet[s] = struct{}{}
	}
	for s := range candStems {
		allStemSet[s] = struct{}{}
	}
	allStems := make([]string, 0, len(allStemSet))
	for s := range allStemSet {
		allStems = append(allStems, s)
	}
	sort.Strings(allStems)

	for _, s := range allStems {
		_, inBase := baseStems[s]
		_, inCand := candStems[s]
		switch {
		case inBase && inCand:
			pairedStems = append(pairedStems, s)
		case inBase && !inCand:
			missingInCand = append(missingInCand, s)
		case !inBase && inCand:
			extraInCand = append(extraInCand, s)
		}
	}

	// Track LUFS filename-slug shifts
	var slugShifts []string
	for _, s := range pairedStems {
		b := baseStems[s]
		c := candStems[s]
		if b.LUFSSlug != "" && c.LUFSSlug != "" && b.LUFSSlug != c.LUFSSlug {
			slugShifts = append(slugShifts, fmt.Sprintf("%s: LUFS-%s -> LUFS-%s", s, b.LUFSSlug, c.LUFSSlug))
		}
	}

	// Load JSON records
	baseRecords := make(map[string]*runRecord, len(pairedStems))
	candRecords := make(map[string]*runRecord, len(pairedStems))
	var hardFailures []string
	var neutralFailures []string

	if len(missingInCand) > 0 {
		hardFailures = append(hardFailures, fmt.Sprintf("missing %d stem(s) in candidate: %s", len(missingInCand), strings.Join(missingInCand, ", ")))
	}
	if len(extraInCand) > 0 {
		hardFailures = append(hardFailures, fmt.Sprintf("extra %d stem(s) in candidate: %s", len(extraInCand), strings.Join(extraInCand, ", ")))
	}
	if candTUI.Found && (candTUI.MaxFailed > 0 || len(candTUI.ErrorLines) > 0) {
		hardFailures = append(hardFailures, fmt.Sprintf("candidate run.tui.log reported %d failed and %d error line(s)", candTUI.MaxFailed, len(candTUI.ErrorLines)))
	}

	for _, s := range pairedStems {
		bArt := baseStems[s]
		cArt := candStems[s]

		if bArt.JSONPath == "" {
			hardFailures = append(hardFailures, fmt.Sprintf("%s: missing baseline .json", s))
		} else {
			rec, err := readRunRecord(bArt.JSONPath)
			if err != nil {
				hardFailures = append(hardFailures, fmt.Sprintf("%s: parse baseline .json: %v", s, err))
			} else {
				baseRecords[s] = rec
				if baseVersion == "" && rec.Run.Version != "" {
					baseVersion = rec.Run.Version
				}
			}
		}

		if cArt.JSONPath == "" {
			hardFailures = append(hardFailures, fmt.Sprintf("%s: missing candidate .json", s))
		} else {
			rec, err := readRunRecord(cArt.JSONPath)
			if err != nil {
				hardFailures = append(hardFailures, fmt.Sprintf("%s: parse candidate .json: %v", s, err))
			} else {
				candRecords[s] = rec
				if candVersion == "" && rec.Run.Version != "" {
					candVersion = rec.Run.Version
				}
			}
		}
	}

	// Layer 1: Hard invariants + discrete adaptation parity
	var withinTargetFailures []string
	var truePeakFailures []string
	var dynamicFallbackRegressions []string
	var preExistingNotes []string
	var discreteDiffs []discreteDiff

	for _, s := range pairedStems {
		bRec := baseRecords[s]
		cRec := candRecords[s]
		if bRec == nil || cRec == nil {
			continue
		}

		// within_target
		var normTPFailure, normTPNote bool
		if cRec.Normalisation == nil {
			msg := fmt.Sprintf("%s: candidate normalisation block is null/missing", s)
			withinTargetFailures = append(withinTargetFailures, msg)
			hardFailures = append(hardFailures, msg)
		} else {
			if !cRec.Normalisation.WithinTarget {
				if bRec.Normalisation != nil && !bRec.Normalisation.WithinTarget {
					preExistingNotes = append(preExistingNotes,
						fmt.Sprintf("%s: normalisation.within_target is false in both baseline and candidate (pre-existing)", s))
				} else if bRec.Normalisation != nil && bRec.Normalisation.WithinTarget {
					msg := fmt.Sprintf("%s: normalisation.within_target regressed true -> false", s)
					withinTargetFailures = append(withinTargetFailures, msg)
					hardFailures = append(hardFailures, msg)
				} else {
					msg := fmt.Sprintf("%s: normalisation.within_target is false in candidate (baseline normalisation missing)", s)
					withinTargetFailures = append(withinTargetFailures, msg)
					hardFailures = append(hardFailures, msg)
				}
			}

			// output_dbtp > -1.0
			var bNormTP *float64
			if bRec.Normalisation != nil {
				bNormTP = bRec.Normalisation.OutputDBTP
			}
			if failMsg, noteMsg := checkTruePeakInvariant(s, "normalisation.output_dbtp", bNormTP, cRec.Normalisation.OutputDBTP); failMsg != "" {
				normTPFailure = true
				truePeakFailures = append(truePeakFailures, failMsg)
				hardFailures = append(hardFailures, failMsg)
			} else if noteMsg != "" {
				normTPNote = true
				preExistingNotes = append(preExistingNotes, noteMsg)
			}

			// actual_norm_dynamic
			if cRec.Normalisation.ActualNormDynamic {
				if bRec.Normalisation != nil && bRec.Normalisation.ActualNormDynamic {
					preExistingNotes = append(preExistingNotes,
						fmt.Sprintf("%s: normalisation.actual_norm_dynamic is true in both baseline and candidate (pre-existing dynamic fallback)", s))
				} else if bRec.Normalisation != nil {
					msg := fmt.Sprintf("%s: normalisation.actual_norm_dynamic regressed false -> true", s)
					dynamicFallbackRegressions = append(dynamicFallbackRegressions, msg)
					hardFailures = append(hardFailures, msg)
				} else {
					msg := fmt.Sprintf("%s: normalisation.actual_norm_dynamic is true in candidate (baseline normalisation missing)", s)
					dynamicFallbackRegressions = append(dynamicFallbackRegressions, msg)
					hardFailures = append(hardFailures, msg)
				}
			}
		}

		// Also verify loudness.stages.final.true_peak_dbtp <= -1.0
		if !normTPFailure {
			failMsg, noteMsg := checkTruePeakInvariant(s, "loudness.stages.final.true_peak_dbtp", extractFinalTP(bRec), extractFinalTP(cRec))
			if failMsg != "" {
				truePeakFailures = append(truePeakFailures, failMsg)
				hardFailures = append(hardFailures, failMsg)
			} else if noteMsg != "" && !normTPNote {
				preExistingNotes = append(preExistingNotes, noteMsg)
			}
		}

		// Discrete adaptation parity
		discreteDiffs = append(discreteDiffs, compareDiscreteFields(s, bRec, cRec)...)
	}

	if len(discreteDiffs) > 0 {
		neutralFailures = append(neutralFailures, fmt.Sprintf("%d discrete adaptation difference(s)", len(discreteDiffs)))
	}

	// Layer 2: RunRecord numeric deltas
	specs := buildMetricSpecs()
	metricSummaries, electionDiffs := evaluateNumericMetrics(pairedStems, baseRecords, candRecords, specs)

	totalMetricOutliers := 0
	for _, ms := range metricSummaries {
		totalMetricOutliers += len(ms.Outliers)
	}
	if totalMetricOutliers > 0 {
		neutralFailures = append(neutralFailures, fmt.Sprintf("%d numeric metric outlier(s) across Layer 2", totalMetricOutliers))
	}
	if len(electionDiffs) > 0 {
		neutralFailures = append(neutralFailures, fmt.Sprintf("%d region election presence difference(s)", len(electionDiffs)))
	}

	// Layer 3: Audio parity (parallel)
	audioResults := make(map[string]audioResult, len(pairedStems))
	if !skipAudio {
		audioResults = runAudioChecks(pairedStems, baseStems, candStems, workers)
		var pcmDiffCount, audioErrCount, audioMissCount int
		for _, s := range pairedStems {
			ar := audioResults[s]
			switch ar.Status {
			case audioMissing:
				audioMissCount++
				hardFailures = append(hardFailures, fmt.Sprintf("%s: %s", s, ar.Err))
			case audioError:
				audioErrCount++
				hardFailures = append(hardFailures, fmt.Sprintf("%s: audio check error: %s", s, ar.Err))
			case audioPCMDiff:
				pcmDiffCount++
			}
		}
		if pcmDiffCount > 0 {
			neutralFailures = append(neutralFailures, fmt.Sprintf("%d stem(s) with decoded PCM differences", pcmDiffCount))
		}
		_ = audioErrCount
		_ = audioMissCount
	}

	// Layer 4: Timings parity (parsed from paired .md reports + optional TIMING.txt)
	baseTimings := make(map[string]timingEntry, len(pairedStems))
	candTimings := make(map[string]timingEntry, len(pairedStems))
	for _, s := range pairedStems {
		if baseStems[s].MDPath != "" {
			baseTimings[s] = parseMDTimings(baseStems[s].MDPath)
		}
		if candStems[s].MDPath != "" {
			candTimings[s] = parseMDTimings(candStems[s].MDPath)
		}
	}

	var perfFailures []string
	if maxSlowdownPct > 0 {
		if baseBatchTiming.Found && baseBatchTiming.HasWall && candBatchTiming.Found && candBatchTiming.HasWall && baseBatchTiming.WallSeconds > 0 {
			pct := ((candBatchTiming.WallSeconds - baseBatchTiming.WallSeconds) / baseBatchTiming.WallSeconds) * 100
			if pct > maxSlowdownPct+tolEpsilon {
				perfFailures = append(perfFailures, fmt.Sprintf(
					"batch wall-clock slowdown +%.1f%% (%.2fs -> %.2fs) exceeds --max-slowdown-pct %.1f%%",
					pct, baseBatchTiming.WallSeconds, candBatchTiming.WallSeconds, maxSlowdownPct,
				))
			}
		}
		baseTotalSum, candTotalSum, timingPairs := computeCorpusTotalDuration(pairedStems, baseTimings, candTimings)
		if timingPairs > 0 && baseTotalSum > 0 {
			pct := ((candTotalSum - baseTotalSum) / baseTotalSum) * 100
			if pct > maxSlowdownPct+tolEpsilon {
				perfFailures = append(perfFailures, fmt.Sprintf(
					"corpus total per-file duration slowdown +%.1f%% (%.1fs -> %.1fs) exceeds --max-slowdown-pct %.1f%%",
					pct, baseTotalSum, candTotalSum, maxSlowdownPct,
				))
			}
		}
	}

	// Layer 5: Diagnostics & Spectrogram parity (parallel)
	var diagDiffs []diagPresenceDiff
	var specResults []specResult
	diffDirCreated := false
	if !skipSpectrograms {
		var specJobs []specResult
		diagDiffs, specJobs = collectDiagnosticsDiffs(pairedStems, baseStems, candStems)
		specResults, diffDirCreated = runSpectrogramChecks(specJobs, diffDir, workers)

		var pixelDiffCount, specErrCount int
		for _, sr := range specResults {
			switch sr.Status {
			case specPixelDiff:
				pixelDiffCount++
			case specError:
				specErrCount++
			}
		}
		if len(diagDiffs) > 0 {
			neutralFailures = append(neutralFailures, fmt.Sprintf("%d diagnostic/spectrogram presence mismatch(es)", len(diagDiffs)))
		}
		if pixelDiffCount > 0 {
			neutralFailures = append(neutralFailures, fmt.Sprintf("%d spectrogram pair(s) with pixel differences", pixelDiffCount))
		}
		if specErrCount > 0 {
			hardFailures = append(hardFailures, fmt.Sprintf("%d spectrogram comparison error(s)", specErrCount))
		}
	}

	// Verdict
	passed := len(hardFailures) == 0 && len(perfFailures) == 0
	if mode == modeNeutral && len(neutralFailures) > 0 {
		passed = false
	}

	// Render report
	rd := reportData{
		Mode:                       mode,
		Passed:                     passed,
		MaxSlowdownPct:             maxSlowdownPct,
		BaseDir:                    baseDir,
		CandDir:                    candDir,
		BaseVersion:                baseVersion,
		CandVersion:                candVersion,
		PairedStems:                pairedStems,
		MissingInCand:              missingInCand,
		ExtraInCand:                extraInCand,
		SlugShifts:                 slugShifts,
		BaseTUI:                    baseTUI,
		CandTUI:                    candTUI,
		HardFailures:               hardFailures,
		PerfFailures:               perfFailures,
		PreExistingNotes:           preExistingNotes,
		NeutralFailures:            neutralFailures,
		WithinTargetFailures:       withinTargetFailures,
		TruePeakFailures:           truePeakFailures,
		DynamicFallbackRegressions: dynamicFallbackRegressions,
		DiscreteDiffs:              discreteDiffs,
		MetricSummaries:            metricSummaries,
		ElectionDiffs:              electionDiffs,
		SkipAudio:                  skipAudio,
		AudioResults:               audioResults,
		BaseBatchTiming:            baseBatchTiming,
		CandBatchTiming:            candBatchTiming,
		BaseTimings:                baseTimings,
		CandTimings:                candTimings,
		SkipSpectrograms:           skipSpectrograms,
		DiagDiffs:                  diagDiffs,
		SpecResults:                specResults,
		DiffDir:                    diffDir,
		DiffDirCreated:             diffDirCreated,
		BaseRecords:                baseRecords,
		CandRecords:                candRecords,
	}
	report := renderMarkdownReport(rd)

	if reportPath != "" {
		if dir := filepath.Dir(reportPath); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				fmt.Fprintf(os.Stderr, "error: create report directory %s: %v\n", dir, err)
				return 2
			}
		}
		if err := os.WriteFile(reportPath, []byte(report), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "error: write report %s: %v\n", reportPath, err)
			return 2
		}
		printConciseSummary(rd, reportPath)
	} else {
		fmt.Print(report)
	}

	if !passed {
		return 1
	}
	return 0
}

// =============================================================================
// Directory Scanning & Provenance
// =============================================================================

func scanOutputDir(dir string) (map[string]*stemArtifacts, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	stems := make(map[string]*stemArtifacts)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		m := reProcessedFile.FindStringSubmatch(name)
		if m == nil {
			continue
		}
		stem, slug, suffix := m[1], m[2], m[3]
		art, ok := stems[stem]
		if !ok {
			art = &stemArtifacts{
				Stem:         stem,
				LUFSSlug:     slug,
				Spectrograms: make(map[string]string),
			}
			stems[stem] = art
		} else if art.LUFSSlug != slug {
			art.SlugConflict = true
		}

		fullPath := filepath.Join(dir, name)
		switch {
		case suffix == ".json":
			art.JSONPath = fullPath
			art.LUFSSlug = slug
		case suffix == ".md":
			art.MDPath = fullPath
		case suffix == ".intervals.jsonl":
			art.IntervalsPath = fullPath
		case suffix == ".candidates.jsonl":
			art.CandidatesPath = fullPath
		case reSpectrogram.MatchString(suffix):
			sm := reSpectrogram.FindStringSubmatch(suffix)
			art.Spectrograms[sm[1]] = fullPath
		case suffix == ".flac":
			art.AudioPath = fullPath
		case isFallbackAudioExt(suffix) && art.AudioPath == "":
			art.AudioPath = fullPath
		}
	}
	return stems, nil
}

func isFallbackAudioExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".wav", ".m4a", ".mp3", ".ogg", ".opus", ".aac":
		return true
	default:
		return false
	}
}

func readVersionLabel(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "VERSION.txt"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func readTimingFile(dir string) batchTiming {
	data, err := os.ReadFile(filepath.Join(dir, "TIMING.txt"))
	if err != nil {
		return batchTiming{}
	}
	bt := batchTiming{Found: true}
	for _, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		switch key {
		case "wall_seconds":
			if v, err := strconv.ParseFloat(val, 64); err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 {
				bt.WallSeconds = v
				bt.HasWall = true
			}
		case "files":
			if n, err := strconv.Atoi(val); err == nil && n >= 0 {
				bt.Files = n
				bt.HasFiles = true
			}
		case "flags":
			bt.Flags = val
			bt.HasFlags = true
		}
	}
	return bt
}

func inspectTUILog(dir string) tuiLogReport {
	candidates := []string{
		filepath.Join(dir, "run.tui.log"),
		filepath.Join(filepath.Dir(dir), "run.tui.log"),
	}
	for _, p := range candidates {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		rep := tuiLogReport{Path: p, Found: true}
		clean := reANSI.ReplaceAllString(string(data), "")
		clean = strings.ReplaceAll(clean, "\r", "\n")

		seenErr := make(map[string]struct{})
		for _, rawLine := range strings.Split(clean, "\n") {
			line := strings.TrimSpace(rawLine)
			if line == "" {
				continue
			}
			for _, m := range reTUIFailed.FindAllStringSubmatch(line, -1) {
				if n, err := strconv.Atoi(m[1]); err == nil && n > rep.MaxFailed {
					rep.MaxFailed = n
				}
			}
			if isTUIErrorLine(line) {
				if _, dup := seenErr[line]; !dup {
					seenErr[line] = struct{}{}
					rep.ErrorLines = append(rep.ErrorLines, line)
				}
			}
		}
		return rep
	}
	return tuiLogReport{}
}

func isTUIErrorLine(line string) bool {
	return strings.HasPrefix(line, "Error:") ||
		strings.HasPrefix(line, "ERROR:") ||
		strings.Contains(line, " Error: ") ||
		strings.Contains(line, "✗")
}

func readRunRecord(path string) (*runRecord, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var rec runRecord
	if err := json.Unmarshal(data, &rec); err != nil {
		return nil, err
	}
	return &rec, nil
}

// =============================================================================
// Layer 1 & Layer 2 Comparisons
// =============================================================================

func checkTruePeakInvariant(stem, field string, baseTP, candTP *float64) (failMsg, noteMsg string) {
	if candTP == nil || *candTP <= maxTruePeakDBTP+tolEpsilon {
		return "", ""
	}
	cTP := *candTP
	if baseTP == nil {
		return fmt.Sprintf("%s: %s = %.3f dBTP (> %.1f, baseline missing)", stem, field, cTP, maxTruePeakDBTP), ""
	}
	bTP := *baseTP
	if bTP <= maxTruePeakDBTP+tolEpsilon {
		return fmt.Sprintf("%s: %s regressed %.3f -> %.3f dBTP (> %.1f)", stem, field, bTP, cTP, maxTruePeakDBTP), ""
	}
	if cTP > bTP+truePeakWorseningTol+tolEpsilon {
		return fmt.Sprintf("%s: %s worsened %.3f -> %.3f dBTP (%+.3f dB > %.2f dB tolerance, limit %.1f)",
			stem, field, bTP, cTP, cTP-bTP, truePeakWorseningTol, maxTruePeakDBTP), ""
	}
	return "", fmt.Sprintf("%s: %s = %.3f dBTP (baseline %.3f dBTP, delta %+.3f dB; pre-existing > %.1f dBTP exceedance)",
		stem, field, cTP, bTP, cTP-bTP, maxTruePeakDBTP)
}

func compareDiscreteFields(stem string, b, c *runRecord) []discreteDiff {
	var diffs []discreteDiff
	check := func(field, bv, cv string) {
		if bv != cv {
			diffs = append(diffs, discreteDiff{Stem: stem, Field: field, Base: bv, Cand: cv})
		}
	}

	bVA, cVA := "<nil>", "<nil>"
	if b.Noise != nil {
		bVA = strconv.FormatBool(b.Noise.VoiceActivated)
	}
	if c.Noise != nil {
		cVA = strconv.FormatBool(c.Noise.VoiceActivated)
	}
	check("noise.voice_activated", bVA, cVA)

	bAE, cAE := "<nil>", "<nil>"
	bNT, cNT := "<nil>", "<nil>"
	if b.Filters != nil && b.Filters.NoiseReduction != nil {
		bAE = strconv.FormatBool(b.Filters.NoiseReduction.AfftdnEnabled)
		bNT = b.Filters.NoiseReduction.AfftdnNoiseType
	}
	if c.Filters != nil && c.Filters.NoiseReduction != nil {
		cAE = strconv.FormatBool(c.Filters.NoiseReduction.AfftdnEnabled)
		cNT = c.Filters.NoiseReduction.AfftdnNoiseType
	}
	check("filters.noise_reduction.afftdn_enabled", bAE, cAE)
	check("filters.noise_reduction.afftdn_noise_type", bNT, cNT)

	bNG, cNG := "<nil>", "<nil>"
	if b.Filters != nil && b.Filters.Diagnostics != nil {
		bNG = strconv.FormatBool(b.Filters.Diagnostics.NarrowGap)
	}
	if c.Filters != nil && c.Filters.Diagnostics != nil {
		cNG = strconv.FormatBool(c.Filters.Diagnostics.NarrowGap)
	}
	check("filters.diagnostics.narrow_gap", bNG, cNG)

	bLE, cLE := "<nil>", "<nil>"
	bLC, cLC := "<nil>", "<nil>"
	if b.Normalisation != nil {
		bLE = strconv.FormatBool(b.Normalisation.LimiterEnabled)
		bLC = strconv.FormatBool(b.Normalisation.LimiterClamped)
	}
	if c.Normalisation != nil {
		cLE = strconv.FormatBool(c.Normalisation.LimiterEnabled)
		cLC = strconv.FormatBool(c.Normalisation.LimiterClamped)
	}
	check("normalisation.limiter_enabled", bLE, cLE)
	check("normalisation.limiter_clamped", bLC, cLC)

	return diffs
}

func buildMetricSpecs() []metricSpec {
	return []metricSpec{
		{
			Name: "loudness.stages.final.integrated_lufs", Unit: "dB", Tolerance: 0.05,
			Extract: func(r *runRecord) *float64 {
				if r.Loudness.Stages.Final == nil {
					return nil
				}
				return r.Loudness.Stages.Final.IntegratedLUFS
			},
		},
		{
			Name: "loudness.stages.final.true_peak_dbtp", Unit: "dB", Tolerance: 0.05,
			Extract: func(r *runRecord) *float64 {
				if r.Loudness.Stages.Final == nil {
					return nil
				}
				return r.Loudness.Stages.Final.TruePeakDBTP
			},
		},
		{
			Name: "loudness.stages.final.lra_lu", Unit: "LU", Tolerance: 0.1,
			Extract: func(r *runRecord) *float64 {
				if r.Loudness.Stages.Final == nil {
					return nil
				}
				return r.Loudness.Stages.Final.LRALU
			},
		},
		{
			Name: "noise.floor_dbfs", Unit: "dB", Tolerance: 0.1,
			Extract: func(r *runRecord) *float64 {
				if r.Noise == nil {
					return nil
				}
				return r.Noise.FloorDBFS
			},
		},
		{
			Name: "regions.gate_statistics.gate_separation_db", Unit: "dB", Tolerance: 0.1,
			Extract: func(r *runRecord) *float64 {
				if r.Regions == nil || r.Regions.GateStatistics == nil {
					return nil
				}
				return r.Regions.GateStatistics.GateSeparationDB
			},
		},
		{
			Name: "regions.room_tone.elected.start_s", Unit: "s", Tolerance: 0.25,
			Extract: func(r *runRecord) *float64 {
				if r.Regions == nil || r.Regions.RoomTone.Elected == nil {
					return nil
				}
				return r.Regions.RoomTone.Elected.StartS
			},
		},
		{
			Name: "regions.room_tone.elected.end_s", Unit: "s", Tolerance: 0.25,
			Extract: func(r *runRecord) *float64 {
				if r.Regions == nil || r.Regions.RoomTone.Elected == nil {
					return nil
				}
				e := r.Regions.RoomTone.Elected
				if e.StartS == nil || e.DurationS == nil {
					return nil
				}
				v := *e.StartS + *e.DurationS
				return &v
			},
		},
		{
			Name: "regions.speech.elected.region.start_s", Unit: "s", Tolerance: 0.25,
			Extract: func(r *runRecord) *float64 {
				if r.Regions == nil || r.Regions.Speech.Elected == nil {
					return nil
				}
				return r.Regions.Speech.Elected.Region.StartS
			},
		},
		{
			Name: "regions.speech.elected.region.end_s", Unit: "s", Tolerance: 0.25,
			Extract: func(r *runRecord) *float64 {
				if r.Regions == nil || r.Regions.Speech.Elected == nil {
					return nil
				}
				return r.Regions.Speech.Elected.Region.EndS
			},
		},
		{
			Name: "filters.speech_gate.threshold_db", Unit: "dB", Tolerance: 0.1,
			Extract: func(r *runRecord) *float64 {
				if r.Filters == nil || r.Filters.SpeechGate == nil {
					return nil
				}
				return r.Filters.SpeechGate.ThresholdDB
			},
		},
		{
			Name: "filters.levelling_compressor.threshold_db", Unit: "dB", Tolerance: 0.1,
			Extract: func(r *runRecord) *float64 {
				if r.Filters == nil || r.Filters.LevellingCompressor == nil {
					return nil
				}
				return r.Filters.LevellingCompressor.ThresholdDB
			},
		},
		{
			Name: "filters.deesser.intensity", Unit: "", Tolerance: 0.01,
			Extract: func(r *runRecord) *float64 {
				if r.Filters == nil || r.Filters.Deesser == nil {
					return nil
				}
				return r.Filters.Deesser.Intensity
			},
		},
		{
			Name: "dynamics.stages.final.rms_level_dbfs", Unit: "dB", Tolerance: 0.1,
			Extract: func(r *runRecord) *float64 {
				if r.Dynamics.Stages.Final == nil {
					return nil
				}
				return r.Dynamics.Stages.Final.RMSLevelDBFS
			},
		},
		{
			Name: "spectral.stages.final.centroid_hz", Unit: "%", Tolerance: 0.01, IsRelative: true,
			Extract: func(r *runRecord) *float64 {
				if r.Spectral.Stages.Final == nil {
					return nil
				}
				return r.Spectral.Stages.Final.CentroidHz
			},
		},
		{
			Name: "spectral.stages.final.flatness", Unit: "%", Tolerance: 0.01, IsRelative: true,
			Extract: func(r *runRecord) *float64 {
				if r.Spectral.Stages.Final == nil {
					return nil
				}
				return r.Spectral.Stages.Final.Flatness
			},
		},
		{
			Name: "spectral.stages.final.rolloff_hz", Unit: "%", Tolerance: 0.01, IsRelative: true,
			Extract: func(r *runRecord) *float64 {
				if r.Spectral.Stages.Final == nil {
					return nil
				}
				return r.Spectral.Stages.Final.RolloffHz
			},
		},
	}
}

func evaluateNumericMetrics(stems []string, baseRecs, candRecs map[string]*runRecord, specs []metricSpec) ([]metricSummary, []electionDiff) {
	summaries := make([]metricSummary, len(specs))
	for i, sp := range specs {
		summaries[i] = metricSummary{Spec: sp}
	}

	var electionDiffs []electionDiff

	for _, s := range stems {
		bRec := baseRecs[s]
		cRec := candRecs[s]
		if bRec == nil || cRec == nil {
			continue
		}

		// Explicit nil/un-elected parity check for room_tone and speech
		bRT := bRec.Regions != nil && bRec.Regions.RoomTone.Elected != nil
		cRT := cRec.Regions != nil && cRec.Regions.RoomTone.Elected != nil
		if bRT != cRT {
			electionDiffs = append(electionDiffs, electionDiff{
				Stem: s, Region: "room_tone",
				Base: electedLabel(bRT), Cand: electedLabel(cRT),
			})
		}
		bSp := bRec.Regions != nil && bRec.Regions.Speech.Elected != nil
		cSp := cRec.Regions != nil && cRec.Regions.Speech.Elected != nil
		if bSp != cSp {
			electionDiffs = append(electionDiffs, electionDiff{
				Stem: s, Region: "speech",
				Base: electedLabel(bSp), Cand: electedLabel(cSp),
			})
		}

		for i, sp := range specs {
			bv := sp.Extract(bRec)
			cv := sp.Extract(cRec)
			if bv == nil && cv == nil {
				continue
			}
			// Region election nil mismatches are already recorded in electionDiffs;
			// avoid double-reporting start_s/end_s as null mismatches for the same region.
			if (bv == nil) != (cv == nil) {
				if strings.HasPrefix(sp.Name, "regions.room_tone.elected.") && bRT != cRT {
					continue
				}
				if strings.HasPrefix(sp.Name, "regions.speech.elected.") && bSp != cSp {
					continue
				}
				summaries[i].Outliers = append(summaries[i].Outliers, metricOutlier{
					Stem:   s,
					Base:   bv,
					Cand:   cv,
					Reason: "null/present mismatch",
				})
				continue
			}

			absDelta := math.Abs(*cv - *bv)
			summaries[i].Compared++
			summaries[i].SumAbsDelta += absDelta
			if absDelta > summaries[i].MaxAbsDelta || summaries[i].MaxAbsStem == "" {
				summaries[i].MaxAbsDelta = absDelta
				summaries[i].MaxAbsStem = s
			}

			if sp.IsRelative {
				var relDelta float64
				if *bv == 0 {
					if *cv == 0 {
						relDelta = 0
					} else {
						relDelta = math.Inf(1)
					}
				} else {
					relDelta = absDelta / math.Abs(*bv)
				}
				if !math.IsInf(relDelta, 0) {
					summaries[i].SumRelDelta += relDelta
				}
				if relDelta > summaries[i].MaxRelDelta || summaries[i].MaxRelStem == "" {
					summaries[i].MaxRelDelta = relDelta
					summaries[i].MaxRelStem = s
				}
				if relDelta > sp.Tolerance+tolEpsilon {
					summaries[i].Outliers = append(summaries[i].Outliers, metricOutlier{
						Stem:     s,
						Base:     bv,
						Cand:     cv,
						AbsDelta: absDelta,
						RelDelta: relDelta,
					})
				}
			} else {
				if absDelta > sp.Tolerance+tolEpsilon {
					summaries[i].Outliers = append(summaries[i].Outliers, metricOutlier{
						Stem:     s,
						Base:     bv,
						Cand:     cv,
						AbsDelta: absDelta,
					})
				}
			}
		}
	}

	return summaries, electionDiffs
}

func electedLabel(elected bool) string {
	if elected {
		return "elected"
	}
	return "none"
}

// =============================================================================
// Layer 3: Audio Parity (Parallel SHA-256 + FFmpeg PCM MD5)
// =============================================================================

func runAudioChecks(stems []string, baseStems, candStems map[string]*stemArtifacts, workers int) map[string]audioResult {
	results := make(map[string]audioResult, len(stems))
	var mu sync.Mutex

	jobs := make(chan string, len(stems))
	for _, s := range stems {
		jobs <- s
	}
	close(jobs)

	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for s := range jobs {
				res := checkOneAudioPair(s, baseStems[s].AudioPath, candStems[s].AudioPath)
				mu.Lock()
				results[s] = res
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return results
}

func checkOneAudioPair(stem, basePath, candPath string) audioResult {
	res := audioResult{Stem: stem}
	if basePath == "" || candPath == "" {
		res.Status = audioMissing
		switch {
		case basePath == "" && candPath == "":
			res.Err = "missing audio file in both baseline and candidate"
		case basePath == "":
			res.Err = "missing baseline audio file"
		default:
			res.Err = "missing candidate audio file"
		}
		return res
	}

	bHash, err := fileSHA256(basePath)
	if err != nil {
		res.Status = audioError
		res.Err = fmt.Sprintf("hash baseline %s: %v", filepath.Base(basePath), err)
		return res
	}
	cHash, err := fileSHA256(candPath)
	if err != nil {
		res.Status = audioError
		res.Err = fmt.Sprintf("hash candidate %s: %v", filepath.Base(candPath), err)
		return res
	}
	res.BaseSHA256 = bHash
	res.CandSHA256 = cHash
	if bHash == cHash {
		res.Status = audioExact
		return res
	}

	bMD5, err := ffmpegPCMMD5(basePath)
	if err != nil {
		res.Status = audioError
		res.Err = fmt.Sprintf("PCM MD5 baseline: %v", err)
		return res
	}
	cMD5, err := ffmpegPCMMD5(candPath)
	if err != nil {
		res.Status = audioError
		res.Err = fmt.Sprintf("PCM MD5 candidate: %v", err)
		return res
	}
	res.BasePCMMD5 = bMD5
	res.CandPCMMD5 = cMD5
	if bMD5 == cMD5 {
		res.Status = audioPCMIdentical
	} else {
		res.Status = audioPCMDiff
	}
	return res
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func ffmpegPCMMD5(path string) (string, error) {
	cmd := exec.Command("ffmpeg", "-v", "error", "-i", path, "-f", "md5", "-")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("ffmpeg md5 failed: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	m := reFFmpegMD5.FindStringSubmatch(string(out))
	if m == nil {
		return "", fmt.Errorf("could not parse MD5 from ffmpeg output: %q", strings.TrimSpace(string(out)))
	}
	return strings.ToLower(m[1]), nil
}

// =============================================================================
// Layer 4: Timings Parsing from Markdown Reports
// =============================================================================

func parseMDTimings(path string) timingEntry {
	f, err := os.Open(path)
	if err != nil {
		return timingEntry{}
	}
	defer f.Close()

	var t timingEntry
	inSummary := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "## ") {
			if line == "## Processing Summary" {
				inSummary = true
				continue
			}
			if inSummary {
				break
			}
		}
		if !inSummary || !strings.HasPrefix(line, "|") {
			continue
		}
		parts := splitMDRow(line)
		if len(parts) < 2 {
			continue
		}
		stage, val := parts[0], parts[1]
		switch stage {
		case "Pass 1 (analysis)":
			if d, ok := parseReportDuration(val); ok {
				t.Pass1 = d
				t.Found = true
			}
		case "Pass 2 (filter chain)":
			if d, ok := parseReportDuration(val); ok {
				t.Pass2 = d
				t.Found = true
			}
		case "Pass 3 (loudnorm measure)":
			if d, ok := parseReportDuration(val); ok {
				t.Pass3 = d
				t.Found = true
			}
		case "Pass 4 (loudnorm apply)":
			if d, ok := parseReportDuration(val); ok {
				t.Pass4 = d
				t.Found = true
			}
		case "Analysis":
			if d, ok := parseReportDuration(val); ok {
				t.Analysis = d
				t.Found = true
			}
		case "Adaptation":
			if d, ok := parseReportDuration(val); ok {
				t.Adaptation = d
				t.Found = true
			}
		case "Real-time factor":
			if m := reRTF.FindStringSubmatch(val); m != nil {
				if rtf, err := strconv.ParseFloat(m[1], 64); err == nil {
					t.RTF = rtf
					t.HasRTF = true
					t.Found = true
				}
			}
		}
	}

	t.Total = t.Pass1 + t.Pass2 + t.Pass3 + t.Pass4
	if t.Total == 0 && (t.Analysis > 0 || t.Adaptation > 0) {
		t.Total = t.Analysis + t.Adaptation
	}
	return t
}

func splitMDRow(line string) []string {
	trimmed := strings.Trim(line, "|")
	raw := strings.Split(trimmed, "|")
	out := make([]string, len(raw))
	for i, c := range raw {
		out[i] = strings.TrimSpace(c)
	}
	return out
}

func computeCorpusTotalDuration(stems []string, baseT, candT map[string]timingEntry) (baseSum, candSum float64, pairs int) {
	for _, s := range stems {
		bt, bOK := baseT[s]
		ct, cOK := candT[s]
		if !bOK || !cOK || !bt.Found || !ct.Found {
			continue
		}
		baseSum += bt.Total
		candSum += ct.Total
		pairs++
	}
	return baseSum, candSum, pairs
}

func parseReportDuration(s string) (float64, bool) {
	if m := reDurationHMS.FindStringSubmatch(s); m != nil {
		h, _ := strconv.ParseFloat(m[1], 64)
		mi, _ := strconv.ParseFloat(m[2], 64)
		sec, _ := strconv.ParseFloat(m[3], 64)
		return h*3600 + mi*60 + sec, true
	}
	if m := reDurationMS.FindStringSubmatch(s); m != nil {
		mi, _ := strconv.ParseFloat(m[1], 64)
		sec, _ := strconv.ParseFloat(m[2], 64)
		return mi*60 + sec, true
	}
	if m := reDurationS.FindStringSubmatch(s); m != nil {
		sec, err := strconv.ParseFloat(m[1], 64)
		return sec, err == nil
	}
	return 0, false
}

// =============================================================================
// Layer 5: Diagnostics & Spectrogram Parity (Parallel SHA-256 + SSIM/PSNR + Diff)
// =============================================================================

func collectDiagnosticsDiffs(stems []string, baseStems, candStems map[string]*stemArtifacts) ([]diagPresenceDiff, []specResult) {
	var diffs []diagPresenceDiff
	var jobs []specResult

	for _, s := range stems {
		b := baseStems[s]
		c := candStems[s]

		if (b.IntervalsPath != "") != (c.IntervalsPath != "") {
			diffs = append(diffs, diagPresenceDiff{
				Stem:   s,
				Detail: fmt.Sprintf(".intervals.jsonl presence mismatch (base=%v, cand=%v)", b.IntervalsPath != "", c.IntervalsPath != ""),
			})
		}
		if (b.CandidatesPath != "") != (c.CandidatesPath != "") {
			diffs = append(diffs, diagPresenceDiff{
				Stem:   s,
				Detail: fmt.Sprintf(".candidates.jsonl presence mismatch (base=%v, cand=%v)", b.CandidatesPath != "", c.CandidatesPath != ""),
			})
		}

		keysSet := make(map[string]struct{}, len(b.Spectrograms)+len(c.Spectrograms))
		for k := range b.Spectrograms {
			keysSet[k] = struct{}{}
		}
		for k := range c.Spectrograms {
			keysSet[k] = struct{}{}
		}
		keys := make([]string, 0, len(keysSet))
		for k := range keysSet {
			keys = append(keys, k)
		}
		sort.Strings(keys)

		for _, k := range keys {
			bp, bOK := b.Spectrograms[k]
			cp, cOK := c.Spectrograms[k]
			if !bOK || !cOK {
				diffs = append(diffs, diagPresenceDiff{
					Stem:   s,
					Detail: fmt.Sprintf("spectrogram %s presence mismatch (base=%v, cand=%v)", k, bOK, cOK),
				})
				continue
			}
			jobs = append(jobs, specResult{
				Stem:     s,
				Key:      k,
				BasePath: bp,
				CandPath: cp,
			})
		}
	}

	return diffs, jobs
}

func runSpectrogramChecks(jobs []specResult, diffDir string, workers int) ([]specResult, bool) {
	if len(jobs) == 0 {
		return nil, false
	}

	out := make([]specResult, len(jobs))
	idxCh := make(chan int, len(jobs))
	for i := range jobs {
		idxCh <- i
	}
	close(idxCh)

	var dirMu sync.Mutex
	dirCreated := false
	ensureDiffDir := func() error {
		dirMu.Lock()
		defer dirMu.Unlock()
		if dirCreated {
			return nil
		}
		if err := os.MkdirAll(diffDir, 0o755); err != nil {
			return err
		}
		dirCreated = true
		return nil
	}

	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range idxCh {
				out[i] = checkOneSpectrogramPair(jobs[i], diffDir, ensureDiffDir)
			}
		}()
	}
	wg.Wait()
	return out, dirCreated
}

func checkOneSpectrogramPair(job specResult, diffDir string, ensureDiffDir func() error) specResult {
	bHash, err := fileSHA256(job.BasePath)
	if err != nil {
		job.Status = specError
		job.Err = fmt.Sprintf("hash baseline PNG: %v", err)
		return job
	}
	cHash, err := fileSHA256(job.CandPath)
	if err != nil {
		job.Status = specError
		job.Err = fmt.Sprintf("hash candidate PNG: %v", err)
		return job
	}
	if bHash == cHash {
		job.Status = specExact
		job.SSIM = 1.0
		job.PSNRInf = true
		return job
	}

	ssim, psnr, psnrInf, err := ffmpegSSIMPSNR(job.BasePath, job.CandPath)
	if err != nil {
		job.Status = specError
		job.Err = err.Error()
		return job
	}
	job.SSIM = ssim
	job.PSNR = psnr
	job.PSNRInf = psnrInf

	if psnrInf && ssim >= 0.999999 {
		job.Status = specLosslessMetadata
		return job
	}

	job.Status = specPixelDiff
	if err := ensureDiffDir(); err != nil {
		job.Status = specError
		job.Err = fmt.Sprintf("create diff dir %s: %v", diffDir, err)
		return job
	}
	outPath := filepath.Join(diffDir, fmt.Sprintf("%s.spectrogram-%s.diff.png", job.Stem, job.Key))
	if err := ffmpegAmplifiedDiff(job.BasePath, job.CandPath, outPath); err != nil {
		job.Status = specError
		job.Err = fmt.Sprintf("render diff PNG: %v", err)
		return job
	}
	job.DiffPath = outPath
	return job
}

func ffmpegSSIMPSNR(basePath, candPath string) (ssim float64, psnr float64, psnrInf bool, err error) {
	cmd := exec.Command(
		"ffmpeg", "-hide_banner",
		"-i", basePath,
		"-i", candPath,
		"-lavfi", "ssim;[0:v][1:v]psnr",
		"-f", "null", "-",
	)
	out, cmdErr := cmd.CombinedOutput()
	text := string(out)
	if cmdErr != nil {
		return 0, 0, false, fmt.Errorf("ffmpeg ssim/psnr failed: %v (%s)", cmdErr, lastNonEmptyLine(text))
	}

	var gotSSIM, gotPSNR bool
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, "SSIM") {
			if m := reFFmpegSSIM.FindStringSubmatch(line); m != nil {
				if v, parseErr := strconv.ParseFloat(m[1], 64); parseErr == nil {
					ssim = v
					gotSSIM = true
				}
			}
		}
		if strings.Contains(line, "PSNR") {
			if m := reFFmpegPSNR.FindStringSubmatch(line); m != nil {
				if strings.EqualFold(m[1], "inf") {
					psnr = math.Inf(1)
					psnrInf = true
					gotPSNR = true
				} else if v, parseErr := strconv.ParseFloat(m[1], 64); parseErr == nil {
					psnr = v
					psnrInf = false
					gotPSNR = true
				}
			}
		}
	}
	if !gotSSIM || !gotPSNR {
		return 0, 0, false, errors.New("could not parse SSIM/PSNR from ffmpeg output")
	}
	return ssim, psnr, psnrInf, nil
}

func ffmpegAmplifiedDiff(basePath, candPath, outPath string) error {
	filter := "[0:v]format=rgb24[a];[1:v]format=rgb24[b];[a][b]blend=all_mode=difference,lutrgb=r='clip(val*8,0,255)':g='clip(val*8,0,255)':b='clip(val*8,0,255)'"
	cmd := exec.Command(
		"ffmpeg", "-y", "-v", "error",
		"-i", basePath,
		"-i", candPath,
		"-lavfi", filter,
		outPath,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg diff failed: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func lastNonEmptyLine(s string) string {
	lines := strings.Split(s, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			return l
		}
	}
	return ""
}

// =============================================================================
// Report Rendering
// =============================================================================

type reportData struct {
	Mode                       string
	Passed                     bool
	MaxSlowdownPct             float64
	BaseDir                    string
	CandDir                    string
	BaseVersion                string
	CandVersion                string
	PairedStems                []string
	MissingInCand              []string
	ExtraInCand                []string
	SlugShifts                 []string
	BaseTUI                    tuiLogReport
	CandTUI                    tuiLogReport
	HardFailures               []string
	PerfFailures               []string
	PreExistingNotes           []string
	NeutralFailures            []string
	WithinTargetFailures       []string
	TruePeakFailures           []string
	DynamicFallbackRegressions []string
	DiscreteDiffs              []discreteDiff
	MetricSummaries            []metricSummary
	ElectionDiffs              []electionDiff
	SkipAudio                  bool
	AudioResults               map[string]audioResult
	BaseBatchTiming            batchTiming
	CandBatchTiming            batchTiming
	BaseTimings                map[string]timingEntry
	CandTimings                map[string]timingEntry
	SkipSpectrograms           bool
	DiagDiffs                  []diagPresenceDiff
	SpecResults                []specResult
	DiffDir                    string
	DiffDirCreated             bool
	BaseRecords                map[string]*runRecord
	CandRecords                map[string]*runRecord
}

func renderMarkdownReport(d reportData) string {
	var b strings.Builder

	verdict := "PASS"
	if !d.Passed {
		verdict = "FAIL"
	}

	b.WriteString("# Corpus A/B Comparison Report\n\n")
	b.WriteString("| Field | Value |\n")
	b.WriteString("| --- | --- |\n")
	fmt.Fprintf(&b, "| Verdict | **%s** |\n", verdict)
	fmt.Fprintf(&b, "| Mode | `%s` |\n", d.Mode)
	fmt.Fprintf(&b, "| Baseline | `%s` (%s) |\n", d.BaseDir, orDash(d.BaseVersion))
	fmt.Fprintf(&b, "| Candidate | `%s` (%s) |\n", d.CandDir, orDash(d.CandVersion))
	fmt.Fprintf(&b, "| Paired stems | %d (missing: %d, extra: %d) |\n", len(d.PairedStems), len(d.MissingInCand), len(d.ExtraInCand))
	fmt.Fprintf(&b, "| Hard invariant failures | %d |\n", len(d.HardFailures))
	if d.MaxSlowdownPct > 0 {
		fmt.Fprintf(&b, "| Performance gate (`--max-slowdown-pct`) | %.1f%% (%d failure(s)) |\n", d.MaxSlowdownPct, len(d.PerfFailures))
	}
	fmt.Fprintf(&b, "| Pre-existing baseline notes | %d |\n", len(d.PreExistingNotes))
	fmt.Fprintf(&b, "| Neutral-mode outlier groups | %d |\n\n", len(d.NeutralFailures))

	if len(d.HardFailures) > 0 {
		b.WriteString("### Hard Invariant Failures\n\n")
		for _, f := range d.HardFailures {
			fmt.Fprintf(&b, "- %s\n", f)
		}
		b.WriteString("\n")
	}
	if len(d.PerfFailures) > 0 {
		b.WriteString("### Performance Gate Failures\n\n")
		for _, f := range d.PerfFailures {
			fmt.Fprintf(&b, "- %s\n", f)
		}
		b.WriteString("\n")
	}
	if len(d.NeutralFailures) > 0 {
		label := "Neutral-Mode Outliers (Blocking)"
		if d.Mode == modeDSP {
			label = "Metric / Parity Deltas (Informational in `dsp` Mode)"
		}
		fmt.Fprintf(&b, "### %s\n\n", label)
		for _, f := range d.NeutralFailures {
			fmt.Fprintf(&b, "- %s\n", f)
		}
		b.WriteString("\n")
	}

	// Stem Pairing & TUI Logs
	b.WriteString("## Stem Pairing & TUI Logs\n\n")
	if len(d.MissingInCand) == 0 && len(d.ExtraInCand) == 0 {
		fmt.Fprintf(&b, "- Stem sets match (%d paired).\n", len(d.PairedStems))
	} else {
		if len(d.MissingInCand) > 0 {
			fmt.Fprintf(&b, "- Missing in candidate (%d): `%s`\n", len(d.MissingInCand), strings.Join(d.MissingInCand, "`, `"))
		}
		if len(d.ExtraInCand) > 0 {
			fmt.Fprintf(&b, "- Extra in candidate (%d): `%s`\n", len(d.ExtraInCand), strings.Join(d.ExtraInCand, "`, `"))
		}
	}
	if len(d.SlugShifts) > 0 {
		fmt.Fprintf(&b, "- LUFS filename-slug shifts (%d):\n", len(d.SlugShifts))
		for _, sh := range d.SlugShifts {
			fmt.Fprintf(&b, "  - %s\n", sh)
		}
	} else {
		b.WriteString("- LUFS filename-slug shifts: 0.\n")
	}
	writeTUILogSummary(&b, "Baseline", d.BaseTUI)
	writeTUILogSummary(&b, "Candidate", d.CandTUI)
	b.WriteString("\n")

	// Layer 1: Hard Invariants & Discrete Adaptation
	b.WriteString("## Layer 1: Hard Invariants & Discrete Adaptation\n\n")
	fmt.Fprintf(&b, "- `normalisation.within_target` new failures: %d\n", len(d.WithinTargetFailures))
	fmt.Fprintf(&b, "- True peak `> -1.0 dBTP` new/worsened failures: %d\n", len(d.TruePeakFailures))
	fmt.Fprintf(&b, "- `normalisation.actual_norm_dynamic` regressions (`false -> true`): %d\n", len(d.DynamicFallbackRegressions))
	fmt.Fprintf(&b, "- Pre-existing baseline exceedances (non-blocking): %d\n", len(d.PreExistingNotes))
	fmt.Fprintf(&b, "- Discrete adaptation differences: %d\n\n", len(d.DiscreteDiffs))

	if len(d.PreExistingNotes) > 0 {
		b.WriteString("### Pre-existing Baseline Notes\n\n")
		for _, note := range d.PreExistingNotes {
			fmt.Fprintf(&b, "- %s\n", note)
		}
		b.WriteString("\n")
	}

	if len(d.DiscreteDiffs) > 0 {
		b.WriteString("| Stem | Field | Baseline | Candidate |\n")
		b.WriteString("| --- | --- | --- | --- |\n")
		for _, dd := range d.DiscreteDiffs {
			fmt.Fprintf(&b, "| %s | `%s` | `%s` | `%s` |\n", dd.Stem, dd.Field, dd.Base, dd.Cand)
		}
		b.WriteString("\n")
	}

	// Layer 2: RunRecord Numeric Deltas
	b.WriteString("## Layer 2: RunRecord Numeric Deltas\n\n")
	b.WriteString("| Metric | Pairs | Tolerance | Max Abs Delta (Stem) | Mean Abs Delta | Outliers |\n")
	b.WriteString("| --- | --- | --- | --- | --- | --- |\n")
	for _, ms := range d.MetricSummaries {
		tolStr := formatTolerance(ms.Spec)
		maxStr := "-"
		meanStr := "-"
		if ms.Compared > 0 {
			if ms.Spec.IsRelative {
				maxStr = fmt.Sprintf("%.4f (%.2f%%, %s)", ms.MaxAbsDelta, ms.MaxRelDelta*100, ms.MaxRelStem)
				meanStr = fmt.Sprintf("%.4f (%.2f%%)", ms.SumAbsDelta/float64(ms.Compared), (ms.SumRelDelta/float64(ms.Compared))*100)
			} else {
				maxStr = fmt.Sprintf("%.4f (%s)", ms.MaxAbsDelta, ms.MaxAbsStem)
				meanStr = fmt.Sprintf("%.4f", ms.SumAbsDelta/float64(ms.Compared))
			}
		}
		fmt.Fprintf(&b, "| `%s` | %d | %s | %s | %s | %d |\n",
			ms.Spec.Name, ms.Compared, tolStr, maxStr, meanStr, len(ms.Outliers))
	}
	b.WriteString("\n")

	if len(d.ElectionDiffs) > 0 {
		b.WriteString("### Region Election Parity Differences\n\n")
		b.WriteString("| Stem | Region | Baseline | Candidate |\n")
		b.WriteString("| --- | --- | --- | --- |\n")
		for _, ed := range d.ElectionDiffs {
			fmt.Fprintf(&b, "| %s | `%s` | %s | %s |\n", ed.Stem, ed.Region, ed.Base, ed.Cand)
		}
		b.WriteString("\n")
	}

	hasOutliers := false
	for _, ms := range d.MetricSummaries {
		if len(ms.Outliers) > 0 {
			hasOutliers = true
			break
		}
	}
	if hasOutliers {
		b.WriteString("### Metric Outliers\n\n")
		b.WriteString("| Metric | Stem | Baseline | Candidate | Delta |\n")
		b.WriteString("| --- | --- | --- | --- | --- |\n")
		for _, ms := range d.MetricSummaries {
			for _, o := range ms.Outliers {
				deltaStr := o.Reason
				if deltaStr == "" {
					if ms.Spec.IsRelative {
						deltaStr = fmt.Sprintf("%+.4f (%.2f%%)", *o.Cand-*o.Base, o.RelDelta*100)
					} else {
						deltaStr = fmt.Sprintf("%+.4f", *o.Cand-*o.Base)
					}
				}
				fmt.Fprintf(&b, "| `%s` | %s | %s | %s | %s |\n",
					ms.Spec.Name, o.Stem, formatOptFloat(o.Base, 4), formatOptFloat(o.Cand, 4), deltaStr)
			}
		}
		b.WriteString("\n")
	}

	// Layer 3: Audio Parity
	b.WriteString("## Layer 3: Audio Parity\n\n")
	if d.SkipAudio {
		b.WriteString("_Skipped (`--skip-audio`)._\n\n")
	} else {
		var exactN, pcmIdentN, pcmDiffN, errN, missN int
		var pcmDiffStems, containerOnlyStems []audioResult
		for _, s := range d.PairedStems {
			ar := d.AudioResults[s]
			switch ar.Status {
			case audioExact:
				exactN++
			case audioPCMIdentical:
				pcmIdentN++
				containerOnlyStems = append(containerOnlyStems, ar)
			case audioPCMDiff:
				pcmDiffN++
				pcmDiffStems = append(pcmDiffStems, ar)
			case audioMissing:
				missN++
			case audioError:
				errN++
			}
		}
		fmt.Fprintf(&b, "- Exact `.flac` SHA-256 matches: %d / %d\n", exactN, len(d.PairedStems))
		fmt.Fprintf(&b, "- FLAC container/metadata diffs with bit-identical PCM: %d\n", pcmIdentN)
		fmt.Fprintf(&b, "- Decoded PCM differences: %d\n", pcmDiffN)
		if missN > 0 || errN > 0 {
			fmt.Fprintf(&b, "- Missing: %d, Errors: %d\n", missN, errN)
		}
		b.WriteString("\n")

		if len(containerOnlyStems) > 0 {
			b.WriteString("### Container/Metadata Diffs (Bit-Identical PCM)\n\n")
			for _, ar := range containerOnlyStems {
				fmt.Fprintf(&b, "- `%s` (PCM MD5 `%s`)\n", ar.Stem, ar.BasePCMMD5)
			}
			b.WriteString("\n")
		}
		if len(pcmDiffStems) > 0 {
			b.WriteString("### Decoded PCM Differences\n\n")
			b.WriteString("| Stem | Baseline PCM MD5 | Candidate PCM MD5 |\n")
			b.WriteString("| --- | --- | --- |\n")
			for _, ar := range pcmDiffStems {
				fmt.Fprintf(&b, "| %s | `%s` | `%s` |\n", ar.Stem, ar.BasePCMMD5, ar.CandPCMMD5)
			}
			b.WriteString("\n")
		}
	}

	// Layer 4: Timings Parity
	writeTimingsSection(&b, d.PairedStems, d.BaseBatchTiming, d.CandBatchTiming, d.BaseTimings, d.CandTimings)

	// Layer 5: Diagnostics & Spectrogram Parity
	b.WriteString("## Layer 5: Diagnostics & Spectrogram Parity\n\n")
	if d.SkipSpectrograms {
		b.WriteString("_Skipped (`--skip-spectrograms`)._\n\n")
	} else {
		var exactN, losslessN, pixelDiffN, errN int
		var nonExact []specResult
		for _, sr := range d.SpecResults {
			switch sr.Status {
			case specExact:
				exactN++
			case specLosslessMetadata:
				losslessN++
				nonExact = append(nonExact, sr)
			case specPixelDiff:
				pixelDiffN++
				nonExact = append(nonExact, sr)
			case specError:
				errN++
				nonExact = append(nonExact, sr)
			}
		}
		fmt.Fprintf(&b, "- Diagnostic/spectrogram presence mismatches: %d\n", len(d.DiagDiffs))
		fmt.Fprintf(&b, "- Paired spectrograms checked: %d\n", len(d.SpecResults))
		fmt.Fprintf(&b, "- SHA-256 identical: %d\n", exactN)
		fmt.Fprintf(&b, "- Lossless/metadata-only (`PSNR=inf`, `SSIM>=0.999999`): %d\n", losslessN)
		fmt.Fprintf(&b, "- Real pixel differences: %d\n", pixelDiffN)
		if errN > 0 {
			fmt.Fprintf(&b, "- Comparison errors: %d\n", errN)
		}
		if d.DiffDirCreated {
			fmt.Fprintf(&b, "- Amplified diff PNG directory: `%s`\n", d.DiffDir)
		}
		b.WriteString("\n")

		if len(d.DiagDiffs) > 0 {
			b.WriteString("### Diagnostic Presence Mismatches\n\n")
			for _, dd := range d.DiagDiffs {
				fmt.Fprintf(&b, "- `%s`: %s\n", dd.Stem, dd.Detail)
			}
			b.WriteString("\n")
		}

		if len(nonExact) > 0 {
			b.WriteString("### Non-Identical Spectrogram Pairs\n\n")
			b.WriteString("| Stem | Spectrogram | Classification | SSIM | PSNR (dB) | Diff PNG |\n")
			b.WriteString("| --- | --- | --- | --- | --- | --- |\n")
			for _, sr := range nonExact {
				psnrStr := "-"
				ssimStr := "-"
				if sr.Status != specError {
					ssimStr = fmt.Sprintf("%.6f", sr.SSIM)
					if sr.PSNRInf {
						psnrStr = "inf"
					} else {
						psnrStr = fmt.Sprintf("%.2f", sr.PSNR)
					}
				}
				diffCell := "-"
				if sr.DiffPath != "" {
					diffCell = "`" + sr.DiffPath + "`"
				} else if sr.Err != "" {
					diffCell = sr.Err
				}
				fmt.Fprintf(&b, "| %s | `%s` | `%s` | %s | %s | %s |\n",
					sr.Stem, sr.Key, sr.Status, ssimStr, psnrStr, diffCell)
			}
			b.WriteString("\n")
		}
	}

	// Torture-Test Highlight Table
	writeTortureTestSection(&b, d)

	return b.String()
}

func writeTUILogSummary(b *strings.Builder, label string, rep tuiLogReport) {
	if !rep.Found {
		fmt.Fprintf(b, "- %s `run.tui.log`: not found.\n", label)
		return
	}
	fmt.Fprintf(b, "- %s `run.tui.log` (`%s`): max `failed` count = %d, error lines = %d.\n",
		label, rep.Path, rep.MaxFailed, len(rep.ErrorLines))
	limit := len(rep.ErrorLines)
	if limit > 10 {
		limit = 10
	}
	for i := 0; i < limit; i++ {
		fmt.Fprintf(b, "  - `%s`\n", rep.ErrorLines[i])
	}
}

func writeTimingsSection(b *strings.Builder, stems []string, baseBatch, candBatch batchTiming, baseT, candT map[string]timingEntry) {
	b.WriteString("## Layer 4: Timings Parity\n\n")

	if baseBatch.Found && baseBatch.HasWall && candBatch.Found && candBatch.HasWall {
		delta := candBatch.WallSeconds - baseBatch.WallSeconds
		deltaStr := fmt.Sprintf("%+.2fs", delta)
		if baseBatch.WallSeconds > 0 {
			deltaStr = fmt.Sprintf("%+.2fs (%+.1f%%)", delta, (delta/baseBatch.WallSeconds)*100)
		}
		speedupStr := "-"
		if baseBatch.WallSeconds > 0 && candBatch.WallSeconds > 0 {
			speedupStr = fmt.Sprintf("%.2fx", baseBatch.WallSeconds/candBatch.WallSeconds)
		}
		b.WriteString("### Batch Wall-Clock\n\n")
		b.WriteString("| Metric | Baseline | Candidate | Delta | Speedup |\n")
		b.WriteString("| --- | --- | --- | --- | --- |\n")
		fmt.Fprintf(b, "| Batch wall-clock | %.2fs | %.2fs | %s | %s |\n\n",
			baseBatch.WallSeconds, candBatch.WallSeconds, deltaStr, speedupStr)
		wroteNote := false
		if baseBatch.HasFiles && candBatch.HasFiles && baseBatch.Files != candBatch.Files {
			fmt.Fprintf(b, "- Note: batch file counts differ (baseline=%d, candidate=%d).\n", baseBatch.Files, candBatch.Files)
			wroteNote = true
		}
		if (baseBatch.HasFlags || candBatch.HasFlags) && baseBatch.Flags != candBatch.Flags {
			fmt.Fprintf(b, "- Note: batch flags differ (baseline=`%s`, candidate=`%s`).\n",
				orNone(baseBatch.Flags), orNone(candBatch.Flags))
			wroteNote = true
		}
		if wroteNote {
			b.WriteString("\n")
		}
	} else if (baseBatch.Found && baseBatch.HasWall) != (candBatch.Found && candBatch.HasWall) {
		present := "baseline"
		if candBatch.Found && candBatch.HasWall {
			present = "candidate"
		}
		fmt.Fprintf(b, "_Batch wall-clock (`TIMING.txt`) present only in %s; skipping batch wall-clock comparison._\n\n", present)
	}

	var (
		bP1, cP1, bP2, cP2, bP3, cP3, bP4, cP4, bTot, cTot, bRTF, cRTF []float64
		deltas                                                         []timingDelta
	)

	for _, s := range stems {
		bt, bOK := baseT[s]
		ct, cOK := candT[s]
		if !bOK || !cOK || !bt.Found || !ct.Found {
			continue
		}
		bP1, cP1 = append(bP1, bt.Pass1), append(cP1, ct.Pass1)
		bP2, cP2 = append(bP2, bt.Pass2), append(cP2, ct.Pass2)
		bP3, cP3 = append(bP3, bt.Pass3), append(cP3, ct.Pass3)
		bP4, cP4 = append(bP4, bt.Pass4), append(cP4, ct.Pass4)
		bTot, cTot = append(bTot, bt.Total), append(cTot, ct.Total)
		if bt.HasRTF && ct.HasRTF {
			bRTF, cRTF = append(bRTF, bt.RTF), append(cRTF, ct.RTF)
		}
		if bt.Total > 0 {
			deltas = append(deltas, timingDelta{
				Stem:      s,
				BaseTotal: bt.Total,
				CandTotal: ct.Total,
				RelChange: (ct.Total - bt.Total) / bt.Total,
			})
		}
	}

	if len(bTot) == 0 {
		b.WriteString("_No paired `.md` timing summaries found._\n\n")
		return
	}

	b.WriteString("| Stage | Base Total | Cand Total | Total Delta | Base Median | Cand Median |\n")
	b.WriteString("| --- | --- | --- | --- | --- | --- |\n")
	writeTimingRow(b, "Pass 1 (analysis)", bP1, cP1)
	writeTimingRow(b, "Pass 2 (filter chain)", bP2, cP2)
	writeTimingRow(b, "Pass 3 (loudnorm measure)", bP3, cP3)
	writeTimingRow(b, "Pass 4 (loudnorm apply)", bP4, cP4)
	writeTimingRow(b, "Total processing", bTot, cTot)
	if len(bRTF) > 0 {
		fmt.Fprintf(b, "| Real-time factor | - | - | - | %.1fx | %.1fx |\n", median(bRTF), median(cRTF))
	}
	b.WriteString("\n")

	if len(deltas) > 0 {
		slowest := append([]timingDelta(nil), deltas...)
		sort.Slice(slowest, func(i, j int) bool { return slowest[i].RelChange > slowest[j].RelChange })
		topN := 5
		if len(slowest) < topN {
			topN = len(slowest)
		}

		b.WriteString("### Top Relative Timing Changes\n\n")
		b.WriteString("Slowest (candidate vs baseline):\n\n")
		b.WriteString("| Stem | Baseline | Candidate | Change |\n")
		b.WriteString("| --- | --- | --- | --- |\n")
		for i := 0; i < topN; i++ {
			td := slowest[i]
			fmt.Fprintf(b, "| %s | %.1fs | %.1fs | %+.1f%% |\n", td.Stem, td.BaseTotal, td.CandTotal, td.RelChange*100)
		}
		b.WriteString("\n")

		fastest := append([]timingDelta(nil), deltas...)
		sort.Slice(fastest, func(i, j int) bool { return fastest[i].RelChange < fastest[j].RelChange })
		b.WriteString("Fastest (candidate vs baseline):\n\n")
		b.WriteString("| Stem | Baseline | Candidate | Change |\n")
		b.WriteString("| --- | --- | --- | --- |\n")
		for i := 0; i < topN; i++ {
			td := fastest[i]
			fmt.Fprintf(b, "| %s | %.1fs | %.1fs | %+.1f%% |\n", td.Stem, td.BaseTotal, td.CandTotal, td.RelChange*100)
		}
		b.WriteString("\n")
	}
}

func writeTimingRow(b *strings.Builder, label string, baseVals, candVals []float64) {
	bSum, cSum := sumFloats(baseVals), sumFloats(candVals)
	deltaStr := fmt.Sprintf("%+.1fs", cSum-bSum)
	if bSum > 0 {
		deltaStr = fmt.Sprintf("%+.1fs (%+.1f%%)", cSum-bSum, ((cSum-bSum)/bSum)*100)
	}
	fmt.Fprintf(b, "| %s | %.1fs | %.1fs | %s | %.1fs | %.1fs |\n",
		label, bSum, cSum, deltaStr, median(baseVals), median(candVals))
}

func writeTortureTestSection(b *strings.Builder, d reportData) {
	b.WriteString("## Torture-Test Highlights (`BF-08-*`, `TT-*`)\n\n")

	var torture []string
	for _, s := range d.PairedStems {
		if strings.HasPrefix(s, "BF-08-") || strings.HasPrefix(s, "TT-") {
			torture = append(torture, s)
		}
	}
	if len(torture) == 0 {
		b.WriteString("_No torture-test stems (`BF-08-*`, `TT-*`) present in this comparison._\n")
		return
	}

	specByStem := make(map[string][]specResult)
	for _, sr := range d.SpecResults {
		specByStem[sr.Stem] = append(specByStem[sr.Stem], sr)
	}

	b.WriteString("| Stem | LUFS (Base -> Cand) | TP dBTP (Base -> Cand) | LRA LU (Base -> Cand) | Noise Floor (Base -> Cand) | PCM Parity | Spectrogram Parity |\n")
	b.WriteString("| --- | --- | --- | --- | --- | --- | --- |\n")
	for _, s := range torture {
		bRec := d.BaseRecords[s]
		cRec := d.CandRecords[s]

		lufs := formatPair(extractFinalLUFS(bRec), extractFinalLUFS(cRec), 2)
		tp := formatPair(extractFinalTP(bRec), extractFinalTP(cRec), 2)
		lra := formatPair(extractFinalLRA(bRec), extractFinalLRA(cRec), 2)
		floor := formatPair(extractNoiseFloor(bRec), extractNoiseFloor(cRec), 2)

		pcm := "skipped"
		if !d.SkipAudio {
			pcm = string(d.AudioResults[s].Status)
		}
		spec := "skipped"
		if !d.SkipSpectrograms {
			spec = summarizeStemSpecs(specByStem[s])
		}
		fmt.Fprintf(b, "| %s | %s | %s | %s | %s | `%s` | %s |\n", s, lufs, tp, lra, floor, pcm, spec)
	}
}

func summarizeStemSpecs(list []specResult) string {
	if len(list) == 0 {
		return "none"
	}
	var exactN, losslessN, diffN, errN int
	for _, sr := range list {
		switch sr.Status {
		case specExact:
			exactN++
		case specLosslessMetadata:
			losslessN++
		case specPixelDiff:
			diffN++
		case specError:
			errN++
		}
	}
	if diffN == 0 && errN == 0 && losslessN == 0 {
		return fmt.Sprintf("%d/%d exact", exactN, len(list))
	}
	parts := []string{fmt.Sprintf("%d exact", exactN)}
	if losslessN > 0 {
		parts = append(parts, fmt.Sprintf("%d metadata", losslessN))
	}
	if diffN > 0 {
		parts = append(parts, fmt.Sprintf("%d pixel-diff", diffN))
	}
	if errN > 0 {
		parts = append(parts, fmt.Sprintf("%d error", errN))
	}
	return strings.Join(parts, ", ")
}

func printConciseSummary(d reportData, reportPath string) {
	verdict := "PASS"
	if !d.Passed {
		verdict = "FAIL"
	}
	fmt.Printf("Corpus A/B verdict: %s (mode=%s, paired=%d, missing=%d, extra=%d)\n",
		verdict, d.Mode, len(d.PairedStems), len(d.MissingInCand), len(d.ExtraInCand))
	fmt.Printf("Hard invariant failures: %d | Pre-existing baseline notes: %d | Neutral outlier groups: %d\n",
		len(d.HardFailures), len(d.PreExistingNotes), len(d.NeutralFailures))
	if d.BaseBatchTiming.Found && d.BaseBatchTiming.HasWall && d.CandBatchTiming.Found && d.CandBatchTiming.HasWall {
		delta := d.CandBatchTiming.WallSeconds - d.BaseBatchTiming.WallSeconds
		deltaPct := "-"
		speedup := "-"
		if d.BaseBatchTiming.WallSeconds > 0 {
			deltaPct = fmt.Sprintf("%+.1f%%", (delta/d.BaseBatchTiming.WallSeconds)*100)
			if d.CandBatchTiming.WallSeconds > 0 {
				speedup = fmt.Sprintf("%.2fx", d.BaseBatchTiming.WallSeconds/d.CandBatchTiming.WallSeconds)
			}
		}
		fmt.Printf("Batch wall-clock: %.2fs -> %.2fs (%+.2fs, %s, speedup %s)\n",
			d.BaseBatchTiming.WallSeconds, d.CandBatchTiming.WallSeconds, delta, deltaPct, speedup)
	}
	if d.MaxSlowdownPct > 0 {
		fmt.Printf("Performance gate (--max-slowdown-pct %.1f%%): %d failure(s)\n", d.MaxSlowdownPct, len(d.PerfFailures))
		for _, pf := range d.PerfFailures {
			fmt.Printf("  - %s\n", pf)
		}
	}
	if !d.SkipAudio {
		var exactN, pcmIdentN, pcmDiffN int
		for _, s := range d.PairedStems {
			switch d.AudioResults[s].Status {
			case audioExact:
				exactN++
			case audioPCMIdentical:
				pcmIdentN++
			case audioPCMDiff:
				pcmDiffN++
			}
		}
		fmt.Printf("Audio parity: %d exact, %d container-only (PCM identical), %d PCM diff\n", exactN, pcmIdentN, pcmDiffN)
	}
	if !d.SkipSpectrograms {
		var exactN, losslessN, diffN int
		for _, sr := range d.SpecResults {
			switch sr.Status {
			case specExact:
				exactN++
			case specLosslessMetadata:
				losslessN++
			case specPixelDiff:
				diffN++
			}
		}
		fmt.Printf("Spectrogram parity: %d exact, %d lossless/metadata, %d pixel diff\n", exactN, losslessN, diffN)
		if d.DiffDirCreated {
			fmt.Printf("Amplified diff PNGs: %s\n", d.DiffDir)
		}
	}
	fmt.Printf("Full report written to: %s\n", reportPath)
}

// =============================================================================
// Formatting & Math Helpers
// =============================================================================

func extractFinalLUFS(r *runRecord) *float64 {
	if r == nil || r.Loudness.Stages.Final == nil {
		return nil
	}
	return r.Loudness.Stages.Final.IntegratedLUFS
}

func extractFinalTP(r *runRecord) *float64 {
	if r == nil || r.Loudness.Stages.Final == nil {
		return nil
	}
	return r.Loudness.Stages.Final.TruePeakDBTP
}

func extractFinalLRA(r *runRecord) *float64 {
	if r == nil || r.Loudness.Stages.Final == nil {
		return nil
	}
	return r.Loudness.Stages.Final.LRALU
}

func extractNoiseFloor(r *runRecord) *float64 {
	if r == nil || r.Noise == nil {
		return nil
	}
	return r.Noise.FloorDBFS
}

func formatPair(b, c *float64, prec int) string {
	return fmt.Sprintf("%s -> %s", formatOptFloat(b, prec), formatOptFloat(c, prec))
}

func formatOptFloat(v *float64, prec int) string {
	if v == nil {
		return "-"
	}
	return strconv.FormatFloat(*v, 'f', prec, 64)
}

func formatTolerance(sp metricSpec) string {
	if sp.IsRelative {
		return fmt.Sprintf("%.1f%% rel", sp.Tolerance*100)
	}
	if sp.Unit == "" {
		return fmt.Sprintf("%.2f abs", sp.Tolerance)
	}
	return fmt.Sprintf("%.2f %s", sp.Tolerance, sp.Unit)
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func orNone(s string) string {
	if s == "" {
		return "(none)"
	}
	return s
}

func sumFloats(vals []float64) float64 {
	var total float64
	for _, v := range vals {
		total += v
	}
	return total
}

func median(vals []float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	cp := append([]float64(nil), vals...)
	sort.Float64s(cp)
	mid := len(cp) / 2
	if len(cp)%2 == 1 {
		return cp[mid]
	}
	return (cp[mid-1] + cp[mid]) / 2
}
