//go:build linux || darwin

package main

import (
	"os"

	"github.com/linuxmatters/jive-vocals/internal/desktop"
)

// The Linux Nix build supplies these paths at link time. Ebitengine runs glxinfo
// from the first, and the GTK file chooser reads its settings from the second.
var mesaBin, gtkData string

// runDesktop also reports whether the window opened.
func runDesktop(files []string) (opened bool, err error) {
	if mesaBin != "" {
		prepend("PATH", mesaBin, "")
		prepend("XDG_DATA_DIRS", gtkData, "/usr/local/share:/usr/share")
	}
	return desktop.Run(version, files)
}

func prepend(name, folders, standard string) {
	current := os.Getenv(name)
	if current == "" {
		current = standard
	}
	if current != "" {
		folders += ":" + current
	}
	_ = os.Setenv(name, folders)
}
