package deliver

import (
	"context"
	"errors"

	"github.com/ebitengine/purego/objc"
)

// Show selects the files in Finder.
func Show(_ context.Context, paths []string) error {
	sel := objc.RegisterName
	class := func(name string) objc.ID { return objc.ID(objc.GetClass(name)) }
	queue := class("NSOperationQueue").Send(sel("mainQueue"))
	if queue == 0 {
		return errors.New("cannot access the main queue")
	}
	done := make(chan struct{})
	show := objc.NewBlock(func(_ objc.Block) {
		defer close(done)
		files := class("NSMutableArray").Send(sel("array"))
		for _, path := range paths {
			name := class("NSString").Send(sel("stringWithUTF8String:"), path)
			files.Send(sel("addObject:"), class("NSURL").Send(sel("fileURLWithPath:"), name))
		}
		class("NSWorkspace").Send(sel("sharedWorkspace")).Send(sel("activateFileViewerSelectingURLs:"), files)
	})
	defer show.Release()
	queue.Send(sel("addOperationWithBlock:"), show)
	<-done
	return nil
}
