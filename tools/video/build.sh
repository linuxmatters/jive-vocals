#!/usr/bin/env bash
# Build the capture copy of Vocals and the demo tools in DIR. Run it in the Nix shell.
#   build.sh DIR
set -euo pipefail
export BASH_ENV=
C=$(git -C "$(dirname "$(realpath "$0")")" rev-parse --show-toplevel)
U=$(realpath -m "$1") T=$C/tools/video
mkdir -p "$U/src/third_party"
(cd "$C"; git ls-files -co --exclude-standard | grep -v '^third_party/ffmpeg-statigo' | rsync -a --files-from=- . "$U/src/")
ln -sfn "$C/third_party/ffmpeg-statigo" "$U/src/third_party/ffmpeg-statigo"
# The driver must have the same Ebitengine as the window, so build it in the main module.
mkdir -p "$U/src/cmd/demo-driver"; rsync -a --delete "$T/driver/" "$U/src/cmd/demo-driver/"
cd "$U/src"
# The file chooser answers with the files in JIVE_PICK, because no person is there.
python3 -I - internal/desktop/chooser.go <<'P'
import sys
p=sys.argv[1]; s=open(p).read(); a='paths, err := dialog.ChooseFiles(title)'
assert a in s, "chooser.go changed"
s=s.replace(a,'paths, err := strings.Split(os.Getenv("JIVE_PICK"), ":"), error(nil)\n\t\t_ = title')
s=s.replace('import (\n\t"errors"\n','import (\n\t"errors"\n\t"os"\n\t"strings"\n')
open(p,'w').write(s)
P
# Draw at twice the size for sharp pictures and close-ups.
grep -q 'AppScale: 1.25' internal/desktop/app.go
sed -i 's/AppScale: 1.25/AppScale: 2.5/' internal/desktop/app.go
sed 's/ebiten.SetPreferredColorMode(ebiten.ColorModeDark)/ebiten.SetPreferredColorMode(ebiten.ColorModeLight)/; s/v.dark = appearance.Watch(ctx)/_ = appearance.Watch/' internal/desktop/app.go > "$U/light.go"
sed -i 's/v.dark = appearance.Watch(ctx)/_ = appearance.Watch/' internal/desktop/app.go
printf '{"Replace":{"%s":"%s"}}' "$U/src/internal/desktop/app.go" "$U/light.go" > "$U/light.json"
b() { CGO_ENABLED=1 go build -tags ebitenginevmguest -ldflags "-X main.version=${VERSION:-0.9.0}" "$@" ./cmd/jive-vocals; }
b -o "$U/guest" & a=$!
b -overlay "$U/light.json" -o "$U/guest-light" & c=$!
go build -o "$U/demo-driver" ./cmd/demo-driver & d=$!
for j in $a $c $d; do wait "$j"; done
