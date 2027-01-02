package main

import "github.com/hajimehoshi/ebiten/v2"

// displayWorks finds a screen that is awake. Guigui panics without one.
func displayWorks() bool { return ebiten.Monitor() != nil }
