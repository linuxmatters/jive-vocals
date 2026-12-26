//go:build !linux

// Package deliver gives finished files to other programs. Here it shows them in
// the file manager.
package deliver

import (
	"context"
	"errors"
	"image"
)

// CanDrag reports that Drag works on this system.
const CanDrag = false

// Drag works only on Linux.
func Drag(context.Context, []string, *image.RGBA, *image.RGBA) (bool, error) {
	return false, errors.ErrUnsupported
}
