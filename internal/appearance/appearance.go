// Package appearance reports the Linux desktop's light or dark preference
// from the XDG desktop portal.
package appearance

import (
	"context"
	"errors"
	"os"
	"runtime"

	"github.com/godbus/dbus/v5"
)

const (
	portal    = "org.freedesktop.portal.Desktop"
	path      = "/org/freedesktop/portal/desktop"
	settings  = "org.freedesktop.portal.Settings"
	namespace = "org.freedesktop.appearance"
	key       = "color-scheme"
)

// Watch reports whether the desktop prefers dark, then each change. "No
// preference" counts as dark. The channel holds only the latest value, so a
// slow reader never blocks the watcher. Start dark and do not wait: the bus
// can start the portal on demand, and without a bus or portal there is no
// value. Cancelling ctx closes the connection. On systems other than Linux,
// Watch reports nothing.
func Watch(ctx context.Context) <-chan bool {
	ch := make(chan bool, 1)
	if runtime.GOOS == "linux" {
		go watch(ctx, ch)
	}
	return ch
}

func watch(ctx context.Context, ch chan bool) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	signals, dark, err := start(ctx)
	if err != nil {
		return
	}
	publish(ch, dark)
	for s := range signals {
		if s.Path == path && s.Name == settings+".SettingChanged" && len(s.Body) == 3 {
			if v, ok := s.Body[2].(dbus.Variant); ok {
				publish(ch, isDark(v))
			}
		}
	}
}

// start subscribes to changes before the first read, so that no change
// between the two is lost. The connection closes when ctx ends.
func start(ctx context.Context) (<-chan *dbus.Signal, bool, error) {
	address := os.Getenv("DBUS_SESSION_BUS_ADDRESS")
	if dir := os.Getenv("XDG_RUNTIME_DIR"); address == "" && dir != "" {
		address = "unix:path=" + dbus.EscapeBusAddressValue(dir+"/bus")
	}
	if address == "" {
		return nil, true, errors.New("appearance: no session bus address")
	}
	// Connect only dials the address. Unlike ConnectSessionBus, it never
	// starts dbus-launch.
	conn, err := dbus.Connect(address, dbus.WithContext(ctx), dbus.WithSignalHandler(dbus.NewSequentialSignalHandler()))
	if err != nil {
		return nil, true, err
	}
	signals := make(chan *dbus.Signal, 1)
	conn.Signal(signals)
	err = conn.AddMatchSignalContext(ctx,
		dbus.WithMatchSender(portal),
		dbus.WithMatchObjectPath(path),
		dbus.WithMatchInterface(settings),
		dbus.WithMatchMember("SettingChanged"),
		dbus.WithMatchArg(0, namespace),
		dbus.WithMatchArg(1, key),
	)
	if err != nil {
		return nil, true, err
	}
	obj := conn.Object(portal, path)
	var v dbus.Variant
	err = obj.CallWithContext(ctx, settings+".ReadOne", 0, namespace, key).Store(&v)
	var dbusErr dbus.Error
	if errors.As(err, &dbusErr) && dbusErr.Name == "org.freedesktop.DBus.Error.UnknownMethod" {
		// Read, from interface version 1, wraps the value in a second variant.
		err = obj.CallWithContext(ctx, settings+".Read", 0, namespace, key).Store(&v)
		if inner, ok := v.Value().(dbus.Variant); ok {
			v = inner
		}
	}
	if err != nil {
		return nil, true, err
	}
	return signals, isDark(v), nil
}

// isDark treats every value except 2 (light) as dark, because dark is
// Vocals' default.
func isDark(v dbus.Variant) bool {
	n, ok := v.Value().(uint32)
	return !ok || n != 2
}

// publish replaces any unread value with v. Only watch sends on ch.
func publish(ch chan bool, v bool) {
	for {
		select {
		case ch <- v:
			return
		default:
			select {
			case <-ch:
			default:
			}
		}
	}
}
