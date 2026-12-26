#!/usr/bin/env bash
# Take the README pictures in both themes, as WebP in OUT, 1920 pixels wide. Run it in the Nix shell.
#   stills.sh DIR OUT
set -euo pipefail
export BASH_ENV=
U=$1 O=$2 T=$(dirname "$(realpath "$0")")
"$T/run.sh" "$U" stills-dark 1280 720 < "$T/shots/stills.txt" & a=$!
LIGHT=1 "$T/run.sh" "$U" stills-light 1280 720 < "$T/shots/stills.txt" & b=$!
wait $a; wait $b
mkdir -p "$O"
for theme in dark light; do for s in add analyse working polish; do
  ffmpeg -v error -y -i "$U/run-stills-$theme/$s.png" -vf scale=1920:-1:flags=lanczos -c:v libwebp -q:v 90 -compression_level 6 "$O/$s-$theme.webp"
done; done
