package main

import (
	"fmt"
	"os"
)

// opensDesktop decides between the window and the terminal. displayWorks can
// take time, so it runs only when nothing else asks for the terminal.
func opensDesktop(args *CLI, goos string, getenv func(string) string, displayWorks func() bool) bool {
	if args.Headless || args.AnalysisOnly || args.Diagnostics || args.Debug {
		return false
	}
	switch goos {
	case "linux":
		// Ebitengine needs X11. It crashes with only a Wayland socket.
		return getenv("DISPLAY") != "" && displayWorks()
	case "darwin":
		return getenv("SSH_CONNECTION") == "" && getenv("SSH_CLIENT") == "" && getenv("SSH_TTY") == "" && displayWorks()
	}
	return false
}

// checkFiles finds an argument that cannot be a recording. Kong's own check
// for files runs before Vocals selects the window or the terminal.
func checkFiles(files []string) error {
	for _, file := range files {
		if file == "-" {
			continue
		}
		info, err := os.Stat(file)
		if err != nil {
			return err
		}
		if info.IsDir() {
			return fmt.Errorf("%q exists but is a directory", file)
		}
	}
	return nil
}
