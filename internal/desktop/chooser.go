package desktop

import (
	"errors"

	"github.com/hajimehoshi/dialog"
)

// fileChooser runs the file panel of the desktop beside the window.
type fileChooser struct {
	pending <-chan func()
}

func (ch *fileChooser) files(title string, fail func(error), accept func([]string)) {
	if ch.pending != nil {
		return
	}
	done := make(chan func(), 1)
	ch.pending = done
	go func() {
		paths, err := dialog.ChooseFiles(title)
		// Only the tick of the window may use the result.
		done <- func() {
			switch {
			case errors.Is(err, dialog.ErrCancelled):
			case err != nil:
				fail(err)
			default:
				accept(paths)
			}
		}
	}()
}
