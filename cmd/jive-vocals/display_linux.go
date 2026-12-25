package main

import (
	"time"

	"github.com/ebitengine/purego"
	"github.com/hajimehoshi/ebiten/v2"
)

// displayWorks connects to the X11 server that DISPLAY names, and finds the
// libraries that the window needs. Ebitengine panics when one is missing.
func displayWorks() bool {
	x11 := library("libX11.so.6")
	if x11 == 0 || library("libXrandr.so.2") == 0 || library("libGLX.so.0", "libGL.so.1", "libEGL.so.1") == 0 {
		return false
	}
	var open func(name *byte) uintptr
	purego.RegisterLibFunc(&open, x11, "XOpenDisplay")
	answer := make(chan bool, 1)
	// The connection stays open, because a private server such as Xvfb starts
	// again when its last program leaves.
	go func() { answer <- open(nil) != 0 }()
	select {
	case works := <-answer:
		return works && ebiten.Monitor() != nil // Ebitengine panics without a monitor.
	case <-time.After(1500 * time.Millisecond): // A server can accept and never answer.
		return false
	}
}

// library returns the first of the libraries that the computer has.
func library(names ...string) uintptr {
	for _, name := range names {
		if handle, err := purego.Dlopen(name, purego.RTLD_LAZY|purego.RTLD_GLOBAL); err == nil {
			return handle
		}
	}
	return 0
}
