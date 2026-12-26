#!/usr/bin/env bash
# Build the film tool, and run it. Run it in the Nix shell.
#   film.sh DIR OUT.mp4            writes the film.
#   film.sh DIR OUT.png SECONDS    writes one picture of the film, OUT-SECONDS.png.
set -euo pipefail
export BASH_ENV=
U=$(realpath "$1") T=$(dirname "$(realpath "$0")"); shift
export FONTS=${FONTS:-$(realpath "$T/../../../jive-studio/internal/video/assets")}
go -C "$T" build -o "$U/demo-film" ./film
"$U/demo-film" "$U" "$@"
