package processor

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/linuxmatters/jive-vocals/internal/audio"
)

// TestGenerateLUFSOutputPath verifies the final LUFS-tagged output path is always FLAC.
func TestGenerateLUFSOutputPath(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{"lowercase wav", "/tmp/foo.wav", "/tmp/foo-LUFS-16-processed.flac"},
		{"uppercase WAV", "/tmp/foo.WAV", "/tmp/foo-LUFS-16-processed.flac"},
		{"flac input", "/tmp/foo.flac", "/tmp/foo-LUFS-16-processed.flac"},
		{"mp3 input", "/tmp/foo.mp3", "/tmp/foo-LUFS-16-processed.flac"},
		{"no extension", "/tmp/foo", "/tmp/foo-LUFS-16-processed.flac"},
		{"multi-dot", "/tmp/foo.bar.wav", "/tmp/foo.bar-LUFS-16-processed.flac"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := generateLUFSOutputPath(tc.input, 16)
			want := filepath.FromSlash(tc.want)
			if got != want {
				t.Errorf("generateLUFSOutputPath(%q, 16) = %q, want %q", tc.input, got, want)
			}
		})
	}
}

func TestLUFSFilenameValueRoundsNearestWhole(t *testing.T) {
	cases := []struct {
		name string
		lufs float64
		want int
	}{
		{"round down", -16.4, 16},
		{"half rounds up", -16.5, 17},
		{"round up", -16.6, 17},
		{"positive value", 15.5, 16},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := lufsFilenameValue(tc.lufs)
			if got != tc.want {
				t.Errorf("lufsFilenameValue(%v) = %d, want %d", tc.lufs, got, tc.want)
			}
		})
	}
}

func TestCreateSiblingTempPath(t *testing.T) {
	dir := t.TempDir()
	targetPath := filepath.Join(dir, "presenter.wav")

	first, err := createSiblingTempPath(targetPath, "processing")
	if err != nil {
		t.Fatalf("createSiblingTempPath() first call failed: %v", err)
	}
	defer os.Remove(first)

	second, err := createSiblingTempPath(targetPath, "processing")
	if err != nil {
		t.Fatalf("createSiblingTempPath() second call failed: %v", err)
	}
	defer os.Remove(second)

	if first == second {
		t.Fatalf("createSiblingTempPath() returned duplicate path %q", first)
	}

	for _, tempPath := range []string{first, second} {
		if filepath.Dir(tempPath) != dir {
			t.Errorf("temp dir = %q, want %q", filepath.Dir(tempPath), dir)
		}
		if base := filepath.Base(tempPath); !strings.Contains(base, "processing") {
			t.Errorf("temp basename = %q, want marker %q", base, "processing")
		}
		if ext := filepath.Ext(tempPath); ext != ".flac" {
			t.Errorf("temp extension = %q, want .flac", ext)
		}
		if !strings.HasSuffix(tempPath, ".tmp.flac") {
			t.Errorf("temp path = %q, want .tmp.flac suffix", tempPath)
		}

		info, err := os.Stat(tempPath)
		if err != nil {
			t.Fatalf("temp path %q was not reserved: %v", tempPath, err)
		}
		if info.Size() != 0 {
			t.Errorf("temp path %q size = %d, want 0", tempPath, info.Size())
		}
	}
}

func TestPublishOutputMovesSource(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "source.flac")
	dst := filepath.Join(dir, "output.flac")
	want := []byte("published audio")

	if err := os.WriteFile(src, want, 0o600); err != nil {
		t.Fatalf("failed to write source: %v", err)
	}

	if err := publishOutput(src, dst); err != nil {
		t.Fatalf("publishOutput() failed: %v", err)
	}

	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("failed to read destination: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("destination bytes = %q, want %q", got, want)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Errorf("source stat error = %v, want not exist", err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("failed to read publish directory: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("publish directory entries = %d, want only destination", len(entries))
	}
	if entries[0].Name() != filepath.Base(dst) {
		t.Fatalf("publish directory entry = %q, want %q", entries[0].Name(), filepath.Base(dst))
	}
}

func TestPublishOutputOverwritesExistingDestination(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "source.flac")
	dst := filepath.Join(dir, "output.flac")
	sourceBytes := []byte("new audio")
	existingBytes := []byte("existing audio")

	if err := os.WriteFile(src, sourceBytes, 0o600); err != nil {
		t.Fatalf("failed to write source: %v", err)
	}
	if err := os.WriteFile(dst, existingBytes, 0o600); err != nil {
		t.Fatalf("failed to write destination: %v", err)
	}

	if err := publishOutput(src, dst); err != nil {
		t.Fatalf("publishOutput() failed, want overwrite: %v", err)
	}

	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("failed to read destination: %v", err)
	}
	if !bytes.Equal(got, sourceBytes) {
		t.Errorf("destination bytes = %q, want overwritten %q", got, sourceBytes)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Errorf("source stat error = %v, want not exist after rename", err)
	}
}

func TestPublishOutputConcurrentOverwrite(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "output.flac")

	const publisherCount = 12
	sources := make([]string, publisherCount)
	sourceBytes := make([][]byte, publisherCount)
	for i := range publisherCount {
		sources[i] = filepath.Join(dir, "source-"+string(rune('a'+i))+".flac")
		sourceBytes[i] = []byte(strings.Repeat(string(rune('A'+i)), 64))
		if err := os.WriteFile(sources[i], sourceBytes[i], 0o600); err != nil {
			t.Fatalf("failed to write source %d: %v", i, err)
		}
	}

	start := make(chan struct{})
	errs := make([]error, publisherCount)
	var wg sync.WaitGroup
	wg.Add(publisherCount)
	for i := range publisherCount {
		go func(index int) {
			defer wg.Done()
			<-start
			errs[index] = publishOutput(sources[index], dst)
		}(i)
	}

	close(start)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("publisher %d error = %v, want nil (last-writer-wins overwrite)", i, err)
		}
	}

	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("failed to read destination: %v", err)
	}
	matched := false
	for _, payload := range sourceBytes {
		if bytes.Equal(got, payload) {
			matched = true
			break
		}
	}
	if !matched {
		t.Fatalf("destination bytes = %q, want one of the source payloads", got)
	}
}

func TestPublishOutputWrapsRenameError(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "source.flac")
	dst := filepath.Join(dir, "output.flac")
	renameErr := errors.New("injected rename failure")

	if err := os.WriteFile(src, []byte("new audio"), 0o600); err != nil {
		t.Fatalf("failed to write source: %v", err)
	}

	oldRename := processorRename
	processorRename = func(_, _ string) error {
		return renameErr
	}
	t.Cleanup(func() {
		processorRename = oldRename
	})

	err := publishOutput(src, dst)
	if err == nil {
		t.Fatal("publishOutput() succeeded, want injected rename error")
	}
	if !errors.Is(err, renameErr) {
		t.Fatalf("publishOutput() error = %v, want injected rename error", err)
	}
	if !strings.Contains(err.Error(), dst) {
		t.Fatalf("publishOutput() error = %v, want destination path %q", err, dst)
	}
}

func TestRenameWithRetry(t *testing.T) {
	transientErr := errors.New("transient access denied")
	fatalErr := errors.New("fatal invalid path")
	isRetryable := func(err error) bool { return errors.Is(err, transientErr) }

	t.Run("succeeds after transient failures", func(t *testing.T) {
		var attempts int
		var sleeps []time.Duration
		err := renameWithRetry(
			"src", "dst",
			func(_, _ string) error {
				attempts++
				if attempts < 4 {
					return transientErr
				}
				return nil
			},
			isRetryable,
			func(d time.Duration) { sleeps = append(sleeps, d) },
		)
		if err != nil {
			t.Fatalf("renameWithRetry() error = %v, want nil", err)
		}
		if attempts != 4 {
			t.Errorf("attempts = %d, want 4", attempts)
		}
		wantSleeps := []time.Duration{
			2 * time.Millisecond,
			4 * time.Millisecond,
			8 * time.Millisecond,
		}
		if !reflect.DeepEqual(sleeps, wantSleeps) {
			t.Errorf("sleeps = %v, want %v", sleeps, wantSleeps)
		}
	})

	t.Run("returns non-retryable error immediately", func(t *testing.T) {
		var attempts int
		var sleepCalls int
		err := renameWithRetry(
			"src", "dst",
			func(_, _ string) error {
				attempts++
				return fatalErr
			},
			isRetryable,
			func(time.Duration) { sleepCalls++ },
		)
		if !errors.Is(err, fatalErr) {
			t.Fatalf("renameWithRetry() error = %v, want %v", err, fatalErr)
		}
		if attempts != 1 {
			t.Errorf("attempts = %d, want 1", attempts)
		}
		if sleepCalls != 0 {
			t.Errorf("sleepCalls = %d, want 0", sleepCalls)
		}
	})

	t.Run("returns last error when attempts exhausted", func(t *testing.T) {
		var attempts int
		var sleeps []time.Duration
		err := renameWithRetry(
			"src", "dst",
			func(_, _ string) error {
				attempts++
				return transientErr
			},
			isRetryable,
			func(d time.Duration) { sleeps = append(sleeps, d) },
		)
		if !errors.Is(err, transientErr) {
			t.Fatalf("renameWithRetry() error = %v, want %v", err, transientErr)
		}
		if attempts != windowsRenameMaxAttempts {
			t.Errorf("attempts = %d, want %d", attempts, windowsRenameMaxAttempts)
		}
		if len(sleeps) != windowsRenameMaxAttempts-1 {
			t.Errorf("sleep count = %d, want %d", len(sleeps), windowsRenameMaxAttempts-1)
		}
		if got := sleeps[len(sleeps)-1]; got != windowsRenameMaxDelay {
			t.Errorf("final sleep = %v, want cap %v", got, windowsRenameMaxDelay)
		}
	})
}

func TestEffectiveConfigFilterOrderIsolation(t *testing.T) {
	base := newTestBaseConfig()
	base.FilterOrder = []FilterID{FilterAnalysis, FilterDeesser}

	first, firstDiagnostics := AdaptConfig(base, &AudioMeasurements{
		Spectral: SpectralMetrics{Centroid: 5000},
	})
	second, secondDiagnostics := AdaptConfig(base, &AudioMeasurements{
		Spectral: SpectralMetrics{Centroid: 2000},
	})
	if first == nil || second == nil {
		t.Fatal("AdaptConfig returned nil")
	}
	if firstDiagnostics == nil || secondDiagnostics == nil {
		t.Fatal("AdaptConfig returned nil diagnostics")
	}

	first.FilterOrder[0] = FilterDownmix

	if reflect.DeepEqual(first.FilterOrder, base.FilterOrder) {
		t.Fatal("test setup failed: first effective FilterOrder did not change")
	}
	if !reflect.DeepEqual(base.FilterOrder, []FilterID{FilterAnalysis, FilterDeesser}) {
		t.Errorf("base FilterOrder = %v, want unchanged custom order", base.FilterOrder)
	}
	if !reflect.DeepEqual(second.FilterOrder, []FilterID{FilterAnalysis, FilterDeesser}) {
		t.Errorf("second effective FilterOrder = %v, want independent copy", second.FilterOrder)
	}
}

func TestProcessorSeedAndProgressCallbackBoundaries(t *testing.T) {
	progressCallbackType := reflect.TypeFor[ProgressCallback]()

	tests := []struct {
		name        string
		fn          any
		configArg   int
		progressArg int
		parameters  int
	}{
		{
			name:        "ProcessAudio",
			fn:          ProcessAudio,
			configArg:   2,
			progressArg: 3,
			parameters:  4,
		},
		{
			name:        "AnalyseOnlyDetailed",
			fn:          AnalyseOnlyDetailed,
			configArg:   2,
			progressArg: 3,
			parameters:  4,
		},
		{
			name:        "AnalyseAudio",
			fn:          AnalyseAudio,
			configArg:   2,
			progressArg: 3,
			parameters:  4,
		},
		{
			name:        "processWithFilters",
			fn:          processWithFilters,
			configArg:   3,
			progressArg: 4,
			parameters:  7,
		},
		{
			name:        "measureWithLoudnorm",
			fn:          measureWithLoudnorm,
			configArg:   2,
			progressArg: 4,
			parameters:  6,
		},
		{
			name:        "ApplyNormalisation",
			fn:          ApplyNormalisation,
			configArg:   2,
			progressArg: 5,
			parameters:  7,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			typ := reflect.TypeOf(tt.fn)
			if typ.NumIn() != tt.parameters {
				t.Fatalf("%s has %d parameters, want %d", tt.name, typ.NumIn(), tt.parameters)
			}

			assertSeedConfigTypeCannotOwnPerFileState(t, typ.In(tt.configArg))

			if typ.In(tt.progressArg) != progressCallbackType {
				t.Fatalf("%s progress callback parameter = %s, want %s",
					tt.name, typ.In(tt.progressArg), progressCallbackType)
			}
		})
	}
}

// TestProcessAudioPreservesSourceSampleRate verifies that ProcessAudio detects
// and preserves non-44.1 kHz input sample rates through Pass 1-4 into the
// encoded FLAC output (including disabling the 20.5 kHz low-pass when source
// Nyquist sits at or below 20.5 kHz).
func TestProcessAudioPreservesSourceSampleRate(t *testing.T) {
	tests := []struct {
		name          string
		sampleRate    int
		wantLowPassOn bool
	}{
		{name: "48kHz", sampleRate: 48000, wantLowPassOn: true},
		{name: "32kHz_nyquist_guard", sampleRate: 32000, wantLowPassOn: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testFile := generateTestAudio(t, TestAudioOptions{
				DurationSecs: 3.0,
				SampleRate:   tt.sampleRate,
				ToneFreq:     440.0,
				ToneLevel:    -18.0,
				NoiseLevel:   -55.0,
				SilenceGap: struct {
					Start    float64
					Duration float64
				}{
					Start:    1.0,
					Duration: 0.3,
				},
			})
			defer cleanupTestAudio(t, testFile)

			config := DefaultFilterConfig()
			result, err := ProcessAudio(context.Background(), testFile, config, nil)
			if err != nil {
				t.Fatalf("ProcessAudio(%d Hz) failed: %v", tt.sampleRate, err)
			}
			defer os.Remove(result.OutputPath)

			reader, outputMetadata, err := audio.OpenAudioFile(result.OutputPath)
			if err != nil {
				t.Fatalf("Failed to reopen output file: %v", err)
			}
			defer reader.Close()

			if outputMetadata.SampleRate != tt.sampleRate {
				t.Errorf("encoded output SampleRate = %d, want %d", outputMetadata.SampleRate, tt.sampleRate)
			}
			if result.Config.Resample.SampleRate != tt.sampleRate {
				t.Errorf("result.Config.Resample.SampleRate = %d, want %d", result.Config.Resample.SampleRate, tt.sampleRate)
			}
			if result.Config.BandlimitLowPass.Enabled != tt.wantLowPassOn {
				t.Errorf("result.Config.BandlimitLowPass.Enabled = %v, want %v", result.Config.BandlimitLowPass.Enabled, tt.wantLowPassOn)
			}
		})
	}
}

// TestProcessAudio tests the complete three-pass processing pipeline
func TestProcessAudio(t *testing.T) {
	// Generate synthetic test audio: 3-second 440Hz tone at -18 dBFS input level
	// (needs to be loud enough for normalisation to be within ±12 dB of -16 LUFS target)
	// Short duration for fast test execution
	testFile := generateTestAudio(t, TestAudioOptions{
		DurationSecs: 3.0,
		SampleRate:   44100,
		ToneFreq:     440.0, // A4 note
		ToneLevel:    -18.0, // Near broadcast level (-16 LUFS target)
		NoiseLevel:   -55.0, // Moderate background noise
		SilenceGap: struct {
			Start    float64
			Duration float64
		}{
			Start:    1.0, // Brief silence at 1 second
			Duration: 0.3, // 300ms silence gap for noise profiling
		},
	})
	defer cleanupTestAudio(t, testFile)

	// Create isolated test config with minimal filters for integration test
	// This ensures the test doesn't break when application defaults change
	config := newTestBaseConfig()
	config.Downmix.Enabled = true
	config.Analysis.Enabled = true
	config.Resample.Enabled = true
	config.RumbleHighPass.Enabled = true // Basic processing
	// Non-default seed on purpose: the HP is fixed, so it must pass through
	// AdaptConfig unchanged (asserted below). Do not "simplify" to 80.
	config.RumbleHighPass.Frequency = 95.0
	baseFilterOrder := append([]FilterID(nil), config.FilterOrder...)

	// Process the audio with a no-op progress callback
	result, err := ProcessAudio(context.Background(), testFile, config, func(update ProgressUpdate) {
		// No-op for tests
	})
	if err != nil {
		t.Fatalf("ProcessAudio failed: %v", err)
	}

	// Verify output file was created
	if result.OutputPath == "" {
		t.Fatal("ProcessAudio returned empty output path")
	}

	if _, err := os.Stat(result.OutputPath); os.IsNotExist(err) {
		t.Fatalf("Output file not created: %s", result.OutputPath)
	}

	// Clean up output file (cleanupTestAudio handles this but be explicit)
	defer os.Remove(result.OutputPath)

	// Verify the output extension is .flac regardless of input extension
	if ext := filepath.Ext(result.OutputPath); ext != ".flac" {
		t.Errorf("Output extension = %q, want %q (path: %s)", ext, ".flac", result.OutputPath)
	}

	// Verify output metadata is readable through the supported audio metadata API.
	reader, outputMetadata, err := audio.OpenAudioFile(result.OutputPath)
	if err != nil {
		t.Fatalf("Failed to reopen output file: %v", err)
	}
	defer reader.Close()
	if outputMetadata.SampleRate != config.Resample.SampleRate {
		t.Errorf("Output sample rate = %d, want %d", outputMetadata.SampleRate, config.Resample.SampleRate)
	}
	if outputMetadata.Channels != 1 {
		t.Errorf("Output channels = %d, want 1", outputMetadata.Channels)
	}

	// Verify the file starts with the FLAC magic bytes ("fLaC")
	header, err := os.ReadFile(result.OutputPath)
	if err != nil {
		t.Fatalf("Failed to read output file: %v", err)
	}
	if len(header) < 4 || !bytes.Equal(header[:4], []byte{0x66, 0x4C, 0x61, 0x43}) {
		t.Errorf("Output magic bytes = %x, want fLaC (66 4C 61 43)", header[:min(4, len(header))])
	}

	// Verify measurements are populated
	if result.Measurements == nil {
		t.Error("ProcessAudio returned nil measurements")
	}
	if !reflect.DeepEqual(config.FilterOrder, baseFilterOrder) {
		t.Errorf("base FilterOrder = %v, want %v", config.FilterOrder, baseFilterOrder)
	}
	if config.RumbleHighPass.Frequency != 95.0 {
		t.Errorf("base RumbleHighPass.Frequency = %.1f, want unchanged 95.0", config.RumbleHighPass.Frequency)
	}
	if result.Config == nil {
		t.Fatal("ProcessAudio returned nil config")
	}
	if result.Diagnostics == nil {
		t.Fatal("ProcessAudio returned nil diagnostics")
	}
	assertNoStaleEffectiveConfigFields(t)
	if !reflect.DeepEqual(result.Config.FilterOrder, Pass2FilterOrder) {
		t.Errorf("result config FilterOrder = %v, want %v", result.Config.FilterOrder, Pass2FilterOrder)
	}
	// The rumble highpass is fixed and non-adaptive: the effective config carries
	// the seed frequency through unchanged (no tuning step overwrites it).
	if result.Config.RumbleHighPass.Frequency != 95.0 {
		t.Errorf("result config RumbleHighPass.Frequency = %.1f, want seed 95.0 passed through unchanged", result.Config.RumbleHighPass.Frequency)
	}
	result.Config.FilterOrder[0] = FilterDeesser
	if config.FilterOrder[0] == FilterDeesser {
		t.Fatal("result config FilterOrder mutation changed base FilterOrder")
	}

	// Verify report-needed input metadata is populated from the processing path
	if result.InputMetadata.SampleRate != 44100 {
		t.Errorf("InputMetadata.SampleRate = %d, want 44100", result.InputMetadata.SampleRate)
	}
	if result.InputMetadata.Channels != 1 {
		t.Errorf("InputMetadata.Channels = %d, want 1", result.InputMetadata.Channels)
	}
	if result.InputMetadata.DurationSecs < 2.9 || result.InputMetadata.DurationSecs > 3.1 {
		t.Errorf("InputMetadata.DurationSecs = %.3f, want about 3.0", result.InputMetadata.DurationSecs)
	}

	// Verify filtered measurements are populated (Pass 2 output analysis)
	if result.FilteredMeasurements == nil {
		t.Error("ProcessAudio returned nil FilteredMeasurements")
	} else {
		// Verify silence sample measurements are captured in Pass 2 output (if NoiseProfile exists)
		if result.Measurements != nil && result.Measurements.Regions.NoiseProfile != nil {
			t.Logf("NoiseProfile exists: Start=%v, Duration=%v", result.Measurements.Regions.NoiseProfile.Start, result.Measurements.Regions.NoiseProfile.Duration)
			if result.FilteredMeasurements.RoomToneSample == nil {
				t.Error("FilteredMeasurements.RoomToneSample is nil despite NoiseProfile existing")
			} else {
				t.Logf("Pass 2 silence sample RMS: %.2f dBFS", result.FilteredMeasurements.RoomToneSample.RMSLevel)
				t.Logf("Pass 2 silence sample spectral centroid: %.1f Hz", result.FilteredMeasurements.RoomToneSample.Spectral.Centroid)
			}
		} else {
			t.Logf("NoiseProfile is nil - skipping silence sample validation")
		}

		// Verify speech sample measurements are captured in Pass 2 output (if SpeechProfile exists)
		if result.Measurements != nil && result.Measurements.Regions.SpeechProfile != nil {
			t.Logf("SpeechProfile exists: Region=%v", result.Measurements.Regions.SpeechProfile.Region)
			if result.FilteredMeasurements.SpeechSample == nil {
				t.Error("FilteredMeasurements.SpeechSample is nil despite SpeechProfile existing")
			} else {
				t.Logf("Pass 2 speech sample RMS: %.2f dBFS", result.FilteredMeasurements.SpeechSample.RMSLevel)
				t.Logf("Pass 2 speech sample spectral centroid: %.1f Hz", result.FilteredMeasurements.SpeechSample.Spectral.Centroid)
			}
		} else {
			t.Logf("SpeechProfile is nil - skipping speech sample validation")
		}

		if (result.FilteredMeasurements.RoomToneSample != nil || result.FilteredMeasurements.SpeechSample != nil) &&
			result.RegionTimings.FilteredOutput <= 0 {
			t.Error("RegionTimings.FilteredOutput was not captured despite filtered region measurements")
		}
	}

	// Verify final measurements are populated (Pass 4 output analysis after normalisation)
	if result.NormResult != nil && result.NormResult.FinalMeasurements != nil {
		// Verify silence sample measurements are captured in Pass 4 output (if NoiseProfile exists)
		if result.Measurements != nil && result.Measurements.Regions.NoiseProfile != nil {
			if result.NormResult.FinalMeasurements.RoomToneSample == nil {
				t.Error("FinalMeasurements.RoomToneSample is nil despite NoiseProfile existing")
			} else {
				t.Logf("Pass 4 silence sample RMS: %.2f dBFS", result.NormResult.FinalMeasurements.RoomToneSample.RMSLevel)
				t.Logf("Pass 4 silence sample spectral centroid: %.1f Hz", result.NormResult.FinalMeasurements.RoomToneSample.Spectral.Centroid)
			}
		}

		// Verify speech sample measurements are captured in Pass 4 output (if SpeechProfile exists)
		if result.Measurements != nil && result.Measurements.Regions.SpeechProfile != nil {
			if result.NormResult.FinalMeasurements.SpeechSample == nil {
				t.Error("FinalMeasurements.SpeechSample is nil despite SpeechProfile existing")
			} else {
				t.Logf("Pass 4 speech sample RMS: %.2f dBFS", result.NormResult.FinalMeasurements.SpeechSample.RMSLevel)
				t.Logf("Pass 4 speech sample spectral centroid: %.1f Hz", result.NormResult.FinalMeasurements.SpeechSample.Spectral.Centroid)
			}
		}
	} else {
		t.Logf("NormResult or FinalMeasurements is nil - skipping Pass 4 validation")
	}

	if result.NormResult != nil && result.NormResult.FinalMeasurements != nil &&
		(result.NormResult.FinalMeasurements.RoomToneSample != nil || result.NormResult.FinalMeasurements.SpeechSample != nil) &&
		result.RegionTimings.FinalOutput <= 0 {
		t.Error("RegionTimings.FinalOutput was not captured despite final region measurements")
	}

	// Log results
	t.Logf("Input LUFS: %.2f", result.InputLUFS)
	t.Logf("Output LUFS: %.2f", result.OutputLUFS)
	t.Logf("Output: %s", result.OutputPath)
}

func TestProcessAudioSecondRunOverwritesOutputAndCleansTemp(t *testing.T) {
	dir := t.TempDir()
	testFile := generateTestAudio(t, TestAudioOptions{
		DurationSecs: 1.5,
		SampleRate:   44100,
		ToneFreq:     440.0,
		ToneLevel:    -18.0,
		NoiseLevel:   -55.0,
		Dir:          dir,
	})
	defer cleanupTestAudio(t, testFile)

	config := newTestBaseConfig()
	config.Downmix.Enabled = true
	config.Analysis.Enabled = true
	config.Resample.Enabled = true
	config.Loudnorm.Enabled = false
	config.Adeclick.Enabled = false

	var tempPaths []string
	oldCreateSiblingTempPath := processorCreateSiblingTempPath
	processorCreateSiblingTempPath = func(targetPath, marker string) (string, error) {
		tempPath, err := oldCreateSiblingTempPath(targetPath, marker)
		if err == nil && marker == "processing" {
			tempPaths = append(tempPaths, tempPath)
		}
		return tempPath, err
	}
	t.Cleanup(func() {
		processorCreateSiblingTempPath = oldCreateSiblingTempPath
	})

	firstResult, err := ProcessAudio(context.Background(), testFile, config, nil)
	if err != nil {
		t.Fatalf("first ProcessAudio() failed: %v", err)
	}
	if firstResult.OutputPath == "" {
		t.Fatal("first ProcessAudio() returned empty output path")
	}

	if _, err := os.ReadFile(firstResult.OutputPath); err != nil {
		t.Fatalf("failed to read first output: %v", err)
	}

	secondResult, err := ProcessAudio(context.Background(), testFile, config, nil)
	if err != nil {
		t.Fatalf("second ProcessAudio() failed, want overwrite: %v", err)
	}
	if secondResult.OutputPath != firstResult.OutputPath {
		t.Fatalf("second ProcessAudio() output path = %q, want %q", secondResult.OutputPath, firstResult.OutputPath)
	}

	if _, err := os.ReadFile(firstResult.OutputPath); err != nil {
		t.Fatalf("failed to read overwritten output: %v", err)
	}

	assertNoProcessingTempFiles(t, dir)

	if len(tempPaths) != 2 {
		t.Fatalf("recorded processing temp paths = %d, want 2: %v", len(tempPaths), tempPaths)
	}
	if tempPaths[0] == tempPaths[1] {
		t.Fatalf("ProcessAudio() reused processing temp path %q", tempPaths[0])
	}
	for _, tempPath := range tempPaths {
		if filepath.Dir(tempPath) != dir {
			t.Errorf("processing temp dir = %q, want %q", filepath.Dir(tempPath), dir)
		}
		if base := filepath.Base(tempPath); !strings.HasPrefix(base, ".processing-") || !strings.HasSuffix(base, ".tmp.flac") {
			t.Errorf("processing temp basename = %q, want .processing-*.tmp.flac", base)
		}
		if _, err := os.Stat(tempPath); !os.IsNotExist(err) {
			t.Errorf("processing temp stat error = %v, want not exist after publish/collision", err)
		}
	}
}

func TestAnalyseOnlyDetailedTimings(t *testing.T) {
	testFile := generateTestAudio(t, TestAudioOptions{
		DurationSecs: 2.0,
		SampleRate:   44100,
		ToneFreq:     440.0,
		ToneLevel:    -18.0,
		NoiseLevel:   -55.0,
		SilenceGap: struct {
			Start    float64
			Duration float64
		}{
			Start:    1.0,
			Duration: 0.3,
		},
	})
	defer cleanupTestAudio(t, testFile)

	config := newTestBaseConfig()
	config.Downmix.Enabled = true
	config.Analysis.Enabled = true
	config.RumbleHighPass.Enabled = true
	config.RumbleHighPass.Frequency = 95.0
	baseFilterOrder := append([]FilterID(nil), config.FilterOrder...)

	result, err := AnalyseOnlyDetailed(context.Background(), testFile, config, nil)
	if err != nil {
		t.Fatalf("AnalyseOnlyDetailed failed: %v", err)
	}

	if result.Measurements == nil {
		t.Fatal("AnalyseOnlyDetailed returned nil measurements")
	}
	if result.Config == nil {
		t.Fatal("AnalyseOnlyDetailed returned nil config")
	}
	if result.Diagnostics == nil {
		t.Fatal("AnalyseOnlyDetailed returned nil diagnostics")
	}
	assertNoStaleEffectiveConfigFields(t)
	if !reflect.DeepEqual(config.FilterOrder, baseFilterOrder) {
		t.Errorf("base FilterOrder = %v, want %v", config.FilterOrder, baseFilterOrder)
	}
	if config.RumbleHighPass.Frequency != 95.0 {
		t.Errorf("base RumbleHighPass.Frequency = %.1f, want unchanged 95.0", config.RumbleHighPass.Frequency)
	}
	if result.AnalysisDuration <= 0 {
		t.Errorf("AnalysisDuration = %s, want > 0", result.AnalysisDuration)
	}
	// AdaptConfig is pure in-memory arithmetic that can complete within a
	// single monotonic timer tick on Windows, so 0s is valid.
	if result.AdaptationDuration < 0 {
		t.Errorf("AdaptationDuration = %s, want >= 0", result.AdaptationDuration)
	}
}

// TestFilterChainBuilder tests the filter specification generation
func TestFilterChainBuilder(t *testing.T) {
	// Use isolated test config to avoid coupling to application defaults
	config := newTestConfig()
	config.Downmix.Enabled = true
	config.Analysis.Enabled = true
	config.Resample.Enabled = true

	// Test Pass 1 (analysis) filter spec
	filterSpec := config.BuildFilterSpec()
	t.Logf("Pass 1 filter spec: %s", filterSpec)

	// Should contain filter chain
	if filterSpec == "" {
		t.Error("Filter spec is empty")
	}

	// Enable additional filters for Pass 2 test
	config.RumbleHighPass.Enabled = true

	filterSpec = config.BuildFilterSpec()
	t.Logf("Pass 2 filter spec: %s", filterSpec)

	// Should contain enabled filters
	if filterSpec == "" {
		t.Error("Filter spec is empty")
	}
}
