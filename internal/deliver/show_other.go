//go:build !linux && !darwin

package deliver

import (
	"context"
	"errors"
)

// Show works only on Linux and macOS.
func Show(context.Context, []string) error { return errors.ErrUnsupported }
