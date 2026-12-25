// SPDX-License-Identifier: ISC
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package dialog

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"sync"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/unix"
)

const (
	gtkResponseAccept     = -3
	gtkResponseCancel     = -6
	gtkActionOpen         = 0
	gtkActionSave         = 1
	gtkActionSelectFolder = 2
)

var (
	gtkInitCheck func(argc, argv uintptr) bool
	// The final button pairs and terminator are variadic in the C API.
	gtkFileChooserDialogNew         func(string, uintptr, int32, string, int32, string, int32, uintptr) uintptr
	gtkFileChooserSetCurrentName    func(uintptr, string)
	gtkFileChooserSetSelectMultiple func(uintptr, bool)
	gtkFileChooserGetFilenames      func(uintptr) *gSList
	gtkDialogRun                    func(uintptr) int32
	gtkWidgetDestroy                func(uintptr)
	gtkEventsPending                func() bool
	gtkMainIteration                func() bool
	gFree                           func(*byte)
	gSListFree                      func(*gSList)
)

// A list of file names, as GLib stores it.
type gSList struct {
	data *byte
	next *gSList
}

func loadGTK() error {
	gtk, err := purego.Dlopen("libgtk-3.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return fmt.Errorf("cannot load GTK 3: %w", err)
	}
	var schemaSource func() uintptr
	var schemaLookup func(uintptr, string, bool) uintptr
	var schemaUnref func(uintptr)
	for name, fn := range map[string]any{
		"gtk_init_check":                       &gtkInitCheck,
		"gtk_file_chooser_dialog_new":          &gtkFileChooserDialogNew,
		"gtk_file_chooser_set_current_name":    &gtkFileChooserSetCurrentName,
		"gtk_file_chooser_set_select_multiple": &gtkFileChooserSetSelectMultiple,
		"gtk_file_chooser_get_filenames":       &gtkFileChooserGetFilenames,
		"gtk_dialog_run":                       &gtkDialogRun,
		"gtk_widget_destroy":                   &gtkWidgetDestroy,
		"gtk_events_pending":                   &gtkEventsPending,
		"gtk_main_iteration":                   &gtkMainIteration,
		"g_free":                               &gFree,
		"g_slist_free":                         &gSListFree,
		"g_settings_schema_source_get_default": &schemaSource,
		"g_settings_schema_source_lookup":      &schemaLookup,
		"g_settings_schema_unref":              &schemaUnref,
	} {
		sym, err := purego.Dlsym(gtk, name)
		if err != nil {
			return fmt.Errorf("cannot load %s: %w", name, err)
		}
		purego.RegisterFunc(fn, sym)
	}
	// GLib otherwise tries dbus-launch when no session bus is available.
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" {
		if err := os.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+os.Getenv("XDG_RUNTIME_DIR")+"/bus"); err != nil {
			return err
		}
	}
	if !gtkInitCheck(0, 0) {
		return errors.New("GTK 3 cannot open the display")
	}
	// GTK aborts the process if the file chooser schema is missing.
	var schema uintptr
	if source := schemaSource(); source != 0 {
		schema = schemaLookup(source, "org.gtk.Settings.FileChooser", true)
	}
	if schema == 0 {
		return errors.New("GTK 3 file chooser settings are not installed")
	}
	schemaUnref(schema)
	return nil
}

// Initialise GTK and run every panel on the same OS thread.
var gtkThread = sync.OnceValue(func() chan func(error) {
	calls := make(chan func(error))
	go func() {
		runtime.LockOSThread()
		err := loadGTK()
		for call := range calls {
			call(err)
		}
	}()
	return calls
})

func show(title, suggested string, kind panel) (paths []string, err error) {
	done := make(chan struct{})
	gtkThread() <- func(initErr error) {
		defer close(done)
		if initErr != nil {
			err = initErr
			return
		}
		action, button := int32(gtkActionOpen), "Open"
		switch kind {
		case openFolder:
			action = gtkActionSelectFolder
		case saveFile:
			action, button = gtkActionSave, "Save"
		}
		dlg := gtkFileChooserDialogNew(title, 0, action, "Cancel", gtkResponseCancel, button, gtkResponseAccept, 0)
		if dlg == 0 {
			err = errors.New("GTK 3 cannot open the file chooser")
			return
		}
		if kind == saveFile {
			gtkFileChooserSetCurrentName(dlg, suggested)
		}
		gtkFileChooserSetSelectMultiple(dlg, kind == openFiles)
		if gtkDialogRun(dlg) != gtkResponseAccept {
			err = ErrCancelled
		} else {
			names := gtkFileChooserGetFilenames(dlg)
			for n := names; n != nil; n = n.next {
				paths = append(paths, unix.BytePtrToString(n.data))
				gFree(n.data)
			}
			gSListFree(names)
		}
		gtkWidgetDestroy(dlg)
		// There is no GTK main loop between panels to finish closing them.
		for gtkEventsPending() {
			gtkMainIteration()
		}
	}
	<-done
	return paths, err
}
