# Development

Building, testing, and validating Jive Vocals from source. For the full source tree, filter specifications, and agent instructions, see [AGENTS.md](https://github.com/linuxmatters/jive-vocals/blob/main/AGENTS.md).

## Build and test

Building requires Go, Nix, and CGO support for static FFmpeg libraries:

```bash
# Enter development shell (FFmpeg dependencies provided)
nix develop

# Initialise submodules and download static FFmpeg libraries
just setup

# Build (never use go build directly - requires CGO + version injection)
just build

# Build and open the window, with recordings if you name them
just run

# Run unit tests
just test

# Run read-only linters and vulnerability checks
just lint

# Run integration tests (fetches short R2 demo fixtures)
just integrationtest

# Install to ~/.local/bin
just install
```

## Packages

GoReleaser makes the deb, rpm and Arch packages from `.goreleaser.yaml`. The scripts in `packaging/` make the other two:

- `flatpak.sh` puts the files of the deb in a Flatpak. `verify-flatpak.sh` installs it, processes a recording in the terminal and in the window, and opens the file chooser.
- `macos.sh` puts the executable in an application bundle with an ad-hoc signature, then runs `--version` from inside it.

The build job runs both for each pull request and keeps the packages as artefacts of the run.

## Bounded worker execution

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/wiki/linuxmatters/jive-vocals/diagrams/worker-execution-dark.png">
  <img src="https://raw.githubusercontent.com/wiki/linuxmatters/jive-vocals/diagrams/worker-execution-light.png" alt="Bounded worker execution in processing and analysis-only modes">
</picture>

The worker pool bounds concurrent file execution to `min(NumCPU, files)` in both processing and analysis-only modes. Processing writes audio, reports, and run records inside each file worker. Analysis-only writes reports in input order after the pool returns. Both modes share the `NumCPU` semaphore for Pass 1 band decodes and wait for optional `--diagnostics` spectrogram renders before exit.

## Tailor integration

The root `justfile` imports the managed Tailor commands with Go, CGO, and `ffmpeg-statigo` enabled in `.tailor.yml`.

- Use `just build`, `just test`, and `just lint` for local quality checks.
- The build also writes the versioned root binary through `just/project/build.sh` with the project flags.
- Default unit tests remain hermetic. The optional `testdata/justfile` keeps audio integration tests and full-corpus validation separate.
- `just lint` checks without changing source and includes local `govulncheck`. Use `just lint correct` only when you intend to tidy modules and format source.
- The pinned GitHub Actions SARIF scan and release workflows remain repository-owned. The root `release` recipe overrides the generic recipe and keeps unprefixed `X.Y.Z` tags.
- Run `just setup` explicitly to update the `ffmpeg-statigo` submodule and download libraries. Quality commands never run setup.
- The Nix shell imports managed packages and hooks alongside the Go toolchain and native dependencies.
- `.envrc` watches the Nix fragments and keeps manual reloads. Stage new Nix files in Git before normal flake evaluation, then approve `.envrc` with `direnv allow`.
