package processor

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	ffmpeg "github.com/linuxmatters/ffmpeg-statigo"
	"github.com/linuxmatters/jive-vocals/internal/audio"
)

func TestEscapeFilterGraphOptionValue(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "clean path is a no-op",
			in:   "/tmp/podcast/.loudnorm-1234.tmp.json",
			want: "/tmp/podcast/.loudnorm-1234.tmp.json",
		},
		{
			name: "colon is double-escaped",
			in:   "/tmp/a:b/stats.json",
			want: `/tmp/a\\:b/stats.json`,
		},
		{
			name: "comma is escaped",
			in:   "/tmp/a,b/stats.json",
			want: `/tmp/a\,b/stats.json`,
		},
		{
			name: "semicolon is escaped",
			in:   "/tmp/a;b/stats.json",
			want: `/tmp/a\;b/stats.json`,
		},
		{
			name: "backslash is double-escaped",
			in:   `/tmp/a\b/stats.json`,
			want: `/tmp/a\\\\b/stats.json`,
		},
		{
			name: "windows drive path is escaped",
			in:   `C:\Users\runner\.loudnorm-1234.tmp.json`,
			want: `C\\:\\\\Users\\\\runner\\\\.loudnorm-1234.tmp.json`,
		},
		{
			name: "single quote is double-escaped",
			in:   "/tmp/a'b/stats.json",
			want: `/tmp/a\\\'b/stats.json`,
		},
		{
			name: "open bracket is escaped",
			in:   "/tmp/a[b/stats.json",
			want: `/tmp/a\[b/stats.json`,
		},
		{
			name: "close bracket is escaped",
			in:   "/tmp/a]b/stats.json",
			want: `/tmp/a\]b/stats.json`,
		},
		{
			name: "all special chars together",
			in:   `/t:m,p;['x']\y/stats.json`,
			want: `/t\\:m\,p\;\[\\\'x\\\'\]\\\\y/stats.json`,
		},
		{
			name: "empty string is a no-op",
			in:   "",
			want: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := escapeFilterGraphOptionValue(tt.in); got != tt.want {
				t.Errorf("escapeFilterGraphOptionValue(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestEscapeFilterGraphOptionValueFFmpegRoundTrip(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	audioPath := generateTestAudio(t, TestAudioOptions{
		DurationSecs: 0.25,
		SampleRate:   44100,
		ToneFreq:     440,
		ToneLevel:    -20,
		NoiseLevel:   -60,
		Dir:          dir,
	})

	// On Windows, t.TempDir() already contains a drive colon and backslashes
	// (C:\Users\...). On Unix, include colons, backslashes, commas, quotes,
	// brackets, and semicolons in the filename to exercise the same two-level
	// FFmpeg filtergraph unescaping path.
	statsName := ".loudnorm-roundtrip.tmp.json"
	if runtime.GOOS != "windows" {
		statsName = `C:\Users\a:b,c;d'e[f]g.tmp.json`
	}
	statsPath := filepath.Join(dir, statsName)

	reader, _, err := audio.OpenAudioFile(audioPath)
	if err != nil {
		t.Fatalf("OpenAudioFile() error = %v", err)
	}
	defer reader.Close()

	spec := "loudnorm=I=-16.0:TP=-1.0:LRA=11.0:dual_mono=true:print_format=json:stats_file=" +
		escapeFilterGraphOptionValue(statsPath) + ",anull"
	graph, src, sink, err := setupFilterGraph(reader.DecoderContext(), spec)
	if err != nil {
		t.Fatalf("setupFilterGraph() error = %v (spec=%s)", err, spec)
	}

	if err := runFilterGraph(context.Background(), reader, src, sink, FrameLoopConfig{}); err != nil {
		ffmpeg.AVFilterGraphFree(&graph)
		t.Fatalf("runFilterGraph() error = %v", err)
	}
	ffmpeg.AVFilterGraphFree(&graph)

	if _, err := parseLoudnormStatsFile(statsPath); err != nil {
		t.Fatalf("loudnorm did not write parseable stats to %q: %v", statsPath, err)
	}
	_ = os.Remove(statsPath)
}
