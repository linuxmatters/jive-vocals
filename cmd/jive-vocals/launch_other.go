//go:build !linux && !darwin

package main

import "errors"

func runDesktop([]string) (opened bool, err error) {
	return false, errors.New("this computer has only the terminal version")
}
