package deliver

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/godbus/dbus/v5"
)

// Show opens each folder that has some of the files, and selects the first of
// them. It asks the desktop over D-Bus, and never runs a program itself.
func Show(ctx context.Context, paths []string) error {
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
	seen := map[string]bool{}
	for _, path := range paths {
		folder := filepath.Dir(path)
		if seen[folder] {
			continue
		}
		seen[folder] = true
		if portal(ctx, conn, path) == nil {
			continue
		}
		// A desktop without the portal can still have a file manager.
		if err := conn.Object("org.freedesktop.FileManager1", "/org/freedesktop/FileManager1").
			CallWithContext(ctx, "org.freedesktop.FileManager1.ShowItems", 0, []string{uri(path)}, "").Err; err != nil {
			return err
		}
	}
	return nil
}

// portal asks the desktop portal to show a file, and waits until it has done so.
// The portal also works in a Flatpak.
func portal(ctx context.Context, conn *dbus.Conn, path string) error {
	file, err := os.Open(path) //nolint:gosec // A file that Vocals wrote.
	if err != nil {
		return err
	}
	defer file.Close()
	match := []dbus.MatchOption{dbus.WithMatchInterface("org.freedesktop.portal.Request"), dbus.WithMatchMember("Response")}
	if err := conn.AddMatchSignalContext(ctx, match...); err != nil {
		return err
	}
	answers := make(chan *dbus.Signal, 4)
	conn.Signal(answers)
	defer conn.RemoveSignal(answers)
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
