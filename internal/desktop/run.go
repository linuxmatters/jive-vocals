package desktop

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/linuxmatters/jive-vocals/internal/pool"
	"github.com/linuxmatters/jive-vocals/internal/processor"
)

// A stage is how far a recording is in one workspace.
type stage int

const (
	idle    stage = iota
	waiting       // In the run, but every worker is busy.
	working
	finished
	failed
)

// An outcome is the state of a recording in one workspace.
type outcome struct {
	stage stage
	done  float64 // From 0 to 1.
	err   string  // The cause of a failure, or of a report file that Vocals could not write.
}

// current reports that the workspace has nothing more to do for the recording.
func (o *outcome) current() bool { return o.stage == finished && o.err == "" }

func (o *outcome) busy() bool { return o.stage == waiting || o.stage == working }

// An analysis is what the Analyse workspace shows of a recording.
type analysis struct {
	outcome
	level   float64 // In dB.
	audible bool    // The processor reported a level.
	values  pool.AdaptedSummary
	advice  processor.RecordingAdvice
	stars   int
}

// A run is the work that starts with one press of the button. The workers put
// their messages in it, and only Tick takes them out.
type run struct {
	mode       workspace
	recordings []*recording
	earlier    []recording // What a cancel brings back.
	cancel     context.CancelFunc
	stopping   bool
	over       chan struct{} // Closed when every worker has cleaned up.
	warnings   chan string   // The report files that the pool could not write.
	unwritten  []string

	mu   sync.Mutex
	news []any
}

func (r *run) put(message any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.news = append(r.news, message)
}

func (r *run) take() []any {
	r.mu.Lock()
	defer r.mu.Unlock()
	news := r.news
	r.news = nil
	return news
}

// analysed replaces the message of the pool when an analysis succeeds.
type analysed struct {
	index  int
	result analysis
}

// start works on the recordings in the current workspace.
func (v *app) start(recordings []*recording) {
	if v.run != nil || len(recordings) == 0 {
		return
	}
	ctx, cancel := context.WithCancel(v.ctx)
	r := &run{mode: v.mode, recordings: recordings, cancel: cancel, over: make(chan struct{})}
	files := make([]string, len(recordings))
	for i, rec := range recordings {
		files[i] = rec.path
		r.earlier = append(r.earlier, *rec)
		if v.mode == polishing {
			rec.polish = polish{stage: waiting}
		} else {
			rec.analysis = analysis{stage: waiting}
		}
	}
	env := pool.Env{
		Ctx:   ctx,
		Files: files,
		Base:  processor.DefaultFilterConfig(),
		Log:   func(string, ...any) {},
		Jobs:  pool.ResolveJobs(len(files), runtime.NumCPU()),
		Send:  r.put,
	}
	if v.mode == polishing {
		r.warnings = make(chan string, 2*len(files)) // A report and a run record for each.
		env.Send = func(message any) {
			// After a cancel, a recording can succeed without all measurements.
			if m, ok := message.(pool.FileCompleteMsg); ok && m.Error == nil {
				m.Error = ctx.Err()
				message = m
			}
			r.put(message)
		}
		done := pool.LaunchProcessing(env, false, r.warnings)
		go func() {
			<-done
			close(r.over)
		}()
	} else {
		go r.analyse(env)
	}
	v.run, v.line = r, glide{}
	v.generation++
}

// analyse measures the recordings and writes their reports.
func (r *run) analyse(env pool.Env) {
	defer close(r.over)
	slots := make([]pool.AnalysisSlot, len(env.Files))
	env.Send = func(message any) {
		// The worker writes the report, because a slow disk must not stop the window.
		// After a cancel, an analysis can succeed without all measurements.
		if m, ok := message.(pool.AnalysisCompleteMsg); ok && m.Error == nil {
			m.Error = env.Ctx.Err()
			message = m
			if m.Error == nil {
				message = analysed{m.FileIndex, reported(env.Files[m.FileIndex], slots[m.FileIndex])}
			}
		}
		r.put(message)
	}
	pool.RunAnalysis(env, slots, pool.DefaultAnalysisDeps())
}

func reported(path string, slot pool.AnalysisSlot) analysis {
	m := slot.Result.Measurements
	a := analysis{
		stage: finished, done: 1,
		values: pool.NewAdaptedSummary(slot.Result.Config, slot.Result.Diagnostics, m),
		advice: processor.AdviseRecording(m),
		stars:  processor.ComputeRecordingScore(m).Stars,
	}
	pool.EmitAnalysisReport(path, slot.Result, slot.Meta, false, pool.DefaultAnalysisWriters(),
		pool.AnalysisRenders{ReportErr: func(problem string) {
			a.err = cause(problem)
		}})
	return a
}

// cause returns the last part of a problem, because the window names the recording.
func cause(problem string) string { return problem[strings.LastIndex(": "+problem, ": "):] }

// follow applies what the workers reported since the last tick.
func (v *app) follow() {
	r := v.run
	if r == nil {
		return
	}
	for _, message := range r.take() {
		switch m := message.(type) {
		case pool.AnalysisStartMsg:
			r.recordings[m.FileIndex].analysis.stage = working
		case pool.AnalysisProgressMsg:
			a := &r.recordings[m.FileIndex].analysis
			a.done = m.Progress
			if m.HasLevel {
				a.level, a.audible = m.Level, true
			}
			continue
		case analysed:
			r.recordings[m.index].analysis = m.result
		case pool.AnalysisCompleteMsg:
			a := &r.recordings[m.FileIndex].analysis
			if errors.Is(m.Error, context.Canceled) {
				r.restore(m.FileIndex)
			} else {
				*a = analysis{stage: failed, err: m.Error.Error()}
			}
		case pool.FileStartMsg:
			p := &r.recordings[m.FileIndex].polish
			p.stage, p.began, p.passed = working, time.Now(), time.Now()
		case pool.ProgressMsg:
			r.recordings[m.FileIndex].polish.advance(m)
			continue
		case pool.AdaptedSummaryMsg:
			r.recordings[m.FileIndex].polish.chain = m.Summary
		case pool.FileCompleteMsg:
			rec := r.recordings[m.FileIndex]
			switch {
			case errors.Is(m.Error, context.Canceled):
				r.restore(m.FileIndex)
			case m.Error != nil:
				rec.polish = polish{stage: failed, err: m.Error.Error()}
			default:
				rec.polish.stage, rec.polish.done = finished, 1
				rec.after = readVoiceprint(rec.ctx, m.OutputPath)
				rec.polish.result, rec.polish.err = m.CompletionResult, r.unwrittenFor(rec.path)
			}
		case pool.AllCompleteMsg:
			for i, rec := range r.recordings {
				if rec.busy() { // Cancelled before a worker took it.
					r.restore(i)
				}
			}
			r.cancel()
			v.run = nil
			v.leaving.popup.SetOpen(false)
		}
		v.generation++
	}
}

// done is the finished part of the whole run, from 0 to 1.
func (r *run) done() float64 {
	done := 0.0
	for _, rec := range r.recordings {
		if o := rec.outcome(r.mode); o.busy() {
			done += o.done
		} else {
			done++
		}
	}
	return done / float64(len(r.recordings))
}

func (r *run) restore(i int) {
	rec, old := r.recordings[i], &r.earlier[i]
	rec.analysis, rec.polish = old.analysis, old.polish
	rec.views[r.mode].stage = rec.outcome(r.mode).stage // An older result is not news.
}

// unwrittenFor returns why the pool could not write a report file of the
// recording. The pool sends its warnings before the result.
func (r *run) unwrittenFor(path string) string {
	for len(r.warnings) != 0 {
		r.unwritten = append(r.unwritten, <-r.warnings)
	}
	for _, problem := range r.unwritten {
		if strings.Contains(problem, " for "+path+": ") {
			return cause(problem)
		}
	}
	return ""
}

// cancelRun stops the workers. They remove their temporary files.
func (v *app) cancelRun() {
	if v.run == nil { // It ended in this tick.
		return
	}
	v.run.cancel()
	v.run.stopping = true
	v.generation++
}

// rest returns the recordings without a current result in the workspace.
func (v *app) rest() []*recording {
	return slices.DeleteFunc(slices.Clone(v.recordings), func(r *recording) bool { return r.outcome(v.mode).current() })
}
