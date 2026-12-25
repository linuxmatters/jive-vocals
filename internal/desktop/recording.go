package desktop

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/guigui-gui/guigui"
	"github.com/linuxmatters/jive-vocals/internal/audio"
	"github.com/linuxmatters/jive-vocals/internal/locale"
	"github.com/nicksnyder/go-i18n/v2/i18n"
)

// A recording keeps its results until the person removes it.
type recording struct {
	path     string
	meta     audio.Metadata
	analysis analysis
	polish   polish
	before   *voiceprint
	after    *voiceprint     // Nil without a finished file.
	views    [2]view         // One for each workspace.
	ctx      context.Context // Until the person removes the recording.
	stop     context.CancelFunc
}

// outcome returns the state of the recording in a workspace.
func (r *recording) outcome(mode workspace) *outcome {
	if mode == polishing {
		return &r.polish.outcome
	}
	return &r.analysis.outcome
}

// busy reports that a worker needs the recording, so it must stay in the list.
func (r *recording) busy() bool { return r.analysis.busy() || r.polish.busy() }

var monoText = i18n.Message{ID: "mono", Description: "A recording with one channel.", Other: "Mono"}

func (r *recording) name() string { return filepath.Base(r.path) }

// about describes the format on one line.
func (r *recording) about() string {
	var channels string
	switch r.meta.Channels {
	case 1:
		channels = locale.Say(monoText)
	case 2:
		channels = locale.Say(i18n.Message{ID: "stereo", Description: "A recording with two channels.", Other: "Stereo"})
	default:
		channels = locale.Say(i18n.Message{
			ID:          "channels",
			Description: "The channels of a sound recording.",
			One:         "{{.Count}} channel",
			Other:       "{{.Count}} channels",
		}, locale.With{"Count": r.meta.Channels})
	}
	length := ""
	if r.meta.Duration > 0 {
		length = clock(r.meta.Duration)
	}
	return facts(length, locale.Decimal(float64(r.meta.SampleRate)/1000, -1)+" kHz", channels)
}

// facts puts separate statements side by side on one line.
func facts(texts ...string) string {
	return strings.Join(slices.DeleteFunc(texts, func(t string) bool { return t == "" }), " · ")
}

func clock(seconds float64) string {
	s := int(seconds + 0.5)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

func (v *app) remove(i int) {
	if v.recordings[i].busy() {
		return
	}
	v.recordings[i].stop()
	v.recordings = slices.Delete(v.recordings, i, i+1)
	if v.selected > i || v.selected == len(v.recordings) {
		v.selected = max(0, v.selected-1)
	}
	v.generation++
	guigui.RequestRebuild()
}
