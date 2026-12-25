//go:build integration

package pool

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/linuxmatters/jive-vocals/internal/processor"
)

// TestRunAnalysisPool_CancellationAbortsPromptly cancels while all fixed workers
// are busy. It checks that no more than jobs analyses start and that the pool
// returns once the in-flight workers release.
func TestRunAnalysisPool_CancellationAbortsPromptly(t *testing.T) {
	const n = 6
	const jobs = 2 // fewer workers than files, so remaining files stay queued

	var started atomic.Int32
	entered := make(chan struct{}, n)
	gate := make(chan struct{})

	analyse := func(ctx context.Context, _ string, _ *processor.BaseFilterConfig, _ processor.ProgressCallback) (*processor.AnalysisResult, error) {
		started.Add(1)
		entered <- struct{}{}
		// Keep active workers busy while the context is cancelled, so no worker
		// can take another queued file before the assertion.
		<-gate
		return nil, ctx.Err()
	}

	files := makeAnalysisFiles(t, n)
	slots := make([]AnalysisSlot, len(files))
	base := processor.DefaultFilterConfig()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	env := Env{Ctx: ctx, Files: files, Base: base, Log: func(string, ...any) {}, Jobs: jobs}
	done := make(chan struct{})
	go func() {
		RunAnalysis(env, slots, poolDepsWithAnalyse(t, analyse))
		close(done)
	}()

	// Wait until every fixed worker has entered the fake. No other file can
	// start while the gate is closed.
	for range jobs {
		<-entered
	}

	cancel()

	// Confirm no further entry appears while the gate is closed. A short settle
	// gives any wrongly admitted worker time to bump the counter.
	if extra := waitForExtraEntry(entered, 100*time.Millisecond); extra {
		t.Fatalf("a queued file entered the fake after cancel (started=%d)", started.Load())
	}
	if got := started.Load(); got != jobs {
		t.Fatalf("started = %d, want %d (queued files must not start after cancel)", got, jobs)
	}

	// Release the gated in-flight workers so they return and the pool unwinds.
	close(gate)

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("RunAnalysis did not return promptly after cancel (every wg.Done() must fire so wg.Wait() unwinds)")
	}
}

// waitForExtraEntry reports whether another worker signals the entered channel
// within d, used to detect a queued file running the fake after cancel.
func waitForExtraEntry(entered <-chan struct{}, d time.Duration) bool {
	select {
	case <-entered:
		return true
	case <-time.After(d):
		return false
	}
}
