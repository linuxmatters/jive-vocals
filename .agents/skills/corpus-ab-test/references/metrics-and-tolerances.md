# Metrics, Tolerances, and Corpus Reference

## Contents

- [Hard invariants](#hard-invariants)
- [RunRecord JSON field paths](#runrecord-json-field-paths)
- [Measurement axes warning](#measurement-axes-warning)
- [Mode tolerances (neutral versus dsp)](#mode-tolerances-neutral-versus-dsp)
- [FLAC SHA-256 versus decoded PCM MD5](#flac-sha-256-versus-decoded-pcm-md5)
- [Spectrogram three-tier interpretation](#spectrogram-three-tier-interpretation)
- [Batch wall-clock and report timing fields](#batch-wall-clock-and-report-timing-fields)
- [66-file corpus breakdown and torture-test roster](#66-file-corpus-breakdown-and-torture-test-roster)

## Hard invariants

Enforce these checks strictly in both `neutral` and `dsp` modes. Any new violation introduced by the candidate is a regression.

| Check | Field or source | Requirement |
| --- | --- | --- |
| Corpus completeness | Input stem inventory | All 66 expected stems present in both runs with `.flac`, `.json`, and `.md` (plus matching spectrogram PNGs when both runs use `--diagnostics`). |
| Schema version | `schema_version` | Equal to `1`. |
| Finite values | All numeric `RunRecord` leaves | No new `null` (marshalled from `NaN` or `±Inf`) where the baseline had a finite number. |
| Linear normalisation | `normalisation.loudnorm_measured.normalization_type` | Equal to `"linear"`. |
| No dynamic fallback | `normalisation.actual_norm_dynamic` | Equal to `false` (and `normalisation.skipped == false`). |
| Loudness target | `loudness.stages.final.integrated_lufs` | Within `±0.5` LU of `-16.0 LUFS` (tight target: within `±0.2` LU, with `normalisation.within_target == true`). |
| True-peak ceiling | `loudness.stages.final.true_peak_dbtp` | At or below `-1.0 dBTP`. |

**Pre-existing baseline exceedances:** when the baseline already exceeds a numeric bound (for example, a torture-test stem whose baseline `true_peak_dbtp` exceeds `-1.0 dBTP` at the same value as the candidate), `compare_corpus.go` reports it separately from new regressions so unchanged edge cases do not mask real defects. Any worsening beyond the baseline value still counts as a new regression.

## RunRecord JSON field paths

Every path below matches `RunRecord` (`schema_version: 1`) serialised by `internal/processor/runrecord_json.go` and `internal/processor/runrecord_wrap.go`.

### Provenance and loudness

- `run.input_file` (output basename, for example `LMP-85-mark-LUFS-16-processed.flac`), `run.version`, `run.duration_s`, `run.sample_rate_hz`, `run.channels`
- `loudness.target_i_lufs` (`-16`)
- `loudness.stages.{input,filtered,final}.integrated_lufs`
- `loudness.stages.{input,filtered,final}.true_peak_dbtp`
- `loudness.stages.{input,filtered,final}.lra_lu`
- `loudness.stages.{input,filtered,final}.thresh_lufs`
- `loudness.stages.{input,filtered,final}.momentary_lufs`
- `loudness.stages.{input,filtered,final}.short_term_lufs`
- `loudness.stages.{input,filtered,final}.sample_peak_dbfs`
- `loudness.stages.{input,filtered,final}.target_offset_db`

### Dynamics and spectral

- `dynamics.stages.{input,filtered,final}.rms_level_dbfs`
- `dynamics.stages.{input,filtered,final}.peak_level_dbfs`
- `dynamics.stages.{input,filtered,final}.crest_factor_astats_db`
- `dynamics.stages.{input,filtered,final}.dynamic_range_db`
- `dynamics.stages.{input,filtered,final}.rms_trough_dbfs`, `rms_peak_dbfs`, `dc_offset`, `flat_factor`, `zero_crossings_rate`, `entropy`, `number_of_samples`
- `spectral.stages.{input,filtered,final}.centroid_hz`, `spread_hz`, `rolloff_hz`, `flatness`, `entropy`, `kurtosis`, `skewness`, `crest`, `flux`, `slope`, `decrease`, `mean`, `variance`

### Noise floor and regions

- `noise.floor_dbfs`, `noise.floor_source`, `noise.floor_prescan_dbfs`, `noise.floor_astats_dbfs`, `noise.room_tone_detect_level_dbfs`, `noise.voice_activated`, `noise.floored_fraction`, `noise.reduction_headroom_db`
- `regions.room_tone.elected.{start_s,duration_s,measured_floor_dbfs,peak_level_dbfs,crest_factor_db,entropy,spectral_centroid_hz,spectral_flatness,spectral_kurtosis,band_noise_dbfs,band_noise_measured}`
- `regions.room_tone.samples.{input,filtered,final}.{rms_level_dbfs,peak_level_dbfs,crest_factor_db,momentary_lufs,short_term_lufs,true_peak_dbtp,sample_peak_dbfs}` plus nested `spectral.*`
- `regions.speech.elected.region.{start_s,end_s,duration_s}`
- `regions.speech.elected.{rms_level_dbfs,peak_level_dbfs,crest_factor_db,momentary_lufs,short_term_lufs,true_peak_dbtp,sample_peak_dbfs,voicing_density,speech_band_body_rms_dbfs,speech_band_sib_rms_dbfs,speech_bands_measured,score,was_refined}`
- `regions.speech.candidates_summary.{evaluated_count,elected_score}`
- `regions.speech.samples.{input,filtered,final}.{rms_level_dbfs,peak_level_dbfs,crest_factor_db,momentary_lufs,short_term_lufs,true_peak_dbtp,sample_peak_dbfs}` plus nested `spectral.*`
- `regions.gate_statistics.{voiced_low_percentile_dbfs,noise_high_percentile_dbfs,gate_separation_db}`

### Filters, normalisation, intervals, and spectrograms

- `filters.rumble_highpass.{enabled,frequency_hz,poles_count}`
- `filters.bandlimit_lowpass.{enabled,frequency_hz,poles_count}`
- `filters.noise_reduction.{enabled,strength,patch_s,research_s,smooth,afftdn_enabled,afftdn_noise_reduction_db,afftdn_noise_type,afftdn_track_noise,afftdn_noise_floor_db,afftdn_band_noise}`
- `filters.speech_gate.{enabled,threshold_db,ratio,attack_ms,release_ms,range_db,knee,detection}`
- `filters.levelling_compressor.{enabled,threshold_db,ratio,attack_ms,release_ms,makeup_db,knee,mix}`
- `filters.deesser.{enabled,intensity,amount,frequency}`
- `filters.diagnostics.{dynamic_range_db,bandlimit_lowpass_reason,quiet_speech_estimate_dbfs,separation_db,speech_headroom_db,threshold_unclamped_db,clamp_reason,speech_gate_depth_db,narrow_gap,afftdn_enabled,afftdn_noise_floor_db,afftdn_disable_reason,afftdn_noise_type}`
- `normalisation.{input_lufs,input_dbtp,output_lufs,output_dbtp,gain_applied_db,within_target,skipped,requested_target_lufs,effective_target_lufs,linear_mode_forced,actual_norm_dynamic,limiter_enabled,ceiling_dbtp,gain_db,filtered_dbtp,pre_gain_db,limiter_clamped,pass3_filter_prefix,region_measurement_s}`
- `normalisation.loudnorm_measured.{input_integrated_lufs,input_true_peak_dbtp,input_lra_lu,input_thresh_lufs,output_integrated_lufs,output_true_peak_dbtp,output_lra_lu,output_thresh_lufs,target_offset_db,normalization_type}`
- `interval_summary.{count,rms_distribution.{min_dbfs,p10_dbfs,p25_dbfs,p50_dbfs,p75_dbfs,p90_dbfs,max_dbfs},largest_gap_db}`
- `spectrograms[].{kind,stage,path}` (`kind`: `whole`, `roomtone`, or `speech`, and `stage`: `before` or `after`)

## Measurement axes warning

Do not subtract or compare across measurement axes:

- **K-weighted momentary-LUFS (VAD axis):** `noise.floor_dbfs`, `noise.floor_prescan_dbfs`, `noise.room_tone_detect_level_dbfs`, `regions.room_tone.elected.measured_floor_dbfs`, `regions.speech.elected.momentary_lufs`, `regions.*.samples.*.momentary_lufs`, and `regions.gate_statistics.*`.
- **Unweighted `astats` RMS dBFS:** `regions.room_tone.samples.*.rms_level_dbfs`, `regions.speech.samples.*.rms_level_dbfs`, `dynamics.stages.*.rms_level_dbfs`, and `noise.floor_astats_dbfs`.
- **EBU R128 integrated/true-peak/LRA:** `loudness.stages.*.{integrated_lufs,true_peak_dbtp,lra_lu}`.

Always compute a before/after SNR delta on one axis (for example, `regions.speech.samples.final.rms_level_dbfs - regions.room_tone.samples.final.rms_level_dbfs`).

## Mode tolerances (neutral versus dsp)

| Metric group | `neutral` tolerance | `dsp` guidance |
| --- | --- | --- |
| Integrated loudness (`integrated_lufs`) | `<= 0.05 LU` (expect `0.00`) | Enforce the `-16.0 LUFS` hard invariant at `final`, and trace any `filtered` shift to the DSP change. |
| True peak (`true_peak_dbtp`) | `<= 0.05 dBTP` (expect `0.00`) | Enforce `<= -1.0 dBTP` hard invariant at `final`. |
| Loudness range (`lra_lu`) | `<= 0.10 LU` | Check for unintended over-compression or pumping. |
| Dynamics RMS, peak, crest (`*_dbfs`, `*_db`) | `<= 0.05 dB` | Confirm speech crest remains near 8 to 12 dB and shifts align with intent. |
| Spectral centroid and rolloff (`centroid_hz`, `rolloff_hz`) | `<= 1.0 Hz` (or `<= 0.1%`) | Check for unintended dulling or high-frequency harshness. |
| Spectral flatness and entropy | `<= 0.005` | Check that room-tone flatness changes match denoiser intent. |
| Noise floor and gate statistics (`noise.floor_dbfs`, `regions.gate_statistics.*`) | `<= 0.05 dB`, exact `noise.voice_activated` match | Confirm no false `voice_activated` flips and stable VAD separation. |
| Region bounds (`start_s`, `duration_s`, `end_s`) | `0.0 s` (exact match and presence) | Inspect any moved window to confirm speech was not elected as room tone. |
| Region sample RMS (`regions.*.samples.*.rms_level_dbfs`) | `<= 0.05 dB` | Primary quality signal: lower `room_tone.samples.final` RMS with steady `speech.samples.final` RMS is an improvement. |
| Filter booleans and enums (`afftdn_enabled`, `afftdn_noise_type`, `clamp_reason`, `narrow_gap`, `limiter_enabled`, `limiter_clamped`) | Exact match | Verify any state flip traces directly to the intended tuning rule. |
| Filter numeric parameters (`threshold_db`, `range_db`, `afftdn_noise_floor_db`, `deesser.intensity`, `ceiling_dbtp`, `pre_gain_db`) | `<= 0.05 dB` (`<= 0.01` for `deesser.intensity`) | Verify deltas match the expected formula change across affected stems only. |

## FLAC SHA-256 versus decoded PCM MD5

Pair baseline and candidate `.flac` files by input stem, never by exact output filename (a 0.1 LUFS shift can change `LUFS-16` to `LUFS-17`).

1. **SHA-256 match:** the encoded `.flac` files are byte-for-byte identical. No PCM decode is needed.
2. **SHA-256 mismatch, decoded PCM MD5 match:** compare decoded streams with `ffmpeg -v error -i <file> -f md5 -`. When MD5 hashes match, the audio samples are bit-identical and the `.flac` difference is container-only (encoder version tag, seektable, or padding). This is a pass in `neutral` mode.
3. **Decoded PCM MD5 mismatch:** output audio samples differ. In `neutral` mode, inspect `RunRecord` metric deltas and spectrogram tiers to distinguish 1 least-significant bit (LSB) floating-point drift from an unintended filter change. In `dsp` mode, expected on files touched by the modified stage.

## Spectrogram three-tier interpretation

Each processing run with `--diagnostics` produces up to 6 PNGs per stem: `<output-stem>.spectrogram-<kind>-<stage>.png` where `<kind>` is `whole`, `roomtone`, or `speech` and `<stage>` is `before` or `after`. Pair PNGs by `(input_stem, kind, stage)`.

| Tier | Check | Outcome | Action |
| --- | --- | --- | --- |
| Tier 1 | PNG SHA-256 hash | Match | Bit-identical image. Done. |
| Tier 2 | `ffmpeg -i <base.png> -i <cand.png> -lavfi "ssim;psnr" -f null -` | `PSNR = inf` and `SSIM = 1.000000` | Pixels are identical, and the difference is PNG or zlib encoder metadata only. Pass. |
| Tier 2 | Same `ffmpeg` command | Finite PSNR or `SSIM < 1.0` | Real pixel difference. Escalate to Tier 3. |
| Tier 3 | Amplified `blend=all_mode=difference` PNG written to `--diff-dir` | Visual diff generated | Open the diff PNG alongside baseline and candidate PNGs. In `neutral` mode, investigate any real pixel diff (including `-before.png`, which flags a `showspectrumpic` renderer change). In `dsp` mode, verify the bright regions correspond to the intended frequency band or time window. |

## Batch wall-clock and report timing fields

Performance comparisons use two complementary timing sources:

### Batch wall-clock file (`TIMING.txt`)

`just process-corpus` writes `$OUT_DIR/TIMING.txt` alongside the processed outputs with `key=value` metadata for the whole batch:

- `wall_seconds`: total elapsed wall-clock seconds for the 66-file batch
- `files`: number of input recordings processed in the batch
- `flags`: CLI flags passed to `jive-vocals` (for example, `--diagnostics`)

`wall_seconds` is the primary measure of end-to-end throughput and parallel scaling. Verify that both runs used identical `files` and `flags` before comparing `wall_seconds`. Because `--diagnostics` spectrogram rendering shares the worker pool semaphore with audio processing, a run with `--diagnostics` includes spectrogram render time in `wall_seconds`.

### Per-file Markdown report timings

Every `<output-stem>.md` report contains a `## Processing Summary` table (`| Stage | Duration |`) rendered by `internal/report/sections.go`:

- `Pass 1 (analysis)`
- `Pass 2 (filter chain)`
- `Pass 3 (loudnorm measure)`
- `Pass 4 (loudnorm apply)`
- `Adaptation` (present when duration is greater than zero)
- `Real-time factor` (formatted as `<N.N>x`, higher is faster)

Because `jive-vocals` processes multiple files concurrently, per-file Pass 1 through Pass 4 totals reflect CPU-contended durations rather than uncontended single-file time. Use per-pass totals and medians to locate which stage sped up or slowed down, and use `TIMING.txt` `wall_seconds` to measure the actual batch wall-clock speedup.

### Slowdown gating and A/B/A repeatability

- Pass `--max-slowdown-pct <float>` to `compare_corpus.go` to fail automatically when batch wall time or pass totals slow beyond the allowed percentage. When evaluating performance optimisations, set a tight gate (for example, `--max-slowdown-pct 5`, or `0` on a quiet host).
- Without `--max-slowdown-pct`, flag any slowdown above 10% in batch wall time or any single pass on comparable host load.
- For small speedups (under 10%), repeat an A/B/A sequence (baseline, candidate, baseline) on an idle host to separate genuine gains from thermal throttling, frequency scaling, or background scheduler noise.

## 66-file corpus breakdown and torture-test roster

`just fetch-corpus` populates 66 recordings across two manifests (`just/project/testdata.sha256` and `just/project/corpus.sha256`). `fixture-5m.flac` is excluded by `process-corpus` because it is a test fixture rather than a corpus recording.

| Group | Pattern | Count | Notes |
| --- | --- | --- | --- |
| Linux Matters full episodes 68 to 85 | `LMP-{68..85}-{mark,martin,popey}.flac` | 54 | 18 full-length episodes, 3 presenters each. |
| Linux Matters short clips | `LMP-81s-{mark,martin,popey}.flac` | 3 | 81-second integration and demo clips (`testdata.sha256`). `martin` and `popey` exercise low-separation white fallback for `afftdn`. |
| Linux Matters episode 89 | `LMP-89-{mark,martin,popey}.flac` | 3 | Additional 3-presenter full episode. |
| Torture tests (TT-202) | `TT-202-{anna,marius,patrick}.flac` | 3 | External multi-speaker stress recordings. |
| Torture tests (TT-203) | `TT-203-{marius,patrick}.flac` | 2 | External stress recordings. |
| Torture test (BF-08) | `BF-08-stephen.flac` | 1 | High-noise-floor recording where custom `afftdn` lowers the floor by ~7 dB. |
| **Total** | | **66** | 3.28 GiB total input size. |

### Torture-test roster (6 stems)

Always inspect these 6 stems first when reviewing `dsp` changes or edge-case regressions:

1. `BF-08-stephen`
2. `TT-202-anna`
3. `TT-202-marius`
4. `TT-202-patrick`
5. `TT-203-marius`
6. `TT-203-patrick`
