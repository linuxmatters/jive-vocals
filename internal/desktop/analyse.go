package desktop

import (
	"fmt"
	"image"

	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"github.com/linuxmatters/jive-vocals/internal/locale"
	"github.com/linuxmatters/jive-vocals/internal/pool"
	"github.com/linuxmatters/jive-vocals/internal/processor"
	"github.com/nicksnyder/go-i18n/v2/i18n"
)

// These name the parts of the waveform.
var (
	speechText = i18n.Message{ID: "speech", Description: "The part of a recording with a voice.", Other: "Speech"}
	roomText   = i18n.Message{ID: "room-tone", Description: "The part of a recording with only the sound of the quiet room.", Other: "Room tone"}
)

// Both workspaces show these.
var (
	notMeasuredText     = i18n.Message{ID: "not-measured", Other: "Not measured"}
	truePeakText        = i18n.Message{ID: "true-peak", Description: "A measurement: the highest level of the sound.", Other: "True peak"}
	noiseFloorText      = i18n.Message{ID: "noise-floor", Description: "A measurement: the level of the room without a voice.", Other: "Noise floor"}
	dynamicsText        = i18n.Message{ID: "dynamics", Description: "A measurement: the difference between quiet and loud parts.", Other: "Dynamics"}
	voiceAboveNoiseText = i18n.Message{ID: "voice-above-noise", Description: "A measurement: how much louder the voice is than the noise floor.", Other: "Voice above noise"}
	loudnessText        = i18n.Message{ID: "loudness", Description: "A measurement: the average loudness of the whole recording.", Other: "Loudness"}
)

// everything makes every bar of a waveform a voice.
const everything = -200.0

func (w *lanes) drawAnalysis(c canvas, p lanePlan, rec *recording) {
	a, v := &rec.analysis, &rec.views[analysing]
	look := portrait{tones: theme.raw, length: rec.meta.Duration, gate: everything, reach: 1, beam: -1}
	if a.stage == working {
		look.reach, look.beam = v.reach, v.reach
	}
	if a.stage == finished {
		look.gate = a.values.GateThreshDB
	}
	c.voice(p.left, rec.before, look)
	switch a.stage {
	case idle, waiting, failed:
	case working:
		w.drawLevel(c, p.foot, v, a.audible)
	case finished:
		if a.err == "" && v.foot > 0.6 {
			w.drawMeasurements(c, p.foot, a, v)
		}
	}
}

// legend explains the two colours of the bars, when there is room for it.
func (c canvas) legend(x, y, room int) {
	u := c.u
	names := []string{locale.Say(speechText), locale.Say(roomText)}
	if c.measure(names[0]+names[1], 1, false)+2*u > room {
		return
	}
	for i, name := range names {
		ink := theme.raw[0]
		if i == 1 {
			ink = theme.subtle
		}
		c.dot(x+u/7, y, float32(u)/7, ink)
		x += c.put(name, x+2*u/5, y, 1, theme.ink, false, text.AlignStart) + u
	}
}

// drawLevel shows the level of the sound that Vocals reads now.
func (w *lanes) drawLevel(c canvas, r image.Rectangle, v *view, audible bool) {
	u := c.u
	value := "…"
	if audible {
		value = locale.Decimal(v.level, 1) + " dB"
	}
	y := r.Min.Y + r.Dy()/2
	c.code().put(value, r.Max.X, y, 1.4, theme.ink, true, text.AlignEnd)
	c.meter(image.Rect(r.Min.X, y-u/2, r.Max.X-5*u, y+u/2), v.level, v.peak)
}

func gainText(g processor.GainAdviceResult) string {
	switch g.Kind {
	case processor.GainClipping:
		return locale.Say(i18n.Message{ID: "gain-clipping", Description: "The recording is so loud that its peaks are cut off.", Other: "Clipping"})
	case processor.GainHot:
		return locale.Say(i18n.Message{ID: "gain-hot", Description: "The recording is a little too loud.", Other: "Too loud"})
	case processor.GainQuiet:
		return locale.Say(i18n.Message{ID: "gain-quiet", Description: "The recording is too quiet.", Other: "Too quiet"})
	case processor.GainFine:
	}
	return locale.Say(i18n.Message{ID: "gain-fine", Description: "The input gain is right.", Other: "Level well set"})
}

// columns divides a row, with a gap between the parts.
func columns(r image.Rectangle, n, gap int) []image.Rectangle {
	out := make([]image.Rectangle, n)
	for i := range out {
		out[i] = r
		out[i].Min.X = r.Min.X + i*(r.Dx()+gap)/n
		out[i].Max.X = r.Min.X + (i+1)*(r.Dx()+gap)/n - gap
	}
	return out
}

func (w *lanes) drawMeasurements(c canvas, r image.Rectangle, a *analysis, v *view) {
	s := &a.values
	grow := smooth(float64(v.since) / settle)
	at := columns(r, 6, c.u)
	c.gain(at[0], a.advice, grow)
	for i, g := range []gauge{
		{name: locale.Say(loudnessText), unit: "LUFS", low: -50, high: 0, to: s.InputLUFS, known: true, digits: 1, target: -16, tone: theme.stops[0]},
		{name: locale.Say(truePeakText), unit: "dBTP", low: -40, high: 0, to: s.TruePeakDBTP, known: true, digits: 1, tone: theme.stops[1]},
		{
			name: locale.Say(voiceAboveNoiseText), unit: "dB",
			low: -96, high: 0, from: s.NoiseFloorDB, to: s.VoiceAvgDB, hasFrom: true, span: true, known: s.HasSpeech && s.HasNoiseFloor,
			value: locale.Decimal(s.SeparationDB, 0), tone: theme.speech.fill,
		},
		{name: locale.Say(dynamicsText), unit: "LU", low: 0, high: 30, to: s.InputLRA, known: true, digits: 1, tone: theme.stops[2]},
		{
			name: locale.Say(i18n.Message{ID: "sibilance", Description: "A measurement: how strong the hiss of the letter S is.", Other: "Sibilance"}),
			unit: "dB", low: -24, high: 6, to: s.SibilanceDB, known: s.HasSibilance, tone: theme.warning.fill,
		},
	} {
		if !g.span {
			g.to = g.low + (g.to-g.low)*grow
		}
		c.gauge(at[i+1], g, 1)
	}
}

// gain says whether the input gain was right, and how far to move it.
func (c canvas) gain(r image.Rectangle, g processor.GainAdviceResult, grow float64) {
	u := c.u
	name := locale.Say(i18n.Message{ID: "input-gain", Description: "The title of advice about the control on the microphone or its interface.", Other: "Input gain"})
	c.put(c.fit(name, 1, false, r.Dx()), r.Min.X, r.Min.Y+u/3, 1, theme.subtle, false, text.AlignStart)
	level := pool.GainLevel(g.InputTP)
	value := gainText(g)
	if g.Kind != processor.GainFine {
		value = fmt.Sprintf("%s %s dB", value, signed(g.DeltaDB))
	}
	scale := min(1.3, 1.3*float64(r.Dx())/float64(max(1, c.measure(value, 1.3, true))))
	c.put(value, r.Min.X, r.Min.Y+r.Dy()/2+u/10, scale, theme.gauge[max(0, min(len(theme.gauge)-1, level-1))], true, text.AlignStart)
	bar := image.Rect(r.Min.X, r.Max.Y-u/3, r.Max.X, r.Max.Y-u/16)
	for i, at := range columns(bar, pool.GainCells, u/8) {
		clr := theme.line
		if float64(i) < float64(level)*grow {
			clr = theme.gauge[i]
		}
		c.round(at, clr, u/12)
	}
}

func signed(v float64) string {
	if v > 0 {
		return "+" + locale.Decimal(v, 0)
	}
	return locale.Decimal(v, 0)
}
