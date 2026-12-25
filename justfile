# Jive Vocals - Just Commands

set allow-duplicate-recipes
import 'just/loader.just'

# Import presenter integration tests if testdata/justfile exists (not in git)
import? 'testdata/justfile'

# List commands
[default]
default:
    @just --list

# Check ffmpeg-statigo submodule is present
_check-submodule:
    #!/usr/bin/env bash
    if [ ! -f "third_party/ffmpeg-statigo/go.mod" ]; then
        echo "Error: ffmpeg-statigo submodule not initialised. Run 'just setup' first."
        exit 1
    fi
    if [ ! -f "third_party/ffmpeg-statigo/lib/$(go env GOOS)_$(go env GOARCH)/libffmpeg.a" ]; then
        echo "Error: ffmpeg-statigo library not downloaded. Run 'just setup' first."
        exit 1
    fi

# Clean build artifacts and generated reports/data (.log, .json run-records, .jsonl sidecars)
clean:
    @rm -fv jive-vocals 2>/dev/null || true
    @rm -fv testdata/*-processed.* 2>/dev/null || true
    @rm -fv testdata/*-analysis.* 2>/dev/null || true
    @rm -fv testdata/.processing-*.tmp.* 2>/dev/null || true
    @rm -fv testdata/.loudnorm-*.tmp.* 2>/dev/null || true
    @rm -fv testdata/LMP-*-stashed.* 2>/dev/null || true
    @rm -fv testdata/*.png 2>/dev/null || true
    @rm -fv testdata/*.txt 2>/dev/null || true

# Build and open the window, with recordings if you name them
[positional-arguments]
run *files: build
    @./jive-vocals "$@"

# Install jive-vocals to ~/.local/bin
install: build
    @mkdir -p ~/.local/bin 2>/dev/null || true
    @mv ./jive-vocals ~/.local/bin/jive-vocals
    @echo "Installed jive-vocals to ~/.local/bin/jive-vocals"
    @echo "Make sure ~/.local/bin is in your PATH"

# Fetch and verify fixtures listed in a SHA-256 manifest from Cloudflare R2
_fetch-manifest manifest label:
    #!/usr/bin/env bash
    set -euo pipefail

    base_url="https://jive-testdata.wimpys.world/jive-vocals"
    manifest="{{ manifest }}"
    label="{{ label }}"

    if [ ! -f "$manifest" ]; then
        echo "Error: manifest not found: ${manifest}" >&2
        exit 1
    fi

    sha256_file() {
        if command -v sha256sum >/dev/null 2>&1; then
            sha256sum "$1" | awk '{print $1}'
        elif command -v shasum >/dev/null 2>&1; then
            shasum -a 256 "$1" | awk '{print $1}'
        else
            echo "Error: neither sha256sum nor shasum found" >&2
            exit 1
        fi
    }

    mkdir -p testdata

    downloaded=0
    verified=0

    while read -r expected path || [ -n "${expected:-}" ]; do
        [ -z "${expected:-}" ] && continue
        case "$expected" in
            \#*) continue ;;
        esac

        if [ -f "$path" ] && [ "$(sha256_file "$path")" = "$expected" ]; then
            verified=$((verified + 1))
            continue
        fi

        mkdir -p "$(dirname "$path")"
        tmp="${path}.tmp"
        url="${base_url}/$(basename "$path")"
        echo "Downloading ${path}..."
        if ! curl -fsSL "$url" -o "$tmp"; then
            rm -f "$tmp"
            echo "Error: failed to download ${url}" >&2
            exit 1
        fi

        actual="$(sha256_file "$tmp")"
        if [ "$actual" != "$expected" ]; then
            rm -f "$tmp"
            echo "Error: SHA-256 mismatch for ${path} (expected ${expected}, got ${actual})" >&2
            exit 1
        fi

        mv "$tmp" "$path"
        downloaded=$((downloaded + 1))
        verified=$((verified + 1))
    done < "$manifest"

    echo "${label} ready: ${downloaded} downloaded, ${verified} verified"

# Fetch and verify demo/integration audio test fixtures from Cloudflare R2
fetch-testdata: (_fetch-manifest "just/project/testdata.sha256" "Test fixtures")

# Fetch and verify the full validation audio corpus from Cloudflare R2
fetch-corpus: (_fetch-manifest "just/project/corpus.sha256" "Corpus fixtures")

# Run Go integration tests and end-to-end CLI smoke tests
integrationtest: build fetch-testdata
    #!/usr/bin/env bash
    set -euo pipefail

    go test -tags integration -race ./cmd/jive-vocals/ ./internal/pool/ ./internal/processor/

    tmpdir="$(mktemp -d)"
    trap 'rm -rf "$tmpdir"' EXIT

    cp -- testdata/LMP-81s-mark.flac testdata/LMP-81s-popey.flac "$tmpdir/"

    # Processing mode opens a Bubble Tea TUI, so allocate a PTY when headless.
    if [ -t 0 ] && [ -t 1 ]; then
        ./jive-vocals --headless "$tmpdir/LMP-81s-mark.flac"
    elif command -v script >/dev/null 2>&1; then
        if script --version >/dev/null 2>&1; then
            cmd="$(printf '%q ' ./jive-vocals --headless "$tmpdir/LMP-81s-mark.flac")"
            if ! script -qefc "$cmd" /dev/null >"$tmpdir/process.log" 2>&1; then
                cat "$tmpdir/process.log" >&2
                exit 1
            fi
        else
            if ! script -q /dev/null ./jive-vocals --headless "$tmpdir/LMP-81s-mark.flac" >"$tmpdir/process.log" 2>&1; then
                cat "$tmpdir/process.log" >&2
                exit 1
            fi
        fi
    else
        ./jive-vocals --headless "$tmpdir/LMP-81s-mark.flac"
    fi

    shopt -s nullglob
    outputs=("$tmpdir"/LMP-81s-mark-LUFS-*-processed.flac)
    shopt -u nullglob

    if [ "${#outputs[@]}" -ne 1 ] || [ ! -s "${outputs[0]}" ]; then
        echo "FAIL: expected one non-empty processed FLAC in ${tmpdir}, found ${#outputs[@]}" >&2
        exit 1
    fi

    processed="${outputs[0]}"
    a_codec="$(ffprobe -v error -select_streams a:0 -show_entries stream=codec_name -of default=noprint_wrappers=1:nokey=1 "$processed")"
    dur="$(ffprobe -v error -show_entries format=duration -of default=noprint_wrappers=1:nokey=1 "$processed")"

    if [ -z "$a_codec" ]; then
        echo "FAIL: no audio stream found in ${processed}" >&2
        exit 1
    fi

    if ! printf '%s\n' "$dur" | grep -qE '^[0-9]+(\.[0-9]+)?$' || [ "$(awk -v d="$dur" 'BEGIN { print (d > 0) ? "1" : "0" }')" != "1" ]; then
        echo "FAIL: invalid or zero duration (${dur}) in ${processed}" >&2
        exit 1
    fi

    processed_md="${processed%.flac}.md"
    if [ ! -s "$processed_md" ]; then
        echo "FAIL: expected processing report ${processed_md} not found or empty" >&2
        exit 1
    fi
    echo "PASS: processing (${a_codec}, ${dur}s, report $(basename "$processed_md"))"

    ./jive-vocals --analysis-only "$tmpdir/LMP-81s-popey.flac"

    analysis_md="${tmpdir}/LMP-81s-popey-flac-analysis.md"
    if [ ! -s "$analysis_md" ]; then
        echo "FAIL: expected analysis report ${analysis_md} not found or empty" >&2
        exit 1
    fi
    echo "PASS: analysis-only (report $(basename "$analysis_md"))"
    echo "All integration tests passed."

# Capture README quality ratings screenshot (pages/quality-ratings.png)
screenshot-ratings: build fetch-testdata
    #!/usr/bin/env bash
    set -euo pipefail

    for tool in ntrecord ffprobe oxipng; do
        command -v "$tool" >/dev/null || {
            printf "just screenshot-ratings: %s not found; enter the Nix shell with 'nix develop'\n" "$tool" >&2
            exit 1
        }
    done

    repo_root="$PWD"
    tmpdir="$(mktemp -d)"
    work_dir="${tmpdir}/work"
    trap 'rm -rf -- "$tmpdir"' EXIT

    mkdir -p pages "$work_dir"
    cp -- testdata/LMP-81s-mark.flac testdata/LMP-81s-martin.flac testdata/LMP-81s-popey.flac "$work_dir/"

    tape="just/project/quality-ratings.tape"
    PATH="$repo_root:$PATH" ntrecord validate "$tape"

    run_tape="${tmpdir}/quality-ratings.tape"
    sed "s|^Output .*|Output ${tmpdir}/quality-ratings.mp4|" "$tape" > "$run_tape"

    font_env=()
    if command -v fc-list >/dev/null 2>&1; then
        cjk_font="$(fc-list :charset=33c8 -f '%{file}\n' 2>/dev/null | head -n 1 || true)"
        if [[ -n "$cjk_font" ]]; then
            base_font_path="$(sed -n "s/^export NTRECORD_FONT_PATH=\${NTRECORD_FONT_PATH-'\([^']*\)'}$/\1/p" "$(command -v ntrecord)" 2>/dev/null || true)"
            if [[ -n "$base_font_path" ]]; then
                font_env=(NTRECORD_FONT_PATH="${base_font_path}:$(dirname "$cjk_font")")
            fi
        fi
    fi

    env -u DIRENV_DIR -u DIRENV_FILE -u DIRENV_DIFF -u DIRENV_WATCHES \
        -u PROMPT_COMMAND -u BASH_ENV \
        PATH="$repo_root:$PATH" \
        JIVE_VOCALS_DEMO_DIR="$work_dir" \
        "${font_env[@]}" \
        ntrecord -mode deterministic "$run_tape"

    oxipng -o 4 --strip safe --quiet pages/quality-ratings.png

    ratings_bytes="$(wc -c < pages/quality-ratings.png | tr -d ' ')"
    ratings_dims="$(ffprobe -v error -select_streams v:0 -show_entries stream=width,height -of csv=p=0:s=x pages/quality-ratings.png)"
    echo "pages/quality-ratings.png: ${ratings_dims}, ${ratings_bytes} bytes"

# Record demo animation (pages/demo.webp), still frame (pages/demo-still.png), and ratings screenshot
record: build fetch-testdata screenshot-ratings
    #!/usr/bin/env bash
    set -euo pipefail

    for tool in ntrecord ffmpeg ffprobe oxipng; do
        command -v "$tool" >/dev/null || {
            printf "just record: %s not found; enter the Nix shell with 'nix develop'\n" "$tool" >&2
            exit 1
        }
    done

    repo_root="$PWD"
    tmpdir="$(mktemp -d)"
    work_dir="${tmpdir}/work"
    trap 'rm -rf -- "$tmpdir"' EXIT

    mkdir -p pages "$work_dir"
    cp -- testdata/LMP-81s-mark.flac testdata/LMP-81s-martin.flac testdata/LMP-81s-popey.flac "$work_dir/"

    tape="just/project/demo.tape"
    PATH="$repo_root:$PATH" ntrecord validate "$tape"

    run_tape="${tmpdir}/demo.tape"
    sed "s|^Output .*|Output ${tmpdir}/demo.mp4|" "$tape" > "$run_tape"

    font_env=()
    if command -v fc-list >/dev/null 2>&1; then
        cjk_font="$(fc-list :charset=33c8 -f '%{file}\n' 2>/dev/null | head -n 1 || true)"
        if [[ -n "$cjk_font" ]]; then
            base_font_path="$(sed -n "s/^export NTRECORD_FONT_PATH=\${NTRECORD_FONT_PATH-'\([^']*\)'}$/\1/p" "$(command -v ntrecord)" 2>/dev/null || true)"
            if [[ -n "$base_font_path" ]]; then
                font_env=(NTRECORD_FONT_PATH="${base_font_path}:$(dirname "$cjk_font")")
            fi
        fi
    fi

    env -u DIRENV_DIR -u DIRENV_FILE -u DIRENV_DIFF -u DIRENV_WATCHES \
        -u PROMPT_COMMAND -u BASH_ENV \
        PATH="$repo_root:$PATH" \
        JIVE_VOCALS_DEMO_DIR="$work_dir" \
        "${font_env[@]}" \
        ntrecord -mode realtime "$run_tape"

    ffmpeg -y -v warning \
        -i "${tmpdir}/demo.mp4" \
        -vf "setpts=0.5*PTS,fps=6" \
        -c:v libwebp_anim \
        -lossless 0 \
        -compression_level 6 \
        -q:v 62 \
        -preset text \
        -loop 0 \
        pages/demo.webp

    oxipng -o 4 --strip safe --quiet pages/demo-still.png

    max_bytes=524288
    webp_bytes="$(wc -c < pages/demo.webp | tr -d ' ')"
    still_bytes="$(wc -c < pages/demo-still.png | tr -d ' ')"
    webp_dims="$(ffprobe -v error -select_streams v:0 -show_entries stream=width,height -of csv=p=0:s=x pages/demo.webp)"
    still_dims="$(ffprobe -v error -select_streams v:0 -show_entries stream=width,height -of csv=p=0:s=x pages/demo-still.png)"

    echo "pages/demo.webp: ${webp_dims}, ${webp_bytes} bytes"
    echo "pages/demo-still.png: ${still_dims}, ${still_bytes} bytes"

    if [ "$webp_bytes" -gt "$max_bytes" ]; then
        echo "Error: pages/demo.webp (${webp_bytes} bytes) exceeds ${max_bytes} bytes (512 KiB) limit" >&2
        exit 1
    fi

# Show current version (from git tags or "dev" if no tags)
version:
    @git describe --tags --always --dirty 2>/dev/null || echo "dev"

# List recent releases
releases:
    @git tag --sort=-creatordate | head -10

# Show what would be in the next release changelog
changelog:
    #!/usr/bin/env bash
    LATEST_TAG=$(git describe --tags --abbrev=0 2>/dev/null || echo "")
    if [ -n "$LATEST_TAG" ]; then
        echo "Changes since $LATEST_TAG:"
        git log $LATEST_TAG..HEAD --pretty=format:"* %s (%h)"
    else
        echo "No previous tags found. All commits:"
        git log --pretty=format:"* %s (%h)"
    fi

# Create a new release tag (requires VERSION=x.y.z)
release VERSION:
    #!/usr/bin/env bash
    set -e

    # Validate version format
    if ! echo "{{VERSION}}" | grep -qE '^[0-9]+\.[0-9]+\.[0-9]+$'; then
        echo "Error: VERSION must be in format x.y.z (e.g., 0.1.0)"
        exit 1
    fi

    # Check for uncommitted changes
    if ! git diff-index --quiet HEAD --; then
        echo "Error: Working directory has uncommitted changes"
        exit 1
    fi

    # Check if tag already exists
    if git rev-parse "{{VERSION}}" >/dev/null 2>&1; then
        echo "Error: Tag {{VERSION}} already exists"
        exit 1
    fi

    echo "Creating release {{VERSION}}..."
    git tag -a "{{VERSION}}" -m "Release {{VERSION}}"
    echo "✓ Tag {{VERSION}} created"
    echo ""
    echo "To publish the release:"
    echo "  git push origin {{VERSION}}"
    echo ""
    echo "This will trigger the GitHub Actions release workflow which will:"
    echo "  - Build binaries for all platforms"
    echo "  - Generate changelog from commits"
    echo "  - Create GitHub release with downloadable assets"
