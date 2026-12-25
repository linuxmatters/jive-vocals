#!/usr/bin/env bash
set -euo pipefail

# Install the bundle and use Vocals in the sandbox. Needs a session bus and an X server.
version=${1:?usage: dbus-run-session -- xvfb-run -a bash packaging/verify-flatpak.sh VERSION RECORDING}
recording=${2:?usage: dbus-run-session -- xvfb-run -a bash packaging/verify-flatpak.sh VERSION RECORDING}
id=sh.linuxmatters.jive-vocals
work=$(mktemp -d "$HOME/verify-flatpak.XXXXXXXX") # The sandbox has its own /tmp.
trap 'flatpak kill "$id" || true; rm -rf "$work"' EXIT
vocals() { flatpak run --user "$id" "$@"; }

flatpak remote-add --user --if-not-exists flathub https://dl.flathub.org/repo/flathub.flatpakrepo
flatpak install --user --noninteractive --assumeyes "artifacts/jive-vocals-$version-$(uname -m).flatpak"
vocals --version | grep -Fx "Version: $version"
permissions=$(flatpak info --user --show-permissions "$id")
if grep -E 'network|pulseaudio' <<< "$permissions"; then
    echo "The sandbox has access to the network or to sound" >&2
    exit 1
fi

mkdir "$work/terminal"
cp "$recording" "$work/terminal/"
script -qefc "flatpak run --user $id --headless $(printf %q "$work/terminal/$(basename "$recording")")" /dev/null > "$work/terminal.log" ||
    { cat "$work/terminal.log" >&2; exit 1; }
ls "$work/terminal/"*-processed.{flac,md}

# The button in the middle of the top bar starts the work.
mkdir "$work/window"
cp "$recording" "$work/window/"
vocals "$work/window/$(basename "$recording")" &
window=$(timeout 60 xdotool search --sync --onlyvisible --name '^Jive Vocals$' | head -1)
sleep 3 # The first frame draws after the window opens.
eval "$(xdotool getwindowgeometry --shell "$window")"
xdotool windowfocus --sync "$window" key ctrl+2
sleep 1
xdotool mousemove --window "$window" $((WIDTH / 2)) 30
sleep 1
xdotool click 1
for _ in {1..150}; do
    if ls "$work/window/"*-processed.{flac,md} 2> /dev/null; then break; fi
    sleep 2
done
ls "$work/window/"*-processed.{flac,md}

# GTK loads when the first file chooser opens. Its window proves that the runtime has it.
xdotool key ctrl+o
for _ in {1..20}; do
    if xdotool search --onlyvisible --name . | grep -vFx "$window" | grep -q .; then
        echo "The file chooser opened"
        exit 0
    fi
    sleep 1
done
echo "The file chooser did not open" >&2
exit 1
