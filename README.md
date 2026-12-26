<p align="center">
  <a href="https://linuxmatters.sh/jive/vocals/"><picture><source media="(prefers-color-scheme: dark)" srcset="pages/hero-dark.svg"><img src="pages/hero-light.svg" alt="Jive Vocals"></picture></a>
</p>

<!-- tailor:social-links:start -->
<p align="center">
  <a href="https://bsky.app/profile/wimpys.world"><picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/linuxmatters/jive-vocals/social-assets/link-bluesky-dark.svg"><img src="https://raw.githubusercontent.com/linuxmatters/jive-vocals/social-assets/link-bluesky-light.svg" alt="Bluesky"></picture></a>
  <a href="https://wimpysworld.social/@martin"><picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/linuxmatters/jive-vocals/social-assets/link-mastodon-dark.svg"><img src="https://raw.githubusercontent.com/linuxmatters/jive-vocals/social-assets/link-mastodon-light.svg" alt="Mastodon"></picture></a>
  <a href="https://linkedin.com/in/martinwimpress"><picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/linuxmatters/jive-vocals/social-assets/link-linkedin-dark.svg"><img src="https://raw.githubusercontent.com/linuxmatters/jive-vocals/social-assets/link-linkedin-light.svg" alt="LinkedIn"></picture></a>
</p>
<!-- tailor:social-links:end -->

<!-- tailor:social-community:start -->
<p align="center">
  <a href="https://t.me/joinchat/Plfd07auVLayNLBD"><picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/linuxmatters/jive-vocals/social-assets/community-dark.svg"><img src="https://raw.githubusercontent.com/linuxmatters/jive-vocals/social-assets/community-light.svg" alt="Telegram community"></picture></a>
</p>
<!-- tailor:social-community:end -->

> Formerly known as Jivetalking.

Raw microphone recordings into broadcast-ready audio. Drop them in the window, choose **Polish**, and press the button. No configuration, and no surprises.

Your files emerge at -16 LUFS / -1 dBTP, the loudness standard for spoken-word podcasts, with room rumble, background hiss, clicks, and harsh sibilance sorted automatically. Multiple files process in parallel, and you watch each voice improve. Jive Vocals is a desktop application on Linux and macOS, and a terminal command everywhere, including Windows. This is not how audio tools usually work, and that is rather the point.

https://github.com/user-attachments/assets/478b9769-e9c0-422f-bd51-03c445a4fb90

<p align="center">
  <picture><source media="(prefers-color-scheme: dark)" srcset="pages/screenshots/polish-dark.webp"><img src="pages/screenshots/polish-light.webp" width="100%" alt="The Polish workspace with three finished recordings. Each one shows its waveform, star rating and measurements before and after."></picture>
</p>

<table align="center">
  <tr>
    <td width="33%"><picture><source media="(prefers-color-scheme: dark)" srcset="pages/screenshots/add-dark.webp"><img src="pages/screenshots/add-light.webp" width="100%" alt="Three recordings in the window, each with a waveform above a spectrogram."></picture></td>
    <td width="33%"><picture><source media="(prefers-color-scheme: dark)" srcset="pages/screenshots/analyse-dark.webp"><img src="pages/screenshots/analyse-light.webp" width="100%" alt="The Analyse workspace, with advice, a star rating and measurements for each recording."></picture></td>
    <td width="33%"><picture><source media="(prefers-color-scheme: dark)" srcset="pages/screenshots/working-dark.webp"><img src="pages/screenshots/working-light.webp" width="100%" alt="The Polish workspace during a run, with the passes and the value of each filter for three recordings."></picture></td>
  </tr>
  <tr>
    <td align="center">Drop in the recordings</td>
    <td align="center">See how to record the next one better</td>
    <td align="center">Watch each filter fit the voice</td>
  </tr>
</table>

## Features

- **Desktop application**: drop in the recordings, analyse or polish them, and compare each voice before and after. The window speaks 13 languages and follows your light or dark theme.
- **Terminal version**: `--headless` does the same work, with the same files, for servers and for people who prefer a terminal.
- **Adaptive four-pass pipeline**: analyses each recording before setting compressor thresholds, noise reduction, speech gate, and de-esser parameters.
- **Automatic spoken-word clean-up**: removes room rumble, background hiss, clicks, and harsh sibilance without manual tuning.
- **Broadcast loudness normalisation**: outputs matched `-16 LUFS` / `-1 dBTP` masters while preserving the source sample rate automatically.
- **Parallel multi-presenter processing**: processes multiple files at once with live progress, the filters that it chose, and Recording and Processed star ratings.
- **Empirical Markdown reports**: writes every measurement and adapted filter setting beside each output file.
- **Analysis-only and diagnostics modes**: check recordings before committing to a take (**Analyse** in the window, `-a` in the terminal), or emit before/after spectrograms and interval sidecars (`--diagnostics`).
- **Self-contained binary**: embeds static FFmpeg libraries for Linux (`amd64`, `arm64`), macOS (`x86_64`, Apple Silicon), and Windows (`amd64`).

<!-- tailor:social-stats:start -->
<p align="center">
  <a href="https://github.com/linuxmatters/jive-vocals/pulse"><picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/linuxmatters/jive-vocals/social-assets/stats-dark.svg"><img src="https://raw.githubusercontent.com/linuxmatters/jive-vocals/social-assets/stats-light.svg" alt="Jive Vocals statistics"></picture></a>
</p>
<!-- tailor:social-stats:end -->

## Install

First-party signed package repositories are published for Linux, macOS, and Windows through [wimpys.world](https://wimpys.world/). Choose your platform below for setup instructions and automatic updates.

<!-- tailor:social-packages:start -->
<p align="center">
  <a href="https://apt.wimpys.world/#jive-vocals"><picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/linuxmatters/jive-vocals/social-assets/pkg-apt-dark.svg"><img src="https://raw.githubusercontent.com/linuxmatters/jive-vocals/social-assets/pkg-apt-light.svg" alt="Debian and Ubuntu"></picture></a>
  <a href="https://rpm.wimpys.world/#jive-vocals"><picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/linuxmatters/jive-vocals/social-assets/pkg-rpm-dark.svg"><img src="https://raw.githubusercontent.com/linuxmatters/jive-vocals/social-assets/pkg-rpm-light.svg" alt="Fedora and openSUSE"></picture></a>
  <a href="https://pkg.wimpys.world/#jive-vocals"><picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/linuxmatters/jive-vocals/social-assets/pkg-pkg-dark.svg"><img src="https://raw.githubusercontent.com/linuxmatters/jive-vocals/social-assets/pkg-pkg-light.svg" alt="Arch Linux"></picture></a>
  <br>
  <a href="https://brew.wimpys.world/#jive-vocals"><picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/linuxmatters/jive-vocals/social-assets/pkg-brew-dark.svg"><img src="https://raw.githubusercontent.com/linuxmatters/jive-vocals/social-assets/pkg-brew-light.svg" alt="macOS (Homebrew)"></picture></a>
  <a href="https://scoop.wimpys.world/#jive-vocals"><picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/linuxmatters/jive-vocals/social-assets/pkg-scoop-dark.svg"><img src="https://raw.githubusercontent.com/linuxmatters/jive-vocals/social-assets/pkg-scoop-light.svg" alt="Windows (Scoop)"></picture></a>
  <a href="https://nix.wimpys.world/#jive-vocals"><picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/linuxmatters/jive-vocals/social-assets/pkg-nix-dark.svg"><img src="https://raw.githubusercontent.com/linuxmatters/jive-vocals/social-assets/pkg-nix-light.svg" alt="Nix and NixOS"></picture></a>
</p>
<!-- tailor:social-packages:end -->

The Linux packages and binaries need glibc 2.39 or later, for example Ubuntu 24.04, Debian 13, or Fedora 40. The window also needs X11, or XWayland on a Wayland desktop. The packages recommend its libraries, so a server that only uses the terminal can leave them out:

```shell
sudo apt install --no-install-recommends jive-vocals
```

<details>
<summary><strong>Flatpak</strong> - install the file from a release</summary>

Download `jive-vocals-<version>-<arch>.flatpak` from the [releases](https://github.com/linuxmatters/jive-vocals/releases), then install it. It can read and write your files, and it has no access to the network or to sound.

```shell
flatpak install --user jive-vocals-*.flatpak
flatpak run sh.linuxmatters.jive-vocals --headless presenter1.flac
```

</details>

<details>
<summary><strong>macOS application</strong> - install the application from a release</summary>

Download `jive-vocals-<version>-macos-arm64.zip` for Apple silicon, or `jive-vocals-<version>-macos-amd64.zip` for Intel, from the [releases](https://github.com/linuxmatters/jive-vocals/releases). Open it and move **Jive Vocals** to Applications.

The application has no Apple developer signature, so macOS blocks the first start. Open **System Settings**, then **Privacy & Security**, and choose **Open Anyway**.

</details>

<details>
<summary><strong>Any platform (<code>bin</code>)</strong> - install and update the release binary directly</summary>

[bin](https://github.com/marcosnils/bin) installs and updates the release binary:

```shell
bin install github.com/linuxmatters/jive-vocals
```

</details>

<!-- tailor:social-sponsors:start -->
<p align="center">
  <a href="https://github.com/sponsors/flexiondotorg"><picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/linuxmatters/jive-vocals/social-assets/sponsors-dark.svg"><img src="https://raw.githubusercontent.com/linuxmatters/jive-vocals/social-assets/sponsors-light.svg" alt="Jive Vocals sponsors"></picture></a>
</p>
<!-- tailor:social-sponsors:end -->

## Quick start

1. Open **Jive Vocals** from your application menu, or run `jive-vocals`.
2. Drop in one recording from each presenter.
3. Choose **Polish** at the top left, then press the button in the middle of the top bar.

The finished audio and its report appear beside each recording. Your own files never change.

### Typical workflow

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="wiki/diagrams/creator-workflow-dark.png">
  <img src="wiki/diagrams/creator-workflow-light.png" alt="Creator workflow from separate recordings to a finished podcast">
</picture>

Each presenter records a separate FLAC file. Jive Vocals processes those files to matched `-16 LUFS` levels so you can import them into your editor, trim and arrange the episode, and export the master.

## Quality ratings

When a file finishes, the window and the terminal show two star ratings: **Recording** (your source capture, the one that varies) and **Processed** (the output against the `-16 LUFS` target, almost always five stars). The pair tells the story: a two-star capture taken to a five-star master.

Read the [Usage guide](https://github.com/linuxmatters/jive-vocals/wiki/Usage#quality-ratings) in the wiki for the three axes behind the Recording score and what a low star is telling you to fix.

## In the terminal

The terminal version does the same work and writes the same files. Use it on a server, in a script, on Windows, or because you prefer it.

```bash
jive-vocals --headless LMP-81s-mark.flac LMP-81s-martin.flac LMP-81s-popey.flac
```

<!-- tailor:social-demo:start -->
<p align="center">
  <picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/linuxmatters/jive-vocals/social-assets/demo-dark.svg"><img src="https://raw.githubusercontent.com/linuxmatters/jive-vocals/social-assets/demo-light.svg" alt="Jive Vocals demo"></picture>
</p>
<!-- tailor:social-demo:end -->

> [!IMPORTANT]
> `jive-vocals <files>` now opens the window with the files in its list, and waits for you to start. Add `--headless` to process them in the terminal, as earlier versions did, and update your scripts. It needs a terminal, so cron and CI jobs on Linux must supply one with `script -qec`.

When the files finish, the terminal shows the measurements before and after, with both star ratings:

[![Jive Vocals completion summary showing Recording and Processed quality star ratings](pages/quality-ratings.png)](pages/quality-ratings.png)

```bash
jive-vocals [flags] <files...>
```

| Flag | Description |
| --- | --- |
| `--headless` | Process the files in the terminal instead of opening the window |
| `-v, --version` | Show version and exit |
| `-a, --analysis-only` | Run Pass 1 analysis only, show Recording stars and gain advice, and skip audio output |
| `-d, --debug` | Write debug logging to `jive-vocals-debug.log` |
| `--diagnostics` | Emit before/after spectrogram PNGs plus `.intervals.jsonl` and `.candidates.jsonl` sidecars |

`--analysis-only`, `--debug` and `--diagnostics` also use the terminal, and so does every command on Windows, in an SSH session on macOS, or without a display.

```bash
# Open the window with recordings in its list
jive-vocals presenter1.flac presenter2.flac

# Process multiple presenters in parallel in the terminal
jive-vocals --headless presenter1.flac presenter2.flac presenter3.flac

# Inspect recordings and get input-gain advice without processing
jive-vocals -a presenter1.flac presenter2.flac

# Process every FLAC file in the current directory
jive-vocals --headless *.flac

# Emit before/after spectrograms and interval sidecars
jive-vocals --diagnostics presenter1.flac
```

Every processed file receives a matching Markdown report (`<name>-LUFS-16-processed.md`) recording all measurements and adapted filter settings. Analysis-only mode writes `<input>-analysis.md`. See [Usage](https://github.com/linuxmatters/jive-vocals/wiki/Usage) in the wiki for the window, analysis-only mode, gain advice, diagnostics, and exit codes.

## Documentation

Full guides and technical references live in the [Jive Vocals wiki](https://github.com/linuxmatters/jive-vocals/wiki):

- [Usage](https://github.com/linuxmatters/jive-vocals/wiki/Usage): the window, quality ratings, analysis-only mode, gain advice, diagnostics, and exit codes.
- [Pipeline](https://github.com/linuxmatters/jive-vocals/wiki/Pipeline): four-pass architecture, Pass 2 filter order, voice-activity detection, adaptive tuning, and linear loudness normalisation.
- [Inspiration](https://github.com/linuxmatters/jive-vocals/wiki/Inspiration): the classic broadcast hardware lessons behind Jive Vocals.
- [Levelator Comparison](https://github.com/linuxmatters/jive-vocals/wiki/Levelator-Comparison): how Jive Vocals compares to The Levelator.
- [Audio Metrics Reference](https://github.com/linuxmatters/jive-vocals/wiki/Audio-Metrics-Reference): objective metric definitions, FFmpeg computations, and loudness standards.
- [Normalisation Tuning](https://github.com/linuxmatters/jive-vocals/wiki/Normalisation-Tuning): corpus-derived limiter and `loudnorm` constants.
- [Development](https://github.com/linuxmatters/jive-vocals/wiki/Development): building from source, Tailor integration, and bounded worker execution.

## Development

Building from source requires Go, Nix, and CGO support:

```bash
nix develop     # enter development shell with FFmpeg dependencies
just setup      # initialise submodules and download static FFmpeg libraries
just build      # build with CGO and version injection (never use go build directly)
just run        # build and open the window
just test       # run hermetic unit tests
just install    # install to ~/.local/bin
```

Read [Development](https://github.com/linuxmatters/jive-vocals/wiki/Development) in the wiki for Tailor integration and worker concurrency details, and [AGENTS.md](AGENTS.md) for the full source layout and filter specifications.

## Support and contributing

Read [Support](SUPPORT.md) for help and [Contributing](CONTRIBUTING.md) before submitting a change.

<!-- tailor:social-stars:start -->
<p align="center">
  <a href="https://github.com/linuxmatters/jive-vocals"><picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/linuxmatters/jive-vocals/social-assets/stars-dark.svg"><img src="https://raw.githubusercontent.com/linuxmatters/jive-vocals/social-assets/stars-light.svg" alt="Jive Vocals star history"></picture></a>
</p>
<!-- tailor:social-stars:end -->

<!-- tailor:social-contributors:start -->
<p align="center">
  <a href="https://github.com/linuxmatters/jive-vocals/graphs/contributors"><picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/linuxmatters/jive-vocals/social-assets/contributors-dark.svg"><img src="https://raw.githubusercontent.com/linuxmatters/jive-vocals/social-assets/contributors-light.svg" alt="Jive Vocals contributors"></picture></a>
</p>
<!-- tailor:social-contributors:end -->

<!-- tailor:social-footer:start -->
<p align="center">
  <a href="https://tailor.wimpys.world"><picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/linuxmatters/jive-vocals/social-assets/footer-dark.svg"><img src="https://raw.githubusercontent.com/linuxmatters/jive-vocals/social-assets/footer-light.svg" alt="Fitted by Tailor"></picture></a>
</p>
<!-- tailor:social-footer:end -->
