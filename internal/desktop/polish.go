package desktop

import (
	"image"
	"image/color"
	"math"
	"path/filepath"
	"slices"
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
	level, peak   float64   // In dB.
	audible       bool      // The processor reported a level.
	length        float64   // Of the recording, in seconds.
	before, after []heard   // The levels of the first and the last pass.
	levels        []float64 // The level of each interval of the recording in dB.
	news          int       // It grows when the waveforms change.
	chain         pool.AdaptedSummary
	result        pool.CompletionResult
}

// The meter shows the same range as the terminal. The waveforms before and after
// share it, so their bars compare.
const quietest = -70.0

func (p *polish) advance(m pool.ProgressMsg) {
	if int(m.Pass) != p.pass {
		p.pass, p.passed = int(m.Pass), time.Now()
		if m.Pass == processor.PassProcessing {
			// The first pass only estimated how far it was.
			for i := range p.before {
				p.before[i].at = float64(i) / float64(len(p.before))
			}
			p.news++
		}
	}
	if m.Measurements != nil && p.levels == nil {
		for _, sample := range m.Measurements.Regions.IntervalSamples {
			p.levels = append(p.levels, sample.RMSLevel)
		}
	}
	p.progress, p.length = m.Progress, max(p.length, m.Duration)
	p.done = (float64(p.pass-1) + m.Progress) / float64(passes)
	if !m.HasLevel {
		return
	}
	if !p.audible {
		p.audible, p.peak = true, quietest
	}
	p.level, p.peak = m.Level, max(p.peak, m.Level)
	p.news++
	switch m.Pass {
	case processor.PassAnalysis:
		if at := m.Progress / processor.BandPhaseProgressStart; at <= 1 {
			p.before = append(p.before, heard{at, m.Level})
		}
	case processor.PassNormalising:
		p.after = append(p.after, heard{m.Progress, m.Level})
	case processor.PassProcessing, processor.PassMeasuring:
	}
}

// pair takes the levels before from the same moments as the levels after.
// Otherwise the two waveforms differ where the sound does not.
func (p *polish) pair() {
	p.news++
	if len(p.levels) == 0 {
		return
	}
	if p.short() {
		p.before = nil
		for i, db := range p.levels {
			p.before = append(p.before, heard{float64(i) / float64(len(p.levels)), db})
		}
		return
	}
	p.before = slices.Clone(p.after)
	for i, l := range p.before {
		p.before[i].level = p.levels[min(len(p.levels)-1, int(l.at*float64(len(p.levels))))]
	}
}

// short reports that the last pass gave too few levels for a waveform. It gives
// one for about each nine seconds of sound.
func (p *polish) short() bool { return len(p.after) < 2 }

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

func passNames() [passes]string {
	return [...]string{
		locale.Say(i18n.Message{ID: "pass-analyse", Description: "The first of four steps. A verb.", Other: "Analyse"}),
		locale.Say(i18n.Message{ID: "pass-process", Description: "The second of four steps: the filters change the sound. A verb.", Other: "Process"}),
		locale.Say(i18n.Message{ID: "pass-measure", Description: "The third of four steps: Vocals measures the changed sound. A verb.", Other: "Measure"}),
		locale.Say(i18n.Message{ID: "pass-normalise", Description: "The last of four steps: Vocals sets the final loudness. A verb.", Other: "Normalise"}),
	}
}

// A polishPlan divides the space for the selected recording.
type polishPlan struct {
	head, top, chain, before, after, foot image.Rectangle
}

// names is the space for the name of each waveform, in units.
const names = 3

func planPolish(r image.Rectangle, u int) polishPlan {
	r = r.Inset(u)
	var p polishPlan
	next := func(height int) image.Rectangle {
		at := r
		at.Max.Y = at.Min.Y + height
		r.Min.Y = at.Max.Y
		return at
	}
	p.head = next(9 * u / 4)
	p.top = next(9 * u / 2)
	next(u / 2)
	p.chain = next(5 * u / 2)
	next(u / 2)
	wave := max(3*u/2, min(8*u, (r.Dy()-7*u/4)/2))
	p.before = next(wave)
	next(u / 4)
	p.after = next(wave)
	next(u / 4)
	p.foot = next(5 * u / 4)
	p.before.Min.X += names * u
	p.after.Min.X += names * u
	return p
}

// tickPolish eases the moving values, and reports whether the picture changed.
func (d *detail) tickPolish(rec *recording, room int) bool {
	p := &rec.polish
	if d.of != rec || p.stage != working && d.stage != working {
		d.shift = 1 // An older result is not news.
		d.level, d.peak = quietest, quietest
	} else if p.stage == finished && d.stage == working {
		d.shift = 0
	}
	moving := p.stage == working || d.shift < 1
	d.of, d.stage = rec, p.stage
	d.shift = min(1, d.shift+1.0/45)
	if p.audible {
		d.level += (max(quietest, p.level) - d.level) * 0.15
		d.peak += (max(quietest, p.peak) - d.peak) * 0.2
	}
	for i, levels := range [][]heard{p.before, p.after} {
		if d.sides[i].tick(rec, samples(levels, room), p.news, func(bars []float64) { sampled(bars, levels) }) {
			moving = true
		}
	}
	return moving
}

func (d *detail) drawPolish(c canvas, p polishPlan, rec *recording) {
	u, o := c.u, &rec.polish
	middle := p.top.Min.Add(p.top.Size().Div(2))
	switch o.stage {
	case idle:
		c.box(p.top, theme.chrome, theme.line)
		c.note(locale.Say(i18n.Message{
			ID:    "not-polished",
			Other: "Polish makes a broadcast-ready copy beside this recording. It never changes the original.",
		}), middle.X, middle.Y, p.top.Dx()-2*u, theme.subtle, text.AlignCenter)
		return
	case waiting:
		c.box(p.top, theme.chrome, theme.line)
		c.note(locale.Say(waitingText), middle.X, middle.Y, p.top.Dx()-2*u, theme.subtle, text.AlignCenter)
		return
	case failed:
		return
	case working:
		d.drawPasses(c, p.top, o)
	case finished:
		d.drawResult(c, p.top, o)
		if o.err == "" {
			seconds, speed := o.result.ProcessingTime.Seconds(), ""
			if o.length > 0 && seconds > 0 {
				speed = times(o.length / seconds)
			}
			width := c.code().put(facts(clock(seconds), speed), p.foot.Max.X, (p.foot.Min.Y+p.foot.Max.Y)/2, 1, theme.subtle, false, text.AlignEnd)
			p.foot.Max.X -= width + u
			c.written(p.foot, locale.Say(i18n.Message{ID: "finished-file", Description: "Before the name of the file that Vocals made.", Other: "Finished file"}), filepath.Base(o.result.OutputPath))
		}
	}
	d.drawChain(c, p.chain, &o.chain)
	for i, r := range []image.Rectangle{p.before, p.after} {
		name, tone := locale.Say(i18n.Message{ID: "before", Description: "The sound of a recording before Vocals changes it.", Other: "Before"}), theme.sync
		if i == 1 {
			name, tone = locale.Say(i18n.Message{ID: "after", Description: "The sound of a recording after Vocals changed it.", Other: "After"}), theme.accent
		}
		c.box(r, theme.chrome, theme.line)
		if i == 1 && o.stage == finished && o.short() {
			c.note(locale.Say(i18n.Message{ID: "too-short", Description: "In the place of the waveform of the finished file.", Other: "This recording is too short for a waveform."}),
				(r.Min.X+r.Max.X)/2, (r.Min.Y+r.Max.Y)/2, r.Dx()-u, theme.subtle, text.AlignCenter)
		} else {
			d.sides[i].draw(c, r, tone.fill, 0, nil)
		}
		c.put(c.fit(name, 1, true, names*u-u/4), r.Min.X-names*u, (r.Min.Y+r.Max.Y)/2, 1, tone.text, true, text.AlignStart)
	}
}

// drawPasses shows the four passes, the time and the level.
func (d *detail) drawPasses(c canvas, r image.Rectangle, o *polish) {
	u, gap := c.u, c.u/4
	width := (r.Dx() - (passes-1)*gap) / passes
	for i, name := range passNames() {
		at := image.Rect(r.Min.X+i*(width+gap), r.Min.Y, r.Min.X+i*(width+gap)+width, r.Min.Y+3*u/8)
		done, ink := 0.0, theme.subtle
		switch {
		case i+1 < o.pass:
			done = 1
		case i+1 == o.pass:
			done, ink = o.progress, theme.ink
		}
		c.fill(at, theme.line)
		c.sweep(at, at.Min.X, at.Min.X+int(min(1, done)*float64(at.Dx())), func(part float64) color.RGBA {
			return theme.gradient((float64(at.Min.X-r.Min.X) + part*float64(at.Dx())) / float64(r.Dx()))
		})
		if i+1 == o.pass {
			// Some steps report nothing for a while. The pulse shows that Vocals works.
			x := min(at.Max.X-u/8, at.Min.X+int(done*float64(at.Dx())))
			pulse := 0.5 + 0.5*math.Sin(float64(d.ticks)/12)
			c.fill(image.Rect(x, at.Min.Y-u/8, x+u/8, at.Max.Y+u/8), blend(theme.line, theme.ink, pulse))
		}
		y := at.Max.Y + 5*u/8
		x := at.Min.X
		if i+1 < o.pass {
			c.glyph("check", image.Pt(x+3*u/8, y), 5*u/8, theme.accent.text)
			x += 7 * u / 8
		}
		c.put(c.fit(name, 1, i+1 == o.pass, at.Max.X-x), x, y, 1, ink, i+1 == o.pass, text.AlignStart)
	}

	progress := percent(o.progress)
	if o.length <= 0 && o.progress == 0 { // The processor reports no progress without a length.
		progress = ""
	}
	y := r.Min.Y + 17*u/8
	x := r.Min.X
	for _, fact := range [][2]string{
		{locale.Say(i18n.Message{ID: "progress", Description: "How much of this step is finished.", Other: "Progress"}), progress},
		{locale.Say(i18n.Message{ID: "elapsed", Description: "The time since the work on this recording began.", Other: "Elapsed"}), clock(math.Floor(time.Since(o.began).Seconds()))},
		{locale.Say(i18n.Message{ID: "speed", Description: "How many times faster than playing the sound.", Other: "Speed"}), o.speed()},
	} {
		width := c.put(fact[0], x, y, 1, theme.subtle, false, text.AlignStart) + u/2
		value := fact[1]
		if value == "" {
			value = "…"
		}
		c.code().put(value, x+width, y, 1, theme.ink, false, text.AlignStart)
		x += r.Dx() / 3
	}
	d.drawMeter(c, image.Rect(r.Min.X, r.Min.Y+23*u/8, r.Max.X, r.Max.Y), o)
}

func (d *detail) drawMeter(c canvas, r image.Rectangle, o *polish) {
	u := c.u
	value := "…"
	if o.audible {
		value = locale.Decimal(o.level, 1) + " dB"
	}
	c.code().put(value, r.Max.X, r.Min.Y+3*u/8, 1, theme.ink, false, text.AlignEnd)
	bar := image.Rect(r.Min.X, r.Min.Y, r.Max.X-4*u, r.Min.Y+3*u/4)
	c.fill(bar, theme.line)
	place := func(db float64) int {
		return bar.Min.X + int(max(0, min(1, 1-db/quietest))*float64(bar.Dx()))
	}
	c.sweep(bar, bar.Min.X, place(d.level), func(part float64) color.RGBA { return theme.loudness(quietest * (1 - part)) })
	if o.audible {
		x := place(d.peak)
		c.fill(image.Rect(x-u/8, bar.Min.Y-u/8, x, bar.Max.Y+u/8), theme.ink)
	}
	for db := quietest; db <= 0; db += 10 {
		align := text.AlignCenter
		switch db {
		case quietest:
			align = text.AlignStart
		case 0:
			align = text.AlignEnd
		}
		c.code().put(locale.Decimal(db, 0), place(db), bar.Max.Y+u/2, 0.85, theme.subtle, false, align)
	}
}

// A link is one stage of the filter chain, with its value on one or two lines.
type link struct {
	name       string
	set, on    bool
	value, sub string
}

func links(s *pool.AdaptedSummary) []link {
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
	return []link{
		{locale.Say(i18n.Message{ID: "filter-downmix", Description: "A step that makes one channel from two. At most 10 characters.", Other: "Downmix"}), ready, s.DownmixMono, locale.Say(monoText), hertz(float64(s.SampleRate))},
		{locale.Say(i18n.Message{ID: "filter-high-pass", Description: "A filter that removes the lowest sounds. At most 10 characters.", Other: "High-pass"}), ready, true, hertz(s.HighPassHz), ""},
		{locale.Say(i18n.Message{ID: "filter-low-pass", Description: "A filter that removes the highest sounds. At most 10 characters.", Other: "Low-pass"}), ready, s.LowPassHz > 0, hertz(s.LowPassHz), ""},
		{locale.Say(i18n.Message{ID: "filter-denoise", Description: "A step that removes noise. At most 10 characters.", Other: "Denoise"}), ready, noise != "", noise, ""},
		{locale.Say(i18n.Message{ID: "filter-gate", Description: "A noise gate. At most 10 characters.", Other: "Gate"}), ready, true, level(s.GateThreshDB), ""},
		{locale.Say(i18n.Message{ID: "filter-compressor", Description: "An audio compressor. At most 10 characters.", Other: "Compressor"}), ready, true, level(s.CompThreshDB), ""},
		{locale.Say(i18n.Message{ID: "filter-de-esser", Description: "A step that softens the hiss of the letter S. At most 10 characters.", Other: "De-esser"}), ready, s.DeesserOn, locale.Decimal(s.DeesserI, 2), ""},
		{locale.Say(i18n.Message{ID: "filter-limiter", Description: "An audio limiter. At most 10 characters.", Other: "Limiter"}), s.LimiterReady, s.LimiterEnabled, locale.Decimal(s.LimiterCeiling, 1), "dBTP"},
	}
}

func (d *detail) drawChain(c canvas, r image.Rectangle, s *pool.AdaptedSummary) {
	u, gap, chain := c.u, c.u/8, links(s)
	c.fill(image.Rect(r.Min.X, r.Min.Y+r.Dy()/2, r.Max.X, r.Min.Y+r.Dy()/2+2), theme.subtle)
	for i, l := range chain {
		at := r
		at.Min.X = r.Min.X + i*(r.Dx()+gap)/len(chain)
		at.Max.X = r.Min.X + (i+1)*(r.Dx()+gap)/len(chain) - gap
		surface, edge, ink := theme.chrome, theme.line, theme.subtle
		value := "…"
		switch {
		case l.set && l.on:
			surface, edge, ink, value = theme.raised, theme.accent.fill, theme.ink, l.value
		case l.set:
			l.sub, value = "", locale.Say(i18n.Message{ID: "filter-off", Description: "A filter that does nothing for this recording.", Other: "Off"})
		default:
			l.sub = ""
		}
		c.box(at, surface, edge)
		x, room := (at.Min.X+at.Max.X)/2, at.Dx()-u/8
		c.put(c.fit(l.name, 0.8, false, room), x, at.Min.Y+u/2, 0.8, ink, false, text.AlignCenter)
		y := at.Min.Y + 3*u/2
		if l.sub != "" {
			y -= u / 8
			c.code().put(c.code().fit(l.sub, 0.85, false, room), x, y+5*u/8, 0.85, ink, false, text.AlignCenter)
		}
		size := 0.85 * min(1, float64(room)/float64(c.code().measure(value, 0.85, false)))
		c.code().put(value, x, y, size, ink, false, text.AlignCenter)
	}
}

// A change is one measurement before and after.
type change struct {
	name, unit    string
	from, to      float64
	known, landed bool // Whether from and to have a value.
	digits        int
}

func changes(o *polish) []change {
	r, s := &o.result, &o.chain
	return []change{
		{locale.Say(loudnessText), "LUFS", r.InputLUFS, r.OutputLUFS, true, true, 1},
		{locale.Say(truePeakText), "dBTP", s.TruePeakDBTP, r.OutputTP, s.ChainReady, true, 1},
		{locale.Say(dynamicsText), "LU", s.InputLRA, r.OutputLRA, s.ChainReady, true, 1},
		{locale.Say(noiseFloorText), "dB", r.InputNoiseFloor, r.FinalNoiseFloor, r.HaveInputNoiseFloor, r.HaveFinalNoiseFloor, 0},
	}
}

// amount writes a level. The terminal shows the same limit for the noise floor.
func (h change) amount(v float64) string {
	if h.digits == 0 && (math.IsInf(v, -1) || v <= -96) {
		return "< -96 " + h.unit
	}
	return locale.Decimal(v, h.digits) + " " + h.unit
}

// drawResult shows the change of each measurement, and the two ratings.
func (d *detail) drawResult(c canvas, r image.Rectangle, o *polish) {
	u, gap, list := c.u, c.u/4, changes(o)
	for i, h := range list {
		at := image.Rect(r.Min.X+i*(r.Dx()+gap)/len(list), r.Min.Y, r.Min.X+(i+1)*(r.Dx()+gap)/len(list)-gap, r.Min.Y+3*u)
		c.box(at, theme.chrome, theme.line)
		x := at.Min.X + u/2
		c.put(c.fit(h.name, 1, false, at.Dx()-u), x, at.Min.Y+u/2, 1, theme.subtle, false, text.AlignStart)
		now, old := locale.Say(notMeasuredText), ""
		switch {
		case h.known && h.landed:
			old = h.amount(h.from)
			now = h.amount(h.to)
			if d.shift < 1 && !math.IsInf(h.from+h.to, 0) {
				now = h.amount(h.from + (h.to-h.from)*d.shift)
			}
		case h.landed:
			now = h.amount(h.to)
		case h.known:
			old = h.amount(h.from)
		}
		if h.landed {
			c.code().put(now, x, at.Min.Y+11*u/8, 1.15, theme.ink, true, text.AlignStart)
		} else {
			c.put(c.fit(now, 1, false, at.Dx()-u), x, at.Min.Y+11*u/8, 1, theme.subtle, false, text.AlignStart)
		}
		if old != "" {
			c.code().put("← "+old, x, at.Min.Y+9*u/4, 0.95, theme.subtle, false, text.AlignStart)
		}
	}
	scores := []struct {
		name  string
		stars int
	}{
		{locale.Say(recordingRatingText), o.result.RecordingQuality.Stars},
		{locale.Say(i18n.Message{ID: "processed-rating", Description: "The title of the star rating for the finished sound.", Other: "Processed"}), o.result.Quality.Stars},
	}
	// Long words leave less room for the stars.
	var words [2]int
	for i, score := range scores {
		words[i] = c.measure(score.name, 1, false) + c.measure(rating(score.stars), 1.1, true) + 3*u/4
	}
	star := min(7*u/8, (r.Dx()-words[0]-words[1]-u/2)/10-u/8)
	x, y := r.Min.X, r.Min.Y+31*u/8
	for i, score := range scores {
		width := words[i] + 5*(star+u/8)
		if i == 1 {
			x = min(max(r.Min.X+r.Dx()/2, x), r.Max.X-width)
		}
		c.rated(x+c.put(score.name, x, y, 1, theme.subtle, false, text.AlignStart)+u/2, y, score.stars, star)
		x += width + u/2
	}
}
