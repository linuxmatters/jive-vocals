package deliver

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/godbus/dbus/v5"
)

// Show opens each folder that has some of the files, in the file manager. The
// desktop portal also works in a Flatpak, and selects the first file.
func Show(ctx context.Context, paths []string) error {
	seen := map[string]bool{}
	for _, path := range paths {
		folder := filepath.Dir(path)
		if seen[folder] {
			continue
		}
		seen[folder] = true
		if portal(ctx, path) == nil {
			continue
		}
		// It can be the file manager itself, which stays when Vocals quits.
		open := exec.CommandContext(context.WithoutCancel(ctx), "xdg-open", folder) //nolint:gosec // A folder of the person.
		if err := open.Start(); err != nil {
			return err
		}
		go func() { _ = open.Wait() }()
	}
	return nil
}

// portal asks the desktop to show a file, and waits until it has done so.
func portal(ctx context.Context, path string) error {
	file, err := os.Open(path) //nolint:gosec // A file that Vocals wrote.
	if err != nil {
		return err
	}
	defer file.Close()
	conn, err := dbus.SessionBusPrivateNoAutoStartup(dbus.WithContext(ctx))
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.Auth(nil); err != nil {
		return err
	}
	if err := conn.Hello(); err != nil {
		return err
	}
	const answer = "org.freedesktop.portal.Request"
	if err := conn.AddMatchSignalContext(ctx, dbus.WithMatchInterface(answer), dbus.WithMatchMember("Response")); err != nil {
		return err
	}
	answers := make(chan *dbus.Signal, 4)
	conn.Signal(answers)
	var request dbus.ObjectPath
	handle := dbus.UnixFD(file.Fd()) //nolint:gosec // Descriptors are small.
	if err := conn.Object("org.freedesktop.portal.Desktop", "/org/freedesktop/portal/desktop").
		CallWithContext(ctx, "org.freedesktop.portal.OpenURI.OpenDirectory", 0, "", handle, map[string]dbus.Variant{}).
		Store(&request); err != nil {
		return err
	}
	for s := range answers {
		if s.Path != request || len(s.Body) == 0 {
			continue
		}
		if code, ok := s.Body[0].(uint32); ok && code > 1 { // 1 is a choice of the person.
			return errors.New("the desktop cannot show the folder")
		}
		return nil
	}
	return ctx.Err()
}
