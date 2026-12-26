// Package deliver gives finished files to other programs: it drags them out of
// the window, and shows them in the file manager.
package deliver

import (
	"cmp"
	"context"
	"errors"
	"image"
	"io"
	"log"
	"net/url"
	"strings"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
)

// CanDrag reports that Drag works on this system.
const CanDrag = true

const (
	version = 5 // Of the drag protocol, https://freedesktop.org/wiki/Specifications/XDND
	beat    = 8 * time.Millisecond
	patient = 5 * time.Second // How long a program can take to read a drop.
)

var errRefused = errors.New("the other program did not take the files")

// atoms are the names that the protocol uses.
type atoms struct {
	aware, selection, enter, position, status, leave, drop, finished, copy, list, targets xproto.Atom
}

// A drag is one movement of files from this window to another program.
//
// It has its own connection to the X server. The window keeps the pointer, as the
// button is still down, so the drag asks the server where the pointer is. An
// error on this connection, such as from a window that closes, ends only the drag.
type drag struct {
	x      *xgb.Conn
	root   xproto.Window
	atoms  atoms
	source xproto.Window // Owns the files. Never on the screen.
	card   xproto.Window // Follows the pointer. 0 for none.
	pen    xproto.Gcontext
	data   []byte
	time   xproto.Timestamp

	from     xproto.Window // The window where the drag began. It never gets the files.
	over     xproto.Window // The window that hears about the drag, or 0.
	version  uint32        // Of that window.
	accepts  bool
	waiting  bool // For the answer of that window.
	x0, y0   int16
	told     [2]int16
	finished bool
	refused  bool
}

// Drag moves the files with the pointer until the person releases the button, or
// until ctx ends. The card follows the pointer, and ready replaces it over a
// program that takes the files. Both have the same size. Drag reports whether a
// program took the files.
func Drag(ctx context.Context, paths []string, card, ready *image.RGBA) (bool, error) {
	xgb.Logger = log.New(io.Discard, "", 0) // It reports each server without a password.
	x, err := xgb.NewConn()
	if err != nil {
		return false, err
	}
	defer x.Close()
	d := &drag{x: x, root: xproto.Setup(x).DefaultScreen(x).Root, data: []byte(uris(paths))}
	if err := d.begin(card); err != nil {
		return false, err
	}
	shown := false
	for ; ; time.Sleep(beat) {
		d.listen()
		at, err := xproto.QueryPointer(x, d.root).Reply()
		if err != nil {
			return false, err
		}
		if ctx.Err() != nil {
			d.enter(0, 0)
			return false, nil
		}
		if at.Mask&xproto.ButtonMask1 == 0 {
			return d.release()
		}
		d.move(at)
		if d.accepts != shown {
			shown = d.accepts
			d.paint(map[bool]*image.RGBA{false: card, true: ready}[shown])
		}
	}
}

func (d *drag) begin(card *image.RGBA) error {
	for name, atom := range map[string]*xproto.Atom{
		"XdndAware": &d.atoms.aware, "XdndSelection": &d.atoms.selection, "XdndEnter": &d.atoms.enter,
		"XdndPosition": &d.atoms.position, "XdndStatus": &d.atoms.status, "XdndLeave": &d.atoms.leave,
		"XdndDrop": &d.atoms.drop, "XdndFinished": &d.atoms.finished, "XdndActionCopy": &d.atoms.copy,
		"text/uri-list": &d.atoms.list, "TARGETS": &d.atoms.targets,
	} {
		reply, err := xproto.InternAtom(d.x, false, uint16(len(name)), name).Reply() //nolint:gosec // Short names.
		if err != nil {
			return err
		}
		*atom = reply.Atom
	}
	var err error
	if d.source, err = xproto.NewWindowId(d.x); err != nil {
		return err
	}
	if err := xproto.CreateWindowChecked(d.x, 0, d.source, d.root, -1, -1, 1, 1, 0, xproto.WindowClassInputOnly, 0,
		xproto.CwEventMask, []uint32{xproto.EventMaskPropertyChange}).Check(); err != nil {
		return err
	}
	// Ownership needs the time of the server, and a change of a property has it.
	xproto.ChangeProperty(d.x, xproto.PropModeReplace, d.source, d.atoms.selection, xproto.AtomAtom, 32, 0, nil)
	for start := time.Now(); d.time == 0; time.Sleep(time.Millisecond) {
		d.listen()
		if time.Since(start) > time.Second {
			return errors.New("the X server does not answer")
		}
	}
	if err := xproto.SetSelectionOwnerChecked(d.x, d.source, d.atoms.selection, d.time).Check(); err != nil {
		return err
	}
	at, err := xproto.QueryPointer(d.x, d.root).Reply()
	if err != nil {
		return err
	}
	d.from, _ = d.target()
	d.x0, d.y0 = at.RootX, at.RootY
	d.show(card)
	return nil
}

// target finds the window under the pointer that takes part in drags. A window
// manager can put frames around it.
func (d *drag) target() (xproto.Window, uint32) {
	for w := d.root; ; {
		at, err := xproto.QueryPointer(d.x, w).Reply()
		if err != nil || at.Child == 0 {
			return 0, 0
		}
		w = at.Child
		aware, err := xproto.GetProperty(d.x, false, w, d.atoms.aware, xproto.GetPropertyTypeAny, 0, 1).Reply()
		if err == nil && aware.Format == 32 && len(aware.Value) >= 4 {
			return w, xgb.Get32(aware.Value)
		}
	}
}

func (d *drag) move(at *xproto.QueryPointerReply) {
	if d.card != 0 {
		xproto.ConfigureWindow(d.x, d.card, xproto.ConfigWindowX|xproto.ConfigWindowY, place(at.RootX, at.RootY))
	}
	w, v := d.target()
	if w == d.from {
		w = 0
	}
	if w != d.over {
		d.enter(w, v)
	}
	if at := [2]int16{at.RootX, at.RootY}; d.over != 0 && !d.waiting && at != d.told {
		d.told, d.waiting = at, true
		//nolint:gosec // The protocol packs both into one number.
		d.send(d.atoms.position, 0, uint32(uint16(at[0]))<<16|uint32(uint16(at[1])), uint32(d.time), uint32(d.atoms.copy))
	}
}

// enter leaves the last window and tells the next one what is coming.
func (d *drag) enter(w xproto.Window, v uint32) {
	if d.over != 0 {
		d.send(d.atoms.leave, 0, 0, 0, 0)
	}
	d.over, d.version, d.accepts, d.waiting, d.told = w, min(v, version), false, false, [2]int16{-1, -1}
	if w != 0 {
		d.send(d.atoms.enter, d.version<<24, uint32(d.atoms.list), 0, 0)
	}
}

// release drops the files, and waits until the program has read them.
func (d *drag) release() (bool, error) {
	if d.card != 0 {
		xproto.UnmapWindow(d.x, d.card)
	}
	for start := time.Now(); d.waiting && time.Since(start) < time.Second; time.Sleep(beat) {
		d.listen() // The last answer can still be on its way.
	}
	if d.over == 0 || !d.accepts {
		d.enter(0, 0)
		return false, nil
	}
	d.send(d.atoms.drop, 0, uint32(d.time), 0, 0)
	for start := time.Now(); !d.finished; time.Sleep(beat) {
		if time.Since(start) > patient {
			return false, errRefused
		}
		d.listen()
	}
	if d.refused {
		return false, errRefused
	}
	return true, nil
}

// send tells the window under the pointer something. The first value is always
// the source.
func (d *drag) send(what xproto.Atom, b, c, e, f uint32) {
	event := xproto.ClientMessageEvent{
		Format: 32, Window: d.over, Type: what,
		Data: xproto.ClientMessageDataUnionData32New([]uint32{uint32(d.source), b, c, e, f}),
	}
	xproto.SendEvent(d.x, false, d.over, xproto.EventMaskNoEvent, string(event.Bytes()))
}

// listen handles everything that arrived. Errors come from windows that closed.
func (d *drag) listen() {
	for {
		event, err := d.x.PollForEvent()
		if event == nil && err == nil {
			return
		}
		switch e := event.(type) {
		case xproto.PropertyNotifyEvent:
			d.time = cmp.Or(d.time, e.Time)
		case xproto.SelectionRequestEvent:
			d.give(e)
		case xproto.ClientMessageEvent:
			if len(e.Data.Data32) < 2 || xproto.Window(e.Data.Data32[0]) != d.over {
				continue
			}
			switch e.Type {
			case d.atoms.status:
				d.accepts, d.waiting = e.Data.Data32[1]&1 != 0, false
			case d.atoms.finished:
				d.finished = true
				// The protocol has a flag in bit 0, but GLFW sends the size of the text.
				d.refused = d.version >= 5 && e.Data.Data32[1] == 0
			}
		}
	}
}

// give hands the addresses of the files to the program that asks for them.
func (d *drag) give(e xproto.SelectionRequestEvent) {
	answer := xproto.SelectionNotifyEvent{
		Time: e.Time, Requestor: e.Requestor, Selection: e.Selection, Target: e.Target,
		Property: cmp.Or(e.Property, e.Target),
	}
	switch e.Target {
	case d.atoms.list:
		xproto.ChangeProperty(d.x, xproto.PropModeReplace, e.Requestor, answer.Property, e.Target, 8, uint32(len(d.data)), d.data) //nolint:gosec // Short.
	case d.atoms.targets:
		names := make([]byte, 8)
		xgb.Put32(names, uint32(d.atoms.targets))
		xgb.Put32(names[4:], uint32(d.atoms.list))
		xproto.ChangeProperty(d.x, xproto.PropModeReplace, e.Requestor, answer.Property, xproto.AtomAtom, 32, 2, names)
	default:
		answer.Property = 0
	}
	xproto.SendEvent(d.x, false, e.Requestor, xproto.EventMaskNoEvent, string(answer.Bytes()))
}

// place puts the card beside the pointer, never under it.
func place(x, y int16) []uint32 {
	return []uint32{uint32(int32(x) + 14), uint32(int32(y) + 10)} //nolint:gosec // The protocol reads them as signed.
}

// show puts the card on the screen. Without a display that has transparency, the
// drag works without it.
func (d *drag) show(card *image.RGBA) {
	screen := xproto.Setup(d.x).DefaultScreen(d.x)
	var visual xproto.Visualid
	for _, depth := range screen.AllowedDepths {
		for _, v := range depth.Visuals {
			if depth.Depth == 32 && v.Class == xproto.VisualClassTrueColor && v.BlueMask == 0xff && v.RedMask == 0xff0000 {
				visual = v.VisualId
			}
		}
	}
	if visual == 0 || card == nil {
		return
	}
	colours, err := xproto.NewColormapId(d.x)
	if err != nil {
		return
	}
	window, err := xproto.NewWindowId(d.x)
	if err != nil {
		return
	}
	pen, err := xproto.NewGcontextId(d.x)
	if err != nil {
		return
	}
	size := card.Rect.Size()
	xproto.CreateColormap(d.x, xproto.ColormapAllocNone, colours, d.root, visual)
	at := place(d.x0, d.y0)
	if xproto.CreateWindowChecked(d.x, 32, window, d.root, int16(at[0]), int16(at[1]), uint16(size.X), uint16(size.Y), 0, xproto.WindowClassInputOutput, visual, //nolint:gosec // Smaller than the window.
		xproto.CwBackPixel|xproto.CwBorderPixel|xproto.CwOverrideRedirect|xproto.CwColormap, []uint32{0, 0, 1, uint32(colours)}).Check() != nil {
		return
	}
	xproto.MapWindow(d.x, window)
	xproto.CreateGC(d.x, pen, xproto.Drawable(window), 0, nil)
	d.card, d.pen = window, pen
	d.paint(card)
}

// paint puts a picture on the card.
func (d *drag) paint(card *image.RGBA) {
	if d.card == 0 {
		return
	}
	size := card.Rect.Size()
	line := 4 * size.X
	pixels := make([]byte, line*size.Y)
	for i := 0; i < len(pixels); i += 4 {
		p := card.Pix[i : i+4]
		pixels[i], pixels[i+1], pixels[i+2], pixels[i+3] = p[2], p[1], p[0], p[3]
	}
	const most = 1 << 17 // The server takes at most 256 KiB in one request.
	for y, rows := 0, max(1, most/line); y < size.Y; y += rows {
		rows = min(rows, size.Y-y)
		//nolint:gosec // Smaller than the window.
		xproto.PutImage(d.x, xproto.ImageFormatZPixmap, xproto.Drawable(d.card), d.pen, uint16(size.X), uint16(rows), 0, int16(y), 0, 32, pixels[y*line:(y+rows)*line])
	}
}

// uris writes paths as a list of addresses, one on each line.
func uris(paths []string) string {
	var b strings.Builder
	for _, path := range paths {
		b.WriteString(uri(path) + "\r\n")
	}
	return b.String()
}

func uri(path string) string { return (&url.URL{Scheme: "file", Path: path}).String() }
