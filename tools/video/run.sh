#!/usr/bin/env bash
# Run the capture copy of Vocals with the script on stdin. Pictures go to DIR/run-NAME.
#   run.sh DIR NAME W H [ARGS...]   LIGHT=1 for the light theme. The + button adds the three clips.
set -euo pipefail
export BASH_ENV=
U=$(realpath "$1") N=$2 W=$3 H=$4; shift 4
S=$U/run-$N; [ ! -e "$S" ] || { echo "$S exists" >&2; exit 1; }
mkdir -p "$S/home/.config" "$S/rec"; cp "$U"/rec/*.flac "$S/rec/"
cd "$S/rec"
env HOME="$S/home" XDG_CONFIG_HOME="$S/home/.config" XDG_CACHE_HOME="$S/home/.cache" LANG=en_GB.UTF-8 LC_ALL=en_GB.UTF-8 LANGUAGE= \
  JIVE_PICK="$S/rec/mark.flac:$S/rec/martin.flac:$S/rec/popey.flac" GUIGUI_DEBUG=devicescale=1 \
  timeout "${LIMIT:-280}" "$U/demo-driver" -pkg "$U/guest${LIGHT:+-light}" -w "$W" -h "$H" -out "$S/last.png" -- "$@" > "$S/log" 2>&1 || { tail -5 "$S/log" >&2; exit 1; }
grep -v '^time=' "$S/log" || true
