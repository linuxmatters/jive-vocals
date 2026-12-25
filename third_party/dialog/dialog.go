// SPDX-License-Identifier: ISC
// Package dialog contains the file panels from github.com/hajimehoshi/dialog
// at dfca0e7cf198, adapted to return initialisation and selection errors and
// several files.
package dialog

import "errors"

var ErrCancelled = errors.New("dialogue cancelled")

type panel int

const (
	openFile panel = iota
	openFiles
	openFolder
	saveFile
)

// Choose opens a folder, saves a suggested file or opens an existing file.
func Choose(title, suggested string, folder bool) (string, error) {
	kind := openFile
	if folder {
		kind = openFolder
	} else if suggested != "" {
		kind = saveFile
	}
	paths, err := choose(title, suggested, kind)
	if err != nil {
		return "", err
	}
	return paths[0], nil
}

// ChooseFiles opens one or more existing files.
func ChooseFiles(title string) ([]string, error) { return choose(title, "", openFiles) }

func choose(title, suggested string, kind panel) ([]string, error) {
	paths, err := show(title, suggested, kind)
	if err == nil && len(paths) == 0 {
		return nil, errors.New("the file chooser returned no path")
	}
	return paths, err
}
