package desktop

import (
	"image"
	"math"
	"strings"

	"github.com/guigui-gui/guigui"
	bw "github.com/guigui-gui/guigui/basicwidget"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"github.com/linuxmatters/jive-vocals/internal/locale"
	"github.com/linuxmatters/jive-vocals/internal/pool"
	"github.com/linuxmatters/jive-vocals/internal/processor"
	"github.com/nicksnyder/go-i18n/v2/i18n"
)

// detail shows the selected recording in the current workspace.
type detail struct {
	guigui.DefaultWidget
	app   *app
	ticks int
	wave  waveform

	// The Polish workspace eases these to the latest values.
	sides       [2]waveform // Before and after.
	level, peak float64     // In dB.
	of          *recording
	stage       stage
	shift       float64 // From 0 to 1, after a recording finishes.
}

func (d *detail) WriteStateKey(_ *guigui.Context, k *guigui.StateKeyWriter) {
	k.WriteInt(d.app.generation)
	k.WriteInt(d.app.selected)
	k.WriteInt(int(d.app.mode))
	k.WriteString(d.app.speaks.code())
}

// A detailPlan divides the space for the selected recording.
type detailPlan struct {
	head, above, wave, under image.Rectangle
	verdict, values, foot    image.Rectangle
}

func planDetail(r image.Rectangle, u int) detailPlan {
	r = r.Inset(u)
	var p detailPlan
	next := func(height int) image.Rectangle {
		at := r
		at.Max.Y = at.Min.Y + height
		r.Min.Y = at.Max.Y
		return at
	}
	const cards, foot = 27, 8 // In quarters of a unit.
	p.head = next(9 * u / 4)
	p.above = next(u)
	p.wave = next(max(3*u, min(12*u, r.Dy()-7*u/4-(cards+foot)*u/4)))
	p.under = next(u)
	next(3 * u / 4)
	p.verdict = next(max(cards*u/4, min(8*u, r.Dy()-foot*u/4)))
	p.values = p.verdict
	p.verdict.Max.X = p.verdict.Min.X + p.verdict.Dx()/2 - u/4
	p.values.Min.X = p.verdict.Max.X + u/2
	p.foot = next(foot * u / 4)
	p.foot.Min.Y += u / 2
	return p
}

// whole ignores the notice, which covers the lower part until the person
// dismisses it.
func (d *detail) whole(b image.Rectangle, u int) image.Rectangle {
	if n := d.app.noticeLines(); n != 0 {
		b.Max.Y += noticeHeight(n, u)
	}
	return b
}

// troubleAt returns the place of a problem and the button for another try.
func (d *detail) troubleAt(o *outcome, b image.Rectangle, u int) image.Rectangle {
	b = d.whole(b, u)
	switch {
	case d.app.mode == polishing && o.stage == failed:
		return planPolish(b, u).top
	case d.app.mode == polishing:
		return planPolish(b, u).foot
	case o.stage == failed:
		p := planDetail(b, u)
		return image.Rect(p.foot.Min.X, p.under.Min.Y+u/2, p.foot.Max.X, p.foot.Max.Y)
	}
	return planDetail(b, u).foot
}

func (d *detail) selected() *recording {
	if len(d.app.recordings) == 0 { // A key removed the last one, before the next Build.
		return nil
	}
	return d.app.recordings[d.app.selected]
}

func (d *detail) Tick(c *guigui.Context, b *guigui.WidgetBounds) error {
	u, rec := bw.UnitSize(c), d.selected()
	if rec == nil {
		return nil
	}
	d.ticks++
	if d.app.mode == polishing {
		if d.tickPolish(rec, planPolish(d.whole(b.Bounds(), u), u).before.Dx()/barStep(u)) {
			guigui.RequestRedraw(d)
		}
		return nil
	}
	a := &rec.analysis
	bars := planDetail(d.whole(b.Bounds(), u), u).wave.Dx() / barStep(u)
	moved := d.wave.tick(rec, bars, len(a.heard)+len(a.levels), func(bars []float64) {
		if len(a.levels) != 0 {
			loudness(bars, a.levels)
		} else {
			arriving(bars, a.heard)
		}
	})
	if moved || a.stage == working && a.done == 0 {
		guigui.RequestRedraw(d)
	}
	return nil
}

func (d *detail) Draw(ctx *guigui.Context, b *guigui.WidgetBounds, dst *ebiten.Image) {
	rec := d.selected()
	if rec == nil {
		return
	}
	c := newCanvas(ctx, dst)
	u, whole := c.u, d.whole(b.Bounds(), c.u)
	p := planDetail(whole, u)
	r := p.head
	c.code().put(c.code().fit(rec.name(), 1.5, true, r.Dx()), r.Min.X, r.Min.Y+u/2, 1.5, theme.ink, true, text.AlignStart)
	c.put(rec.about(), r.Min.X, r.Min.Y+3*u/2, 1.05, theme.subtle, false, text.AlignStart)
	if d.app.mode == analysing {
		d.drawAnalysis(c, p, rec)
	} else {
		d.drawPolish(c, planPolish(whole, u), rec)
	}
	if o := rec.outcome(d.app.mode); o.err != "" {
		c.trouble(d.troubleAt(o, b.Bounds(), u), o)
	}
}

var (
	speechText = i18n.Message{ID: "speech", Description: "The part of a recording with a voice.", Other: "Speech"}
	roomText   = i18n.Message{ID: "room-tone", Description: "The part of a recording with only the sound of the quiet room.", Other: "Room tone"}
)

func (d *detail) drawAnalysis(c canvas, p detailPlan, rec *recording) {
	u, a := c.u, &rec.analysis
	c.box(p.wave, theme.chrome, theme.line)
	middle := p.wave.Min.Add(p.wave.Size().Div(2))
	status := image.Rect(p.wave.Min.X, p.under.Min.Y+u/2, p.wave.Max.X, p.under.Min.Y+u)
	switch a.stage {
	case idle:
		c.note(locale.Say(i18n.Message{
			ID:    "not-analysed",
			Other: "Analyse measures this recording and writes a report. It never changes the sound.",
		}), middle.X, middle.Y, p.wave.Dx()-2*u, theme.subtle, text.AlignCenter)
	case waiting:
		c.put(locale.Say(waitingText), middle.X, middle.Y, 1, theme.subtle, false, text.AlignCenter)
	case working:
		d.wave.draw(c, p.wave, theme.subtle, 0, nil)
		name := locale.Say(i18n.Message{ID: "analysing", Description: "Vocals measures a recording now.", Other: "Analysing"})
		c.running(status, name, a.done, d.ticks)
	case failed:
	case finished:
		marks := []mark{
			{a.speech, locale.Say(speechText), locale.Say(i18n.Message{ID: "no-speech", Other: "No speech found"}), theme.speech, false},
			{a.room, locale.Say(roomText), locale.Say(i18n.Message{ID: "no-room-tone", Other: "No room tone found"}), theme.room, true},
		}
		d.wave.draw(c, p.wave, theme.subtle, a.length, marks)
		marks[0].label(c, p.wave, p.above, a.length)
		marks[1].label(c, p.wave, p.under, a.length)
		d.drawVerdict(c, p.verdict, a)
		d.drawValues(c, p.values, a)
		if a.err == "" {
			c.written(p.foot, locale.Say(i18n.Message{ID: "report", Description: "Before the name of the file with the measurements.", Other: "Report"}), a.report)
		}
	}
}

// waitingText is for a recording in a run while every worker is busy.
var waitingText = i18n.Message{ID: "waiting", Description: "A recording that Vocals starts soon.", Other: "Waiting for another recording to finish"}

// running shows the progress of one recording. A file without a length in its
// header has no known progress, so a highlight moves instead.
func (c canvas) running(r image.Rectangle, name string, done float64, ticks int) {
	bar, y := image.Rect(r.Min.X, r.Min.Y, r.Max.X-2*c.u, r.Max.Y), (r.Min.Y+r.Max.Y)/2
	if done > 0 {
		c.progress(bar, 0, done)
		c.code().put(percent(done), r.Max.X, y, 1, theme.ink, false, text.AlignEnd)
	} else {
		from := 0.85 * (1 - math.Cos(float64(ticks)/15)) / 2
		c.progress(bar, from, from+0.15)
	}
	c.put(name, r.Min.X, y+c.u, 1, theme.ink, false, text.AlignStart)
}

func percent(done float64) string { return locale.Decimal(float64(int(100*min(1, done))), 0) + "%" }

// written names the file that Vocals wrote.
func (c canvas) written(r image.Rectangle, name, file string) {
	y := (r.Min.Y + r.Max.Y) / 2
	x := r.Min.X + c.put(name, r.Min.X, y, 1, theme.subtle, false, text.AlignStart) + c.u/2
	c.code().put(c.code().fit(file, 1, false, r.Max.X-x), x, y, 1, theme.ink, false, text.AlignStart)
}

// trouble says what failed, beside the button for another try. The cause comes
// from the processor, in English.
func (c canvas) trouble(r image.Rectangle, o *outcome) {
	what := locale.Say(i18n.Message{ID: "recording-failed", Other: "Vocals could not process this recording."})
	if o.stage == finished {
		what = locale.Say(i18n.Message{ID: "report-failed", Other: "Vocals could not write every report file."})
	}
	u, room := c.u, r.Dx()-7*c.u
	c.put(c.fit(what, 1, true, room), r.Min.X, r.Min.Y+u/4, 1, theme.warning.text, true, text.AlignStart)
	n := max(1, min(3, (r.Dy()-u/2)/(3*u/4)))
	for i, line := range c.code().lines(strings.TrimSpace(o.err), 0.95, room, n) {
		c.code().put(line, r.Min.X, r.Min.Y+u+i*3*u/4, 0.95, theme.subtle, false, text.AlignStart)
	}
}

func rating(stars int) string {
	switch stars {
	case 5:
		return locale.Say(i18n.Message{ID: "rating-excellent", Description: "A rating with five of five stars.", Other: "Excellent"})
	case 4:
		return locale.Say(i18n.Message{ID: "rating-great", Description: "A rating with four of five stars.", Other: "Great"})
	case 3:
		return locale.Say(i18n.Message{ID: "rating-good", Description: "A rating with three of five stars.", Other: "Good"})
	case 2:
		return locale.Say(i18n.Message{ID: "rating-fair", Description: "A rating with two of five stars.", Other: "Fair"})
	}
	return locale.Say(i18n.Message{ID: "rating-poor", Description: "The lowest rating, with one of five stars.", Other: "Poor"})
}

// rated draws the stars of a rating and its name.
func (c canvas) rated(x, y, stars, size int) {
	for i := range 5 {
		clr := theme.warning.fill
		if i >= stars {
			clr = theme.subtle
		}
		c.star(image.Pt(x+size/2+i*(size+c.u/8), y), size, i < stars, clr)
	}
	c.put(rating(stars), x+5*(size+c.u/8)+c.u/4, y, 1.1, theme.ink, true, text.AlignStart)
}

// Both workspaces show these.
var (
	recordingRatingText = i18n.Message{
		ID:          "recording-rating",
		Description: "The title of the star rating for the recording as it is, before Vocals changes the sound.",
		Other:       "Recording",
	}
	notMeasuredText = i18n.Message{ID: "not-measured", Other: "Not measured"}
	truePeakText    = i18n.Message{ID: "true-peak", Description: "A measurement: the highest level of the sound.", Other: "True peak"}
	noiseFloorText  = i18n.Message{ID: "noise-floor", Description: "A measurement: the level of the room without a voice.", Other: "Noise floor"}
	dynamicsText    = i18n.Message{ID: "dynamics", Description: "A measurement: the difference between quiet and loud parts.", Other: "Dynamics"}
	loudnessText    = i18n.Message{ID: "loudness", Description: "A measurement: the average loudness of the whole recording.", Other: "Loudness"}
)

func gainTexts(g processor.GainAdviceResult) (state, change string) {
	by := locale.With{"Change": locale.Decimal(max(g.DeltaDB, -g.DeltaDB), 0) + " dB"}
	lower := i18n.Message{ID: "lower-the-gain", Description: "The input gain is the control on the microphone or its interface.", Other: "Lower the input gain by about {{.Change}}."}
	switch g.Kind {
	case processor.GainClipping:
		return locale.Say(i18n.Message{ID: "gain-clipping", Description: "The recording is so loud that its peaks are cut off.", Other: "Clipping"}), locale.Say(lower, by)
	case processor.GainHot:
		return locale.Say(i18n.Message{ID: "gain-hot", Description: "The recording is a little too loud.", Other: "Too loud"}), locale.Say(lower, by)
	case processor.GainQuiet:
		return locale.Say(i18n.Message{ID: "gain-quiet", Description: "The recording is too quiet.", Other: "Too quiet"}),
			locale.Say(i18n.Message{ID: "raise-the-gain", Other: "Raise the input gain by about {{.Change}}."}, by)
	case processor.GainFine:
	}
	return locale.Say(i18n.Message{ID: "gain-fine", Description: "The input gain is right.", Other: "Level well set"}),
		locale.Say(i18n.Message{ID: "keep-the-gain", Other: "Keep the input gain as it is."})
}

func (d *detail) drawVerdict(c canvas, r image.Rectangle, a *analysis) {
	u := c.u
	c.box(r, theme.chrome, theme.line)
	r = r.Inset(3 * u / 4)
	c.put(locale.Say(recordingRatingText), r.Min.X, r.Min.Y+u/4, 1, theme.subtle, false, text.AlignStart)
	c.rated(r.Min.X, r.Min.Y+5*u/4, a.stars, 7*u/8)

	c.put(locale.Say(i18n.Message{ID: "input-gain", Description: "The title of advice about the control on the microphone or its interface.", Other: "Input gain"}),
		r.Min.X, r.Min.Y+21*u/8, 1, theme.subtle, false, text.AlignStart)
	state, change := gainTexts(a.advice)
	y, cell := r.Min.Y+29*u/8, 5*u/8
	for i := range pool.GainCells {
		at := image.Rect(r.Min.X+i*(cell+u/8), y-cell/2, r.Min.X+i*(cell+u/8)+cell, y+cell/2)
		if i < pool.GainLevel(a.advice.InputTP) {
			c.fill(at, theme.gauge[i])
		} else {
			c.frame(at, theme.subtle)
		}
	}
	x := r.Min.X + pool.GainCells*(cell+u/8) + u/4
	c.put(c.fit(state, 1.1, true, r.Max.X-x), x, y, 1.1, theme.ink, true, text.AlignStart)
	c.note(change, r.Min.X, r.Min.Y+39*u/8, r.Dx(), theme.ink, text.AlignStart)
}

// drawValues shows the measurements in the order of the terminal.
func (d *detail) drawValues(c canvas, r image.Rectangle, a *analysis) {
	c.box(r, theme.chrome, theme.line)
	r = r.Inset(5 * c.u / 8)
	rows := measurements(&a.values)
	for i, row := range rows {
		y := r.Min.Y + (2*i+1)*r.Dy()/(2*len(rows))
		var width int
		if row.value != "" {
			width = c.code().put(row.value, r.Max.X, y, 1, theme.ink, false, text.AlignEnd)
		} else {
			width = c.put(locale.Say(notMeasuredText), r.Max.X, y, 1, theme.subtle, false, text.AlignEnd)
		}
		c.put(c.fit(row.name, 1, false, r.Dx()-width-c.u/4), r.Min.X, y, 1, theme.subtle, false, text.AlignStart)
	}
}

type measurement struct{ name, value string }

func measurements(s *pool.AdaptedSummary) []measurement {
	when := func(known bool, v float64, digits int, unit string) string {
		if !known {
			return ""
		}
		return locale.Decimal(v, digits) + " " + unit
	}
	return []measurement{
		{locale.Say(truePeakText), when(true, s.TruePeakDBTP, 1, "dBTP")},
		{locale.Say(i18n.Message{ID: "voice-average", Description: "A measurement: the average level of the voice.", Other: "Voice average"}), when(s.HasSpeech, s.VoiceAvgDB, 1, "dB")},
		{locale.Say(noiseFloorText), when(s.HasNoiseFloor, s.NoiseFloorDB, 0, "dB")},
		{locale.Say(i18n.Message{ID: "voice-above-noise", Description: "A measurement: how much louder the voice is than the noise floor.", Other: "Voice above noise"}), when(s.HasSpeech && s.HasNoiseFloor, s.SeparationDB, 0, "dB")},
		{locale.Say(i18n.Message{ID: "gate-depth", Description: "How much the noise gate lowers the sound between words.", Other: "Gate depth"}), when(s.GateDepthDB > 0, s.GateDepthDB, 0, "dB")},
		{locale.Say(dynamicsText), when(true, s.InputLRA, 1, "LU → "+locale.Decimal(s.GateRatio, 1)+":1")},
		{locale.Say(i18n.Message{ID: "sibilance", Description: "A measurement: how strong the hiss of the letter S is.", Other: "Sibilance"}), when(s.HasSibilance, s.SibilanceDB, 0, "dB")},
		{locale.Say(loudnessText), when(true, s.InputLUFS, 1, "LUFS")},
	}
}
