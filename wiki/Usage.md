# Usage

In-depth guide to driving Jive Vocals and reading what it produces. For the basic flag table and first-run examples, see the [README](https://github.com/linuxmatters/jive-vocals#in-the-terminal). For the pipeline itself, see [Pipeline](Pipeline).

## The Window

On Linux and macOS, Jive Vocals opens a window. It has two workspaces, and both show all your recordings at once, one below the other:

- **Analyse** measures each recording and writes its analysis report. It rates the capture and tells you what to change for the next recording. Hold the pointer on the advice to see the reasons. It never makes audio.
- **Polish** processes each recording and writes the finished audio and its report. It shows the four passes and the value that each filter chose for every recording. Then it shows the sound before and after, side by side.

<picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/linuxmatters/jive-vocals/main/pages/screenshots/add-dark.webp"><img src="https://raw.githubusercontent.com/linuxmatters/jive-vocals/main/pages/screenshots/add-light.webp" width="100%" alt="Three recordings in the window, each with a waveform above a spectrogram."></picture>

Each recording is a waveform above a spectrogram. The waveform shows how loud the voice is. The spectrogram shows its frequencies, from low at the bottom to high at the top, and bright means loud. Raw sound is blue, and finished sound is pink. Both use the same scale.

The noise floor of a quiet recording can rise, because the whole recording becomes louder. **Voice above noise** shows how much clearer the voice is.

### Analyse

<picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/linuxmatters/jive-vocals/main/pages/screenshots/analyse-dark.webp"><img src="https://raw.githubusercontent.com/linuxmatters/jive-vocals/main/pages/screenshots/analyse-light.webp" width="100%" alt="The Analyse workspace, with advice, a star rating and measurements for each recording."></picture>

To test your setup, record a minute of speech, open it and press **Analyse**. Then select the copy button beside the stars, and paste the report into a chat or a document. It has the rating, what to change first, and the measurements, as Markdown text in the language of the window. In **Polish**, the report also has the rating and the measurements of the finished sound, its file name and the filter settings.

### Polish

During a run, each recording shows its four passes and its filter chain:

<picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/linuxmatters/jive-vocals/main/pages/screenshots/working-dark.webp"><img src="https://raw.githubusercontent.com/linuxmatters/jive-vocals/main/pages/screenshots/working-light.webp" width="100%" alt="The Polish workspace during a run, with the passes and the value of each filter for three recordings."></picture>

Then it shows the sound and the measurements before and after:

<picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/linuxmatters/jive-vocals/main/pages/screenshots/polish-dark.webp"><img src="https://raw.githubusercontent.com/linuxmatters/jive-vocals/main/pages/screenshots/polish-light.webp" width="100%" alt="The Polish workspace with three finished recordings. Each one shows its waveform, star rating and measurements before and after."></picture>

When a recording finishes in **Polish**, new buttons appear at the top right:

- The drag button, for example **Drag 3 files**, is only on Linux. It holds all the finished files. Drag it onto the window of Jive Studio, and Jive Studio opens a new project with them. It also works with other X11 programs that take audio files. `Esc` cancels.
- The folder button shows the finished files in your file manager. It is on Linux and macOS. Use it for a program that does not take the files directly.

### Recordings, keys and language

Add recordings with drag and drop, with the **+** button, or on the command line. Then press the button in the middle of the top bar. A recording that you add during a run waits for the next run. If you quit during a run, Jive Vocals asks first.

| Keys | Action |
|------|--------|
| `Ctrl+O` | Add recordings |
| `Ctrl+1`, `Ctrl+2` | Analyse, Polish |
| `Up`, `Down` | Choose a recording |
| `Ctrl+C` | Copy the report of the recording |
| `Delete` | Remove the recording from the list |
| `Tab`, then `Space` or `Enter` | Use any button |
| `F1` | Help |
| `Ctrl+Q` | Quit |

On macOS, use `Command` instead of `Ctrl`.

The window uses the language of your desktop if it has that language, and otherwise English. To choose another, select the globe at the top right. Reports and file names stay in English.

## The Terminal

`jive-vocals <files>` opens the window with the files in its list. Add `--headless` to process them in the terminal instead, as versions before the window did:

```bash
jive-vocals --headless presenter1.flac presenter2.flac
```

Processing needs a terminal. A cron or CI job on Linux has none, so supply one:

```bash
script -qec 'jive-vocals --headless presenter1.flac' /dev/null
```

These also use the terminal: `--analysis-only`, `--diagnostics`, `--debug`, every command on Windows, an SSH session on macOS, a Mac without a screen that is awake, and a Linux computer without an X11 display or its graphics libraries.

The files are the same from the window and from the terminal. The Flatpak accepts the same flags after `flatpak run sh.linuxmatters.jive-vocals`.

## Quality Ratings

When a file finishes, Jive Vocals shows two star ratings. In the window, they are above the waveforms. In the terminal, they are in the completion box:

```
Jive Vocals 🗣️

╭──────────────────────────────────────────╮
│ Processing 3 files, 3 complete, 0 failed │
╰──────────────────────────────────────────╯

 🗸 LMP-83-mark-LUFS-16-processed.flac
╭──────────────────────────────────────────╮
│ Time        02:31  ·  ⚡ 19.0×           │
│ Loudness    -35.2 → -16.1 LUFS  Δ +19.1  │
│ True peak    -6.2 →  -1.7 ㏈TP  Δ  +4.5  │
│ Dynamics     15.0 →  13.3 LU    Δ  -1.7  │
│ Noise floor < -96 ㏈                     │
│ Recording   ★★★★☆  Great                 │
│ Processed   ★★★★★  Excellent             │
╰──────────────────────────────────────────╯
 🗸 LMP-83-martin-LUFS-16-processed.flac
╭──────────────────────────────────────────╮
│ Time        02:38  ·  ⚡ 18.1×           │
│ Loudness    -27.8 → -16.0 LUFS  Δ +11.8  │
│ True peak    -4.5 →  -1.8 ㏈TP  Δ  +2.7  │
│ Dynamics     14.7 →  12.0 LU    Δ  -2.7  │
│ Noise floor -91 ㏈                       │
│ Recording   ★★★★☆  Great                 │
│ Processed   ★★★★★  Excellent             │
╰──────────────────────────────────────────╯
 🗸 LMP-83-popey-LUFS-16-processed.flac
╭──────────────────────────────────────────╮
│ Time        02:43  ·  ⚡ 17.6×           │
│ Loudness    -29.8 → -16.0 LUFS  Δ +13.8  │
│ True peak    -0.1 →  -1.3 ㏈TP  Δ  -1.2  │
│ Dynamics     12.3 →   8.9 LU    Δ  -3.4  │
│ Noise floor -86 ㏈                       │
│ Recording   ★★☆☆☆  Fair                  │
│ Processed   ★★★★★  Excellent             │
╰──────────────────────────────────────────╯
```

**Recording** grades your source capture, the raw audio you fed in. This is the one that varies, and the one you can act on. **Processed** grades the output against the -16 LUFS broadcast target, and it is usually five stars, because hitting that target is Jive Vocals' job and it reliably does. Side by side, the pair tells the story: we took your two-star capture to a five-star master.

The Recording score looks at three things, in plain terms:

- **Clean:** low background hiss and a healthy gap between your voice and the room
- **Headroom:** no clipping; a capture recorded too hot scores zero here
- **Level:** recorded at a sensible loudness, without wild swings

Scores run 1 to 5 stars (Poor, Fair, Good, Great, Excellent). The scale is grounded on a real podcast corpus, so the stars mean something rather than being plucked from the air.

A low Recording star is a hint to improve the capture next time: record in a quieter room, back the gain off so peaks do not clip, and get the level up if it is too quiet. Either way, Jive Vocals still rescues the file to a broadcast-ready master.

## Analysis-Only Mode

Pass `--analysis-only` to run only Pass 1 analysis in the terminal. **Analyse** does the same in the window. It writes a Markdown analysis report (`<input>-analysis.md`) next to each input and shows the Recording stars plus gain advice on screen, without producing any processed audio. Useful for quickly understanding what Jive Vocals sees in your recordings, diagnosing setup problems, or checking whether a file needs processing at all.

The analysis report covers:

- **Loudness & dynamics**: integrated LUFS, true peak, loudness range, crest factor
- **Room tone & speech detection**: a single voice-activity detector splits speech from silence; the best-scoring speech region is elected for speech-aware metrics and the longest quiet stretch profiles the noise floor; voice-activated recording detected automatically from the digital-silence fraction (Riverside, Zencastr)
- **Derived measurements**: noise floor, gate baseline, noise-to-speech headroom
- **Filter adaptation**: the exact parameters Jive Vocals would apply, including highpass frequency, gate threshold, NR settings, de-esser intensity, and levelling-compressor configuration
- **Spectral summary**: full spectral characterisation with objective metric definitions

### Gain advice

Analysis mode is the place to fix your capture before you commit to a take. Alongside the Recording stars, each file gets a single-line verdict and a five-cell thermometer bar that fills with your input true peak, running cyan (quiet) through green (well set) to red (clipping):

```
Jive Vocals 🗣️

╭─────────────────────────────────────────╮
│ Analysing 3 files, 3 complete, 0 failed │
╰─────────────────────────────────────────╯

 🗸 LMP-83-mark.flac → LMP-83-mark-flac-analysis.md
   Recording  ★★★★☆  Great
   Gain       ▰▰▰▱▱  Level well set. Peaks at -6.2 ㏈TP. No action required.

 🗸 LMP-83-martin.flac → LMP-83-martin-flac-analysis.md
   Recording  ★★★★☆  Great
   Gain       ▰▰▰▱▱  Level well set. Peaks at -4.5 ㏈TP. No action required.

 🗸 LMP-83-popey.flac → LMP-83-popey-flac-analysis.md
   Recording  ★★☆☆☆  Fair
   Gain       ▰▰▰▰▱  Hot. Peaks at -0.1 ㏈TP. Lower input gain ~6 ㏈.
```

The verdict reads `Interpretation. Level. Advice.` and keys off the input true peak alone, with a target of -6 ㏈TP:

| State | Input true peak | Advice |
|-------|-----------------|--------|
| **Clipping** | ≥ 0 ㏈TP | Lower input gain by the stated amount |
| **Hot** | -1 to 0 ㏈TP | Lower input gain by the stated amount |
| **Well set** | -12 to -1 ㏈TP | No action required |
| **Quiet** | < -12 ㏈TP | Raise input gain by the stated amount |

The stars and the gain advice are only on the screen: the Markdown report stays empirical and verdict-free.

## Diagnostics

`--diagnostics` writes extra artefacts beside the report for sweeps and before/after comparison. It changes no DSP, so the processed audio is byte-identical with the flag on or off; it only adds FFmpeg passes to render the extras. The flag emits:

- **Before/after spectrogram PNGs**, named `<name>-LUFS-NN-processed.spectrogram-<kind>-<stage>.png`. `<kind>` is `whole`, `roomtone`, or `speech`; `<stage>` is `before` or `after`. Each before/after pair shares identical dimensions and scales for an honest side-by-side. Analysis-only emits `input` spectrograms (no "after"). The Markdown report links them in a `## Spectrograms` section.
- **Interval sidecars** `<name>.intervals.jsonl` and `<name>.candidates.jsonl`, the raw 250 ms interval samples and the scored speech candidates. The report's inline summaries cover the common case, so these are only needed for deep analysis.

## Exit Codes

For scripts and batch runs: `jive-vocals` exits 0 on success and 1 when any file fails to process or analyse. Quitting early with `q` or `Ctrl+C` exits 0. The window exits 0 when you close it, even if a file failed. Failures writing the report, sidecars, or spectrograms print warnings but leave the exit code untouched.
