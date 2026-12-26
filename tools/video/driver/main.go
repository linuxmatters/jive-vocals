// Copyright 2026 The Ebitengine Authors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// This file is a changed copy of the headless driver template of Ebitengine. Jive Vocals
// added the script on stdin, the recorded shots, the text input and the zoom.

// Command driver runs the window of Jive Vocals with no display, follows a script on
// stdin, and saves pictures and shots. The script commands are above the function script.
// It uses exp/vmhost, which is experimental, so a new Ebitengine can need changes here.
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"hash/maphash"
	"image"
	"image/png"
	"io"
	"log/slog"
	"math"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/exp/vmhost"
)

var (
	pkg      = flag.String("pkg", "", "package path of the guest app to test, e.g. ./examples/paint")
	ticks    = flag.Int("ticks", 60, "number of ticks to run before dumping the frame and exiting")
	out      = flag.String("out", "frame.png", "PNG output path for the final frame")
	logicalW = flag.Int("w", 320, "logical screen width in device-independent pixels")
	zoom     = flag.Float64("zoom", 2, "pixels for each logical pixel. Build the guest with the same AppScale factor")
	logicalH = flag.Int("h", 240, "logical screen height in device-independent pixels")
)

// driver is the host: an ebiten.Game that drives one guest and composites its final frame into its own
// (hidden) screen image. It does all its work in a single Update, then terminates.
type driver struct {
	guest              *vmhost.GuestSession
	screen             *ebiten.Image
	dumped             bool
	guestSessionClosed bool
	closeErr           error

	// audioStreams holds the guest's currently-open streams. onAudioStream appends to it during
	// AdvanceTicks and WaitTicks in Update; appendAudioStreams reads it (dropping any the guest has
	// closed) on the same goroutine, so no lock is needed.
	audioStreams []*vmhost.GuestAudioStream
	text         *vmhost.GuestTextInput
	shot         *shot
	due          time.Time
	x, y         float64
	down         bool
}

// onAudioStream records a new guest audio stream. It is the session's OnAudioStream handler, invoked
// during AdvanceTicks and WaitTicks; it stashes the handle for appendAudioStreams to hand back.
func (d *driver) onAudioStream(s *vmhost.GuestAudioStream) {
	d.audioStreams = append(d.audioStreams, s)
}

// appendAudioStreams appends the guest's currently-open audio streams to dst and returns the extended
// slice, dropping any the guest has closed (IsClosed) — a closed stream never plays again and its Read is
// at io.EOF — so the tracked set stays live instead of growing without bound. Safe to call from Update.
func (d *driver) appendAudioStreams(dst []*vmhost.GuestAudioStream) []*vmhost.GuestAudioStream {
	d.audioStreams = slices.DeleteFunc(d.audioStreams, func(s *vmhost.GuestAudioStream) bool {
		return s.IsClosed()
	})
	return append(dst, d.audioStreams...)
}

func (d *driver) Update() error {
	defer func() {
		if err := d.guest.Close(); err != nil {
			d.closeErr = err
		}
		d.guestSessionClosed = true
	}()

	// Create the host-owned screen and size the guest to it. SetOutsideScreen must precede AdvanceTicks.
	// The guest renders at the host's device scale factor, so the image is sized in physical pixels.
	scale := ebiten.Monitor().DeviceScaleFactor() * *zoom
	d.screen = ebiten.NewImage(int(float64(*logicalW)*scale), int(float64(*logicalH)*scale))
	if err := d.guest.SetOutsideScreen(d.screen); err != nil {
		return err
	}

	// ---- INPUT SCRIPT ---------------------------------------------------------------------------------
	// Drive the guest through its ticks. Advancing many ticks in one call compresses wall-clock time: the
	// guest runs them back-to-back as fast as it can rather than at the host's frame rate, and a tick
	// forwards no rendering (only a frame does). To feed input, split the run into segments and inject
	// between them; injected state is seen from the next tick on and persists until changed. Examples:
	//
	//	d.guest.PressKey(ebiten.KeyArrowRight) // held down for the whole run
	//	d.guest.AdvanceTicks(*ticks)
	//
	//	d.guest.AdvanceTicks(30)               // let it settle for 30 ticks
	//	d.guest.MoveCursor(160, 120)
	//	d.guest.PressMouseButton(ebiten.MouseButtonLeft)
	//	d.guest.AdvanceTicks(1)                // one tick with the button held
	//	d.guest.ReleaseMouseButton(ebiten.MouseButtonLeft)
	//	d.guest.AdvanceTicks(*ticks)
	//
	// To capture the app in several states in one run — the multi-snapshot pattern — call d.snapshot(i)
	// between segments; each call renders the current state and writes a numbered PNG next to -out.
	//
	// Default — no input, just run *ticks ticks:
	if err := d.script(); err != nil {
		return err
	}
	// ---------------------------------------------------------------------------------------------------

	// Render the final frame. WaitFrame blocks until every queued tick has run and the frame is rendered,
	// so the screen reflects the end of the run.
	d.guest.AdvanceFrame()
	if !d.guest.WaitFrame() {
		// The session ended (guest terminated, crashed, or timed out; see Err()), or no frame was ever
		// requested (a zero-tick run). Either way d.dumped stays false and xmain reports it.
		return ebiten.Termination
	}
	if !d.guest.CompositeFrame() {
		return errors.New("compositing the guest frame failed")
	}

	if err := d.dump(*out); err != nil {
		return err
	}
	d.dumped = true
	return ebiten.Termination
}

// dump writes the current screen to a PNG at path. ReadPixels returns premultiplied-alpha RGBA, which is
// identical to non-premultiplied bytes for an opaque screen (the common case).
func (d *driver) dump(path string) error {
	b := d.screen.Bounds()
	img := image.NewRGBA(b)
	d.screen.ReadPixels(img.Pix)
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer func() {
		_ = f.Close()
	}()
	return png.Encode(f, img)
}

// Script commands. Positions are in logical pixels before -zoom.
//
//	rec NAME          start a shot. cut ends it.
//	wait SECONDS      run in real time, and capture 30 frames each second in a shot.
//	move X Y [S]      move the pointer smoothly. click, rclick and hold X Y move first.
//	drag X Y X2 Y2 S  press, move and release.
//	scroll N S        turn the wheel by N in total.
//	type TEXT         an underscore is a space.
//	key ctrl k        press keys together.
//	snap NAME         save one picture.
const fps = 30

func (d *driver) script() error {
	keys := map[string]ebiten.Key{
		"ctrl": ebiten.KeyControlLeft, "shift": ebiten.KeyShiftLeft, "alt": ebiten.KeyAltLeft, "esc": ebiten.KeyEscape,
		"pgdn": ebiten.KeyPageDown, "pgup": ebiten.KeyPageUp, "f1": ebiten.KeyF1, "space": ebiten.KeySpace, "enter": ebiten.KeyEnter, "tab": ebiten.KeyTab,
		"home": ebiten.KeyHome, "end": ebiten.KeyEnd, "up": ebiten.KeyArrowUp, "down": ebiten.KeyArrowDown, "left": ebiten.KeyArrowLeft, "right": ebiten.KeyArrowRight,
		"a": ebiten.KeyA, "e": ebiten.KeyE, "k": ebiten.KeyK, "l": ebiten.KeyL, "s": ebiten.KeyS, "z": ebiten.KeyZ, "minus": ebiten.KeyMinus, "equal": ebiten.KeyEqual,
	}
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 0 || f[0][0] == '#' {
			continue
		}
		var v [6]float64
		for i := range v {
			if i+1 < len(f) {
				_, _ = fmt.Sscan(f[i+1], &v[i]) // A name is not a number, and stays 0.
			}
		}
		g := d.guest
		var err error
		switch f[0] {
		case "rec":
			err = d.open(f[1])
		case "cut":
			d.shut()
		case "wait":
			err = d.run(v[0])
		case "move":
			err = d.move(v[0], v[1], v[2])
		case "click", "rclick", "hold":
			if len(f) > 2 {
				err = d.move(v[0], v[1], v[2])
			}
			button := ebiten.MouseButtonLeft
			if f[0] == "rclick" {
				button = ebiten.MouseButtonRight
			}
			d.down = true
			g.PressMouseButton(button)
			err = errors.Join(err, d.run(0.1))
			if f[0] != "hold" {
				d.down = false
				g.ReleaseMouseButton(button)
				err = errors.Join(err, d.run(0.1))
			}
		case "release":
			d.down = false
			g.ReleaseMouseButton(ebiten.MouseButtonLeft)
			err = d.run(0.1)
		case "drag":
			err = d.move(v[0], v[1], 0)
			d.down = true
			g.PressMouseButton(ebiten.MouseButtonLeft)
			err = errors.Join(err, d.run(0.1), d.move(v[2], v[3], v[4]))
			d.down = false
			g.ReleaseMouseButton(ebiten.MouseButtonLeft)
			err = errors.Join(err, d.run(0.1))
		case "scroll":
			n := max(1, int(v[1]*fps))
			for range n {
				g.ScrollWheel(0, v[0]/float64(n))
				err = errors.Join(err, d.step())
			}
			g.ScrollWheel(0, 0)
		case "type":
			for _, r := range strings.ReplaceAll(f[1], "_", " ") {
				if d.text == nil || d.text.IsClosed() {
					return errors.New("no text session")
				}
				d.text.Commit(string(r))
				err = errors.Join(err, d.run(0.06))
			}
		case "key":
			for _, k := range f[1:] {
				key, ok := keys[k]
				if !ok {
					return fmt.Errorf("no key %s", k)
				}
				g.PressKey(key)
				err = errors.Join(err, d.run(0.034))
			}
			for _, k := range f[1:] {
				g.ReleaseKey(keys[k])
			}
			err = errors.Join(err, d.run(0.1))
		case "snap":
			if err = d.render(); err == nil {
				err = d.dump(filepath.Join(filepath.Dir(*out), f[1]+".png"))
			}
		default:
			err = fmt.Errorf("unknown command %s", f[0])
		}
		if err != nil {
			return fmt.Errorf("%s: %w", sc.Text(), err)
		}
	}
	d.shut()
	return sc.Err()
}

// A shot is a folder with a PNG for each frame that differs from the last one,
// the sound, and a list of the picture and the pointer for every frame.
type shot struct {
	dir   string
	list  *os.File
	sound *os.File
	last  uint64
	name  string
	n     int
	wg    sync.WaitGroup
	slots chan bool
	start time.Time
}

var seed = maphash.MakeSeed()

func (d *driver) open(name string) error {
	d.shut()
	dir := filepath.Join(filepath.Dir(*out), name)
	if err := os.Mkdir(dir, 0o700); err != nil {
		return err
	}
	list, err := os.Create(filepath.Join(dir, "frames.txt"))
	if err != nil {
		return err
	}
	sound, err := os.Create(filepath.Join(dir, "sound.f32"))
	if err != nil {
		return err
	}
	d.shot = &shot{dir: dir, list: list, sound: sound, slots: make(chan bool, 12), start: time.Now()}
	return nil
}

func (d *driver) shut() {
	if s := d.shot; s != nil {
		s.wg.Wait()
		_ = s.list.Close()
		_ = s.sound.Close()
		fmt.Printf("%s: %d frames in %.1f s\n", filepath.Base(s.dir), s.n, time.Since(s.start).Seconds())
		d.shot = nil
	}
}

func (d *driver) render() error {
	d.guest.AdvanceFrame()
	if !d.guest.WaitFrame() || !d.guest.CompositeFrame() {
		return fmt.Errorf("frame: %w", d.guest.Err())
	}
	return nil
}

// step runs one thirtieth of a second.
func (d *driver) step() error {
	d.due = d.due.Add(time.Second / fps)
	if wait := time.Until(d.due); wait > 0 {
		time.Sleep(wait)
	} else {
		d.due = time.Now()
	}
	d.guest.AdvanceTicks(2)
	d.guest.WaitTicks()
	if err := d.guest.Err(); err != nil {
		return err
	}
	// Playback moves only when the host takes the sound.
	var mix []byte
	if rate := d.guest.AudioSampleRate(); rate > 0 {
		for _, s := range d.appendAudioStreams(nil) {
			if s.IsPlaying() {
				buf := make([]byte, rate/fps*8)
				n, _ := io.ReadFull(s, buf)
				if n > len(mix) {
					mix = buf[:n]
				}
			}
		}
		if s := d.shot; s != nil {
			mix = append(mix, make([]byte, rate/fps*8-len(mix))...)
			_, _ = s.sound.Write(mix)
		}
	}
	s := d.shot
	if s == nil {
		return nil
	}
	if err := d.render(); err != nil {
		return err
	}
	img := image.NewRGBA(d.screen.Bounds())
	d.screen.ReadPixels(img.Pix)
	if h := maphash.Bytes(seed, img.Pix); h != s.last {
		s.last, s.name = h, fmt.Sprintf("%05d.png", s.n)
		path := filepath.Join(s.dir, s.name)
		s.slots <- true
		s.wg.Go(func() {
			f, err := os.Create(path)
			if err == nil {
				err = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(f, img)
				err = errors.Join(err, f.Close())
			}
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
			}
			<-s.slots
		})
	}
	pressed := 0
	if d.down {
		pressed = 1
	}
	fmt.Fprintf(s.list, "%s %.1f %.1f %d %d\n", s.name, d.x, d.y, pressed, d.guest.CursorShape())
	s.n++
	return nil
}

func (d *driver) run(seconds float64) error {
	for range max(1, int(math.Round(seconds*fps))) {
		if err := d.step(); err != nil {
			return err
		}
	}
	return nil
}

func (d *driver) move(x, y, seconds float64) error {
	fx, fy := d.x, d.y
	if seconds == 0 {
		seconds = 0.25 + math.Hypot(x-fx, y-fy)/1600
	}
	n := max(1, int(seconds*fps))
	for i := 1; i <= n; i++ {
		t := float64(i) / float64(n)
		t = t * t * t * (t*(6*t-15) + 10)
		d.x, d.y = fx+(x-fx)*t, fy+(y-fy)*t
		d.guest.MoveCursor(d.x**zoom, d.y**zoom)
		if err := d.step(); err != nil {
			return err
		}
	}
	return nil
}

func (d *driver) Draw(screen *ebiten.Image) {
	// Nothing to present: the host window is hidden, and the guest's frame is composited into d.screen
	// in Update. Draw d.screen here instead if a visible host window is wanted.
}

func (d *driver) Layout(outsideWidth, outsideHeight int) (int, int) {
	return outsideWidth, outsideHeight
}

func main() {
	if err := xmain(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func xmain() error {
	flag.Parse()
	if *pkg == "" {
		return errors.New("specify the guest package with -pkg, e.g. -pkg ./examples/paint")
	}

	// A short temp dir keeps the unix socket path within the OS limit (~104 bytes on macOS).
	dir, err := os.MkdirTemp("", "vg")
	if err != nil {
		return err
	}
	defer func() {
		_ = os.RemoveAll(dir)
	}()

	ln, err := net.Listen("unix", filepath.Join(dir, "g.sock"))
	if err != nil {
		return err
	}
	defer func() {
		_ = ln.Close()
	}()

	endpoint, err := vmhost.EndpointURLFromAddr(ln.Addr())
	if err != nil {
		return err
	}

	cmd := exec.Command(*pkg, flag.Args()...)
	cmd.Env = append(os.Environ(), "EBITENGINE_VM_ENDPOINT="+endpoint)
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("starting the guest failed: %w", err)
	}
	var processDone bool
	defer func() {
		if processDone {
			return
		}
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	if dl, ok := ln.(interface{ SetDeadline(time.Time) error }); ok {
		if err := dl.SetDeadline(time.Now().Add(60 * time.Second)); err != nil {
			return err
		}
	}
	conn, err := ln.Accept()
	if err != nil {
		return fmt.Errorf("accepting the guest failed: %w", err)
	}
	// The listener served this one guest: retire the endpoint now that the guest has connected, so that
	// a process the guest starts cannot reach this host through it. Closing a Unix listener removes its
	// socket file. The deferred Close above covers the paths that return before this point.
	if err := ln.Close(); err != nil {
		return fmt.Errorf("closing the guest listener failed: %w", err)
	}

	// The OnAudioStream handler below is a method on d, so build d before the session; its guest field is
	// filled in once NewGuestSession returns.
	d := &driver{}
	// NewGuestSession performs the protocol handshake over the connection; it needs no graphics context,
	// so it can run before RunGame. IdleTimeout fails fast if the guest wedges. OnAudioStream collects the
	// guest's audio streams as they start (see the "Observing audio" section of SKILL.md).
	guest, err := vmhost.NewGuestSession(conn, &vmhost.NewGuestSessionOptions{
		IdleTimeout:   60 * time.Second,
		OnAudioStream: d.onAudioStream,
		OnTextInput:   func(t *vmhost.GuestTextInput) { d.text = t },
	})
	if err != nil {
		return err
	}
	d.guest = guest

	// Drive the guest from a hidden host window.
	ebiten.SetWindowVisible(false)
	runErr := ebiten.RunGame(d)

	// Close is called from Update, which is inside the host's frame.
	if d.closeErr != nil {
		slog.Warn("closing the guest session failed", "err", d.closeErr)
	}
	var waitErr error
	if d.guestSessionClosed {
		waitErr = waitForGuestExit(cmd)
	} else {
		// Update never ran (the host run ended before it), so the session was never closed and the guest is
		// still attached to this host. Kill and reap it; its exit status is expected and discarded.
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}
	processDone = true

	if runErr != nil {
		return fmt.Errorf("host run failed: %w", runErr)
	}
	if waitErr != nil {
		return waitErr
	}
	if err := guest.Err(); err != nil && !errors.Is(err, ebiten.Termination) {
		return fmt.Errorf("guest session failed: %w", err)
	}
	if !d.dumped {
		// Reachable when the guest terminated itself (its Update returned ebiten.Termination) before the
		// final frame rendered, or when the run advanced no ticks so no frame was requested.
		if err := guest.Err(); err != nil {
			return fmt.Errorf("the guest ended before the frame was captured: %w", err)
		}
		return errors.New("no frame was captured; the run must advance at least one tick")
	}
	slog.Info("wrote frame", "path", *out, "ticks", *ticks)
	return nil
}

// waitForGuestExit reaps the guest after its session was closed. The closed session left the guest
// without a host, which ends its RunGame without an error, so it exits with code 0 on its own; a non-zero
// exit is therefore a genuine guest failure (a crash), not teardown noise. The guest only notices the
// closed session when it next touches the connection, so one wedged in its own Update would never exit:
// the wait is bounded, and a guest that overruns it is killed and reported rather than hanging the run.
func waitForGuestExit(cmd *exec.Cmd) error {
	const guestExitTimeout = 30 * time.Second

	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()
	select {
	case err := <-done:
		if err != nil {
			return fmt.Errorf("the guest process exited with an error: %w", err)
		}
		return nil
	case <-time.After(guestExitTimeout):
		_ = cmd.Process.Kill()
		err := <-done
		return fmt.Errorf("the guest did not exit within %v of its session being closed (is its Update wedged?): %w", guestExitTimeout, err)
	}
}
