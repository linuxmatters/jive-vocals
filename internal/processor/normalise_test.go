// Package processor handles audio analysis and processing
package processor

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	ffmpeg "github.com/linuxmatters/ffmpeg-statigo"
	"github.com/linuxmatters/jive-vocals/internal/audio"
)

const loudnormCaptureTestJSON = `{"input_i":"-23.0","input_tp":"-4.0","input_lra":"5.0","input_thresh":"-33.0","output_i":"-16.0","output_tp":"-2.0","output_lra":"5.0","output_thresh":"-26.0","normalization_type":"linear","target_offset":"0.0"}`

// injectLoudnormStatsViaRun returns a loudnormDeps whose run hook is a no-op
// that writes body into the per-call .loudnorm-*.tmp.json stats file the
// loudnorm pass created next to inputPath. Setup is stubbed to a nil filter
// graph so the post-free AVFilterGraphFree is a no-op that writes nothing, and
// the run hook (which fires after setup, before that free) is the sole writer
// of the stats file. parseLoudnormStatsFile then reads the controlled fixture.
// The optional onRun hook runs before the stats write for tests that drive
// progress.
func injectLoudnormStatsViaRun(
	t *testing.T,
	inputPath, body string,
	onRun func(config FrameLoopConfig) error,
) loudnormDeps {
	t.Helper()

	deps := defaultLoudnormDeps()
	deps.setupFilterGraph = func(
		*ffmpeg.AVCodecContext,
		string,
	) (*ffmpeg.AVFilterGraph, *ffmpeg.AVFilterContext, *ffmpeg.AVFilterContext, error) {
		return nil, nil, nil, nil
	}
	deps.runFilterGraph = func(
		_ context.Context,
		_ *audio.Reader,
		_, _ *ffmpeg.AVFilterContext,
		config FrameLoopConfig,
	) error {
		if onRun != nil {
			if err := onRun(config); err != nil {
				return err
			}
		}
		writeLoudnormStatsForInput(t, inputPath, body)
		return nil
	}
	return deps
}

func TestMeasureWithLoudnormReturnsOpenError(t *testing.T) {
	t.Parallel()

	_, err := measureWithLoudnorm(context.Background(), "/does/not/exist.wav", defaultNormalisationTestConfig(), "", nil, defaultLoudnormDeps())
	if err == nil {
		t.Fatal("measureWithLoudnorm() error = nil, want open error")
	}
	if !strings.Contains(err.Error(), "failed to open input") {
		t.Fatalf("measureWithLoudnorm() error = %q, want open context", err.Error())
	}
}

func TestMeasureWithLoudnormReturnsSetupError(t *testing.T) {
	t.Parallel()

	testFile := generateLoudnormApplicationTestAudio(t)

	_, err := measureWithLoudnorm(context.Background(), testFile, defaultNormalisationTestConfig(), "not_a_real_filter", nil, defaultLoudnormDeps())
	if err == nil {
		t.Fatal("measureWithLoudnorm() error = nil, want setup error")
	}
	if !strings.Contains(err.Error(), "failed to create filter graph") {
		t.Fatalf("measureWithLoudnorm() error = %q, want filter graph context", err.Error())
	}
	requireNoLoudnormStatsFiles(t, testFile)
}

func TestMeasureWithLoudnormLoopErrorTakesPrecedenceOverStats(t *testing.T) {
	t.Parallel()

	testFile := generateTestAudio(t, TestAudioOptions{
		DurationSecs: 0.2,
		SampleRate:   44100,
		ToneFreq:     440.0,
		ToneLevel:    -18.0,
		Dir:          t.TempDir(),
	})
	defer cleanupTestAudio(t, testFile)

	runErr := errors.New("injected frame loop failure")
	deps := defaultLoudnormDeps()
	deps.runFilterGraph = func(
		_ context.Context,
		reader *audio.Reader,
		bufferSrcCtx, bufferSinkCtx *ffmpeg.AVFilterContext,
		config FrameLoopConfig,
	) error {
		return runErr
	}

	_, err := measureWithLoudnorm(context.Background(), testFile, defaultNormalisationTestConfig(), "", nil, deps)
	if !errors.Is(err, runErr) {
		t.Fatalf("measureWithLoudnorm() error = %v, want wrapped run error", err)
	}
	if !strings.Contains(err.Error(), "loudnorm measurement loop failed") {
		t.Fatalf("measureWithLoudnorm() error = %q, want measurement loop context", err.Error())
	}
	if strings.Contains(err.Error(), "failed to read loudnorm stats file") {
		t.Fatalf("measureWithLoudnorm() error = %q, want loop error precedence over stats-file error", err.Error())
	}
	requireNoLoudnormStatsFiles(t, testFile)
}

func TestMeasureWithLoudnormEmptyStatsFileFails(t *testing.T) {
	t.Parallel()

	testFile := generateLoudnormApplicationTestAudio(t)
	deps := injectLoudnormStatsViaRun(t, testFile, "", nil)

	_, err := measureWithLoudnorm(context.Background(), testFile, defaultNormalisationTestConfig(), "", nil, deps)
	if err == nil {
		t.Fatal("measureWithLoudnorm() error = nil, want missing JSON error")
	}
	if !strings.Contains(err.Error(), "failed to read loudnorm stats file") {
		t.Fatalf("measureWithLoudnorm() error = %q, want stats-file context", err.Error())
	}
	if !strings.Contains(err.Error(), "no JSON found in loudnorm stats file") {
		t.Fatalf("measureWithLoudnorm() error = %q, want missing JSON context", err.Error())
	}
	requireNoLoudnormStatsFiles(t, testFile)
}

func TestMeasureWithLoudnormMalformedStatsFileFails(t *testing.T) {
	t.Parallel()

	testFile := generateLoudnormApplicationTestAudio(t)
	deps := injectLoudnormStatsViaRun(t, testFile, "{not-json}", nil)

	_, err := measureWithLoudnorm(context.Background(), testFile, defaultNormalisationTestConfig(), "", nil, deps)
	if err == nil {
		t.Fatal("measureWithLoudnorm() error = nil, want malformed JSON error")
	}
	if !strings.Contains(err.Error(), "failed to read loudnorm stats file") {
		t.Fatalf("measureWithLoudnorm() error = %q, want stats-file context", err.Error())
	}
	if !strings.Contains(err.Error(), "failed to parse loudnorm JSON") {
		t.Fatalf("measureWithLoudnorm() error = %q, want malformed JSON context", err.Error())
	}
	requireNoLoudnormStatsFiles(t, testFile)
}

func TestMeasureWithLoudnormParsesStatsFile(t *testing.T) {
	t.Parallel()

	testFile := generateLoudnormApplicationTestAudio(t)
	deps := injectLoudnormStatsViaRun(t, testFile, loudnormCaptureTestJSON, nil)

	measurement, err := measureWithLoudnorm(context.Background(), testFile, defaultNormalisationTestConfig(), "", nil, deps)
	if err != nil {
		t.Fatalf("measureWithLoudnorm() error = %v", err)
	}

	want := loudnormMeasurementFromFixture(t, loudnormCaptureTestJSON)
	if *measurement != *want {
		t.Fatalf("measureWithLoudnorm() = %+v, want %+v (live parse of fixture)", *measurement, *want)
	}
	requireNoLoudnormStatsFiles(t, testFile)
}

func TestMeasureWithLoudnormRejectsInvalidNumericField(t *testing.T) {
	t.Parallel()

	testFile := generateLoudnormApplicationTestAudio(t)

	badJSON := strings.Replace(loudnormCaptureTestJSON, `"input_i":"-23.0"`, `"input_i":"not-a-number"`, 1)
	deps := injectLoudnormStatsViaRun(t, testFile, badJSON, nil)

	_, err := measureWithLoudnorm(context.Background(), testFile, defaultNormalisationTestConfig(), "", nil, deps)
	if err == nil {
		t.Fatal("measureWithLoudnorm() error = nil, want invalid numeric field error")
	}
	if !strings.Contains(err.Error(), `invalid loudnorm input_i value "not-a-number"`) {
		t.Fatalf("measureWithLoudnorm() error = %q, want input_i parse context", err.Error())
	}
	requireNoLoudnormStatsFiles(t, testFile)
}

func TestMeasureWithLoudnormStatsFileYieldsFiniteMeasurement(t *testing.T) {
	t.Parallel()

	testFile := generateTestAudio(t, TestAudioOptions{
		DurationSecs: 0.5,
		SampleRate:   44100,
		ToneFreq:     440.0,
		ToneLevel:    -18.0,
		Dir:          t.TempDir(),
	})
	t.Cleanup(func() {
		cleanupTestAudio(t, testFile)
	})

	deps := injectLoudnormStatsViaRun(t, testFile, loudnormCaptureTestJSON, nil)

	measurement, err := measureWithLoudnorm(context.Background(), testFile, defaultNormalisationTestConfig(), "", nil, deps)
	if err != nil {
		t.Fatalf("measureWithLoudnorm() error = %v", err)
	}
	if measurement == nil {
		t.Fatal("measureWithLoudnorm() measurement = nil, want measurement from stats file")
	}

	values := map[string]float64{
		"InputI":      measurement.InputI,
		"InputTP":     measurement.InputTP,
		"InputLRA":    measurement.InputLRA,
		"InputThresh": measurement.InputThresh,
	}
	for name, value := range values {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			t.Fatalf("measurement.%s = %v, want finite value from stats file", name, value)
		}
	}
	requireNoLoudnormStatsFiles(t, testFile)
}

func TestMeasureWithLoudnormProgressCadenceCapsAt099(t *testing.T) {
	t.Parallel()

	testFile := generateLoudnormApplicationTestAudio(t)
	deps := injectLoudnormStatsViaRun(t, testFile, loudnormCaptureTestJSON, func(config FrameLoopConfig) error {
		frame := ffmpeg.AVFrameAlloc()
		defer ffmpeg.AVFrameFree(&frame)
		frame.SetNbSamples(44100)

		for range 100 {
			config.OnInputFrame(frame)
		}
		return nil
	})

	var events []loudnormProgressEvent
	_, err := measureWithLoudnorm(context.Background(), testFile, defaultNormalisationTestConfig(), "", func(update ProgressUpdate) {
		events = append(events, loudnormProgressEvent{pass: update.Pass, passName: update.PassName, progress: update.Progress})
	}, deps)
	if err != nil {
		t.Fatalf("measureWithLoudnorm() error = %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("progress events = %+v, want one cadence event", events)
	}
	requireLoudnormProgressEvent(t, events[0], loudnormProgressEvent{
		pass:     PassMeasuring,
		passName: "Measuring",
		progress: 0.99,
	})
	requireNoLoudnormStatsFiles(t, testFile)
}

func TestMeasureWithLoudnormDefersFrameErrorsToStatsFile(t *testing.T) {
	t.Parallel()

	testFile := generateLoudnormApplicationTestAudio(t)
	frameErr := errors.New("injected loudnorm frame error")
	deps := injectLoudnormStatsViaRun(t, testFile, loudnormCaptureTestJSON, func(config FrameLoopConfig) error {
		if config.OnPushError == nil || config.OnPullError == nil {
			return errors.New("loudnorm frame policies must be explicit")
		}
		if err := config.OnPushError(frameErr); err != nil {
			return fmt.Errorf("OnPushError returned %w, want nil", err)
		}
		if err := config.OnPullError(frameErr); err != nil {
			return fmt.Errorf("OnPullError returned %w, want nil", err)
		}
		return nil
	})

	measurement, err := measureWithLoudnorm(context.Background(), testFile, defaultNormalisationTestConfig(), "", nil, deps)
	if err != nil {
		t.Fatalf("measureWithLoudnorm() error = %v", err)
	}
	if measurement == nil {
		t.Fatal("measureWithLoudnorm() measurement = nil, want stats-file measurement")
	}
	requireNoLoudnormStatsFiles(t, testFile)
}

func TestLoudnormApplicationFrameLoopDefersFrameErrorsToStatsFile(t *testing.T) {
	t.Parallel()

	frameErr := errors.New("injected loudnorm frame error")
	config := newLoudnormApplicationFrameLoop(
		&loudnormApplicationPreparation{metadata: &audio.Metadata{Duration: 1, SampleRate: 48000}},
		nil,
		&loudnormTestEncoder{},
		&outputMetadataAccumulators{},
	)

	if config.OnPushError == nil || config.OnPullError == nil {
		t.Fatal("loudnorm application frame policies must be explicit")
	}
	if err := config.OnPushError(frameErr); err != nil {
		t.Fatalf("OnPushError returned %v, want nil", err)
	}
	if err := config.OnPullError(frameErr); err != nil {
		t.Fatalf("OnPullError returned %v, want nil", err)
	}
}

// requireNoLoudnormStatsFiles asserts the per-call .loudnorm-*.tmp.json stats
// file was unlinked, so no stats residue survives success or error (proposal AC
// 5). The deferred unlink in measureWithLoudnorm/applyLoudnormAndMeasure removes
// it on every path.
func requireNoLoudnormStatsFiles(t *testing.T, inputPath string) {
	t.Helper()

	matches, err := filepath.Glob(filepath.Join(filepath.Dir(inputPath), ".loudnorm-*.tmp.json"))
	if err != nil {
		t.Fatalf("glob loudnorm stats files: %v", err)
	}
	if len(matches) != 0 {
		t.Fatalf("loudnorm stats files remain: %v", matches)
	}
}

// injectPass4StatsViaRun returns a loudnormDeps that stubs the Pass 4 apply
// graph so the per-call .loudnorm-*.tmp.json stats file holds the controlled
// body when applyLoudnormAndMeasure reads it post-free. Setup returns a nil
// filter graph (so the post-free AVFilterGraphFree writes nothing), the encoder
// is a no-op fake, and the run hook drives one ebur128-metadata frame through
// OnFrame so the output accumulators populate (non-nil finalMeasurements)
// before writing body into the stats file. The caller still supplies a rename
// stub.
func injectPass4StatsViaRun(t *testing.T, inputPath, body string) loudnormDeps {
	t.Helper()

	deps := defaultLoudnormDeps()
	deps.setupFilterGraph = func(
		*ffmpeg.AVCodecContext,
		string,
	) (*ffmpeg.AVFilterGraph, *ffmpeg.AVFilterContext, *ffmpeg.AVFilterContext, error) {
		return nil, nil, nil, nil
	}
	deps.createEncoder = func(
		string,
		*ffmpeg.AVFilterContext,
	) (loudnormOutputEncoder, error) {
		return &loudnormTestEncoder{}, nil
	}
	deps.runFilterGraph = func(
		_ context.Context,
		_ *audio.Reader,
		_, _ *ffmpeg.AVFilterContext,
		config FrameLoopConfig,
	) error {
		frame := newEbur128MetadataFrame(t)
		defer ffmpeg.AVFrameFree(&frame)
		if err := config.OnFrame(frame, frame); err != nil {
			return err
		}
		writeLoudnormStatsForInput(t, inputPath, body)
		return nil
	}
	return deps
}

// newEbur128MetadataFrame allocates a frame whose metadata carries an ebur128
// integrated-loudness key, so extractOutputFrameMetadata marks ebur128Found and
// finalizeOutputMeasurements returns a non-nil OutputMeasurements. Used to give
// nil-graph apply tests populated output measurements without a real graph.
func newEbur128MetadataFrame(t *testing.T) *ffmpeg.AVFrame {
	t.Helper()

	frame := ffmpeg.AVFrameAlloc()
	key := ffmpeg.ToCStr("lavfi.r128.I")
	defer key.Free()
	value := ffmpeg.ToCStr("-16.0")
	defer value.Free()

	metadata := frame.Metadata()
	if _, err := ffmpeg.AVDictSet(&metadata, key, value, 0); err != nil {
		ffmpeg.AVFrameFree(&frame)
		t.Fatalf("AVDictSet() error = %v", err)
	}
	frame.SetMetadata(metadata)
	return frame
}

// writeFixtureStatsFile writes body to a fresh sibling stats path and returns it
// so a test can compare against the live parseLoudnormStatsFile output rather than
// a re-typed expectation.
func writeFixtureStatsFile(t *testing.T, body string) string {
	t.Helper()

	statsPath, err := createSiblingStatsPath(filepath.Join(t.TempDir(), "fixture.flac"), "loudnorm")
	if err != nil {
		t.Fatalf("createSiblingStatsPath() error = %v", err)
	}
	if err := os.WriteFile(statsPath, []byte(body), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	return statsPath
}

// loudnormMeasurementFromFixture parses body through the live parseLoudnormStatsFile
// over a sibling temp file, then converts the string fields to a LoudnormMeasurement
// the same way measureWithLoudnorm does. Tests compare measureWithLoudnorm's result
// against this live parse rather than a re-typed expectation.
func loudnormMeasurementFromFixture(t *testing.T, body string) *LoudnormMeasurement {
	t.Helper()

	statsPath, err := createSiblingStatsPath(filepath.Join(t.TempDir(), "fixture.flac"), "loudnorm")
	if err != nil {
		t.Fatalf("createSiblingStatsPath() error = %v", err)
	}
	if err := os.WriteFile(statsPath, []byte(body), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	stats, err := parseLoudnormStatsFile(statsPath)
	if err != nil {
		t.Fatalf("parseLoudnormStatsFile() error = %v", err)
	}

	parseFloat := func(name, value string) float64 {
		parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		if err != nil {
			t.Fatalf("parse %s value %q: %v", name, value, err)
		}
		return parsed
	}

	return &LoudnormMeasurement{
		InputI:      parseFloat("input_i", stats.InputI),
		InputTP:     parseFloat("input_tp", stats.InputTP),
		InputLRA:    parseFloat("input_lra", stats.InputLRA),
		InputThresh: parseFloat("input_thresh", stats.InputThresh),
	}
}

// writeLoudnormStatsForInput writes body into the per-call loudnorm stats file
// that measureWithLoudnorm created next to inputPath (.loudnorm-*.tmp.json),
// overwriting whatever the real frameless graph emitted. This mirrors what
// FFmpeg 8.1's loudnorm uninit() does on graph free, so the stats_file readback
// observes the controlled fixture. Call it from inside the free seam.
func writeLoudnormStatsForInput(t *testing.T, inputPath, body string) {
	t.Helper()

	matches, err := filepath.Glob(filepath.Join(filepath.Dir(inputPath), ".loudnorm-*.tmp.json"))
	if err != nil {
		t.Fatalf("glob loudnorm stats file: %v", err)
	}
	if len(matches) != 1 {
		t.Fatalf("loudnorm stats file count = %d, want 1 (%v)", len(matches), matches)
	}
	if err := os.WriteFile(matches[0], []byte(body), 0o600); err != nil {
		t.Fatalf("write loudnorm stats file: %v", err)
	}
}

type loudnormTestEncoder struct {
	writeFrame func(*ffmpeg.AVFrame) error
	flush      func() error
	close      func() error
	flushErr   error
	closeErr   error
	closed     bool
	closeN     int
}

func (e *loudnormTestEncoder) WriteFrame(frame *ffmpeg.AVFrame) error {
	if e.writeFrame != nil {
		return e.writeFrame(frame)
	}
	return nil
}

func (e *loudnormTestEncoder) Flush() error {
	if e.flush != nil {
		return e.flush()
	}
	return e.flushErr
}

func (e *loudnormTestEncoder) Close() error {
	e.closeN++
	if e.close != nil {
		return e.close()
	}
	if e.closed {
		return nil
	}
	e.closed = true
	return e.closeErr
}

func defaultNormalisationTestConfig() *EffectiveFilterConfig {
	return DefaultEffectiveFilterConfig()
}

func loudnormApplicationTestConfig() *EffectiveFilterConfig {
	config := defaultNormalisationTestConfig()
	config.Adeclick.Enabled = false
	return config
}

func loudnormApplicationTestMeasurement() *LoudnormMeasurement {
	return &LoudnormMeasurement{
		InputI:      -23.0,
		InputTP:     -4.0,
		InputLRA:    5.0,
		InputThresh: -33.0,
	}
}

func generateLoudnormApplicationTestAudio(t *testing.T) string {
	t.Helper()

	testFile := generateTestAudio(t, TestAudioOptions{
		DurationSecs: 0.2,
		SampleRate:   44100,
		ToneFreq:     440.0,
		ToneLevel:    -18.0,
		Dir:          t.TempDir(),
	})
	t.Cleanup(func() {
		cleanupTestAudio(t, testFile)
	})
	return testFile
}

type loudnormProgressEvent struct {
	pass     PassNumber
	passName string
	progress float64
}

func requireLoudnormProgressEvent(t *testing.T, got loudnormProgressEvent, want loudnormProgressEvent) {
	t.Helper()

	if got.pass != want.pass {
		t.Fatalf("progress pass = %d, want %d", got.pass, want.pass)
	}
	if got.passName != want.passName {
		t.Fatalf("progress passName = %q, want %q", got.passName, want.passName)
	}
	if math.Abs(got.progress-want.progress) > 0.000001 {
		t.Fatalf("progress value = %.6f, want %.6f", got.progress, want.progress)
	}
}

func oldFixedLoudnormTempPath(inputPath string) string {
	return strings.TrimSuffix(inputPath, filepath.Ext(inputPath)) + ".loudnorm.tmp.flac"
}

func requireLoudnormTempPath(t *testing.T, inputPath, tempPath string) {
	t.Helper()

	if filepath.Dir(tempPath) != filepath.Dir(inputPath) {
		t.Fatalf("temp file dir = %q, want %q", filepath.Dir(tempPath), filepath.Dir(inputPath))
	}
	base := filepath.Base(tempPath)
	if !strings.HasPrefix(base, ".loudnorm-") || !strings.HasSuffix(base, ".tmp.flac") {
		t.Fatalf("temp file basename = %q, want .loudnorm-*.tmp.flac", base)
	}
	if tempPath == oldFixedLoudnormTempPath(inputPath) {
		t.Fatalf("temp file path = %q, want non-fixed loudnorm temp path", tempPath)
	}
}

func requireNoLoudnormTempFiles(t *testing.T, inputPath string) {
	t.Helper()

	matches, err := filepath.Glob(filepath.Join(filepath.Dir(inputPath), ".loudnorm-*.tmp.flac"))
	if err != nil {
		t.Fatalf("failed to glob loudnorm temp files: %v", err)
	}
	if len(matches) != 0 {
		t.Fatalf("loudnorm temp files remain: %v", matches)
	}
	if _, err := os.Stat(oldFixedLoudnormTempPath(inputPath)); !os.IsNotExist(err) {
		t.Fatalf("old fixed loudnorm temp stat error = %v, want not exist", err)
	}
}

func applyLoudnormTest(
	t *testing.T,
	inputPath string,
	deps loudnormDeps,
) (*loudnormApplicationResult, error) {
	t.Helper()

	return applyLoudnormAndMeasure(context.Background(), loudnormApplicationRequest{
		inputPath:   inputPath,
		config:      loudnormApplicationTestConfig(),
		measurement: loudnormApplicationTestMeasurement(),
	}, nil, deps)
}

func TestApplyLoudnormAndMeasureReturnsOpenError(t *testing.T) {
	t.Parallel()

	_, err := applyLoudnormTest(t, "/does/not/exist.wav", defaultLoudnormDeps())
	if err == nil {
		t.Fatal("applyLoudnormAndMeasure() error = nil, want open error")
	}
	if !strings.Contains(err.Error(), "failed to open input") {
		t.Fatalf("applyLoudnormAndMeasure() error = %q, want open context", err.Error())
	}
}

func TestApplyLoudnormAndMeasureSetupErrorRemovesTempAndStats(t *testing.T) {
	t.Parallel()

	testFile := generateLoudnormApplicationTestAudio(t)

	setupErr := errors.New("injected setup failure")
	deps := defaultLoudnormDeps()
	deps.setupFilterGraph = func(
		*ffmpeg.AVCodecContext,
		string,
	) (*ffmpeg.AVFilterGraph, *ffmpeg.AVFilterContext, *ffmpeg.AVFilterContext, error) {
		return nil, nil, nil, setupErr
	}

	_, err := applyLoudnormTest(t, testFile, deps)
	if !errors.Is(err, setupErr) {
		t.Fatalf("applyLoudnormAndMeasure() error = %v, want wrapped setup error", err)
	}
	if !strings.Contains(err.Error(), "failed to create filter graph") {
		t.Fatalf("applyLoudnormAndMeasure() error = %q, want filter graph context", err.Error())
	}
	requireNoLoudnormTempFiles(t, testFile)
	requireNoLoudnormStatsFiles(t, testFile)
}

func TestApplyLoudnormAndMeasureEncoderCreationErrorRemovesTemp(t *testing.T) {
	t.Parallel()

	testFile := generateLoudnormApplicationTestAudio(t)

	createErr := errors.New("injected encoder creation failure")
	var tempPath string
	deps := defaultLoudnormDeps()
	deps.createEncoder = func(
		outputPath string,
		_ *ffmpeg.AVFilterContext,
	) (loudnormOutputEncoder, error) {
		tempPath = outputPath
		requireLoudnormTempPath(t, testFile, outputPath)
		return nil, createErr
	}

	_, err := applyLoudnormTest(t, testFile, deps)
	if !errors.Is(err, createErr) {
		t.Fatalf("applyLoudnormAndMeasure() error = %v, want wrapped encoder creation error", err)
	}
	if !strings.Contains(err.Error(), "failed to create encoder") {
		t.Fatalf("applyLoudnormAndMeasure() error = %q, want encoder context", err.Error())
	}
	if tempPath == "" {
		t.Fatal("encoder was not given a temp output path")
	}
	if _, err := os.Stat(tempPath); !os.IsNotExist(err) {
		t.Fatalf("temp file stat error = %v, want not exist after encoder creation failure", err)
	}
	requireNoLoudnormTempFiles(t, testFile)
	requireNoLoudnormStatsFiles(t, testFile)
}

func TestApplyLoudnormAndMeasureLoopErrorRemovesTemp(t *testing.T) {
	t.Parallel()

	testFile := generateLoudnormApplicationTestAudio(t)
	encoder := &loudnormTestEncoder{}
	var tempPath string
	deps := defaultLoudnormDeps()
	deps.createEncoder = func(
		outputPath string,
		_ *ffmpeg.AVFilterContext,
	) (loudnormOutputEncoder, error) {
		tempPath = outputPath
		requireLoudnormTempPath(t, testFile, outputPath)
		return encoder, nil
	}

	runErr := errors.New("injected application loop failure")
	deps.runFilterGraph = func(
		_ context.Context,
		reader *audio.Reader,
		bufferSrcCtx, bufferSinkCtx *ffmpeg.AVFilterContext,
		config FrameLoopConfig,
	) error {
		return runErr
	}

	_, err := applyLoudnormTest(t, testFile, deps)
	if !errors.Is(err, runErr) {
		t.Fatalf("applyLoudnormAndMeasure() error = %v, want loop error", err)
	}
	if encoder.closeN != 1 {
		t.Fatalf("encoder close calls = %d, want 1", encoder.closeN)
	}
	if tempPath == "" {
		t.Fatal("encoder was not given a temp output path")
	}
	if _, err := os.Stat(tempPath); !os.IsNotExist(err) {
		t.Fatalf("temp file stat error = %v, want not exist after loop failure", err)
	}
	requireNoLoudnormTempFiles(t, testFile)
	requireNoLoudnormStatsFiles(t, testFile)
}

func TestApplyLoudnormAndMeasureFlushErrorRemovesTemp(t *testing.T) {
	t.Parallel()

	testFile := generateLoudnormApplicationTestAudio(t)

	flushErr := errors.New("injected flush failure")
	encoder := &loudnormTestEncoder{flushErr: flushErr}
	var tempPath string
	deps := defaultLoudnormDeps()
	deps.createEncoder = func(
		outputPath string,
		_ *ffmpeg.AVFilterContext,
	) (loudnormOutputEncoder, error) {
		tempPath = outputPath
		requireLoudnormTempPath(t, testFile, outputPath)
		return encoder, nil
	}

	deps.runFilterGraph = func(
		_ context.Context,
		reader *audio.Reader,
		bufferSrcCtx, bufferSinkCtx *ffmpeg.AVFilterContext,
		config FrameLoopConfig,
	) error {
		return nil
	}

	_, err := applyLoudnormTest(t, testFile, deps)
	if !errors.Is(err, flushErr) {
		t.Fatalf("applyLoudnormAndMeasure() error = %v, want wrapped flush error", err)
	}
	if !strings.Contains(err.Error(), "failed to flush encoder") {
		t.Fatalf("applyLoudnormAndMeasure() error = %q, want flush context", err.Error())
	}
	if encoder.closeN != 1 {
		t.Fatalf("encoder close calls = %d, want 1", encoder.closeN)
	}
	if tempPath == "" {
		t.Fatal("encoder was not given a temp output path")
	}
	if _, err := os.Stat(tempPath); !os.IsNotExist(err) {
		t.Fatalf("temp file stat error = %v, want not exist after flush failure", err)
	}
	requireNoLoudnormTempFiles(t, testFile)
	requireNoLoudnormStatsFiles(t, testFile)
}

func TestApplyLoudnormAndMeasureCloseErrorRemovesTemp(t *testing.T) {
	t.Parallel()

	testFile := generateLoudnormApplicationTestAudio(t)

	closeErr := errors.New("injected close failure")
	encoder := &loudnormTestEncoder{closeErr: closeErr}
	var tempPath string
	deps := defaultLoudnormDeps()
	deps.createEncoder = func(
		outputPath string,
		_ *ffmpeg.AVFilterContext,
	) (loudnormOutputEncoder, error) {
		tempPath = outputPath
		requireLoudnormTempPath(t, testFile, outputPath)
		return encoder, nil
	}

	deps.runFilterGraph = func(
		_ context.Context,
		reader *audio.Reader,
		bufferSrcCtx, bufferSinkCtx *ffmpeg.AVFilterContext,
		config FrameLoopConfig,
	) error {
		return nil
	}

	_, err := applyLoudnormTest(t, testFile, deps)
	if !errors.Is(err, closeErr) {
		t.Fatalf("applyLoudnormAndMeasure() error = %v, want wrapped close error", err)
	}
	if !strings.Contains(err.Error(), "failed to close encoder") {
		t.Fatalf("applyLoudnormAndMeasure() error = %q, want close context", err.Error())
	}
	if encoder.closeN != 1 {
		t.Fatalf("encoder close calls = %d, want 1", encoder.closeN)
	}
	if tempPath == "" {
		t.Fatal("encoder was not given a temp output path")
	}
	if _, err := os.Stat(tempPath); !os.IsNotExist(err) {
		t.Fatalf("temp file stat error = %v, want not exist after close failure", err)
	}
	requireNoLoudnormTempFiles(t, testFile)
	requireNoLoudnormStatsFiles(t, testFile)
}

func TestApplyLoudnormAndMeasureRenameErrorRemovesTemp(t *testing.T) {
	t.Parallel()

	testFile := generateLoudnormApplicationTestAudio(t)
	encoder := &loudnormTestEncoder{}
	deps := defaultLoudnormDeps()
	deps.createEncoder = func(
		string,
		*ffmpeg.AVFilterContext,
	) (loudnormOutputEncoder, error) {
		return encoder, nil
	}

	deps.runFilterGraph = func(
		_ context.Context,
		reader *audio.Reader,
		bufferSrcCtx, bufferSinkCtx *ffmpeg.AVFilterContext,
		config FrameLoopConfig,
	) error {
		return nil
	}

	renameErr := errors.New("injected rename failure")
	var tempPath string
	deps.rename = func(oldPath, newPath string) error {
		tempPath = oldPath
		requireLoudnormTempPath(t, testFile, oldPath)
		if newPath != testFile {
			t.Fatalf("rename target = %q, want %q", newPath, testFile)
		}
		return renameErr
	}

	_, err := applyLoudnormTest(t, testFile, deps)
	if !errors.Is(err, renameErr) {
		t.Fatalf("applyLoudnormAndMeasure() error = %v, want wrapped rename error", err)
	}
	if !strings.Contains(err.Error(), "failed to rename output") {
		t.Fatalf("applyLoudnormAndMeasure() error = %q, want rename context", err.Error())
	}
	if encoder.closeN != 1 {
		t.Fatalf("encoder close calls = %d, want 1", encoder.closeN)
	}
	if tempPath == "" {
		t.Fatal("rename was not given a temp output path")
	}
	if _, err := os.Stat(tempPath); !os.IsNotExist(err) {
		t.Fatalf("temp file stat error = %v, want not exist after rename failure", err)
	}
	requireNoLoudnormTempFiles(t, testFile)
	requireNoLoudnormStatsFiles(t, testFile)
}

func TestApplyLoudnormAndMeasureSuccessParsesStatsFile(t *testing.T) {
	t.Parallel()

	testFile := generateLoudnormApplicationTestAudio(t)

	// Write the fixture into the per-call stats file from the run hook (after
	// graph setup, before the post-free readback), so applyLoudnormAndMeasure
	// parses the controlled fixture as its Pass 4 LoudnormStats.
	deps := injectPass4StatsViaRun(t, testFile, loudnormCaptureTestJSON)

	var tempPath string
	deps.rename = func(oldPath, newPath string) error {
		tempPath = oldPath
		requireLoudnormTempPath(t, testFile, oldPath)
		return os.Rename(oldPath, newPath)
	}

	result, err := applyLoudnormTest(t, testFile, deps)
	if err != nil {
		t.Fatalf("applyLoudnormAndMeasure() error = %v", err)
	}
	if result == nil {
		t.Fatal("loudnorm application result = nil")
	}
	stats := result.loudnormStats
	if stats == nil {
		t.Fatal("loudnorm stats = nil, want parsed stats")
	}

	want, err := parseLoudnormStatsFile(writeFixtureStatsFile(t, loudnormCaptureTestJSON))
	if err != nil {
		t.Fatalf("parseLoudnormStatsFile() error = %v", err)
	}
	if *stats != *want {
		t.Fatalf("loudnorm stats = %+v, want %+v (live parse of fixture)", *stats, *want)
	}

	finalMeasurements := result.finalMeasurements
	if finalMeasurements == nil {
		t.Fatal("final measurements = nil, want measurements")
	}
	if math.IsNaN(result.finalLUFS) {
		t.Fatal("final LUFS is NaN")
	}
	if tempPath == "" {
		t.Fatal("rename was not given a temp output path")
	}
	if _, err := os.Stat(tempPath); !os.IsNotExist(err) {
		t.Fatalf("temp file stat error = %v, want not exist after successful rename", err)
	}
	requireNoLoudnormTempFiles(t, testFile)
	requireNoLoudnormStatsFiles(t, testFile)
}

func TestApplyLoudnormAndMeasureMissingPass4StatsReturnsNilStatsWithoutError(t *testing.T) {
	t.Parallel()

	testFile := generateLoudnormApplicationTestAudio(t)

	// Empty the per-call stats file so the post-free readback fails: nil stats,
	// no error (the report's Norm Type diagnostic is omitted).
	deps := injectPass4StatsViaRun(t, testFile, "")

	deps.rename = func(oldPath, newPath string) error {
		requireLoudnormTempPath(t, testFile, oldPath)
		return os.Rename(oldPath, newPath)
	}

	result, err := applyLoudnormTest(t, testFile, deps)
	if err != nil {
		t.Fatalf("applyLoudnormAndMeasure() error = %v", err)
	}
	if result == nil {
		t.Fatal("loudnorm application result = nil")
	}
	if result.loudnormStats != nil {
		t.Fatalf("loudnorm stats = %+v, want nil", result.loudnormStats)
	}
	if result.finalMeasurements == nil {
		t.Fatal("final measurements = nil, want measurements")
	}
	requireNoLoudnormTempFiles(t, testFile)
	requireNoLoudnormStatsFiles(t, testFile)
}

func TestApplyLoudnormAndMeasureMalformedPass4StatsReturnsNilStatsWithoutError(t *testing.T) {
	t.Parallel()

	testFile := generateLoudnormApplicationTestAudio(t)

	// Malformed stats so the post-free readback fails to parse: nil stats, no error.
	deps := injectPass4StatsViaRun(t, testFile, "{not-json}")

	deps.rename = func(oldPath, newPath string) error {
		requireLoudnormTempPath(t, testFile, oldPath)
		return os.Rename(oldPath, newPath)
	}

	result, err := applyLoudnormTest(t, testFile, deps)
	if err != nil {
		t.Fatalf("applyLoudnormAndMeasure() error = %v", err)
	}
	if result == nil {
		t.Fatal("loudnorm application result = nil")
	}
	if result.loudnormStats != nil {
		t.Fatalf("loudnorm stats = %+v, want nil", result.loudnormStats)
	}
	if result.finalMeasurements == nil {
		t.Fatal("final measurements = nil, want measurements")
	}
	requireNoLoudnormTempFiles(t, testFile)
	requireNoLoudnormStatsFiles(t, testFile)
}

func TestApplyNormalisationWithDepsRejectsNilBoundaries(t *testing.T) {
	t.Parallel()

	_, err := applyNormalisationWithDeps(
		context.Background(),
		"unused.flac",
		nil,
		&OutputMeasurements{},
		nil,
		nil,
		nil,
		defaultLoudnormDeps(),
	)
	if err == nil || !strings.Contains(err.Error(), "normalisation config is nil") {
		t.Fatalf("nil config error = %v, want config guard", err)
	}

	_, err = applyNormalisationWithDeps(
		context.Background(),
		"unused.flac",
		defaultNormalisationTestConfig(),
		nil,
		nil,
		nil,
		nil,
		defaultLoudnormDeps(),
	)
	if err == nil || !strings.Contains(err.Error(), "normalisation output measurements are nil") {
		t.Fatalf("nil output measurements error = %v, want output guard", err)
	}
}

func TestFinalizeLoudnormOutputMeasurementsSkipsRegionsWithoutFinalMeasurements(t *testing.T) {
	t.Parallel()

	input := &AudioMeasurements{
		Regions: RegionMetrics{
			NoiseProfile: &NoiseProfile{
				Start:    time.Second,
				Duration: time.Second,
			},
			SpeechProfile: &SpeechCandidateMetrics{
				Region: SpeechRegion{
					Start:    2 * time.Second,
					End:      3 * time.Second,
					Duration: time.Second,
				},
			},
		},
	}

	measurements, elapsed := finalizeLoudnormOutputMeasurements(
		context.Background(),
		"unused.flac",
		input,
		&outputMetadataAccumulators{},
		nil,
	)
	if measurements != nil {
		t.Fatalf("final measurements = %+v, want nil when no output metadata was captured", measurements)
	}
	if elapsed != 0 {
		t.Fatalf("region measurement time = %v, want 0", elapsed)
	}
}

func TestApplyNormalisationProgressCadenceGuard(t *testing.T) {
	t.Parallel()

	testFile := generateLoudnormApplicationTestAudio(t)
	deps := defaultLoudnormDeps()
	deps.setupFilterGraph = func(
		*ffmpeg.AVCodecContext,
		string,
	) (*ffmpeg.AVFilterGraph, *ffmpeg.AVFilterContext, *ffmpeg.AVFilterContext, error) {
		return nil, nil, nil, nil
	}
	deps.createEncoder = func(
		string,
		*ffmpeg.AVFilterContext,
	) (loudnormOutputEncoder, error) {
		return &loudnormTestEncoder{}, nil
	}
	deps.rename = func(oldPath, _ string) error {
		return os.Remove(oldPath)
	}

	var runCalls int
	deps.runFilterGraph = func(
		_ context.Context,
		_ *audio.Reader,
		_, _ *ffmpeg.AVFilterContext,
		config FrameLoopConfig,
	) error {
		runCalls++
		frame := ffmpeg.AVFrameAlloc()
		defer ffmpeg.AVFrameFree(&frame)
		frame.SetNbSamples(44100)

		for range 100 {
			config.OnInputFrame(frame)
			if runCalls == 2 {
				if err := config.OnFrame(frame, frame); err != nil {
					return err
				}
			}
		}
		// Each pass (Pass 3 measure, Pass 4 apply) writes its own per-call stats
		// file; feed the fixture so the Pass 3 measurement parse succeeds.
		writeLoudnormStatsForInput(t, testFile, loudnormCaptureTestJSON)
		return nil
	}

	var events []loudnormProgressEvent
	_, err := applyNormalisationWithDeps(
		context.Background(),
		testFile,
		defaultNormalisationTestConfig(),
		&OutputMeasurements{Loudness: OutputLoudnessMetrics{OutputI: -20.0, OutputTP: -10.0}},
		nil,
		func(update ProgressUpdate) {
			events = append(events, loudnormProgressEvent{pass: update.Pass, passName: update.PassName, progress: update.Progress})
		},
		nil,
		deps,
	)
	if err != nil {
		t.Fatalf("ApplyNormalisation() error = %v", err)
	}
	if runCalls != 2 {
		t.Fatalf("loudnorm run calls = %d, want 2", runCalls)
	}

	want := []loudnormProgressEvent{
		{pass: PassMeasuring, passName: "Measuring", progress: 0.0},
		{pass: PassMeasuring, passName: "Measuring", progress: 0.99},
		{pass: PassMeasuring, passName: "Measuring", progress: 1.0},
		{pass: PassNormalising, passName: "Normalising", progress: 0.0},
		{pass: PassNormalising, passName: "Normalising", progress: 0.99},
		{pass: PassNormalising, passName: "Normalising", progress: 1.0},
	}
	if len(events) != len(want) {
		t.Fatalf("progress events = %+v, want %+v", events, want)
	}
	for i := range want {
		requireLoudnormProgressEvent(t, events[i], want[i])
	}
	requireNoLoudnormTempFiles(t, testFile)
	requireNoLoudnormStatsFiles(t, testFile)
}

// TestLoudnormInternalTargetTPCancellation asserts the load-bearing invariant of
// the per-file internal TP: feeding loudnormInternalTargetTP's output back into
// calculateLinearModeTarget's maxLinearTargetI arithmetic, the measuredTP/measuredI
// terms cancel and the result collapses to TargetI + measurementCushionDB,
// independent of the file. Because measurementCushionDB >= 0 (and the cap test is
// desiredI <= maxLinearTargetI), the linear-mode cap is inert by construction:
// every file reaches full TargetI in linear mode without a corpus-tuned constant.
func TestLoudnormInternalTargetTPCancellation(t *testing.T) {
	cfg := LoudnormConfig{TargetI: -16.0, TargetTP: -1.0}

	cases := []struct {
		name       string
		measuredTP float64
		measuredI  float64
	}{
		{"corpus-typical", -1.2, -19.5},
		{"quiet clamped", -24.0, -36.5},
		{"hot near ceiling", -2.0, -14.0},
		{"loud already", -0.5, -16.0},
		{"deep negative", -30.0, -45.0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			internalTP := loudnormInternalTargetTP(cfg, tc.measuredTP, tc.measuredI)

			// Mirror calculateLinearModeTarget's maxLinearTargetI with targetTP = internalTP.
			maxLinearTargetI := internalTP - tc.measuredTP + tc.measuredI - linearSafetyMargin

			want := cfg.TargetI + measurementCushionDB
			if math.Abs(maxLinearTargetI-want) > 1e-9 {
				t.Fatalf("cancellation failed: maxLinearTargetI = %.6f, want %.6f (TargetI + measurementCushionDB)", maxLinearTargetI, want)
			}

			// The cap is inert: desiredI == TargetI must be <= maxLinearTargetI.
			if cfg.TargetI > maxLinearTargetI {
				t.Fatalf("cap binds: TargetI %.6f > maxLinearTargetI %.6f", cfg.TargetI, maxLinearTargetI)
			}
		})
	}
}

func TestCalculateLinearModeTarget(t *testing.T) {
	// Note: calculateLinearModeTarget includes a 0.1 dB safety margin to ensure
	// we stay safely within linear mode bounds, accounting for floating point
	// precision differences between Go and FFmpeg's internal calculations.
	const margin = 0.1

	tests := []struct {
		name               string
		measuredI          float64
		measuredTP         float64
		desiredI           float64
		targetTP           float64
		wantEffectiveI     float64
		wantOffset         float64
		wantLinearPossible bool
	}{
		{
			name:       "linear mode requires target adjustment - peak limited",
			measuredI:  -20.0,
			measuredTP: -5.0, // 3.5 dB headroom to target TP
			desiredI:   -16.0,
			targetTP:   -1.5,
			// max linear: -1.5 - (-5.0) + (-20.0) - 0.1 = -16.6 LUFS (with margin)
			// desired -16.0 > -16.6 (louder than max), so adjustment needed
			wantEffectiveI:     -16.5 - margin,
			wantOffset:         3.5 - margin, // -16.6 - (-20) = 3.4 dB gain
			wantLinearPossible: false,
		},
		{
			name:               "linear mode requires target adjustment - severely peak limited",
			measuredI:          -20.0,
			measuredTP:         -2.0, // Only 0.5 dB headroom
			desiredI:           -16.0,
			targetTP:           -1.5,
			wantEffectiveI:     -19.5 - margin, // max linear: -1.5 - (-2.0) + (-20.0) - 0.1 = -19.6
			wantOffset:         0.5 - margin,   // -19.6 - (-20) = 0.4 dB gain
			wantLinearPossible: false,
		},
		{
			name:       "already at target with headroom",
			measuredI:  -16.0,
			measuredTP: -3.0,
			desiredI:   -16.0,
			targetTP:   -1.5,
			// max linear: -1.5 - (-3.0) + (-16.0) - 0.1 = -14.6 LUFS (louder than desired)
			// desired -16.0 <= -14.6, so achievable
			wantEffectiveI:     -16.0,
			wantOffset:         0.0,
			wantLinearPossible: true,
		},
		{
			name:       "needs attenuation - always achievable",
			measuredI:  -12.0,
			measuredTP: -1.0,
			desiredI:   -16.0,
			targetTP:   -1.5,
			// max linear: -1.5 - (-1.0) + (-12.0) - 0.1 = -12.6 LUFS
			// desired -16.0 < -12.6 (quieter), so achievable
			wantEffectiveI:     -16.0,
			wantOffset:         -4.0, // -16 - (-12) = -4 dB
			wantLinearPossible: true,
		},
		{
			name:       "large boost with headroom",
			measuredI:  -26.0,
			measuredTP: -10.0, // 8.5 dB headroom
			desiredI:   -16.0,
			targetTP:   -1.5,
			// max linear: -1.5 - (-10.0) + (-26.0) - 0.1 = -17.6 LUFS
			// desired -16.0 > -17.6 (louder than max), so adjustment needed
			wantEffectiveI:     -17.5 - margin,
			wantOffset:         8.5 - margin, // -17.6 - (-26) = 8.4 dB
			wantLinearPossible: false,
		},
		{
			name:               "typical podcast scenario - target adjustment needed",
			measuredI:          -24.88,
			measuredTP:         -5.04,
			desiredI:           -16.0,
			targetTP:           -2.0,
			wantEffectiveI:     -21.84 - margin, // max linear: -2.0 - (-5.04) + (-24.88) - 0.1 = -21.94
			wantOffset:         3.04 - margin,   // -21.94 - (-24.88) = 2.94 dB
			wantLinearPossible: false,
		},
		{
			name:       "generous headroom allows full target",
			measuredI:  -30.0,
			measuredTP: -18.0, // Lots of headroom
			desiredI:   -16.0,
			targetTP:   -1.5,
			// max linear: -1.5 - (-18.0) + (-30.0) - 0.1 = -13.6 LUFS
			// desired -16.0 < -13.6 (quieter than max), so achievable
			wantEffectiveI:     -16.0,
			wantOffset:         14.0, // -16 - (-30) = 14 dB
			wantLinearPossible: true,
		},
		{
			name:       "post-gain I - Anna values with clamped ceiling",
			measuredI:  -36.5, // postGainI = -43.4 + 6.9 deficit
			measuredTP: -24.0, // re-derived ceiling
			desiredI:   -16.0,
			targetTP:   -2.0,
			// max linear: -2.0 - (-24.0) + (-36.5) - 0.1 = -14.6 LUFS
			// desired -16.0 <= -14.6, so achievable
			wantEffectiveI:     -16.0,
			wantOffset:         20.5, // -16.0 - (-36.5) = 20.5 dB
			wantLinearPossible: true,
		},
		{
			name:       "post-gain I - extremely quiet, still cannot reach target",
			measuredI:  -40.0, // postGainI after deficit, still very quiet
			measuredTP: -24.0, // re-derived ceiling at minimum
			desiredI:   -16.0,
			targetTP:   -2.0,
			// max linear: -2.0 - (-24.0) + (-40.0) - 0.1 = -18.1 LUFS
			// desired -16.0 > -18.1, so clamped
			wantEffectiveI:     -18.0 - margin,
			wantOffset:         22.0 - margin, // -18.1 - (-40.0) = 21.9 dB
			wantLinearPossible: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			effectiveI, offset, linearPossible := calculateLinearModeTarget(
				tt.measuredI, tt.measuredTP, tt.desiredI, tt.targetTP)

			if math.Abs(effectiveI-tt.wantEffectiveI) > 0.01 {
				t.Errorf("effectiveI = %.2f, want %.2f", effectiveI, tt.wantEffectiveI)
			}
			if math.Abs(offset-tt.wantOffset) > 0.01 {
				t.Errorf("offset = %.2f, want %.2f", offset, tt.wantOffset)
			}
			if linearPossible != tt.wantLinearPossible {
				t.Errorf("linearPossible = %v, want %v", linearPossible, tt.wantLinearPossible)
			}
		})
	}
}

// refLimiterCeiling and refPreGain are reference oracles for
// TestDeriveLimiterAndPreGainEquivalence: refPreGain mirrors the former
// calculatePreGain arithmetic verbatim, and refLimiterCeiling adds the 0 dBFS
// upper clamp (high-clamp behaviour is pinned directly in
// TestDeriveLimiterAndPreGainPinned and TestApplyNormalisationHotInputHighCeilingClamp).
func refLimiterCeiling(measuredI, measuredTP, targetI, targetTP float64) (ceiling float64, needed, clamped bool) {
	gainRequired := targetI - measuredI
	projectedTP := measuredTP + gainRequired
	if projectedTP <= targetTP {
		return 0, false, false
	}
	ceiling = targetTP - gainRequired
	if ceiling < minLimiterCeilingDB {
		ceiling = minLimiterCeilingDB
		clamped = true
	}
	// alimiter limit max is 1.0 (0 dBFS): clamp down, not flagged as clamped.
	if ceiling > maxLimiterCeilingDB {
		ceiling = maxLimiterCeilingDB
	}
	return ceiling, true, clamped
}

func refPreGain(measuredI, targetI, targetTP float64) (preGainDB, reDerivedCeiling float64) {
	gainRequired := targetI - measuredI
	idealCeiling := targetTP - gainRequired
	if idealCeiling >= minLimiterCeilingDB {
		return 0.0, 0.0
	}
	preGainDB = minLimiterCeilingDB - idealCeiling
	postGainI := measuredI + preGainDB
	newGainRequired := targetI - postGainI
	reDerivedCeiling = targetTP - newGainRequired
	return preGainDB, reDerivedCeiling
}

// TestDeriveLimiterAndPreGainEquivalence proves deriveLimiterAndPreGain returns
// bit-identical results to the former calculateLimiterCeiling + calculatePreGain
// pair (preserved here as refLimiterCeiling / refPreGain) across a grid of
// (measuredI, measuredTP, targetI, targetTP), including the minLimiterCeilingDB
// clamp boundary where the ceiling re-derivation fires. One deliberate
// deviation from the former pair: when limiting is not needed the merged
// helper zeroes the pre-gain pair (the old helpers leaked it), so the oracle
// composition below applies the same zeroing.
func TestDeriveLimiterAndPreGainEquivalence(t *testing.T) {
	measuredIs := []float64{-55.0, -43.2, -40.0, -36.6, -33.5, -24.9, -20.0, -16.0, -12.0, -8.0}
	measuredTPs := []float64{-30.0, -20.0, -18.6, -15.0, -10.0, -6.0, -5.0, -3.0, -1.0, 6.0}
	targetIs := []float64{-16.0, -14.0}
	targetTPs := []float64{-2.0, -1.5, -1.0}

	for _, mI := range measuredIs {
		for _, mTP := range measuredTPs {
			for _, tI := range targetIs {
				for _, tTP := range targetTPs {
					wantCeiling, wantNeeded, wantClamped := refLimiterCeiling(mI, mTP, tI, tTP)
					wantPreGainDB, wantReDerived := refPreGain(mI, tI, tTP)
					if !wantNeeded {
						wantPreGainDB, wantReDerived = 0.0, 0.0
					}

					got := deriveLimiterAndPreGain(mI, mTP, tI, tTP)

					if got.ceiling != wantCeiling || got.needed != wantNeeded || got.clamped != wantClamped ||
						got.preGainDB != wantPreGainDB || got.reDerivedCeiling != wantReDerived {
						t.Errorf("deriveLimiterAndPreGain(%.2f, %.2f, %.2f, %.2f) = "+
							"{ceiling:%v needed:%v clamped:%v preGainDB:%v reDerivedCeiling:%v}, "+
							"want {ceiling:%v needed:%v clamped:%v preGainDB:%v reDerivedCeiling:%v}",
							mI, mTP, tI, tTP,
							got.ceiling, got.needed, got.clamped, got.preGainDB, got.reDerivedCeiling,
							wantCeiling, wantNeeded, wantClamped, wantPreGainDB, wantReDerived)
					}
				}
			}
		}
	}
}

// TestDeriveLimiterAndPreGainPinned pins the merged helper's exact expected values
// at named points, including the clamp boundary where reDerivedCeiling fires. This
// outlives the reference oracle: it does not depend on any pre-merge implementation.
func TestDeriveLimiterAndPreGainPinned(t *testing.T) {
	tests := []struct {
		name             string
		mI, mTP, tI, tTP float64
		want             limiterDerivation
	}{
		{
			name: "no limiting - quiet peaks",
			mI:   -20.0, mTP: -10.0, tI: -16.0, tTP: -2.0,
			// gain 4.0, projectedTP -6.0 <= -2.0 -> no limiting; idealCeiling -6.0 >= -24.0 -> no pre-gain
			want: limiterDerivation{},
		},
		{
			name: "limiting needed - not clamped",
			mI:   -24.9, mTP: -5.0, tI: -16.0, tTP: -2.0,
			// gain 8.9, projectedTP 3.9 > -2.0, ceiling -2.0 - 8.9 = -10.9 (above -24.0)
			want: limiterDerivation{ceiling: -10.9, needed: true},
		},
		{
			name: "clamped - re-derivation fires",
			mI:   -43.2, mTP: -18.6, tI: -16.0, tTP: -2.0,
			// gain 27.2, projectedTP 8.6 > -2.0, idealCeiling -29.2 < -24.0 -> clamped
			// deficit -24.0 - (-29.2) = 5.2, postGainI -38.0, reDerived -2.0 - 22.0 = -24.0
			want: limiterDerivation{ceiling: -24.0, needed: true, clamped: true, preGainDB: 5.2, reDerivedCeiling: -24.0},
		},
		{
			name: "clamp boundary - ceiling equals minimum exactly, not clamped",
			mI:   -36.6, mTP: -15.0, tI: -16.0, tTP: -2.0,
			// gain 20.6, projectedTP 5.6 > -2.0, ceiling -22.6 (above -24.0), idealCeiling -22.6 >= -24.0
			want: limiterDerivation{ceiling: -22.6, needed: true},
		},
		{
			// Regression: hot, high-crest file (filtered I > -15 LUFS with TP > 0 dBTP).
			// Unclamped ceiling +3.0 dBTP -> alimiter limit 1.41 > 1.0 -> AVERROR(ERANGE)
			// "Numerical result out of range" from AVFilterGraphParsePtr in Pass 3.
			name: "hot file - ceiling clamped to alimiter maximum (0 dBFS), not flagged clamped",
			mI:   -12.0, mTP: 4.0, tI: -16.0, tTP: -1.0,
			// gain -4.0 (attenuation), projectedTP 0.0 > -1.0 -> needed
			// ceiling -1.0 - (-4.0) = +3.0 > maxLimiterCeilingDB -> 0.0; no pre-gain, clamped=false
			want: limiterDerivation{ceiling: maxLimiterCeilingDB, needed: true},
		},
		{
			name: "high clamp boundary - ceiling exactly 0 dBFS, unchanged",
			mI:   -15.0, mTP: 1.0, tI: -16.0, tTP: -1.0,
			// gain -1.0, projectedTP 0.0 > -1.0 -> needed, ceiling -1.0 - (-1.0) = 0.0 (== max)
			want: limiterDerivation{ceiling: 0.0, needed: true},
		},
	}

	const tol = 1e-9
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := deriveLimiterAndPreGain(tt.mI, tt.mTP, tt.tI, tt.tTP)
			if got.needed != tt.want.needed || got.clamped != tt.want.clamped {
				t.Fatalf("flags: got needed=%v clamped=%v, want needed=%v clamped=%v",
					got.needed, got.clamped, tt.want.needed, tt.want.clamped)
			}
			if math.Abs(got.ceiling-tt.want.ceiling) > tol {
				t.Errorf("ceiling = %v, want %v", got.ceiling, tt.want.ceiling)
			}
			if math.Abs(got.preGainDB-tt.want.preGainDB) > tol {
				t.Errorf("preGainDB = %v, want %v", got.preGainDB, tt.want.preGainDB)
			}
			if math.Abs(got.reDerivedCeiling-tt.want.reDerivedCeiling) > tol {
				t.Errorf("reDerivedCeiling = %v, want %v", got.reDerivedCeiling, tt.want.reDerivedCeiling)
			}
		})
	}
}

// TestDeriveLimiterAndPreGainNotNeededZero pins the invariant that needed ==
// false implies a fully zero derivation: preGainDB and reDerivedCeiling never
// leak into diagnostics when the limiter is disabled. The key case is a very
// quiet file at a very low true peak, where idealCeiling < minLimiterCeilingDB
// (the pre-gain block fires) yet projectedTP <= targetTP (no limiting).
func TestDeriveLimiterAndPreGainNotNeededZero(t *testing.T) {
	tests := []struct {
		name             string
		mI, mTP, tI, tTP float64
	}{
		{
			// gain 27.2, idealCeiling -29.2 < -24.0, projectedTP -2.8 <= -2.0
			name: "ideal ceiling below minimum, no limiting",
			mI:   -43.2, mTP: -30.0, tI: -16.0, tTP: -2.0,
		},
		{
			// gain 28.0, idealCeiling -30.0 < -24.0, projectedTP exactly -2.0
			// (values chosen exact in float64 so the boundary holds bit-wise)
			name: "ideal ceiling below minimum, projected TP at target boundary",
			mI:   -44.0, mTP: -30.0, tI: -16.0, tTP: -2.0,
		},
		{
			// gain 4.0, idealCeiling -6.0 >= -24.0, projectedTP -6.0 <= -2.0
			name: "quiet peaks, no pre-gain path",
			mI:   -20.0, mTP: -10.0, tI: -16.0, tTP: -2.0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := deriveLimiterAndPreGain(tt.mI, tt.mTP, tt.tI, tt.tTP)
			if got.needed {
				t.Fatalf("needed = true, want false (case must exercise the not-needed branch)")
			}
			if got != (limiterDerivation{}) {
				t.Errorf("deriveLimiterAndPreGain(%.2f, %.2f, %.2f, %.2f) = %+v, want zero limiterDerivation",
					tt.mI, tt.mTP, tt.tI, tt.tTP, got)
			}
		})
	}
}

func TestCalculateLimiterCeiling(t *testing.T) {
	// Minimum ceiling is -24.0 dBTP (alimiter limit=0.0625)
	const minCeiling = -24.0

	tests := []struct {
		name        string
		measuredI   float64
		measuredTP  float64
		targetI     float64
		targetTP    float64
		wantCeiling float64
		wantNeeded  bool
		wantClamped bool
	}{
		{
			name:       "limiting needed - typical podcast",
			measuredI:  -24.9,
			measuredTP: -5.0,
			targetI:    -16.0,
			targetTP:   -2.0,
			// gain = -16.0 - (-24.9) = 8.9 dB
			// projected TP = -5.0 + 8.9 = 3.9 dBTP (exceeds -2.0)
			// ceiling = -2.0 - 8.9 = -10.9 dBTP (derived: targetTP - gainRequired)
			wantCeiling: -10.9,
			wantNeeded:  true,
			wantClamped: false,
		},
		{
			name:       "limiting needed - loud peaks",
			measuredI:  -20.0,
			measuredTP: -3.0,
			targetI:    -16.0,
			targetTP:   -2.0,
			// gain = -16.0 - (-20.0) = 4.0 dB
			// projected TP = -3.0 + 4.0 = 1.0 dBTP (exceeds -2.0)
			// ceiling = -2.0 - 4.0 = -6.0 dBTP (derived: targetTP - gainRequired)
			wantCeiling: -6.0,
			wantNeeded:  true,
			wantClamped: false,
		},
		{
			name:       "no limiting needed - quiet peaks",
			measuredI:  -20.0,
			measuredTP: -10.0,
			targetI:    -16.0,
			targetTP:   -2.0,
			// gain = -16.0 - (-20.0) = 4.0 dB
			// projected TP = -10.0 + 4.0 = -6.0 dBTP (under -2.0)
			wantCeiling: 0,
			wantNeeded:  false,
			wantClamped: false,
		},
		{
			name:       "no limiting needed - needs attenuation",
			measuredI:  -12.0,
			measuredTP: -1.0,
			targetI:    -16.0,
			targetTP:   -2.0,
			// gain = -16.0 - (-12.0) = -4.0 dB (attenuation)
			// projected TP = -1.0 + (-4.0) = -5.0 dBTP (under -2.0)
			wantCeiling: 0,
			wantNeeded:  false,
			wantClamped: false,
		},
		{
			name:       "exactly at boundary - no limiting",
			measuredI:  -20.0,
			measuredTP: -6.0,
			targetI:    -16.0,
			targetTP:   -2.0,
			// gain = -16.0 - (-20.0) = 4.0 dB
			// projected TP = -6.0 + 4.0 = -2.0 dBTP (exactly at target)
			wantCeiling: 0,
			wantNeeded:  false,
			wantClamped: false,
		},
		{
			name:       "very quiet audio - clamped to minimum",
			measuredI:  -43.0,
			measuredTP: -20.0,
			targetI:    -16.0,
			targetTP:   -2.0,
			// gain = -16.0 - (-43.0) = 27.0 dB
			// projected TP = -20.0 + 27.0 = 7.0 dBTP (exceeds -2.0)
			// derived ceiling = -2.0 - 27.0 = -29.0 dBTP
			// but -29.0 < -24.0, so clamped to -24.0 dBTP
			wantCeiling: minCeiling,
			wantNeeded:  true,
			wantClamped: true,
		},
		{
			name:       "just under minimum - clamped",
			measuredI:  -40.0,
			measuredTP: -15.0,
			targetI:    -16.0,
			targetTP:   -2.0,
			// gain = -16.0 - (-40.0) = 24.0 dB
			// projected TP = -15.0 + 24.0 = 9.0 dBTP (exceeds -2.0)
			// derived ceiling = -2.0 - 24.0 = -26.0 dBTP
			// -26.0 < -24.0, so clamped to -24.0 dBTP
			wantCeiling: minCeiling,
			wantNeeded:  true,
			wantClamped: true,
		},
		{
			name:       "just above minimum - not clamped",
			measuredI:  -33.5,
			measuredTP: -15.0,
			targetI:    -16.0,
			targetTP:   -2.0,
			// gain = -16.0 - (-33.5) = 17.5 dB
			// projected TP = -15.0 + 17.5 = 2.5 dBTP (exceeds -2.0)
			// ceiling = -2.0 - 17.5 = -19.5 dBTP (above -24.0)
			wantCeiling: -19.5,
			wantNeeded:  true,
			wantClamped: false,
		},
		{
			name:       "Anna exact values - clamped with verifiable deficit",
			measuredI:  -43.2,
			measuredTP: -18.6,
			targetI:    -16.0,
			targetTP:   -2.0,
			// gain = -16.0 - (-43.2) = 27.2 dB
			// projected TP = -18.6 + 27.2 = 8.6 dBTP (exceeds -2.0)
			// idealCeiling = -2.0 - 27.2 = -29.2 dBTP
			// -29.2 < -24.0, so clamped to -24.0 dBTP
			// deficit = minLimiterCeilingDB - idealCeiling = -24.0 - (-29.2) = 5.2 dB
			wantCeiling: minCeiling,
			wantNeeded:  true,
			wantClamped: true,
		},
		{
			name:       "exact clamping boundary - ceiling equals minimum exactly",
			measuredI:  -36.6,
			measuredTP: -15.0,
			targetI:    -16.0,
			targetTP:   -2.0,
			// gain = -16.0 - (-36.6) = 20.6 dB
			// projected TP = -15.0 + 20.6 = 5.6 dBTP (exceeds -2.0)
			// ceiling = -2.0 - 20.6 = -22.6 dBTP (above minLimiterCeilingDB)
			// Not clamped: -22.6 > -24.0.
			wantCeiling: -22.6,
			wantNeeded:  true,
			wantClamped: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ceiling, needed, clamped := refLimiterCeiling(
				tt.measuredI, tt.measuredTP, tt.targetI, tt.targetTP)

			if needed != tt.wantNeeded {
				t.Errorf("needed = %v, want %v", needed, tt.wantNeeded)
			}
			if clamped != tt.wantClamped {
				t.Errorf("clamped = %v, want %v", clamped, tt.wantClamped)
			}
			if needed && math.Abs(ceiling-tt.wantCeiling) > 0.01 {
				t.Errorf("ceiling = %.2f dBTP, want %.2f dBTP", ceiling, tt.wantCeiling)
			}

			// Verify deficit arithmetic independently for clamped cases.
			// deficit = minLimiterCeilingDB - (targetTP - gainRequired)
			if clamped {
				gainRequired := tt.targetI - tt.measuredI
				idealCeiling := tt.targetTP - gainRequired
				deficit := minLimiterCeilingDB - idealCeiling
				if deficit <= 0 {
					t.Errorf("deficit should be positive when clamped, got %.2f", deficit)
				}
				// Verify the ideal ceiling is below the minimum (confirms clamping)
				if idealCeiling >= minLimiterCeilingDB {
					t.Errorf("idealCeiling = %.2f should be below minLimiterCeilingDB (%.2f) when clamped",
						idealCeiling, minLimiterCeilingDB)
				}
			}
		})
	}
}

// TestDerivedCeilingFormula pins the derived ceiling to its closed form:
// ceiling = targetTP - gainRequired
// = filtered_I + (targetTP - targetI), the crest budget B above
// the pre-limiter loudness.
func TestDerivedCeilingFormula(t *testing.T) {
	const targetI, targetTP = -16.0, -2.0
	crestBudget := targetTP - targetI // B = 14.0 dB

	cases := []struct {
		name      string
		filteredI float64
		// filteredTP chosen high enough that limiting is needed (projected TP > targetTP)
		filteredTP float64
	}{
		{name: "LMP-72-martin-like high crest", filteredI: -31.4, filteredTP: -11.3},
		{name: "moderate crest", filteredI: -24.9, filteredTP: -5.0},
		{name: "loud peaks", filteredI: -20.0, filteredTP: -3.0},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ceiling, needed, clamped := refLimiterCeiling(c.filteredI, c.filteredTP, targetI, targetTP)
			if !needed {
				t.Fatalf("expected limiting to be needed for filteredI=%.1f filteredTP=%.1f", c.filteredI, c.filteredTP)
			}
			if clamped {
				t.Skipf("ceiling clamped to alimiter floor; closed form not directly observable")
			}
			// Closed form 1: ceiling = filtered_I + B
			wantFromBudget := c.filteredI + crestBudget
			// Closed form 2: ceiling = targetTP - gainRequired
			gainRequired := targetI - c.filteredI
			wantFromGain := targetTP - gainRequired

			if math.Abs(wantFromBudget-wantFromGain) > 0.001 {
				t.Fatalf("closed forms disagree: filtered_I+B=%.3f, targetTP-gainRequired=%.3f", wantFromBudget, wantFromGain)
			}
			if math.Abs(ceiling-wantFromBudget) > 0.01 {
				t.Errorf("ceiling = %.2f dBTP, want %.2f dBTP (filtered_I + B)", ceiling, wantFromBudget)
			}
		})
	}
}

// TestBindingGainCapOnHighCrestInput proves the gain cap binds on a high-crest
// post-limiter signal: when the requested target would push the true peak above
// targetTP, calculateLinearModeTarget lowers the effective target so the realised
// scalar gain holds final TP <= targetTP (minus the 0.1 dB epsilon). It mirrors the
// high-crest failure: post-limiter measured_I far below the pre-limiter plan, so
// the requested -16.0 would overshoot.
func TestBindingGainCapOnHighCrestInput(t *testing.T) {
	const desiredI, targetTP = -16.0, -2.0
	const epsilon = 0.1

	// Post-limiter measurements after the alimiter has shaped a 24.8 dB-crest stem.
	// measured_I sits well below the pre-limiter filtered_I the ceiling planned from,
	// so the requested target would overshoot the true peak.
	measuredI := -19.0
	measuredTP := -3.0 // post-limiter crest = 16.0 dB > B (14.0), so the cap must bind

	effectiveI, offset, linearPossible := calculateLinearModeTarget(measuredI, measuredTP, desiredI, targetTP)

	if linearPossible {
		t.Fatalf("expected the cap to bind (linearPossible=false) on a high-crest input; got effectiveI=%.2f", effectiveI)
	}

	// The cap pins the effective target to measured_I + (targetTP - measured_TP) - epsilon.
	wantEffectiveI := measuredI + (targetTP - measuredTP) - epsilon
	if math.Abs(effectiveI-wantEffectiveI) > 0.01 {
		t.Errorf("effectiveI = %.2f, want %.2f (capped below desired %.1f)", effectiveI, wantEffectiveI, desiredI)
	}
	if effectiveI >= desiredI {
		t.Errorf("effectiveI = %.2f should be strictly below desired %.1f when the cap binds", effectiveI, desiredI)
	}

	// The realised scalar gain is offset = effectiveI - measured_I. Applying it to
	// the oversampled measured_TP must land final TP at or under targetTP.
	predictedFinalTP := measuredTP + offset
	if predictedFinalTP > targetTP+0.001 {
		t.Errorf("predicted final TP = %.2f dBTP exceeds target %.1f; cap did not bind", predictedFinalTP, targetTP)
	}
	if math.Abs(offset-(effectiveI-measuredI)) > 0.001 {
		t.Errorf("offset = %.3f, want effectiveI - measured_I = %.3f", offset, effectiveI-measuredI)
	}
}

func TestBuildLoudnormFilterSpec_PreGain(t *testing.T) {
	tests := []struct {
		name             string
		inputI           float64
		inputTP          float64
		inputLRA         float64
		inputThresh      float64
		targetOffset     float64
		wantVolumeFilter bool    // (a)/(b): volume filter present or absent
		wantDeficit      float64 // (c): expected deficit in dB (0 when no pre-gain)
		wantClamped      bool
	}{
		{
			name:         "clamped - very quiet audio (Anna-like)",
			inputI:       -43.2,
			inputTP:      -18.6,
			inputLRA:     8.0,
			inputThresh:  -53.0,
			targetOffset: -2.5,
			// gain = -16.0 - (-43.2) = 27.2
			// idealCeiling = -1.0 - 27.2 = -28.2
			// deficit = -24.0 - (-28.2) = 4.2
			wantVolumeFilter: true,
			wantDeficit:      4.2,
			wantClamped:      true,
		},
		{
			name:         "not clamped - typical podcast (Marius-like)",
			inputI:       -24.9,
			inputTP:      -5.0,
			inputLRA:     6.0,
			inputThresh:  -35.0,
			targetOffset: -0.5,
			// gain = -16.0 - (-24.9) = 8.9
			// idealCeiling = -1.0 - 8.9 = -9.9 (above -24.0)
			wantVolumeFilter: false,
			wantDeficit:      0.0,
			wantClamped:      false,
		},
		{
			name:         "clamped - moderate deficit",
			inputI:       -39.5,
			inputTP:      -15.0,
			inputLRA:     7.0,
			inputThresh:  -48.0,
			targetOffset: -1.0,
			// gain = -16.0 - (-39.5) = 23.5
			// idealCeiling = -1.0 - 23.5 = -24.5
			// deficit = -24.0 - (-24.5) = 0.5
			wantVolumeFilter: true,
			wantDeficit:      0.5,
			wantClamped:      true,
		},
		{
			name:         "no limiter needed - quiet peaks",
			inputI:       -20.0,
			inputTP:      -10.0,
			inputLRA:     5.0,
			inputThresh:  -30.0,
			targetOffset: 0.0,
			// gain = -16.0 - (-20.0) = 4.0
			// projectedTP = -10.0 + 4.0 = -6.0 (under -2.0, no limiter)
			wantVolumeFilter: false,
			wantDeficit:      0.0,
			wantClamped:      false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := defaultNormalisationTestConfig()
			measurement := &LoudnormMeasurement{
				InputI:      tt.inputI,
				InputTP:     tt.inputTP,
				InputLRA:    tt.inputLRA,
				InputThresh: tt.inputThresh,
			}

			// Pre-compute values (the caller's responsibility)
			ceiling, needsLimiting, clamped := refLimiterCeiling(
				tt.inputI, tt.inputTP, config.Loudnorm.TargetI, config.Loudnorm.TargetTP,
			)
			preGainDB, reDerivedCeiling := refPreGain(
				tt.inputI, config.Loudnorm.TargetI, config.Loudnorm.TargetTP,
			)
			if clamped {
				ceiling = reDerivedCeiling
			}

			filterSpec := buildLoudnormFilterSpec(config, measurement, tt.targetOffset, limiterPlan{preGainDB: preGainDB, ceilingDB: ceiling, needed: needsLimiting}, 48000, "")

			// (a)/(b): Check volume filter presence
			hasVolume := strings.Contains(filterSpec, "volume=")
			if hasVolume != tt.wantVolumeFilter {
				t.Errorf("volume filter present = %v, want %v\nfilterSpec: %s", hasVolume, tt.wantVolumeFilter, filterSpec)
			}

			// Check clamped value from pre-computation
			if clamped != tt.wantClamped {
				t.Errorf("clamped = %v, want %v", clamped, tt.wantClamped)
			}

			// (c): Check deficit value from pre-computation
			if math.Abs(preGainDB-tt.wantDeficit) > 0.01 {
				t.Errorf("preGainDB = %.2f, want %.2f", preGainDB, tt.wantDeficit)
			}

			// (new): Verify measurement.InputI and measurement.InputTP are passed
			// directly to loudnorm as measured_I and measured_TP (no adjustment)
			wantDirectI := fmt.Sprintf("measured_I=%.2f", tt.inputI)
			if !strings.Contains(filterSpec, wantDirectI) {
				t.Errorf("loudnorm should pass measurement.InputI directly as measured_I=%q\nfilterSpec: %s", wantDirectI, filterSpec)
			}
			wantDirectTP := fmt.Sprintf("measured_TP=%.2f", tt.inputTP)
			if !strings.Contains(filterSpec, wantDirectTP) {
				t.Errorf("loudnorm should pass measurement.InputTP directly as measured_TP=%q\nfilterSpec: %s", wantDirectTP, filterSpec)
			}

			if tt.wantVolumeFilter {
				// (c): Verify deficit value in the filter string
				wantVolumeStr := fmt.Sprintf("volume=%.1fdB", tt.wantDeficit)
				if !strings.Contains(filterSpec, wantVolumeStr) {
					t.Errorf("filter spec missing %q\nfilterSpec: %s", wantVolumeStr, filterSpec)
				}

				// (d): Re-derived ceiling used for alimiter
				reDerivedLinear := math.Pow(10, reDerivedCeiling/20.0)
				wantLimit := fmt.Sprintf("limit=%.6f", reDerivedLinear)
				if !strings.Contains(filterSpec, wantLimit) {
					t.Errorf("alimiter should use re-derived ceiling (limit=%.6f), not found\nfilterSpec: %s", reDerivedLinear, filterSpec)
				}

				// Verify volume filter appears before alimiter in the chain
				volumeIdx := strings.Index(filterSpec, "volume=")
				alimiterIdx := strings.Index(filterSpec, "alimiter=")
				if alimiterIdx == -1 {
					t.Error("alimiter filter missing from spec when clamped")
				} else if volumeIdx > alimiterIdx {
					t.Error("volume filter must appear before alimiter")
				}
			} else {
				// The brickwall alimiter (attack=1) is always appended in Pass 4, so
				// presence of "alimiter=" no longer signals a pre-limiter. Discriminate
				// the pre-limiter levelling limiter specifically by its attack=5 signature
				// (buildPreLimiterPrefix), so this measures "was a pre-limiter added".
				hasLimiter := strings.Contains(filterSpec, "attack=5")
				if hasLimiter != needsLimiting {
					t.Errorf("pre-limiter present = %v, want %v\nfilterSpec: %s", hasLimiter, needsLimiting, filterSpec)
				}
			}
		})
	}
}

func TestBuildLoudnormFilterSpec_DoesNotMutateConfig(t *testing.T) {
	config := defaultNormalisationTestConfig()
	config.Resample.Enabled = false
	config.Resample.SampleRate = 48000
	config.Resample.Format = "s32"
	config.Resample.FrameSize = 2048

	measurement := &LoudnormMeasurement{
		InputI:      -24.0,
		InputTP:     -5.0,
		InputLRA:    6.0,
		InputThresh: -34.0,
	}
	const offset = -0.5

	filterSpec := buildLoudnormFilterSpec(config, measurement, offset, limiterPlan{ceilingDB: -1.0}, 48000, "")

	if config.Resample.Enabled {
		t.Error("buildLoudnormFilterSpec mutated config.Resample.Enabled")
	}

	want := "aformat=sample_rates=48000:channel_layouts=mono:sample_fmts=s32,asetnsamples=n=2048"
	if !strings.Contains(filterSpec, want) {
		t.Errorf("buildLoudnormFilterSpec() missing required output format %q\nfilterSpec: %s", want, filterSpec)
	}
}

func TestBuildLoudnormFilterSpec_Adeclick(t *testing.T) {
	measurement := &LoudnormMeasurement{
		InputI:      -24.0,
		InputTP:     -5.0,
		InputLRA:    6.0,
		InputThresh: -34.0,
	}
	const offset = -0.5

	t.Run("uses Pass 4 adeclick helper", func(t *testing.T) {
		config := defaultNormalisationTestConfig()

		filterSpec := buildLoudnormFilterSpec(config, measurement, offset, limiterPlan{ceilingDB: -1.0}, 48000, "")

		const want = "adeclick=t=1.7:w=55:o=50:m=s"
		if !strings.Contains(filterSpec, want) {
			t.Errorf("buildLoudnormFilterSpec() missing %q\nfilterSpec: %s", want, filterSpec)
		}
	})

	t.Run("omits disabled adeclick", func(t *testing.T) {
		config := defaultNormalisationTestConfig()
		config.Adeclick.Enabled = false

		filterSpec := buildLoudnormFilterSpec(config, measurement, offset, limiterPlan{ceilingDB: -1.0}, 48000, "")

		if strings.Contains(filterSpec, "adeclick=") {
			t.Errorf("buildLoudnormFilterSpec() emitted disabled adeclick\nfilterSpec: %s", filterSpec)
		}
	})
}

func TestBuildLoudnormFilterSpecSourceRateResample(t *testing.T) {
	measurement := &LoudnormMeasurement{
		InputI:      -24.0,
		InputTP:     -5.0,
		InputLRA:    6.0,
		InputThresh: -34.0,
	}
	const offset = -0.5

	// Pins source-rate derivation against a NON-48000 rate so a future refactor
	// that hardcodes 48000 (instead of deriving from metadata) or drops the
	// param is caught. The resample must sit after loudnorm and immediately
	// before adeclick.
	t.Run("derives resample rate and orders it between loudnorm and adeclick", func(t *testing.T) {
		config := defaultNormalisationTestConfig()

		filterSpec := buildLoudnormFilterSpec(config, measurement, offset, limiterPlan{ceilingDB: -1.0}, 96000, "")

		const wantResample = "aresample=96000"
		if !strings.Contains(filterSpec, wantResample) {
			t.Fatalf("buildLoudnormFilterSpec() missing %q (hardcoded 48000?)\nfilterSpec: %s", wantResample, filterSpec)
		}
		if strings.Contains(filterSpec, "aresample=48000") {
			t.Fatalf("buildLoudnormFilterSpec() emitted hardcoded aresample=48000 for 96000 source rate\nfilterSpec: %s", filterSpec)
		}

		loudnormAt := strings.Index(filterSpec, "loudnorm=")
		resampleAt := strings.Index(filterSpec, wantResample)
		adeclickAt := strings.Index(filterSpec, "adeclick=")
		if loudnormAt < 0 || resampleAt < 0 || adeclickAt < 0 {
			t.Fatalf("missing a required stage (loudnorm=%d aresample=%d adeclick=%d)\nfilterSpec: %s", loudnormAt, resampleAt, adeclickAt, filterSpec)
		}
		if loudnormAt >= resampleAt || resampleAt >= adeclickAt {
			t.Fatalf("stage order = loudnorm@%d, aresample@%d, adeclick@%d, want loudnorm < aresample < adeclick\nfilterSpec: %s", loudnormAt, resampleAt, adeclickAt, filterSpec)
		}
	})

	// Pins the sourceSampleRate <= 0 guard: no resample stage emitted, adeclick
	// still present.
	t.Run("omits resample when source rate is zero", func(t *testing.T) {
		config := defaultNormalisationTestConfig()

		filterSpec := buildLoudnormFilterSpec(config, measurement, offset, limiterPlan{ceilingDB: -1.0}, 0, "")

		if strings.Contains(filterSpec, "aresample=") {
			t.Fatalf("buildLoudnormFilterSpec() emitted aresample for zero source rate\nfilterSpec: %s", filterSpec)
		}
		if !strings.Contains(filterSpec, "adeclick=") {
			t.Fatalf("buildLoudnormFilterSpec() dropped adeclick when source rate is zero\nfilterSpec: %s", filterSpec)
		}
	})
}

func TestBuildLoudnormFilterSpecIgnoresNonNormalisationFields(t *testing.T) {
	measurement := &LoudnormMeasurement{
		InputI:      -24.0,
		InputTP:     -5.0,
		InputLRA:    6.0,
		InputThresh: -34.0,
	}
	const offset = -0.5

	base := defaultNormalisationTestConfig()
	assertNoStaleEffectiveConfigFields(t)
	controlSpec := buildLoudnormFilterSpec(base, measurement, offset, limiterPlan{ceilingDB: -1.0}, 48000, "")

	withUnrelatedFilterFields := *base
	withUnrelatedFilterFields.FilterOrder = []FilterID{FilterAnalysis}
	withUnrelatedFilterFields.BandlimitLowPass.Frequency = 12000
	withUnrelatedFilterFields.SpeechGate.Ratio = 4.0
	withUnrelatedFilterFields.LevellingCompressor.Threshold = -30.0

	gotSpec := buildLoudnormFilterSpec(&withUnrelatedFilterFields, measurement, offset, limiterPlan{ceilingDB: -1.0}, 48000, "")
	if gotSpec != controlSpec {
		t.Fatalf("buildLoudnormFilterSpec() changed when unrelated filter fields changed\ncontrol: %s\ngot:     %s", controlSpec, gotSpec)
	}
}

func TestPreGainCeilingRederivation(t *testing.T) {
	// Validates the mathematical invariant: applying the deficit as pre-gain
	// converts a clamped scenario into a non-clamped scenario, with the
	// re-derived ceiling landing at or near minLimiterCeilingDB.

	tests := []struct {
		name       string
		measuredI  float64
		measuredTP float64
		targetI    float64
		targetTP   float64
	}{
		{
			name:       "Anna-like - very quiet, large deficit",
			measuredI:  -43.2,
			measuredTP: -18.6,
			targetI:    -16.0,
			targetTP:   -2.0,
		},
		{
			name:       "moderate deficit - just below clamping",
			measuredI:  -39.0,
			measuredTP: -15.0,
			targetI:    -16.0,
			targetTP:   -2.0,
		},
		{
			name:       "extreme quiet - large gain required",
			measuredI:  -50.0,
			measuredTP: -25.0,
			targetI:    -16.0,
			targetTP:   -2.0,
		},
		{
			name:       "different target TP",
			measuredI:  -40.0,
			measuredTP: -16.0,
			targetI:    -16.0,
			targetTP:   -1.5,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Step 1: original values should be clamped
			origCeiling, origNeeded, origClamped := refLimiterCeiling(
				tt.measuredI, tt.measuredTP, tt.targetI, tt.targetTP)

			if !origNeeded {
				t.Fatal("expected limiter to be needed for original values")
			}
			if !origClamped {
				t.Fatal("expected original ceiling to be clamped")
			}
			if math.Abs(origCeiling-minLimiterCeilingDB) > 0.01 {
				t.Fatalf("clamped ceiling = %.2f, want %.2f", origCeiling, minLimiterCeilingDB)
			}

			// Step 2: calculate deficit
			gainRequired := tt.targetI - tt.measuredI
			idealCeiling := tt.targetTP - gainRequired
			deficit := minLimiterCeilingDB - idealCeiling

			if deficit <= 0 {
				t.Fatalf("deficit should be positive for clamped scenario, got %.2f", deficit)
			}

			// Step 3: apply deficit as pre-gain and re-derive ceiling
			postGainI := tt.measuredI + deficit
			postGainTP := tt.measuredTP + deficit

			newCeiling, newNeeded, newClamped := refLimiterCeiling(
				postGainI, postGainTP, tt.targetI, tt.targetTP)

			if !newNeeded {
				t.Error("expected limiter to still be needed after pre-gain")
			}
			if newClamped {
				t.Error("expected re-derived ceiling to NOT be clamped after pre-gain")
			}

			// Step 4: re-derived ceiling should land at minLimiterCeilingDB
			if math.Abs(newCeiling-minLimiterCeilingDB) > 0.01 {
				t.Errorf("re-derived ceiling = %.2f dBTP, want %.2f dBTP (minLimiterCeilingDB)",
					newCeiling, minLimiterCeilingDB)
			}
		})
	}
}

func TestClampedTargetPropagation_Arithmetic(t *testing.T) {
	// Verifies the arithmetic chain that ApplyNormalisation uses when the
	// ceiling is clamped: deriveLimiterAndPreGain -> deficit -> post-gain I ->
	// calculateLinearModeTarget -> buildLoudnormFilterSpec. Each function is
	// called with the same inputs ApplyNormalisation would derive, confirming
	// the full -16.0 LUFS target is preserved.
	//
	// This does not exercise ApplyNormalisation itself (which requires audio
	// files and the full FFmpeg pipeline); it validates the pure-function chain.

	tests := []struct {
		name           string
		measuredI      float64
		measuredTP     float64
		targetI        float64
		targetTP       float64
		wantEffectiveI float64
		wantLinear     bool
	}{
		{
			name:       "Anna - very quiet, clamped ceiling caps target just below -16.0",
			measuredI:  -43.4,
			measuredTP: -19.2,
			targetI:    -16.0,
			targetTP:   -2.0,
			// gain 27.4, idealCeiling = -2 - 27.4 = -29.4, deficit = -24 - (-29.4) = 5.4,
			// postGainI = -43.4 + 5.4 = -38.0, re-derived ceiling = -24.0,
			// maxLinear = -2 - (-24) + (-38.0) - 0.1 = -16.1; -16.0 > -16.1, so the cap binds at -16.1
			wantEffectiveI: -16.1,
			wantLinear:     false,
		},
		{
			name:       "Anna-like with different measurements",
			measuredI:  -43.2,
			measuredTP: -18.6,
			targetI:    -16.0,
			targetTP:   -2.0,
			// gain 27.2, idealCeiling = -2 - 27.2 = -29.2, deficit = -24 - (-29.2) = 5.2,
			// postGainI = -43.2 + 5.2 = -38.0, re-derived ceiling = -24.0,
			// maxLinear = -2 - (-24) + (-38.0) - 0.1 = -16.1; -16.0 > -16.1, so the cap binds at -16.1
			wantEffectiveI: -16.1,
			wantLinear:     false,
		},
		{
			name:       "extreme quiet - large gain, clamped ceiling caps target just below -16.0",
			measuredI:  -55.0,
			measuredTP: -30.0,
			targetI:    -16.0,
			targetTP:   -2.0,
			// gain = 39.0, idealCeiling = -2 - 39.0 = -41.0, deficit = -24 - (-41.0) = 17.0
			// postGainI = -55.0 + 17.0 = -38.0, re-derived ceiling = -24.0
			// maxLinear = -2.0 - (-24.0) + (-38.0) - 0.1 = -16.1
			// -16.0 > -16.1, so the cap binds at -16.1
			wantEffectiveI: -16.1,
			wantLinear:     false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Step 1: limiter ceiling decision (same as ApplyNormalisation)
			_, limiterNeeded, limiterClamped := refLimiterCeiling(
				tt.measuredI, tt.measuredTP, tt.targetI, tt.targetTP)

			if !limiterNeeded {
				t.Fatal("expected limiter to be needed")
			}
			if !limiterClamped {
				t.Fatal("expected ceiling to be clamped")
			}

			// Step 2: replicate the effectiveTP and effectiveMeasuredI logic
			gainRequired := tt.targetI - tt.measuredI
			idealCeiling := tt.targetTP - gainRequired
			deficit := minLimiterCeilingDB - idealCeiling
			postGainI := tt.measuredI + deficit
			newGainRequired := tt.targetI - postGainI
			reDerivedCeiling := tt.targetTP - newGainRequired
			effectiveTP := reDerivedCeiling
			effectiveMeasuredI := postGainI

			// Step 3: calculateLinearModeTarget with post-gain I
			effectiveTargetI, _, linearPossible := calculateLinearModeTarget(
				effectiveMeasuredI, effectiveTP, tt.targetI, tt.targetTP)

			if math.Abs(effectiveTargetI-tt.wantEffectiveI) > 0.01 {
				t.Errorf("effectiveTargetI = %.2f, want %.2f", effectiveTargetI, tt.wantEffectiveI)
			}
			if linearPossible != tt.wantLinear {
				t.Errorf("linearPossible = %v, want %v", linearPossible, tt.wantLinear)
			}

			// Step 4: verify buildLoudnormFilterSpec receives the capped target.
			// The limiter prefix is planned from the REQUESTED target I (production
			// planLimiterForLoudnorm uses loudnorm.TargetI, not the capped value);
			// only the loudnorm I= takes the capped effectiveTargetI.
			config := defaultNormalisationTestConfig()
			config.Loudnorm.TargetI = effectiveTargetI
			measurement := &LoudnormMeasurement{
				InputI:      tt.measuredI,
				InputTP:     tt.measuredTP,
				InputLRA:    8.0,
				InputThresh: tt.measuredI - 10.0,
			}

			// Pre-compute values (the caller's responsibility)
			bCeiling, bNeeded, bClamped := refLimiterCeiling(
				tt.measuredI, tt.measuredTP, tt.targetI, tt.targetTP,
			)
			preGainDB, bReDerived := refPreGain(
				tt.measuredI, tt.targetI, tt.targetTP,
			)
			if bClamped {
				bCeiling = bReDerived
			}

			filterSpec := buildLoudnormFilterSpec(config, measurement, -2.5, limiterPlan{preGainDB: preGainDB, ceilingDB: bCeiling, needed: bNeeded}, 48000, "")
			if !bClamped {
				t.Error("expected pre-computation to report clamped")
			}
			if math.Abs(preGainDB-deficit) > 0.01 {
				t.Errorf("preGainDB = %.2f, want deficit = %.2f", preGainDB, deficit)
			}

			// Verify the filter spec contains the expected loudnorm parameters
			if !strings.Contains(filterSpec, "loudnorm=") {
				t.Error("filter spec missing loudnorm filter")
			}
		})
	}
}

func TestCalculatePreGain(t *testing.T) {
	tests := []struct {
		name              string
		measuredI         float64
		targetI           float64
		targetTP          float64
		wantPreGainDB     float64
		wantReDerivedCeil float64
	}{
		{
			name:      "clamped - returns positive deficit and valid re-derived ceiling",
			measuredI: -43.2,
			targetI:   -16.0,
			targetTP:  -2.0,
			// gainRequired = -16.0 - (-43.2) = 27.2
			// idealCeiling = -2.0 - 27.2 = -29.2
			// deficit = -24.0 - (-29.2) = 5.2
			// postGainI = -43.2 + 5.2 = -38.0
			// newGainRequired = -16.0 - (-38.0) = 22.0
			// reDerivedCeiling = -2.0 - 22.0 = -24.0
			wantPreGainDB:     5.2,
			wantReDerivedCeil: -24.0,
		},
		{
			name:      "not clamped - returns zeros",
			measuredI: -24.9,
			targetI:   -16.0,
			targetTP:  -2.0,
			// gainRequired = 8.9
			// idealCeiling = -2.0 - 8.9 = -10.9 (above -24.0)
			wantPreGainDB:     0.0,
			wantReDerivedCeil: 0.0,
		},
		{
			name:      "boundary - ideal ceiling equals minLimiterCeilingDB exactly",
			measuredI: -38.0,
			targetI:   -16.0,
			targetTP:  -2.0,
			// gainRequired = 22.0
			// idealCeiling = -2.0 - 22.0 = -24.0 (exactly minLimiterCeilingDB)
			wantPreGainDB:     0.0,
			wantReDerivedCeil: 0.0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			preGainDB, reDerivedCeiling := refPreGain(tt.measuredI, tt.targetI, tt.targetTP)

			if math.Abs(preGainDB-tt.wantPreGainDB) > 0.01 {
				t.Errorf("preGainDB = %.2f, want %.2f", preGainDB, tt.wantPreGainDB)
			}
			if math.Abs(reDerivedCeiling-tt.wantReDerivedCeil) > 0.01 {
				t.Errorf("reDerivedCeiling = %.2f, want %.2f", reDerivedCeiling, tt.wantReDerivedCeil)
			}
		})
	}
}

func TestBuildPreLimiterPrefix(t *testing.T) {
	tests := []struct {
		name          string
		preGainDB     float64
		ceiling       float64
		needsLimiting bool
		wantEmpty     bool
		wantVolume    bool
		wantAlimiter  bool
	}{
		{
			name:          "clamped - volume and alimiter",
			preGainDB:     6.7,
			ceiling:       -24.0,
			needsLimiting: true,
			wantEmpty:     false,
			wantVolume:    true,
			wantAlimiter:  true,
		},
		{
			name:          "needed but not clamped - alimiter only",
			preGainDB:     0.0,
			ceiling:       -12.4,
			needsLimiting: true,
			wantEmpty:     false,
			wantVolume:    false,
			wantAlimiter:  true,
		},
		{
			name:          "not needed - empty string",
			preGainDB:     0.0,
			ceiling:       0.0,
			needsLimiting: false,
			wantEmpty:     true,
			wantVolume:    false,
			wantAlimiter:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := buildPreLimiterPrefix(tt.preGainDB, tt.ceiling, tt.needsLimiting)

			if tt.wantEmpty {
				if result != "" {
					t.Errorf("expected empty string, got %q", result)
				}
				return
			}

			hasVolume := strings.Contains(result, "volume=")
			if hasVolume != tt.wantVolume {
				t.Errorf("volume present = %v, want %v\nresult: %s", hasVolume, tt.wantVolume, result)
			}

			hasAlimiter := strings.Contains(result, "alimiter=")
			if hasAlimiter != tt.wantAlimiter {
				t.Errorf("alimiter present = %v, want %v\nresult: %s", hasAlimiter, tt.wantAlimiter, result)
			}

			// (d): volume appears before alimiter when both present
			if hasVolume && hasAlimiter {
				volumeIdx := strings.Index(result, "volume=")
				alimiterIdx := strings.Index(result, "alimiter=")
				if volumeIdx > alimiterIdx {
					t.Error("volume must appear before alimiter")
				}
			}

			// Verify correct volume value when present
			if tt.wantVolume {
				wantVolumeStr := fmt.Sprintf("volume=%.1fdB", tt.preGainDB)
				if !strings.Contains(result, wantVolumeStr) {
					t.Errorf("expected %q in result %q", wantVolumeStr, result)
				}
			}

			// Verify correct ceiling in alimiter when present
			if tt.wantAlimiter {
				limiterLinear := math.Pow(10, tt.ceiling/20.0)
				wantLimit := fmt.Sprintf("limit=%.6f", limiterLinear)
				if !strings.Contains(result, wantLimit) {
					t.Errorf("expected %q in result %q", wantLimit, result)
				}
			}
		})
	}
}

func TestLoudnormPrefixAndFilterSpecParityRepresentativeCases(t *testing.T) {
	tests := []struct {
		name           string
		outputI        float64
		outputTP       float64
		measurement    LoudnormMeasurement
		offset         float64
		wantPass3      string
		wantPass4      string
		wantPass4Start string
	}{
		{
			name:     "non-limited",
			outputI:  -20.0,
			outputTP: -10.0,
			measurement: LoudnormMeasurement{
				InputI:      -20.0,
				InputTP:     -10.0,
				InputLRA:    5.0,
				InputThresh: -30.0,
			},
			offset:         0.0,
			wantPass3:      "",
			wantPass4Start: "loudnorm=",
			wantPass4:      "loudnorm=I=-16.00:TP=-5.70:LRA=20.0:measured_I=-20.00:measured_TP=-10.00:measured_LRA=5.00:measured_thresh=-30.00:offset=0.00:dual_mono=true:linear=true:print_format=json,aresample=48000,adeclick=t=1.7:w=55:o=50:m=s,alimiter=limit=0.803526:attack=1:release=50:level_in=1:level_out=1:level=0:latency=1:asc=1:asc_level=0.8,astats=metadata=1:measure_perchannel=all,aspectralstats=win_size=2048:win_func=hann:measure=all,ebur128=metadata=1:peak=sample+true:dualmono=true,aformat=sample_rates=44100:channel_layouts=mono:sample_fmts=s16,asetnsamples=n=4096", // #nosec G101 -- FFmpeg filter fixture, not a credential.
		},
		{
			name:     "limited",
			outputI:  -24.9,
			outputTP: -5.0,
			measurement: LoudnormMeasurement{
				InputI:      -24.9,
				InputTP:     -5.0,
				InputLRA:    6.0,
				InputThresh: -35.0,
			},
			offset:         -0.5,
			wantPass3:      "alimiter=limit=0.319890:attack=5:release=100:level_in=1:level_out=1:level=0:latency=1:asc=1:asc_level=0.8",
			wantPass4Start: "alimiter=limit=0.319890:attack=5:release=100:level_in=1:level_out=1:level=0:latency=1:asc=1:asc_level=0.8,loudnorm=",
			wantPass4:      "alimiter=limit=0.319890:attack=5:release=100:level_in=1:level_out=1:level=0:latency=1:asc=1:asc_level=0.8,loudnorm=I=-16.00:TP=0.00:LRA=20.0:measured_I=-24.90:measured_TP=-5.00:measured_LRA=6.00:measured_thresh=-35.00:offset=-0.50:dual_mono=true:linear=true:print_format=json,aresample=48000,adeclick=t=1.7:w=55:o=50:m=s,alimiter=limit=0.803526:attack=1:release=50:level_in=1:level_out=1:level=0:latency=1:asc=1:asc_level=0.8,astats=metadata=1:measure_perchannel=all,aspectralstats=win_size=2048:win_func=hann:measure=all,ebur128=metadata=1:peak=sample+true:dualmono=true,aformat=sample_rates=44100:channel_layouts=mono:sample_fmts=s16,asetnsamples=n=4096", // #nosec G101 -- FFmpeg filter fixture, not a credential. internalTP +4.20 clamped to FFmpeg's [-9, 0] range
		},
		{
			name:     "clamped pre-gain",
			outputI:  -43.2,
			outputTP: -18.6,
			measurement: LoudnormMeasurement{
				InputI:      -36.5,
				InputTP:     -24.0,
				InputLRA:    8.0,
				InputThresh: -46.5,
			},
			offset:         -2.5,
			wantPass3:      "volume=4.2dB,alimiter=limit=0.063096:attack=5:release=100:level_in=1:level_out=1:level=0:latency=1:asc=1:asc_level=0.8",
			wantPass4Start: "volume=4.2dB,alimiter=limit=0.063096:attack=5:release=100:level_in=1:level_out=1:level=0:latency=1:asc=1:asc_level=0.8,loudnorm=",
			wantPass4:      "volume=4.2dB,alimiter=limit=0.063096:attack=5:release=100:level_in=1:level_out=1:level=0:latency=1:asc=1:asc_level=0.8,loudnorm=I=-16.00:TP=-3.20:LRA=20.0:measured_I=-36.50:measured_TP=-24.00:measured_LRA=8.00:measured_thresh=-46.50:offset=-2.50:dual_mono=true:linear=true:print_format=json,aresample=48000,adeclick=t=1.7:w=55:o=50:m=s,alimiter=limit=0.803526:attack=1:release=50:level_in=1:level_out=1:level=0:latency=1:asc=1:asc_level=0.8,astats=metadata=1:measure_perchannel=all,aspectralstats=win_size=2048:win_func=hann:measure=all,ebur128=metadata=1:peak=sample+true:dualmono=true,aformat=sample_rates=44100:channel_layouts=mono:sample_fmts=s16,asetnsamples=n=4096", // #nosec G101 -- FFmpeg filter fixture, not a credential.
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := defaultNormalisationTestConfig()
			output := &OutputMeasurements{
				Loudness: OutputLoudnessMetrics{
					OutputI:  tt.outputI,
					OutputTP: tt.outputTP,
				},
			}

			limiter := planLimiterForLoudnorm(output, config)
			if limiter.pass3Prefix != tt.wantPass3 {
				t.Fatalf("pass 3 prefix = %q, want %q", limiter.pass3Prefix, tt.wantPass3)
			}

			gotPass4 := buildLoudnormFilterSpec(
				config,
				&tt.measurement,
				tt.offset,
				limiter,
				48000,
				"",
			)
			if !strings.HasPrefix(gotPass4, tt.wantPass4Start) {
				t.Fatalf("pass 4 filter spec prefix = %q, want prefix %q", gotPass4, tt.wantPass4Start)
			}
			if gotPass4 != tt.wantPass4 {
				t.Fatalf("pass 4 filter spec changed\ngot:  %s\nwant: %s", gotPass4, tt.wantPass4)
			}
		})
	}
}

// TestPlanLimiterForLoudnormHotFilePrefixWithinAlimiterRange is the regression
// for the Pass 3 failure "failed to parse filter graph: averror -34: Numerical
// result out of range". A hot, high-crest Pass 2 output (I > -15 LUFS with TP >
// 0 dBTP) used to derive a ceiling above 0 dBFS, emitting alimiter limit > 1.0,
// which FFmpeg rejects with AVERROR(ERANGE) (the option's range is 0.0625..1.0).
// The prefix must now carry limit=1.000000 exactly, with no volume pre-gain.
func TestPlanLimiterForLoudnormHotFilePrefixWithinAlimiterRange(t *testing.T) {
	config := defaultNormalisationTestConfig()
	config.Loudnorm.TargetI = -16.0
	config.Loudnorm.TargetTP = -1.0

	tests := []struct {
		name     string
		outputI  float64
		outputTP float64
	}{
		// Near the reproduction point (filtered I just above -15 LUFS, TP just above 0 dBTP -> limit≈1.01).
		{name: "just over 0 dBFS ceiling", outputI: -14.9, outputTP: 0.4},
		{name: "well over 0 dBFS ceiling", outputI: -8.0, outputTP: 8.0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			output := &OutputMeasurements{
				Loudness: OutputLoudnessMetrics{OutputI: tt.outputI, OutputTP: tt.outputTP},
			}
			plan := planLimiterForLoudnorm(output, config)

			if !plan.needed {
				t.Fatalf("limiter should be needed (projected TP %.2f > target %.2f)",
					tt.outputTP+(config.Loudnorm.TargetI-tt.outputI), config.Loudnorm.TargetTP)
			}
			if plan.clamped {
				t.Errorf("high clamp must not set clamped (pre-gain path is low-clamp only)")
			}
			if plan.preGainDB != 0 {
				t.Errorf("preGainDB = %v, want 0", plan.preGainDB)
			}
			if plan.ceilingDB != maxLimiterCeilingDB {
				t.Errorf("ceilingDB = %v, want %v", plan.ceilingDB, maxLimiterCeilingDB)
			}
			if !strings.Contains(plan.pass3Prefix, "alimiter=limit=1.000000:") {
				t.Errorf("pass3Prefix must carry alimiter limit=1.000000, got %q", plan.pass3Prefix)
			}
			if strings.Contains(plan.pass3Prefix, "volume=") {
				t.Errorf("pass3Prefix must not carry a volume pre-gain, got %q", plan.pass3Prefix)
			}
		})
	}
}

// TestApplyNormalisationHotInputHighCeilingClamp exercises the real FFmpeg Pass
// 3/4 pipeline end to end on a synthetic hot, high-crest WAV (I > -15 LUFS and
// TP > 0 dBTP). Before maxLimiterCeilingDB clamped the derived ceiling to 0 dBFS,
// Pass 3 emitted alimiter limit > 1.0 and AVFilterGraphParsePtr failed with
// AVERROR(ERANGE).
func TestApplyNormalisationHotInputHighCeilingClamp(t *testing.T) {
	t.Parallel()

	const (
		sampleRate   = 44100
		durationSecs = 4.0
		toneFreq     = 1000.0
	)

	// Two-level 4s tone gives non-zero LRA (> 3s short-term window) so FFmpeg
	// loudnorm stays eligible for linear mode, while integrated loudness stays
	// above -15 LUFS.
	totalSamples := int(durationSecs * sampleRate)
	samples := make([]int16, totalSamples)
	hotAmp := math.Pow(10.0, -11.5/20.0)
	midAmp := math.Pow(10.0, -16.5/20.0)
	maxInt16 := float64(math.MaxInt16)
	half := totalSamples / 2
	for i := range totalSamples {
		amp := hotAmp
		if i >= half {
			amp = midAmp
		}
		phase := 2.0 * math.Pi * toneFreq * float64(i) / sampleRate
		samples[i] = int16(amp * math.Sin(phase) * maxInt16)
	}
	// Inject one 8-sample full-scale phase-reversed transient so 4x-oversampled
	// true peak exceeds 0 dBTP without skewing integrated loudness.
	burst := []int16{math.MaxInt16, -math.MaxInt16, math.MaxInt16, -math.MaxInt16, -math.MaxInt16, math.MaxInt16, -math.MaxInt16, math.MaxInt16}
	copy(samples[sampleRate:], burst)

	testFile := filepath.Join(t.TempDir(), "hot-high-crest.wav")
	f, err := os.Create(testFile)
	if err != nil {
		t.Fatalf("create synthetic hot WAV: %v", err)
	}
	if err := writeWAV(f, samples, sampleRate); err != nil {
		_ = f.Close()
		t.Fatalf("write synthetic hot WAV: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close synthetic hot WAV: %v", err)
	}

	config := defaultNormalisationTestConfig()
	config.Loudnorm.Enabled = true
	config.Loudnorm.TargetI = -16.0
	config.Loudnorm.TargetTP = -1.0

	// Measure the synthetic input with real FFmpeg loudnorm so Pass 2 output
	// measurements match the audio and genuinely trigger the high-ceiling clamp.
	baseline, err := measureWithLoudnorm(context.Background(), testFile, config, "", nil, defaultLoudnormDeps())
	if err != nil {
		t.Fatalf("baseline measureWithLoudnorm() error = %v", err)
	}
	if baseline.InputI <= config.Loudnorm.TargetI-config.Loudnorm.TargetTP {
		t.Fatalf("synthetic input I = %.2f LUFS, want > %.2f LUFS to trigger high clamp",
			baseline.InputI, config.Loudnorm.TargetI-config.Loudnorm.TargetTP)
	}
	if baseline.InputTP <= 0.0 {
		t.Fatalf("synthetic input TP = %.2f dBTP, want > 0.0 dBTP", baseline.InputTP)
	}
	if projectedTP := baseline.InputTP + (config.Loudnorm.TargetI - baseline.InputI); projectedTP <= config.Loudnorm.TargetTP {
		t.Fatalf("synthetic input projected TP = %.2f dBTP, want > %.2f dBTP to require limiting",
			projectedTP, config.Loudnorm.TargetTP)
	}

	pass2Output := &OutputMeasurements{
		Loudness: OutputLoudnessMetrics{
			OutputI:  baseline.InputI,
			OutputTP: baseline.InputTP,
		},
	}

	result, err := ApplyNormalisation(context.Background(), testFile, config, pass2Output, nil, nil, nil)
	if err != nil {
		t.Fatalf("ApplyNormalisation() error = %v", err)
	}

	if !result.LimiterEnabled {
		t.Errorf("LimiterEnabled = false, want true")
	}
	if result.LimiterClamped {
		t.Errorf("LimiterClamped = true, want false for high clamp")
	}
	if result.PreGainDB != 0 {
		t.Errorf("PreGainDB = %.2f, want 0", result.PreGainDB)
	}
	if result.LimiterCeiling != maxLimiterCeilingDB {
		t.Errorf("LimiterCeiling = %.2f dBTP, want %.2f dBTP", result.LimiterCeiling, maxLimiterCeilingDB)
	}
	if !strings.Contains(result.Pass3FilterPrefix, "alimiter=limit=1.000000:") {
		t.Errorf("Pass3FilterPrefix = %q, want alimiter=limit=1.000000:", result.Pass3FilterPrefix)
	}
	if strings.Contains(result.Pass3FilterPrefix, "volume=") {
		t.Errorf("Pass3FilterPrefix = %q, must not include volume pre-gain", result.Pass3FilterPrefix)
	}
	if result.LoudnormStats == nil {
		t.Fatal("LoudnormStats = nil, want populated Pass 4 loudnorm stats")
	}
	if !strings.EqualFold(strings.TrimSpace(result.LoudnormStats.NormalizationType), "linear") {
		t.Errorf("NormalizationType = %q, want linear", result.LoudnormStats.NormalizationType)
	}
	if result.ActualNormDynamic {
		t.Errorf("ActualNormDynamic = true, want false")
	}
	if result.OutputTP > config.Loudnorm.TargetTP {
		t.Errorf("OutputTP = %.2f dBTP, want <= %.2f dBTP", result.OutputTP, config.Loudnorm.TargetTP)
	}
	if !result.WithinTarget {
		t.Errorf("WithinTarget = false (OutputLUFS = %.2f, EffectiveTargetI = %.2f)", result.OutputLUFS, result.EffectiveTargetI)
	}
	requireNoLoudnormTempFiles(t, testFile)
	requireNoLoudnormStatsFiles(t, testFile)
}

func TestPlanLimiterForLoudnormMatchesInlineCalculation(t *testing.T) {
	tests := []struct {
		name       string
		outputI    float64
		outputTP   float64
		wantNeeded bool
		wantClamp  bool
	}{
		{
			name:       "non-limited",
			outputI:    -20.0,
			outputTP:   -10.0,
			wantNeeded: false,
			wantClamp:  false,
		},
		{
			name:       "limited",
			outputI:    -24.9,
			outputTP:   -5.0,
			wantNeeded: true,
			wantClamp:  false,
		},
		{
			name:       "clamped",
			outputI:    -43.2,
			outputTP:   -18.6,
			wantNeeded: true,
			wantClamp:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := defaultNormalisationTestConfig()
			output := &OutputMeasurements{
				Loudness: OutputLoudnessMetrics{
					OutputI:  tt.outputI,
					OutputTP: tt.outputTP,
				},
			}

			wantCeiling, wantNeeded, wantClamped := refLimiterCeiling(
				output.Loudness.OutputI,
				output.Loudness.OutputTP,
				config.Loudnorm.TargetI,
				config.Loudnorm.TargetTP,
			)
			wantPreGainDB, reDerivedCeiling := refPreGain(
				output.Loudness.OutputI,
				config.Loudnorm.TargetI,
				config.Loudnorm.TargetTP,
			)
			if wantClamped {
				wantCeiling = reDerivedCeiling
			}
			wantGainDB := config.Loudnorm.TargetI - output.Loudness.OutputI
			wantPrefix := buildPreLimiterPrefix(wantPreGainDB, wantCeiling, wantNeeded)

			got := planLimiterForLoudnorm(output, config)

			if got.needed != wantNeeded || got.needed != tt.wantNeeded {
				t.Fatalf("needed = %v, want inline %v and case %v", got.needed, wantNeeded, tt.wantNeeded)
			}
			if got.clamped != wantClamped || got.clamped != tt.wantClamp {
				t.Fatalf("clamped = %v, want inline %v and case %v", got.clamped, wantClamped, tt.wantClamp)
			}
			if math.Abs(got.preGainDB-wantPreGainDB) > 0.01 {
				t.Fatalf("preGainDB = %.2f, want %.2f", got.preGainDB, wantPreGainDB)
			}
			if math.Abs(got.ceilingDB-wantCeiling) > 0.01 {
				t.Fatalf("ceilingDB = %.2f, want %.2f", got.ceilingDB, wantCeiling)
			}
			if math.Abs(got.gainDB-wantGainDB) > 0.01 {
				t.Fatalf("gainDB = %.2f, want %.2f", got.gainDB, wantGainDB)
			}
			if got.pass3Prefix != wantPrefix {
				t.Fatalf("pass3Prefix = %q, want %q", got.pass3Prefix, wantPrefix)
			}
		})
	}
}
