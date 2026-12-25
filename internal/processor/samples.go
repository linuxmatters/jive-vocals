package processor

import (
	"context"
	"fmt"
	"unsafe"

	ffmpeg "github.com/linuxmatters/ffmpeg-statigo"
	"github.com/linuxmatters/jive-vocals/internal/audio"
)

// ReadSamples decodes a file to one channel and gives its samples to take, for
// a picture of the sound. The samples are valid only during the call.
func ReadSamples(ctx context.Context, path string, take func(rate int, samples []float32)) error {
	reader, _, err := audio.OpenAudioFile(path)
	if err != nil {
		return fmt.Errorf("open audio file: %w", err)
	}
	defer reader.Close()
	graph, src, sink, err := setupFilterGraph(reader.DecoderContext(), "aformat=sample_fmts=flt:channel_layouts=mono")
	if err != nil {
		return err
	}
	defer ffmpeg.AVFilterGraphFree(&graph)
	return runFilterGraph(ctx, reader, src, sink, FrameLoopConfig{
		OnReadError: abortOnError,
		OnFrame: func(_, frame *ffmpeg.AVFrame) error {
			if data := frame.Data().Get(0); data != nil {
				take(frame.SampleRate(), unsafe.Slice((*float32)(data), frame.NbSamples()))
			}
			return nil
		},
	})
}
