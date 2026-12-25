package desktop

import (
	"context"
	"errors"
	"image"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"

	"github.com/guigui-gui/guigui"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"github.com/linuxmatters/jive-vocals/internal/audio"
	"github.com/linuxmatters/jive-vocals/internal/locale"
	"github.com/nicksnyder/go-i18n/v2/i18n"
)

// A candidate is a file that the person offers.
type candidate struct {
	path   string
	meta   *audio.Metadata
	reason *i18n.Message // Why it is not a recording. Nil for a recording.
	err    error         // For a reason that names it.
}

// A problem is one line of the notice at the bottom of the window. The text is
// a function, because the language can change.
type problem struct {
	name string
	text func() string
}

func (v *app) takeDrop() {
	files := ebiten.DroppedFiles()
	if files == nil {
		return
	}
	paths, err := droppedPaths(files, ".", nil)
	if err != nil {
		v.report("", i18n.Message{ID: "files-not-taken", Other: "Could not take these files: {{.Error}}"}, err)
	}
	v.check(paths)
}

// droppedPaths finds the files that the person dropped. Ebitengine puts files
// from different folders in a tree of invented folders, which have no system
// data. A folder that the person dropped has it, and is not opened.
func droppedPaths(files fs.FS, folder string, paths []string) ([]string, error) {
	entries, failed := fs.ReadDir(files, folder)
	for _, entry := range entries {
		if info, err := entry.Info(); err == nil && info.IsDir() && info.Sys() == nil {
			if paths, err = droppedPaths(files, path.Join(folder, entry.Name()), paths); err != nil {
				failed = err
			}
		} else if file, ok := entry.(ebiten.AbsPather); ok {
			paths = append(paths, file.AbsPath())
		}
	}
	return paths, failed
}

func (v *app) chooseFiles() {
	v.chooser.files(locale.Say(addText), func(err error) {
		v.report("", i18n.Message{ID: "no-file-chooser", Other: "Cannot open file chooser: {{.Error}}"}, err)
	}, v.check)
}

// report adds a line to the notice. A problem without a file goes first and
// replaces the last one, so the files cannot hide it.
func (v *app) report(name string, m i18n.Message, err error) {
	at := len(v.problems)
	if name == "" {
		at = 0
		v.problems = slices.DeleteFunc(v.problems, func(p problem) bool { return p.name == "" })
	}
	v.problems = slices.Insert(v.problems, at, problem{name, func() string { return locale.Say(m, locale.With{"Error": err}) }})
	v.generation++
}

// check reads the files beside the window, because a slow disk must not stop it.
func (v *app) check(paths []string) {
	if len(paths) == 0 {
		return
	}
	v.checking++
	go func() {
		group := make([]candidate, len(paths))
		for i, path := range paths {
			group[i] = examine(path)
		}
		select {
		case v.arrivals <- group:
		case <-v.ctx.Done():
		}
	}()
}

func examine(path string) candidate {
	c := candidate{path: path}
	if abs, err := filepath.Abs(path); err == nil {
		c.path = abs
	}
	notRecording := &i18n.Message{ID: "file-is-not-a-recording", Description: "Why Vocals did not add a file.", Other: "This is not a recording that Vocals can read."}
	info, err := os.Stat(c.path)
	if err == nil && info.Mode().IsRegular() {
		var file *os.File
		if file, err = os.Open(c.path); err == nil {
			file.Close()
		}
	}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		c.reason = &i18n.Message{ID: "file-does-not-exist", Description: "Why Vocals did not add a file.", Other: "This file does not exist."}
		return c
	case errors.Is(err, fs.ErrPermission):
		c.reason = &i18n.Message{ID: "file-not-readable", Description: "Why Vocals did not add a file.", Other: "Vocals has no permission to read this file."}
		return c
	case err != nil:
		if p := new(fs.PathError); errors.As(err, &p) {
			err = p.Err // The notice names the file.
		}
		c.reason, c.err = &i18n.Message{ID: "file-error", Description: "Why Vocals did not add a file.", Other: "Vocals cannot read this file: {{.Error}}"}, err
		return c
	case info.IsDir():
		c.reason = &i18n.Message{ID: "file-is-a-folder", Description: "Why Vocals did not add a file.", Other: "This is a folder. Add the recordings inside it."}
		return c
	case !info.Mode().IsRegular(): // Opening a pipe can wait without end.
		c.reason = notRecording
		return c
	}
	reader, meta, err := audio.OpenAudioFile(c.path)
	if err == nil {
		reader.Close()
	}
	// FFmpeg opens some text files as audio without a sample rate.
	if err != nil || meta.SampleRate <= 0 || meta.Channels <= 0 {
		c.reason = notRecording
		return c
	}
	c.meta = meta
	return c
}

// receive adds the recordings to the list, and reports the other files.
func (v *app) receive(group []candidate) {
	first := -1
	for _, c := range group {
		if c.reason != nil {
			v.report(filepath.Base(c.path), *c.reason, c.err)
			continue
		}
		at := slices.IndexFunc(v.recordings, func(r *recording) bool { return r.path == c.path })
		if at < 0 {
			at = len(v.recordings)
			rec := &recording{path: c.path, meta: *c.meta}
			rec.ctx, rec.stop = context.WithCancel(v.ctx)
			rec.before = readVoiceprint(rec.ctx, c.path)
			v.recordings = append(v.recordings, rec)
		}
		if first < 0 {
			first = at
		}
	}
	if first >= 0 {
		v.selected = first
		v.lanes.reveal = true
	}
	v.generation++
	guigui.RequestRebuild()
}

const noticeRows = 5

func (v *app) noticeLines() int { return min(len(v.problems), noticeRows) }

func noticeHeight(lines, u int) int { return u + lines*7*u/8 }

// dismissProblems removes the files with a name on the screen, so that the next
// ones show.
func (v *app) dismissProblems() {
	named := len(v.problems)
	if named > noticeRows {
		named = noticeRows - 1
	}
	v.problems = v.problems[named:]
	v.generation++
}

// drawNotice names each file that is not in the list, with the reason.
func (v *app) drawNotice(c canvas, r image.Rectangle) {
	u := c.u
	c.fill(r, theme.chrome)
	c.fill(image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+1), theme.line)
	code, right := c.code(), r.Max.X-5*u/2
	for i := range v.noticeLines() {
		x, y := r.Min.X+3*u/4, r.Min.Y+u/2+(2*i+1)*7*u/16
		if left := len(v.problems) - i; i == noticeRows-1 && left > 1 {
			c.put(locale.Say(i18n.Message{
				ID:          "more-files-not-added",
				Description: "The last line of a list of files that Vocals did not add.",
				One:         "{{.Count}} more file was not added.",
				Other:       "{{.Count}} more files were not added.",
			}, locale.With{"Count": left}), x, y, 1, theme.warning.text, false, text.AlignStart)
			return
		}
		p := v.problems[i]
		if p.name != "" {
			x += code.put(code.fit(p.name, 1, true, (right-x)*2/5), x, y, 1, theme.ink, true, text.AlignStart) + u/2
		}
		c.put(c.fit(p.text(), 1, false, right-x), x, y, 1, theme.warning.text, false, text.AlignStart)
	}
}
