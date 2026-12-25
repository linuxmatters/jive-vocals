package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/linuxmatters/jive-vocals/internal/pool"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/alecthomas/kong"
	"github.com/charmbracelet/colorprofile"
	ffmpeg "github.com/linuxmatters/ffmpeg-statigo"
	"github.com/linuxmatters/jive-vocals/internal/audio"
	"github.com/linuxmatters/jive-vocals/internal/cli"
	"github.com/linuxmatters/jive-vocals/internal/processor"
	"github.com/linuxmatters/jive-vocals/internal/report"
	"github.com/linuxmatters/jive-vocals/internal/ui"
	"github.com/mattn/go-runewidth"
)

// version is injected via ldflags at build time. Local dev builds keep "dev";
// release builds carry the git tag (e.g. "0.1.0").
var version = "dev"

const debugLogPath = "jive-vocals-debug.log"

// createDebugLogFile is a package var over os.Create so tests can substitute a
// fake and exercise openDebugLog without touching the filesystem.
var createDebugLogFile = os.Create

// CLI defines the command-line interface parsed by kong.
type CLI struct {
	Version      bool     `short:"v" help:"Show version information"`
	Debug        bool     `short:"d" help:"Enable debug logging to jive-vocals-debug.log"`
	AnalysisOnly bool     `short:"a" help:"Run analysis only (Pass 1), display results, skip processing"`
	Diagnostics  bool     `name:"diagnostics" help:"Write bulk diagnostic artefacts for sweeps and quality comparison: the .intervals.jsonl and .candidates.jsonl sidecars plus before/after spectrogram PNGs (whole-file and elected room-tone/speech regions). Adds extra FFmpeg passes. Off by default." default:"false"`
	Headless     bool     `help:"Process files in the terminal instead of opening the desktop window"`
	Files        []string `arg:"" name:"files" help:"Audio files to process" type:"path" optional:""`
}

func main() {
	// Suppress FFmpeg info/verbose logging so astats and other filters do not
	// print summaries to stderr and clutter the console.
	ffmpeg.AVLogSetLevel(ffmpeg.AVLogError)

	// Pin display-width measurement to non-East-Asian so the peak-marker
	// superscript '·' decimal separator (U+00B7, East-Asian ambiguous) measures
	// as one column under any locale. Without this it widens to two columns under
	// a CJK locale and shifts the peak-marker arrow off its column.
	runewidth.DefaultCondition.EastAsianWidth = false

	cliArgs := &CLI{}
	ctx := kong.Parse(
		cliArgs,
		kong.Name("jive-vocals"),
		kong.Description("Professional podcast audio pre-processor"),
		kong.UsageOnError(),
		kong.Vars{
			"version": version,
		},
		kong.Help(cli.StyledHelpPrinter()),
	)

	if cliArgs.Version {
		cli.PrintVersion(version)
		os.Exit(0)
	}

	// Stamp the same version string the run records carry, so the report run
	// section matches --version output.
	processor.RunVersion = version

	if opensDesktop(cliArgs, runtime.GOOS, os.Getenv, displayWorks) {
		opened, err := runDesktop(cliArgs.Files)
		if err == nil {
			return
		}
		if opened {
			cli.PrintError(fmt.Sprintf("The window stopped: %v", err))
			os.Exit(1)
		}
		// For example, an X11 server without OpenGL.
		cli.PrintWarning(fmt.Sprintf("Cannot open the window: %v", err))
	}

	if len(cliArgs.Files) == 0 {
		cli.PrintError("No input files specified")
		_ = ctx.PrintUsage(false)
		os.Exit(1)
	}

	// The window names such a file and opens. The terminal stops here.
	if err := checkFiles(cliArgs.Files); err != nil {
		_ = ctx.PrintUsage(false)
		fmt.Println()
		ctx.Errorf("[<files> ...]: %v", err)
		os.Exit(80) // The exit code of Kong for a wrong argument.
	}

	config := processor.DefaultFilterConfig()

	debugLog, err := openDebugLog(cliArgs.Debug)
	if err != nil {
		cli.PrintError(err.Error())
		os.Exit(1)
	}
	if debugLog != nil {
		defer debugLog.Close()
	}
	sink := pool.NewDebugSink(debugLog)
	log := func(format string, args ...any) {
		sink.Logf(format, args...)
	}

	// Route the filter chain's debug output through the same serialised sink.
	config.SetLogger(log)

	if cliArgs.AnalysisOnly {
		if failed := runAnalysisOnly(cliArgs.Files, config, log, pool.ResolveJobs(len(cliArgs.Files), runtime.NumCPU()), cliArgs.Diagnostics); failed > 0 {
			if debugLog != nil {
				debugLog.Close()
			}
			os.Exit(1) //nolint:gocritic // exitAfterDefer: debugLog explicitly closed above
		}
		return
	}

	model := ui.NewModel(cliArgs.Files)

	p := tea.NewProgram(model)
	reportWarnings := make(chan string, len(cliArgs.Files))
	pool.ResetDroppedWarnings()

	runCtx, cancel := context.WithCancel(context.Background())

	jobs := pool.ResolveJobs(len(cliArgs.Files), runtime.NumCPU())

	env := pool.Env{
		Ctx:   runCtx,
		Send:  sendTo(p),
		Files: cliArgs.Files,
		Base:  config,
		Log:   log,
		Jobs:  jobs,
	}
	poolDone := pool.LaunchProcessing(env, cliArgs.Diagnostics, reportWarnings)

	finalModel, runErr := p.Run()

	// p.Run() blocks until tea.Quit, fired on q/ctrl+c and on AllCompleteMsg.
	// Fire cancel() unconditionally: a no-op on natural completion (workers
	// already finished), and on user quit it stops in-flight workers via
	// ctx.Done() so their deferred temp cleanup runs and wg.Wait() completes.
	cancel()

	// Wait for the pool before exiting so cancelled workers can observe ctx,
	// finish deferred cleanup, and report the final failure count.
	failedFiles := <-poolDone
	close(reportWarnings)

	if runErr != nil {
		cli.PrintError(fmt.Sprintf("UI error: %v", runErr))
		if debugLog != nil {
			debugLog.Close()
		}
		os.Exit(1) //nolint:gocritic // exitAfterDefer: debugLog explicitly closed above
	}

	// Persist the completion summary to the normal screen so it survives the
	// alt-screen restore on exit. Only on natural completion (Done == true); an
	// early user quit (q/ctrl+c) leaves Done == false and must skip the print to
	// avoid a misleading "complete" summary. A non-ui.Model also skips.
	if m, ok := finalModel.(ui.Model); ok && m.Done {
		fmt.Fprintln(colorprofile.NewWriter(os.Stdout, os.Environ()), ui.FinalSummary(m))
	}

	for warning := range reportWarnings {
		cli.PrintWarning(warning)
	}
	if dropped := pool.DroppedWarningCount(); dropped > 0 {
		cli.PrintWarning(formatDroppedWarningCount(dropped))
	}

	// Per-file processing failures (excluding cancellation) make the run exit
	// non-zero so scripted callers see the failure. Report, run-record, sidecar,
	// and spectrogram write failures stay warnings and never affect the exit.
	if failedFiles > 0 {
		if debugLog != nil {
			debugLog.Close()
		}
		os.Exit(1) //nolint:gocritic // exitAfterDefer: debugLog explicitly closed above
	}
}

// sendTo adapts a Bubble Tea program to the message function the pools call.
func sendTo(p *tea.Program) func(any) {
	return func(msg any) { p.Send(msg) }
}

func openDebugLog(enabled bool) (*os.File, error) {
	if !enabled {
		return nil, nil
	}

	logFile, err := createDebugLogFile(debugLogPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open debug log %s: %w", debugLogPath, err)
	}
	return logFile, nil
}

func formatDroppedWarningCount(count uint64) string {
	if count == 1 {
		return "1 warning was dropped because the warning channel was full"
	}
	return fmt.Sprintf("%d warnings were dropped because the warning channel was full", count)
}

type analysisOnlyDeps struct {
	stdout              io.Writer
	hasTTY              func() bool
	openMetadata        func(string) (*audio.Metadata, error)
	analyse             func(context.Context, string, *processor.BaseFilterConfig, processor.ProgressCallback) (*processor.AnalysisResult, error)
	printError          func(string)
	writeMarkdownReport func(*processor.RunRecord, report.Timings, string) error
	writeRunRecord      func(*processor.RunRecord, string) error
	writeSidecars       func(*processor.AudioMeasurements, string) error
}

func defaultAnalysisOnlyDeps() analysisOnlyDeps {
	poolDeps := pool.DefaultAnalysisDeps()
	writers := pool.DefaultAnalysisWriters()
	return analysisOnlyDeps{
		stdout:              os.Stdout,
		hasTTY:              isTTY,
		openMetadata:        poolDeps.OpenMetadata,
		analyse:             poolDeps.Analyse,
		printError:          cli.PrintError,
		writeMarkdownReport: writers.Markdown,
		writeRunRecord:      writers.Record,
		writeSidecars:       writers.Sidecars,
	}
}

// runAnalysisOnly performs Pass 1 analysis on each file under a bounded worker
// pool, then displays results to console in input order. Skips full 4-pass
// processing. Returns the number of files whose analysis failed with a real
// (non-cancellation) error.
func runAnalysisOnly(files []string, config *processor.BaseFilterConfig, log func(string, ...any), jobs int, diagnostics bool) int {
	return runAnalysisOnlyWithDeps(files, config, log, jobs, diagnostics, defaultAnalysisOnlyDeps())
}

// runAnalysisOnlyWithDeps drives the analysis-only path with injected
// dependencies for testing. diagnostics gates the bulk diagnostic artefacts (the
// .jsonl sidecars and the input-only spectrogram PNGs). When false the always-on
// set (.md/.json) still writes; only the opt-in sidecars skip. Returns the
// number of files whose analysis failed with a real error; cancellation
// (context.Canceled-wrapped errors and never-started slots) is excluded.
func runAnalysisOnlyWithDeps(files []string, config *processor.BaseFilterConfig, log func(string, ...any), jobs int, diagnostics bool, deps analysisOnlyDeps) int {
	slots := make([]pool.AnalysisSlot, len(files))

	poolDeps := pool.AnalysisDeps{
		Analyse:      deps.analyse,
		OpenMetadata: deps.openMetadata,
	}

	runCtx, cancel := context.WithCancel(context.Background())

	// Spectrogram renders run in background goroutines off the post-pool report
	// loop, mirroring the processing pool. specSem bounds them to the jobs budget
	// shared across ALL files - one semaphore, never one unbounded goroutine per
	// PNG. specWG tracks every render so the function waits for all input-only
	// PNGs before it returns. specCtx is a FRESH context (not runCtx): runCtx is
	// already cancelled by the unconditional cancel() below by the time the report
	// loop runs, so renders launched there must not inherit that cancellation;
	// specCancel fires on return and specWG.Wait() ensures partials are cleaned.
	specSem := make(chan struct{}, jobs)
	var specWG sync.WaitGroup
	specCtx, specCancel := context.WithCancel(context.Background())
	defer func() {
		specWG.Wait()
		specCancel()
	}()

	tty := deps.hasTTY()

	if tty {
		model := ui.NewAnalysisModel(files)
		p := tea.NewProgram(model)

		env := pool.Env{Ctx: runCtx, Send: sendTo(p), Files: files, Base: config, Log: log, Jobs: jobs}
		poolDone := make(chan struct{})
		go func() {
			pool.RunAnalysis(env, slots, poolDeps)
			close(poolDone)
		}()

		if _, err := p.Run(); err != nil {
			deps.printError(fmt.Sprintf("UI error: %v", err))
		}

		// Fire cancel() unconditionally: a no-op on natural completion (workers
		// already finished), and on user quit it stops in-flight workers via
		// ctx.Done() so wg.Wait() completes.
		cancel()

		// Join the pool goroutine before reading results/metas/errs. On user
		// quit p.Run() returns before the pool drains, so waiting here prevents
		// a data race on the shared result slices.
		<-poolDone
	} else {
		// No terminal: one up-front banner, then the pool runs synchronously.
		log("[ANALYSIS] No TTY available, running without progress UI")
		fmt.Fprintf(deps.stdout, "Analysing %d files…\n", len(files))

		env := pool.Env{Ctx: runCtx, Files: files, Base: config, Log: log, Jobs: jobs}
		pool.RunAnalysis(env, slots, poolDeps)

		cancel()
	}

	// Write each file's report to <source-name>-analysis.md in input order
	// after the pool completes. A queued file skipped after cancellation leaves
	// both results[i] and errs[i] nil; a worker cancelled mid-analysis sets
	// errs[i] to a context.Canceled-wrapped error. Both cases are skipped: a
	// user who quit should get no error spew. Real errors still print so
	// per-file failures stay isolated.
	//
	// In no-TTY mode the post-loop prints the one-line confirmation to stdout;
	// in TTY mode the persisted analysis TUI already shows it, so we skip the
	// stdout print to avoid doubling up. The .md report is written in both modes.
	// reportErr serialises the render goroutines' stderr writes. Background
	// spectrogram renders (up to jobs at once) each call deps.printError on
	// failure, an unsynchronised fmt.Fprintf(os.Stderr, ...); a mutex round the
	// call stops two concurrent failures interleaving on the write. The volume of
	// these errors is low, so a mutex fits better than the processing path's
	// buffered warning channel.
	var reportErrMu sync.Mutex
	reportErr := func(msg string) {
		reportErrMu.Lock()
		defer reportErrMu.Unlock()
		deps.printError(msg)
	}

	render := pool.AnalysisRenders{Ctx: specCtx, Sem: specSem, WG: &specWG, ReportErr: reportErr}
	writers := pool.AnalysisWriters{
		Markdown: deps.writeMarkdownReport,
		Record:   deps.writeRunRecord,
		Sidecars: deps.writeSidecars,
	}
	failed := 0
	for i := range files {
		if slots[i].Err != nil {
			if errors.Is(slots[i].Err, context.Canceled) {
				continue
			}
			reportErr(fmt.Sprintf("Analysis failed for %s: %v", files[i], slots[i].Err))
			failed++
			continue
		}

		if slots[i].Result == nil {
			continue // cancelled before analysis ran
		}

		reportPath, written := pool.EmitAnalysisReport(files[i], slots[i].Result, slots[i].Meta, diagnostics, writers, render)
		if !tty && written {
			printAnalysisConfirmation(deps.stdout, files[i], reportPath, slots[i].Result.Measurements)
		}
	}
	return failed
}

// printAnalysisConfirmation writes the styled confirmation line
// "🗸 <source-basename> → <report-basename>" through a colour-aware writer so the
// green check downgrades cleanly on non-colour stdout, then the two light-touch
// verdict lines (Recording stars + label, one-lever Gain advice) computed from
// the Pass-1 INPUT measurements. The .md report stays verdict-free; these lines
// live only on the console, mirroring the analysis TUI. A nil measurements
// (defensive) drops the verdict lines but still prints the confirmation.
func printAnalysisConfirmation(w io.Writer, inputPath, reportPath string, m *processor.AudioMeasurements) {
	icon := lipgloss.NewStyle().Foreground(cli.ColorGreen).Render("🗸")
	cw := colorprofile.NewWriter(w, os.Environ())
	fmt.Fprintf(cw, "%s %s → %s\n", icon, filepath.Base(inputPath), filepath.Base(reportPath))

	if m == nil {
		return
	}
	starStyle := lipgloss.NewStyle().Foreground(cli.ColorOrange)
	labelStyle := lipgloss.NewStyle().Foreground(cli.ColorMuted)
	rec := processor.ComputeRecordingScore(m)
	advice := processor.GainAdvice(m.Loudness.InputTP)
	fmt.Fprintf(cw, "   %s  %s  %s\n",
		labelStyle.Render("Recording"), starStyle.Render(ui.QualityStars(rec.Stars)), rec.Label)
	fmt.Fprintf(cw, "   %s  %s  %s\n",
		labelStyle.Render("Gain     "), ui.GainBar(m.Loudness.InputTP), advice.Message())
}

// isTTY reports whether stdout is connected to a terminal.
func isTTY() bool {
	fileInfo, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return (fileInfo.Mode() & os.ModeCharDevice) != 0
}
