module github.com/linuxmatters/jive-vocals

go 1.27.4

toolchain go1.27.5

require (
	charm.land/bubbles/v2 v2.2.2
	charm.land/bubbletea/v2 v2.4.1
	charm.land/lipgloss/v2 v2.1.1
	github.com/alecthomas/kong v1.17.0
	github.com/charmbracelet/colorprofile v0.4.3
	github.com/charmbracelet/harmonica v0.2.0
	github.com/charmbracelet/x/ansi v0.12.1
	github.com/ebitengine/purego v0.11.3
	github.com/go-playground/locales v0.14.2
	github.com/godbus/dbus/v5 v5.2.4
	github.com/guigui-gui/guigui v0.2.0-alpha.0.20261213083211-215086d5f85d
	github.com/hajimehoshi/dialog v0.0.0-20260703050910-dfca0e7cf198
	github.com/hajimehoshi/ebiten/v2 v2.11.0-alpha.0.20261105142445-ab7a373dc140
	github.com/jezek/xgb v1.3.1
	github.com/linuxmatters/ffmpeg-statigo v0.0.0
	github.com/mattn/go-runewidth v0.0.33
	github.com/nicksnyder/go-i18n/v2 v2.7.0
	golang.org/x/text v0.44.0
)

replace github.com/linuxmatters/ffmpeg-statigo => ./third_party/ffmpeg-statigo

replace github.com/charmbracelet/colorprofile => ./third_party/colorprofile

replace github.com/hajimehoshi/dialog => ./third_party/dialog

require (
	github.com/BurntSushi/toml v1.6.0 // indirect
	github.com/bits-and-blooms/bitset v1.24.6 // indirect
	github.com/charmbracelet/ultraviolet v0.0.0-20261204153200-39a299002c94 // indirect
	github.com/charmbracelet/x/term v0.2.2 // indirect
	github.com/charmbracelet/x/termios v0.1.1 // indirect
	github.com/charmbracelet/x/windows v0.2.2 // indirect
	github.com/clipperhouse/displaywidth v0.11.0 // indirect
	github.com/clipperhouse/uax29/v2 v2.7.0 // indirect
	github.com/ebitengine/gomobile v0.0.0-20260820040257-d11f821a26a6 // indirect
	github.com/ebitengine/hideconsole v1.0.0 // indirect
	github.com/go-text/typesetting v0.3.5 // indirect
	github.com/hajimehoshi/iro v0.4.0 // indirect
	github.com/lucasb-eyer/go-colorful v1.4.1 // indirect
	github.com/muesli/cancelreader v0.2.2 // indirect
	github.com/rivo/uniseg v0.4.8-0.20261110175422-3a370411ca06 // indirect
	github.com/xo/terminfo v1.0.0 // indirect
	go.yaml.in/yaml/v3 v3.0.5 // indirect
	golang.org/x/image v0.47.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
)

tool github.com/nicksnyder/go-i18n/v2/goi18n
