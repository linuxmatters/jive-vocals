package desktop

import (
	"image"
	"math"
	"time"

	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"github.com/linuxmatters/jive-vocals/internal/locale"
	"github.com/linuxmatters/jive-vocals/internal/pool"
	"github.com/linuxmatters/jive-vocals/internal/processor"
	"github.com/nicksnyder/go-i18n/v2/i18n"
)

const passes = int(processor.PassNormalising)

// A polish is what the Polish workspace shows of a recording.
type polish struct {
	outcome
	pass          int     // From 1.
	progress      float64 // Of this pass.
	began, passed time.Time
	level         float64 // In dB.
	audible       bool    // The processor reported a level.
	length        float64 // Of the recording, in seconds.
	chain         pool.AdaptedSummary
	result        pool.CompletionResult
}

func (p *polish) advance(m pool.ProgressMsg) {
	if int(m.Pass) != p.pass {
		p.pass, p.passed = int(m.Pass), time.Now()
	}
	p.progress, p.length = m.Progress, max(p.length, m.Duration)
	p.done = (float64(p.pass-1) + m.Progress) / float64(passes)
	if m.HasLevel {
		p.level, p.audible = m.Level, true
	}
}

// speed compares the length of the sound with the time that this pass takes.
// It is empty until the comparison means something.
func (p *polish) speed() string {
	took, done := time.Since(p.passed).Seconds(), p.progress
	if p.pass == int(processor.PassAnalysis) {
		done = min(1, done/processor.BandPhaseProgressStart)
	}
	if p.length <= 0 || p.progress <= 0.02 || took <= 0.3 {
		return ""
	}
	return times(done * p.length / took)
}

func times(v float64) string { return locale.Decimal(v, 1) + "×" }

func passName(pass int) string {
	switch processor.PassNumber(pass) {
	case processor.PassProcessing:
		return locale.Say(i18n.Message{ID: "pass-process", Description: "The second of four steps: the filters change the sound. A verb.", Other: "Process"})
	case processor.PassMeasuring:
		return locale.Say(i18n.Message{ID: "pass-measure", Description: "The third of four steps: Vocals measures the changed sound. A verb.", Other: "Measure"})
	case processor.PassNormalising:
		return locale.Say(i18n.Message{ID: "pass-normalise", Description: "The last of four steps: Vocals sets the final loudness. A verb.", Other: "Normalise"})
	case processor.PassAnalysis:
	}
	return locale.Say(i18n.Message{ID: "pass-analyse", Description: "The first of four steps. A verb.", Other: "Analyse"})
}

func (w *lanes) drawPolish(c canvas, p lanePlan, rec *recording) {
	o, v := &rec.polish, &rec.views[polishing]
	raw := portrait{tones: theme.raw, length: rec.meta.Duration, gate: everything, reach: 1, beam: -1}
	if o.stage == working {
		pass, reach := v.place(polishing)
		raw.beam = reach
		if pass == int(processor.PassAnalysis) {
			raw.reach = reach
		}
	}
	c.voice(p.left, rec.before, raw)
	if o.stage != working && o.stage != finished {
		return
	}
	if o.stage == working {
		if v.split > 0.95 {
			w.drawMachine(c, p, o, v)
		}
		if v.foot > 0.95 {
			w.drawChain(c, p.foot, o, v)
		}
		return
	}
	done := portrait{tones: theme.stops, length: rec.meta.Duration, gate: everything, reach: 1, beam: -1}
	if v.wipe < 1 { // The finished sound sweeps in.
		done.beam = smooth(v.wipe)
		done.reach = done.beam
	}
	c.voice(p.right, rec.after, done)
	if o.err == "" && v.foot > 0.6 {
		at := columns(p.foot, 5, c.u)
		for i, g := range changes(o) {
			c.gauge(at[i], g, smooth(float64(v.since-8)/settle))
		}
	}
}

// drawMachine shows the four passes as a ring, with the time and the level.
func (w *lanes) drawMachine(c canvas, p lanePlan, o *polish, v *view) {
	u, r := c.u, p.right
	size := min(r.Dy(), 9*u)
	ring := image.Rect(r.Min.X+u/3, r.Min.Y+(r.Dy()-size)/2, r.Min.X+u/3+size, r.Min.Y+(r.Dy()+size)/2)
	c.ring(ring, v.way.at, wave(w.ticks, 45))
	pass, _ := v.place(polishing)
	done := percent(v.way.at / float64(passes))

	// Low lanes have the texts above the sound, beside the name.
	x, right, low := ring.Max.X+2*u/3, r.Max.X-u/3, r.Dy() < 5*u/2
	high := min(r.Dy(), 9*u/2)
	top := r.Min.Y + (r.Dy()-high)/2
	line := func(part float64) int { return top + int(part*float64(high)) }
	first, lights := line(0.2), image.Rect(x, line(0.7), right, line(0.98))
	if low {
		first, lights = (p.head.Min.Y+p.head.Max.Y)/2, image.Rect(x, r.Min.Y+r.Dy()/6, right, r.Max.Y-r.Dy()/6)
		x = r.Min.X
	}
	value := "…"
	if o.audible {
		value = locale.Decimal(v.level.at, 1) + " dB"
	}
	end := right - max(5*u, c.code().put(value, right, first, 1.2, theme.ink, true, text.AlignEnd))
	step := locale.Decimal(float64(pass), 0) + "/" + locale.Decimal(float64(passes), 0)
	spent := facts(clock(math.Floor(time.Since(o.began).Seconds())), o.speed())
	big := 1.5
	if low {
		big = 1.2
	}
	after := x + c.put(c.fit(passName(pass), big, true, end-x-2*u), x, first, big, theme.ink, true, text.AlignStart) + u/2
	if low {
		step = facts(done, spent) // The ring shows the pass.
		if c.code().measure(step, 1, false) > end-after {
			step = done
		}
	} else {
		middle := ring.Min.Add(ring.Size().Div(2))
		c.code().put(done, middle.X, middle.Y, 0.42*float64(size)/float64(u), theme.ink, true, text.AlignCenter)
		c.code().put(spent, x, line(0.5), 1, theme.subtle, false, text.AlignStart)
	}
	c.code().put(c.code().fit(step, 1, false, end-after), after, first, 1, theme.subtle, false, text.AlignStart)
	c.meter(lights, v.level.at, v.peak)
}

// stages is the length of the filter chain.
const stages = 8

// A link is one stage of the filter chain.
type link struct {
	name    string
	set, on bool
	value   string
}

func links(s *pool.AdaptedSummary) [stages]link {
	hertz := func(v float64) string {
		if v >= 1000 {
			return locale.Decimal(math.Round(v/100)/10, -1) + " kHz"
		}
		return locale.Decimal(v, 0) + " Hz"
	}
	level := func(v float64) string { return locale.Decimal(v, 1) + " dB" }
	noise := ""
	switch {
	case s.DenoiseNLM && s.DenoiseFFT:
		noise = "NLM+FFT"
	case s.DenoiseNLM:
		noise = "NLM"
	case s.DenoiseFFT:
		noise = "FFT"
	}
	ready := s.ChainReady
	return [...]link{
		{locale.Say(i18n.Message{ID: "filter-downmix", Description: "A step that makes one channel from two. At most 10 characters.", Other: "Downmix"}), ready, s.DownmixMono, locale.Say(monoText)},
		{locale.Say(i18n.Message{ID: "filter-high-pass", Description: "A filter that removes the lowest sounds. At most 10 characters.", Other: "High-pass"}), ready, true, hertz(s.HighPassHz)},
		{locale.Say(i18n.Message{ID: "filter-low-pass", Description: "A filter that removes the highest sounds. At most 10 characters.", Other: "Low-pass"}), ready, s.LowPassHz > 0, hertz(s.LowPassHz)},
		{locale.Say(i18n.Message{ID: "filter-denoise", Description: "A step that removes noise. At most 10 characters.", Other: "Denoise"}), ready, noise != "", noise},
		{locale.Say(i18n.Message{ID: "filter-gate", Description: "A noise gate. At most 10 characters.", Other: "Gate"}), ready, true, level(s.GateThreshDB)},
		{locale.Say(i18n.Message{ID: "filter-compressor", Description: "An audio compressor. At most 10 characters.", Other: "Compressor"}), ready, true, level(s.CompThreshDB)},
		{locale.Say(i18n.Message{ID: "filter-de-esser", Description: "A step that softens the hiss of the letter S. At most 10 characters.", Other: "De-esser"}), ready, s.DeesserOn, locale.Decimal(s.DeesserI, 2)},
		{locale.Say(i18n.Message{ID: "filter-limiter", Description: "An audio limiter. At most 10 characters.", Other: "Limiter"}), s.LimiterReady, s.LimiterEnabled, level(s.LimiterCeiling) + "TP"},
	}
}

var filterOffText = i18n.Message{ID: "filter-off", Description: "A filter that does nothing for this recording.", Other: "Off"}

// drawChain shows the filters as lights on a cable. Each one lights when
// Vocals sets it. The sparks on the cable show only that the filters work.
func (w *lanes) drawChain(c canvas, r image.Rectangle, o *polish, v *view) {
	u, chain := c.u, links(&o.chain)
	at := columns(r, stages, 0)
	y := r.Min.Y + 2*u/5
	place := func(i int) int { return (at[i].Min.X + at[i].Max.X) / 2 }
	c.fill(image.Rect(place(0), y-1, place(stages-1), y+1), theme.line)
	for i := range stages - 1 {
		end := place(i) + int(float64(place(i+1)-place(i))*v.lit[i+1])
		if v.lit[i+1] > 0 {
			c.fill(image.Rect(place(i), y-1, end, y+1), theme.gradient(float64(i)/(stages-1)))
		}
	}
	if pass, _ := v.place(polishing); pass == int(processor.PassProcessing) || pass == int(processor.PassNormalising) {
		const sparks, turn = 5, 260
		for i := range sparks {
			part := math.Mod(float64(w.ticks)/turn+float64(i)/sparks, 1)
			x := place(0) + int(part*float64(place(stages-1)-place(0)))
			clr := theme.gradient(part)
			c.dot(x, y, float32(u)/7, fade(clr, 0.35))
			c.dot(x, y, float32(u)/14, blend(clr, theme.ink, 0.5))
		}
	}
	for i, l := range chain {
		x, lit := place(i), v.lit[i]
		clr, ink, value := theme.gradient(float64(i)/(stages-1)), theme.subtle, "…"
		radius := float32(u) / 5
		c.dot(x, y, radius*1.35, theme.chrome)
		switch {
		case l.set && l.on && lit > 0.02:
			ink, value = theme.ink, l.value
			flash := 1 + 1.6*float32(math.Sin(math.Pi*lit))
			c.dot(x, y, radius*1.9*flash, fade(clr, 0.28))
			c.dot(x, y, radius, blend(theme.line, clr, lit))
		case l.set && lit > 0.02:
			value = locale.Say(filterOffText)
			fallthrough
		default:
			c.dot(x, y, radius, theme.line)
			c.dot(x, y, radius*0.55, theme.chrome)
		}
		room := at[i].Dx() - u/4
		c.put(c.fit(l.name, 0.95, false, room), x, r.Min.Y+23*u/20, 0.95, theme.subtle, false, text.AlignCenter)
		size := min(1.1, 1.1*float64(room)/float64(max(1, c.code().measure(value, 1.1, true))))
		c.code().put(value, x, r.Min.Y+37*u/20, size, ink, true, text.AlignCenter)
	}
}

// changes lists the measurements before and after.
func changes(o *polish) []gauge {
	r, s := &o.result, &o.chain
	return []gauge{
		{name: locale.Say(loudnessText), unit: "LUFS", low: -50, high: 0, from: r.InputLUFS, to: r.OutputLUFS, hasFrom: true, known: true, digits: 1, target: -16, tone: theme.stops[0]},
		{name: locale.Say(truePeakText), unit: "dBTP", low: -40, high: 0, from: s.TruePeakDBTP, to: r.OutputTP, hasFrom: s.ChainReady, known: true, digits: 1, target: -1, tone: theme.stops[1]},
		{name: locale.Say(dynamicsText), unit: "LU", low: 0, high: 30, from: s.InputLRA, to: r.OutputLRA, hasFrom: s.ChainReady, known: r.OutputLRA > 0, digits: 1, tone: theme.stops[2]},
		{name: locale.Say(noiseFloorText), unit: "dB", low: -96, high: -30, from: r.InputNoiseFloor, to: r.FinalNoiseFloor, hasFrom: r.HaveInputNoiseFloor, known: r.HaveFinalNoiseFloor, tone: theme.raw[1]},
		{name: locale.Say(voiceAboveNoiseText), unit: "dB", low: 0, high: 80, from: r.InputSeparation, to: r.OutputSeparation, hasFrom: true, known: r.HaveSeparation, tone: theme.speech.fill},
	}
}
