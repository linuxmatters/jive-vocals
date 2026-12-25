// SPDX-License-Identifier: ISC

package dialog

import (
	"errors"

	"github.com/ebitengine/purego/objc"
)

func show(title, suggested string, kind panel) (paths []string, err error) {
	sel := objc.RegisterName
	queue := objc.ID(objc.GetClass("NSOperationQueue")).Send(sel("mainQueue"))
	if queue == 0 {
		return nil, errors.New("cannot access the main queue")
	}
	done := make(chan struct{})
	show := objc.NewBlock(func(_ objc.Block) {
		app := objc.ID(objc.GetClass("NSApplication")).Send(sel("sharedApplication"))
		window := app.Send(sel("mainWindow"))
		var panel objc.ID
		if kind == saveFile {
			panel = objc.ID(objc.GetClass("NSSavePanel")).Send(sel("savePanel"))
		} else {
			panel = objc.ID(objc.GetClass("NSOpenPanel")).Send(sel("openPanel"))
		}
		if window == 0 || panel == 0 {
			err = errors.New("cannot open the file panel")
			close(done)
			return
		}
		nsString := func(s string) objc.ID {
			return objc.ID(objc.GetClass("NSString")).Send(sel("stringWithUTF8String:"), s)
		}
		panel.Send(sel("setMessage:"), nsString(title))
		switch kind {
		case saveFile:
			panel.Send(sel("setNameFieldStringValue:"), nsString(suggested))
		case openFolder:
			panel.Send(sel("setCanChooseDirectories:"), true)
			panel.Send(sel("setCanChooseFiles:"), false)
		case openFiles:
			panel.Send(sel("setAllowsMultipleSelection:"), true)
		}
		// A sheet lets the main thread continue servicing the editor's event loop.
		complete := objc.NewBlock(func(_ objc.Block, response int64) {
			if response != 1 { // NSModalResponseOK
				err = ErrCancelled
			} else if kind == saveFile { // A save panel has no list of URLs.
				paths = append(paths, objc.Send[string](panel.Send(sel("URL")).Send(sel("path")), sel("UTF8String")))
			} else {
				urls := panel.Send(sel("URLs"))
				for i := range objc.Send[uint](urls, sel("count")) {
					paths = append(paths, objc.Send[string](urls.Send(sel("objectAtIndex:"), i).Send(sel("path")), sel("UTF8String")))
				}
			}
			close(done)
		})
		defer complete.Release()
		panel.Send(sel("beginSheetModalForWindow:completionHandler:"), window, complete)
	})
	defer show.Release()
	queue.Send(sel("addOperationWithBlock:"), show)
	<-done
	return paths, err
}
