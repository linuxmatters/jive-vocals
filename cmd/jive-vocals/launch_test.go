package main

import "testing"

// A wrong launch opens a window in a script, or crashes on a server.
func TestOpensDesktop(t *testing.T) {
	x11 := map[string]string{"DISPLAY": ":0"}
	works := func() bool { return true }
	tests := []struct {
		name  string
		args  CLI
		goos  string
		env   map[string]string
		works func() bool
		want  bool
	}{
		{"no files", CLI{}, "linux", x11, works, true},
		{"files", CLI{Files: []string{"a.flac"}}, "linux", x11, works, true},
		{"headless", CLI{Headless: true}, "linux", x11, works, false},
		{"analysis only", CLI{AnalysisOnly: true}, "linux", x11, works, false},
		{"diagnostics", CLI{Diagnostics: true}, "linux", x11, works, false},
		{"debug", CLI{Debug: true}, "linux", x11, works, false},
		{"display refuses", CLI{}, "linux", x11, func() bool { return false }, false},
		{"no display", CLI{}, "linux", nil, works, false},
		{"only Wayland", CLI{}, "linux", map[string]string{"WAYLAND_DISPLAY": "wayland-0"}, works, false},
		{"Mac", CLI{}, "darwin", nil, works, true},
		{"Mac without a display", CLI{}, "darwin", nil, func() bool { return false }, false},
		{"Mac with headless", CLI{Headless: true}, "darwin", nil, works, false},
		{"Mac over SSH", CLI{}, "darwin", map[string]string{"SSH_CONNECTION": "192.0.2.1 50000 192.0.2.2 22"}, works, false},
		{"Windows", CLI{}, "windows", x11, works, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			getenv := func(key string) string { return tt.env[key] }
			if got := opensDesktop(&tt.args, tt.goos, getenv, tt.works); got != tt.want {
				t.Errorf("opensDesktop() = %t, want %t", got, tt.want)
			}
		})
	}
}
