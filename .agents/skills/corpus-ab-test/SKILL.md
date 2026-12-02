---
name: corpus-ab-test
description: "Runs full-corpus A/B regression and performance benchmarks for jive-vocals against a baseline release or build. Use when validating FFmpeg or ffmpeg-statigo upgrades, DSP changes, or pipeline speed optimisations across the 63-file audio corpus."
---

# Corpus A/B Test

Run sequential full-corpus A/B comparisons of `jive-vocals` against a baseline release or local build and verify audio parity, metrics, timings, and spectrograms.

## Decide the test mode first

Classify the change before running the comparison:

- **`neutral` mode:** FFmpeg or `ffmpeg-statigo` upgrades, dependency bumps, build changes, non-DSP refactors, or performance optimisations. Expect bit-identical decoded PCM (or sub-tolerance rounding only), identical filter adaptations, identical region elections, identical spectrogram pixels, and zero audio quality regressions while measuring speedups. Pass `--max-slowdown-pct <N>` when gating runtime regressions.
- **`dsp` mode:** intentional changes to filters, voice-activity detection (VAD), adaptive tuning, limiting, or normalisation. Enforce all hard invariants strictly, and evaluate every metric and visual delta against the design intent.

## Pre-flight checks

Confirm all five prerequisites before running the corpus:

1. **Initialise the FFmpeg submodule (fresh clones):** verify `third_party/ffmpeg-statigo/lib/$(go env GOOS)_$(go env GOARCH)/libffmpeg.a` exists; on a fresh clone, run `just setup` first so `just build` succeeds.
2. **Fetch the corpus:** run `just fetch-corpus` to download and SHA-256 verify all 63 full-length FLAC recordings (3.26 GiB) from `https://jive-testdata.wimpys.world/jive-vocals`.
3. **Check disk space:** ensure at least 6 GiB of free space is available. Two `--diagnostics` corpus runs write processed FLACs, `.md` and `.json` reports, `.jsonl` sidecars, and up to 6 PNG spectrograms per file (~3 GiB per run).
4. **Check host tools:** `just process-corpus` requires `script` (GNU/util-linux or macOS/BSD, to allocate a pseudo-terminal for the processing TUI) and `curl` (already in `flake.nix`, downloads public GitHub release binaries with no authentication required). The supported release floor is `0.5.0`. Releases above `0.5.0` and source builds pass `--diagnostics` automatically (release `0.5.0` passes no report flag).
5. **NixOS fallback for release binaries:** when a downloaded GitHub release binary cannot execute on NixOS without `nix-ld`, build the baseline tag with Nix and place it at the cache path that `just process-corpus <ver>` checks:

```sh
nix build github:linuxmatters/jive-vocals/<ver>
mkdir -p testdata/corpus-<ver>/bin
cp result/bin/jive-vocals testdata/corpus-<ver>/bin/jive-vocals
chmod +x testdata/corpus-<ver>/bin/jive-vocals
```

When `testdata/corpus-<ver>/bin/jive-vocals` is executable and `--version` reports `<ver>`, `just process-corpus <ver>` uses it without downloading from GitHub.

## Run baseline and candidate sequentially

Always run the two corpus passes sequentially. Never run two `just process-corpus` commands in parallel. Both invocations write `<stem>-LUFS-*-processed.*` beside `testdata/*.flac` before moving artefacts into `testdata/corpus-<label>/out/`, so parallel runs race and corrupt outputs.

**Comparing a tagged release against the current working tree:**

```sh
just process-corpus <baseline-ver>
just process-corpus
```

Baseline artefacts land in `testdata/corpus-<baseline-ver>/out/` and candidate artefacts land in `testdata/corpus-source/out/`. `just process-corpus` invokes `just build` automatically for the source run.

**Comparing two local commits or branches:**

1. Check out the baseline commit and run `just process-corpus`.
2. Move the baseline directory out of the source slot:

```sh
mv testdata/corpus-source testdata/corpus-<baseline-label>
```

3. Check out the candidate commit and run `just process-corpus`. Candidate artefacts land in `testdata/corpus-source/out/`.

### Benchmarking discipline

- Run both passes on an idle host (no competing builds, encodes, or heavy background jobs) so CPU scheduling and thermal throttling do not skew timings.
- Account for `--diagnostics` overhead: spectrogram rendering shares the worker pool semaphore with audio processing, so batch wall time includes both when `--diagnostics` is active.
- Repeat an A/B/A sequence (baseline, candidate, baseline) for small speedups (<10%) to confirm the gain exceeds host run-to-run variance.

## Run automated comparison

Compare the two output directories with the bundled comparison CLI (pass `--max-slowdown-pct <N>` to fail when runtime slows beyond a percentage threshold):

```sh
go run .agents/skills/corpus-ab-test/scripts/compare_corpus.go \
  --mode <neutral|dsp> \
  --diff-dir <dir> \
  --report <path> \
  testdata/corpus-<baseline>/out \
  testdata/corpus-source/out
```

The script verifies four layers across all 63 input stems:

1. **Hard invariants (strict in both modes):** complete 63-stem pairing, `schema_version: 1`, no new `null` (non-finite) metrics, linear normalisation (`normalization_type == "linear"`, `actual_norm_dynamic == false`), integrated loudness within target around `-16.0 LUFS`, and final true peak at or below `-1.0 dBTP`. Pre-existing baseline exceedances (such as an unchanged torture-test true-peak overshoot) are reported separately from new regressions.
2. **RunRecord metrics and FLAC/PCM parity:** checks loudness, dynamics, spectral, noise, region, filter, and normalisation deltas against mode tolerances. Compares `.flac` SHA-256 hashes first, then decodes mismatches to raw PCM MD5 so container metadata differences do not mask bit-identical audio.
3. **Batch wall-clock and pass timings:** compares `TIMING.txt` batch wall-clock duration (`wall_seconds`) when present alongside per-file `Pass 1` through `Pass 4` durations and `Real-time factor` from each `.md` report, gated by `--max-slowdown-pct` when supplied.
4. **Three-tier spectrogram comparison:** pairs `<kind>-<stage>` PNGs by input stem and escalates through (a) PNG SHA-256 exact match, (b) `ffmpeg` `ssim` and `psnr` to separate metadata-only changes (`PSNR = inf`, `SSIM = 1.0`) from real pixel changes, and (c) amplified `blend=all_mode=difference` diff PNGs written to `--diff-dir`.

## Visual inspection and cleanup

- When `--diff-dir` contains diff PNGs, inspect them alongside the matching baseline and candidate spectrograms before reporting a pass or failure.
- On `dsp` runs, spot-check the 6 torture-test stems (listed in `references/metrics-and-tolerances.md`) even when all hard invariants pass.
- Do not delete `testdata/corpus-*` (~6 GiB) without checking policy. Follow any explicit cleanup instruction from the user, or ask whether to keep or remove `testdata/corpus-*` once you deliver the comparison report.

## Anti-patterns

- Running baseline and candidate `just process-corpus` jobs in parallel (races on `testdata/*.flac` side-by-side outputs).
- Matching artefacts across runs by exact output filename instead of input stem (a small loudness shift can change `LUFS-16` to `LUFS-17` in the filename).
- Calling a `.flac` SHA-256 mismatch an audio regression without checking decoded PCM MD5 (encoder version strings and padding differ across FFmpeg builds while PCM samples stay identical).
- Calling a spectrogram PNG SHA-256 mismatch a visual regression without checking `psnr` and `ssim` (zlib or PNG metadata can change while pixels stay identical).
- Running `go build` directly instead of `just build` or `just process-corpus` (omits CGO flags and version ldflags).
- Subtracting or comparing metrics across measurement axes (momentary-LUFS noise floor versus unweighted `astats` RMS room tone).

## Supporting files

- `references/metrics-and-tolerances.md`: Read `references/metrics-and-tolerances.md` when interpreting metric deltas, `TIMING.txt` and pass timings, tuning thresholds, or checking the torture-test roster.
- `scripts/compare_corpus.go`: Standalone comparison script (`//go:build ignore`), run via `go run .agents/skills/corpus-ab-test/scripts/compare_corpus.go`.
