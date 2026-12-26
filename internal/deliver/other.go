//go:build !linux

// Package deliver gives finished files to other programs. Here it shows them in
// the file manager.
package deliver

import (
	"context"
	"errors"
	"image"
	"os/exec"
)

// CanDrag reports that Drag works on this system.
const CanDrag = false

// Drag works only on Linux.
func Drag(context.Context, []string, *image.RGBA, *image.RGBA) (bool, error) {
	return false, errors.ErrUnsupported
}

// Show selects the files in Finder.
func Show(ctx context.Context, paths []string) error {
	return exec.CommandContext(ctx, "open", append([]string{"-R"}, paths...)...).Run() //nolint:gosec // The arguments are files of Vocals.
}
