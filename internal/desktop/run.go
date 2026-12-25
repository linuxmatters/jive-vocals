package desktop

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/guigui-gui/guigui"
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
	heard        []heard   // While the analysis reads the recording.
	levels       []float64 // The level of each interval in dB, after it.
	length       float64   // In seconds. The header of a file can be without it.
	speech, room span
	values       pool.AdaptedSummary
	advice       processor.GainAdviceResult
	stars        int
	report       string // The name of the file.
}

// heard is one level that a worker reported on its way.
type heard struct{ at, level float64 }

// A span is a part of a recording. An empty one means that Vocals found none.
type span struct{ from, to time.Duration }

// A run is the work that starts with one press of the button. The workers put
// their messages in it, and only Tick takes them out.
type run struct {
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
	r := &run{recordings: recordings, cancel: cancel, over: make(chan struct{})}
	files := make([]string, len(recordings))
	for i, rec := range recordings {
		files[i] = rec.path
		r.earlier = append(r.earlier, *rec)
		if v.mode == polishing {
			rec.polish = polish{stage: waiting, news: rec.polish.news + 1}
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
	v.run = r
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
		levels: make([]float64, len(m.Regions.IntervalSamples)),
		values: pool.NewAdaptedSummary(slot.Result.Config, slot.Result.Diagnostics, m),
		advice: processor.GainAdvice(m.Loudness.InputTP),
		stars:  processor.ComputeRecordingScore(m).Stars,
	}
	for i, sample := range m.Regions.IntervalSamples {
		a.levels[i] = sample.RMSLevel
		a.length = sample.Timestamp.Seconds()
	}
	a.length = max(a.length, m.Duration)
	if p := m.Regions.SpeechProfile; p != nil {
		a.speech = span{p.Region.Start, p.Region.End}
	}
	if p := m.Regions.NoiseProfile; p != nil {
		a.room = span{p.Start, p.Start + p.Duration}
	}
	file, _ := pool.EmitAnalysisReport(path, slot.Result, slot.Meta, false, pool.DefaultAnalysisWriters(),
		pool.AnalysisRenders{ReportErr: func(problem string) {
			a.err = cause(problem)
		}})
	a.report = filepath.Base(file)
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
			if at := m.Progress / processor.BandPhaseProgressStart; m.HasLevel && at <= 1 {
				a.heard = append(a.heard, heard{at, m.Level})
			}
			guigui.RequestRedraw(&v.list)
			guigui.RequestRedraw(&v.detail)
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
			guigui.RequestRedraw(&v.list)
			guigui.RequestRedraw(&v.detail)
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
				rec.polish.pair()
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

func (r *run) restore(i int) { *r.recordings[i] = r.earlier[i] }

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
