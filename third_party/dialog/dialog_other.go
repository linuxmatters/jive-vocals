//go:build !linux && !darwin

package dialog

import "errors"

func show(string, string, panel) ([]string, error) {
	return nil, errors.ErrUnsupported
}
