// Package processor handles audio analysis and processing
package processor

import (
	"context"
	"errors"
	"fmt"

	ffmpeg "github.com/linuxmatters/ffmpeg-statigo"
	"github.com/linuxmatters/jive-vocals/internal/audio"
)

// breakOnError is the lenient error policy: swallow the error so the caller's
// loop stops (read loop) or skips (pull loop) without aborting the whole run.
func breakOnError(error) error { return nil }

// abortOnError is the strict error policy: propagate the error so the whole
// run aborts.
func abortOnError(err error) error { return err }

// deferLoudnormFrameErrorToStatsFile keeps the historic loudnorm frame-loop
// tolerance explicit. Pass 3 still requires a parseable stats file after graph
// free; Pass 4 still fails through encoder, flush, close, and publish errors.
func deferLoudnormFrameErrorToStatsFile(error) error { return nil }

// logAndSkipOptionalMeasurementFrameError names optional region and band probes:
// the policy logs the skipped frame error and leaves the sample unmeasured.
func logAndSkipOptionalMeasurementFrameError(log debugLogger, measurement string) func(error) error {
	return func(err error) error {
		log.Logf("Warning: %s frame error skipped: %v", measurement, err)
		return nil
	}
}

// FrameLoopConfig controls the behaviour of runFilterGraph.
//
// Each error callback returns nil to continue leniently or the error to abort
// strictly. A nil callback is normalised to an explicit default policy at the
// top of runFilterGraph: OnReadError defaults to breakOnError (lenient),
// OnPushError and OnPullError default to abortOnError (strict). Set a field to
// breakOnError or abortOnError to make the policy explicit at the call site.
type FrameLoopConfig struct {
	// OnReadError is called when reader.ReadFrame returns an error.
	// Return nil to break the read loop (lenient); return the error to abort (strict).
	// nil = breakOnError (lenient).
	OnReadError func(err error) error

	// OnPushError is called when AVBuffersrcAddFrameFlags returns an error.
	// Return nil to continue reading (lenient); return the error to abort (strict).
	// nil = abortOnError (strict).
	OnPushError func(err error) error

	// OnPullError is called when AVBuffersinkGetFrame returns an error that is
	// NOT EAGAIN and NOT EOF (those are handled internally by breaking the pull loop).
	// Return nil to break the pull loop and continue reading (lenient);
	// return the error to abort both loops (strict).
	// nil = abortOnError (strict).
	OnPullError func(err error) error

	// OnFrame is called for each filtered frame pulled from the sink.
	// inputFrame is the most recently read input frame (before filtering).
	// filteredFrame is the frame pulled from the filter graph output.
	// A non-nil error aborts both loops.
	OnFrame func(inputFrame, filteredFrame *ffmpeg.AVFrame) error

	// OnInputFrame is called for each input frame before it is pushed into
	// the filter graph. Use for pre-filter work (progress tracking, RMS accumulation).
	OnInputFrame func(inputFrame *ffmpeg.AVFrame)
}

// runFilterGraph runs the read-push-pull loop over a filter graph.
// It reads frames from reader, pushes them through the filter graph via
// bufferSrcCtx, pulls filtered frames from bufferSinkCtx, and calls the
// configured callbacks. After EOF, it flushes the filter graph and drains
// remaining frames.
//
// The caller owns the filter graph lifetime - runFilterGraph does NOT free it.
func runFilterGraph(
	ctx context.Context,
	reader *audio.Reader,
	bufferSrcCtx, bufferSinkCtx *ffmpeg.AVFilterContext,
	config FrameLoopConfig,
) error {
	// Normalise nil callbacks to explicit default policies so the loop bodies
	// read one uniform rule: call the handler, abort on non-nil, otherwise act
	// leniently. OnReadError is lenient by default; OnPushError and OnPullError
	// are strict by default.
	if config.OnReadError == nil {
		config.OnReadError = breakOnError
	}
	if config.OnPushError == nil {
		config.OnPushError = abortOnError
	}
	if config.OnPullError == nil {
		config.OnPullError = abortOnError
	}

	filteredFrame := ffmpeg.AVFrameAlloc()
	defer ffmpeg.AVFrameFree(&filteredFrame)

	// pullFrames drains filtered frames from the sink, calling OnFrame for each.
	// Returns an error only when the caller should abort both loops.
	pullFrames := func(inputFrame *ffmpeg.AVFrame) error {
		for {
			if _, err := ffmpeg.AVBuffersinkGetFrame(bufferSinkCtx, filteredFrame); err != nil {
				if errors.Is(err, ffmpeg.EAgain) || errors.Is(err, ffmpeg.AVErrorEOF) {
					break
				}
				if cbErr := config.OnPullError(err); cbErr != nil {
					return cbErr
				}
				break // handler returned nil = lenient, break inner loop
			}

			if config.OnFrame != nil {
				err := config.OnFrame(inputFrame, filteredFrame)
				ffmpeg.AVFrameUnref(filteredFrame)
				if err != nil {
					return err
				}
			} else {
				ffmpeg.AVFrameUnref(filteredFrame)
			}
		}
		return nil
	}

	// Main read loop
	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		frame, err := reader.ReadFrame()
		if err != nil {
			if cbErr := config.OnReadError(err); cbErr != nil {
				return cbErr
			}
			break // handler returned nil = lenient, stop reading
		}
		if frame == nil {
			break // EOF
		}

		if config.OnInputFrame != nil {
			config.OnInputFrame(frame)
		}

		// Push frame into filter graph
		if _, err := ffmpeg.AVBuffersrcAddFrameFlags(bufferSrcCtx, frame, 0); err != nil {
			if cbErr := config.OnPushError(err); cbErr != nil {
				return cbErr
			}
			continue // handler returned nil = lenient, skip this frame
		}

		// Pull filtered frames
		if err := pullFrames(frame); err != nil {
			return err
		}
	}

	// Flush the filter graph by sending nil frame
	if _, err := ffmpeg.AVBuffersrcAddFrameFlags(bufferSrcCtx, nil, 0); err != nil {
		if cbErr := config.OnPushError(err); cbErr != nil {
			return cbErr // strict handler aborted: report the failed flush, do not drop the tail
		}
		return nil // lenient handler swallowed it: skip the drain, treat as clean EOF
	}

	// Drain remaining filtered frames
	return pullFrames(nil)
}

// setupFilterGraph creates and configures a complete filter graph with the given
// filter specification string. Returns the graph, source context, and sink context.
// The caller owns the returned filter graph and must free it.
func setupFilterGraph(decCtx *ffmpeg.AVCodecContext, filterSpec string) (
	*ffmpeg.AVFilterGraph,
	*ffmpeg.AVFilterContext,
	*ffmpeg.AVFilterContext,
	error,
) {
	filterGraph := ffmpeg.AVFilterGraphAlloc()
	if filterGraph == nil {
		return nil, nil, nil, fmt.Errorf("failed to allocate filter graph")
	}

	bufferSrcCtx, err := createBufferSource(filterGraph, decCtx)
	if err != nil {
		ffmpeg.AVFilterGraphFree(&filterGraph)
		return nil, nil, nil, err
	}

	bufferSinkCtx, err := createBufferSink(filterGraph)
	if err != nil {
		ffmpeg.AVFilterGraphFree(&filterGraph)
		return nil, nil, nil, err
	}

	inputs, outputs, err := allocFilterInOuts(bufferSrcCtx, bufferSinkCtx)
	if err != nil {
		ffmpeg.AVFilterGraphFree(&filterGraph)
		return nil, nil, nil, err
	}
	defer ffmpeg.AVFilterInoutFree(&outputs)
	defer ffmpeg.AVFilterInoutFree(&inputs)

	filterSpecC := ffmpeg.ToCStr(filterSpec)
	defer filterSpecC.Free()

	if _, err := ffmpeg.AVFilterGraphParsePtr(filterGraph, filterSpecC, &inputs, &outputs, nil); err != nil {
		ffmpeg.AVFilterGraphFree(&filterGraph)
		return nil, nil, nil, fmt.Errorf("failed to parse filter graph: %w", err)
	}

	if _, err := ffmpeg.AVFilterGraphConfig(filterGraph, nil); err != nil {
		ffmpeg.AVFilterGraphFree(&filterGraph)
		return nil, nil, nil, fmt.Errorf("failed to configure filter graph: %w", err)
	}

	return filterGraph, bufferSrcCtx, bufferSinkCtx, nil
}

// allocFilterInOuts allocates and populates the inputs ("out" -> sink) and
// outputs ("in" -> src) AVFilterInOut descriptors for AVFilterGraphParsePtr.
//
// avfilter_inout_free frees each descriptor's name with av_freep, so names
// MUST be allocated with FFmpeg's allocator (AVStrdup), never ToCStr/C.CString:
// on Windows av_malloc uses _aligned_malloc and av_free calls _aligned_free,
// which corrupts the heap (STATUS_HEAP_CORRUPTION / 0xc0000374) on a malloc'd pointer.
func allocFilterInOuts(src, sink *ffmpeg.AVFilterContext) (inputs, outputs *ffmpeg.AVFilterInOut, err error) {
	outputs = ffmpeg.AVFilterInoutAlloc()
	inputs = ffmpeg.AVFilterInoutAlloc()
	if outputs == nil || inputs == nil {
		if outputs != nil {
			ffmpeg.AVFilterInoutFree(&outputs)
		}
		if inputs != nil {
			ffmpeg.AVFilterInoutFree(&inputs)
		}
		return nil, nil, fmt.Errorf("failed to allocate filter inout")
	}

	outName := ffmpeg.AVStrdup(ffmpeg.GlobalCStr("in"))
	if outName == nil {
		ffmpeg.AVFilterInoutFree(&outputs)
		ffmpeg.AVFilterInoutFree(&inputs)
		return nil, nil, fmt.Errorf("failed to allocate filter inout name %q", "in")
	}
	outputs.SetName(outName)
	outputs.SetFilterCtx(src)
	outputs.SetPadIdx(0)
	outputs.SetNext(nil)

	inName := ffmpeg.AVStrdup(ffmpeg.GlobalCStr("out"))
	if inName == nil {
		ffmpeg.AVFilterInoutFree(&outputs)
		ffmpeg.AVFilterInoutFree(&inputs)
		return nil, nil, fmt.Errorf("failed to allocate filter inout name %q", "out")
	}
	inputs.SetName(inName)
	inputs.SetFilterCtx(sink)
	inputs.SetPadIdx(0)
	inputs.SetNext(nil)

	return inputs, outputs, nil
}

// createBufferSource creates and configures the abuffer source filter
func createBufferSource(filterGraph *ffmpeg.AVFilterGraph, decCtx *ffmpeg.AVCodecContext) (*ffmpeg.AVFilterContext, error) {
	bufferSrc := ffmpeg.AVFilterGetByName(ffmpeg.GlobalCStr("abuffer"))
	if bufferSrc == nil {
		return nil, fmt.Errorf("abuffer filter not found")
	}

	// Get channel layout description
	layoutPtr := ffmpeg.AllocCStr(64)
	defer layoutPtr.Free()

	if _, err := ffmpeg.AVChannelLayoutDescribe(decCtx.ChLayout(), layoutPtr, 64); err != nil {
		return nil, fmt.Errorf("failed to get channel layout: %w", err)
	}

	pktTimebase := decCtx.PktTimebase()
	args := fmt.Sprintf(
		"time_base=%d/%d:sample_rate=%d:sample_fmt=%s:channel_layout=%s",
		pktTimebase.Num(), pktTimebase.Den(),
		decCtx.SampleRate(),
		ffmpeg.AVGetSampleFmtName(decCtx.SampleFmt()).String(),
		layoutPtr.String(),
	)

	argsC := ffmpeg.ToCStr(args)
	defer argsC.Free()

	var bufferSrcCtx *ffmpeg.AVFilterContext
	if _, err := ffmpeg.AVFilterGraphCreateFilter(
		&bufferSrcCtx,
		bufferSrc,
		ffmpeg.GlobalCStr("in"),
		argsC,
		nil,
		filterGraph,
	); err != nil {
		return nil, fmt.Errorf("failed to create abuffer: %w", err)
	}

	return bufferSrcCtx, nil
}

// createBufferSink creates and configures the abuffersink filter
func createBufferSink(filterGraph *ffmpeg.AVFilterGraph) (*ffmpeg.AVFilterContext, error) {
	bufferSink := ffmpeg.AVFilterGetByName(ffmpeg.GlobalCStr("abuffersink"))
	if bufferSink == nil {
		return nil, fmt.Errorf("abuffersink filter not found")
	}

	var bufferSinkCtx *ffmpeg.AVFilterContext
	if _, err := ffmpeg.AVFilterGraphCreateFilter(
		&bufferSinkCtx,
		bufferSink,
		ffmpeg.GlobalCStr("out"),
		nil,
		nil,
		filterGraph,
	); err != nil {
		return nil, fmt.Errorf("failed to create abuffersink: %w", err)
	}

	return bufferSinkCtx, nil
}
