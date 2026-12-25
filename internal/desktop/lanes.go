package desktop

import (
	"image"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/guigui-gui/guigui"
	bw "github.com/guigui-gui/guigui/basicwidget"
	"github.com/guigui-gui/guigui/basicwidget/basicwidgetdraw"
	"github.com/guigui-gui/guigui/clipboard"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"github.com/linuxmatters/jive-vocals/internal/locale"
	"github.com/nicksnyder/go-i18n/v2/i18n"
)

// The lanes show every recording at once, one below the other. They share the
// height of the window, and scroll only when that becomes too little.
type lanes struct {
	guigui.DefaultWidget
	app    *app
	room   int // The height of the window for the lanes.
	over   spot
	tip    bw.TooltipArea
	copied struct {
		recording *recording
		mode      workspace
		ticks     int // Until the check mark goes away.
	}
	reveal bool // Scroll to the selected lane.
	ticks  int
}

// A spot is the part of a lane under the pointer.
type spot struct {
	lane   int // From 1.
	button spotButton
}

type spotButton int

const (
	noButton spotButton = iota
	removeButton
	copyButton
	retryButton
	advice // Not a button, but it has a tooltip.
)

// A lanePlan divides one lane.
type lanePlan struct {
	card, head, remove image.Rectangle
	copy               image.Rectangle // Empty without a result.
	left, right        image.Rectangle // The sound before, and the work or the sound after.
	foot, note         image.Rectangle
}

// advice is the place of the advice in the Analyse workspace.
func (p *lanePlan) advice() image.Rectangle {
	if p.note.Empty() {
		return p.head
	}
	return p.note
}

func laneGap(u int) int { return 2 * u / 5 }

func (w *lanes) height(u int) int {
	each := func(n int) int { return (w.room - (n+1)*laneGap(u)) / n }
	// More than three share the height only while the pictures stay clear.
	return max(28*u/5, min(7*u, each(3)), each(max(1, len(w.app.recordings))))
}

func (w *lanes) plan(b image.Rectangle, i, u int) lanePlan {
	var p lanePlan
	h, gap := w.height(u), laneGap(u)
	v := &w.app.recordings[i].views[w.app.mode]
	p.card = image.Rect(b.Min.X+gap, 0, b.Max.X-gap, h).Add(image.Pt(0, b.Min.Y+gap+i*(h+gap)))
	p.card = p.card.Add(image.Pt(0, int(float64(2*u)*(1-smooth(float64(v.age)/arrive)))))
	r := p.card.Inset(2 * u / 5)
	p.head = image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+u)
	p.remove = image.Rect(r.Max.X-u, r.Min.Y, r.Max.X, r.Min.Y+u)
	p.head.Max.X = p.remove.Min.X - u/3
	if w.app.recordings[i].outcome(w.app.mode).stage == finished {
		p.copy = p.remove.Sub(image.Pt(9*u/8, 0))
		p.head.Max.X = p.copy.Min.X - u/4
	}
	if h >= 10*u { // A lower lane has the advice beside the name.
		p.note = image.Rect(r.Min.X, r.Max.Y-int(v.note*float64(u)), r.Max.X, r.Max.Y)
		r.Max.Y -= int(v.note * float64(5*u/4))
	}
	p.foot = image.Rect(r.Min.X, r.Max.Y-footHeight(h, u), r.Max.X, r.Max.Y)
	picture := image.Rect(r.Min.X, r.Min.Y+6*u/5, r.Max.X, r.Max.Y-int(v.foot*float64(footHeight(h, u)+u/3)))
	p.left, p.right = picture, picture
	half := int(v.split * float64(picture.Dx()+3*u/5) / 2)
	p.left.Max.X -= half
	p.right.Min.X = p.left.Max.X + 3*u/5
	return p
}

// footHeight gives a tall lane more space for its numbers.
func footHeight(lane, u int) int { return max(21*u/10, min(3*u, lane/4)) }

// retry is the place of the button for another try.
func (w *lanes) retry(c canvas, p lanePlan) image.Rectangle {
	width := c.measure(locale.Say(retryText), 1, true) + c.u
	return image.Rect(p.foot.Max.X-width, p.foot.Min.Y+c.u/4, p.foot.Max.X, p.foot.Min.Y+3*c.u/2)
}

var retryText = i18n.Message{ID: "try-again", Other: "Try again"}

func (w *lanes) Measure(c *guigui.Context, limits guigui.Constraints) image.Point {
	u := bw.UnitSize(c)
	width, _ := limits.FixedWidth()
	return image.Pt(width, len(w.app.recordings)*(w.height(u)+laneGap(u))+laneGap(u))
}

func (w *lanes) WriteStateKey(_ *guigui.Context, k *guigui.StateKeyWriter) {
	k.WriteInt(w.app.generation)
	k.WriteInt(w.app.selected)
	k.WriteInt(int(w.app.mode))
	k.WriteInt(w.room)
	k.WriteString(w.app.speaks.code())
	k.WriteBool(w.focused())
	if w.over.button != noButton { // For the tooltip.
		k.WriteInt(int(w.over.button))
		k.WriteInt(w.over.lane)
	}
}

func (w *lanes) Build(_ *guigui.Context, a *guigui.ChildAdder) error {
	a.AddWidget(&w.tip)
	switch w.over.button {
	case removeButton:
		w.tip.SetText(withKeys(locale.Say(removeText), removeKey()))
	case copyButton:
		w.tip.SetText(withKeys(locale.Say(copyText), commandName()+"C"))
	case advice:
		if w.over.lane <= len(w.app.recordings) { // Until Tick sees a removal.
			a := &w.app.recordings[w.over.lane-1].analysis
			w.tip.SetText(explained(tips(a.advice, &a.values)))
		}
	case noButton, retryButton:
	}
	return nil
}

func (w *lanes) Layout(_ *guigui.Context, b *guigui.WidgetBounds, l *guigui.ChildLayouter) {
	l.LayoutWidget(&w.tip, b.Bounds())
}

func (w *lanes) focused() bool {
	s, ok := w.app.ring.current()
	return ok && s.widget == w
}

// canRetry reports that a lane shows a problem and the button for another try.
func (w *lanes) canRetry(rec *recording) bool {
	return w.app.run == nil && rec.outcome(w.app.mode).err != ""
}

// under finds the part at the pointer, and the place of its button.
func (w *lanes) under(c *guigui.Context, b *guigui.WidgetBounds) (spot, image.Rectangle) {
	if !b.IsHitAtCursor() {
		return spot{}, image.Rectangle{}
	}
	at := image.Pt(ebiten.CursorPosition())
	cv := newCanvas(c, nil)
	for i, rec := range w.app.recordings {
		p := w.plan(b.Bounds(), i, cv.u)
		switch {
		case !at.In(p.card):
			continue
		case at.In(p.remove) && !rec.busy():
			return spot{i + 1, removeButton}, p.remove
		case at.In(p.copy):
			return spot{i + 1, copyButton}, p.copy
		case w.canRetry(rec) && at.In(w.retry(cv, p)):
			return spot{i + 1, retryButton}, image.Rectangle{} // It has a text.
		}
		if place := p.advice(); w.app.mode == analysing && rec.analysis.current() && at.In(place) {
			return spot{i + 1, advice}, place
		}
		return spot{i + 1, noButton}, image.Rectangle{}
	}
	return spot{}, image.Rectangle{}
}

func (w *lanes) Tick(c *guigui.Context, b *guigui.WidgetBounds) error {
	w.ticks++
	moved := false
	over, button := w.under(c, b)
	if over != w.over {
		w.over, moved = over, true
		button = image.Rectangle{} // Closes the tooltip of the last part.
	}
	w.tip.SetHitAreas([]image.Rectangle{button})
	if w.copied.ticks > 0 {
		w.copied.ticks--
		moved = moved || w.copied.ticks == 0
	}
	for _, rec := range w.app.recordings {
		if rec.tick(w.app.mode) {
			moved = true
		}
	}
	if moved {
		guigui.RequestRedraw(w)
	}
	if w.reveal && len(w.app.recordings) != 0 {
		w.reveal = false
		u := bw.UnitSize(c)
		card := w.plan(image.Rectangle{Max: b.Bounds().Size()}, w.app.selected, u).card
		w.app.panel.EnsureRectangleVisible(card.Inset(-laneGap(u)))
	}
	return nil
}

func (w *lanes) HandlePointingInput(c *guigui.Context, b *guigui.WidgetBounds) guigui.HandleInputResult {
	at, _ := w.under(c, b)
	if at.lane == 0 || !inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) {
		return guigui.HandleInputResult{}
	}
	w.app.selected = at.lane - 1
	switch at.button {
	case removeButton:
		w.app.remove(at.lane - 1)
	case copyButton:
		w.copy()
	case retryButton:
		w.app.start([]*recording{w.app.recordings[at.lane-1]})
	case noButton, advice:
	}
	return guigui.HandleInputByWidget(w)
}

func (w *lanes) CursorShape(*guigui.Context, *guigui.WidgetBounds) (ebiten.CursorShapeType, bool) {
	return ebiten.CursorShapePointer, w.over.button != noButton && w.over.button != advice
}

// copy puts the report of the selected recording on the clipboard.
func (w *lanes) copy() {
	v := w.app
	if len(v.recordings) == 0 {
		return
	}
	rec := v.recordings[v.selected]
	if rec.outcome(v.mode).stage != finished {
		return
	}
	if err := clipboard.Write(clipboard.Contents{Text: []byte(rec.report(v.mode, v.version))}); err != nil {
		return // Without the check mark, the person tries again.
	}
	w.copied.recording, w.copied.mode, w.copied.ticks = rec, v.mode, 120
	guigui.RequestRedraw(w)
}

// keys moves the selection. The arrow keys have no other use in the window, so
// they work wherever the focus is.
func (w *lanes) keys() {
	v := w.app
	if len(v.recordings) == 0 {
		return
	}
	at := v.selected
	switch {
	case inpututil.IsKeyJustPressed(ebiten.KeyArrowDown):
		at++
	case inpututil.IsKeyJustPressed(ebiten.KeyArrowUp):
		at--
	case inpututil.IsKeyJustPressed(ebiten.KeyHome):
		at = 0
	case inpututil.IsKeyJustPressed(ebiten.KeyEnd):
		at = len(v.recordings) - 1
	case inpututil.IsKeyJustPressed(ebiten.KeyDelete),
		runtime.GOOS == "darwin" && inpututil.IsKeyJustPressed(ebiten.KeyBackspace):
		v.remove(at)
		return
	case w.focused() && w.canRetry(v.recordings[at]) &&
		(inpututil.IsKeyJustPressed(ebiten.KeyEnter) || inpututil.IsKeyJustPressed(ebiten.KeySpace)):
		v.start([]*recording{v.recordings[at]})
		guigui.RequestRebuild()
		return
	default:
		return
	}
	v.selected = max(0, min(at, len(v.recordings)-1))
	v.ring.on, v.ring.shown = w, true // Show which one it is.
	w.reveal = true
}

func (w *lanes) Draw(ctx *guigui.Context, b *guigui.WidgetBounds, dst *ebiten.Image) {
	c := newCanvas(ctx, dst)
	for i, rec := range w.app.recordings {
		p := w.plan(b.Bounds(), i, c.u)
		if !p.card.Inset(-c.u).Overlaps(b.VisibleBounds()) {
			continue
		}
		w.drawLane(c, p, i, rec)
	}
}

func (w *lanes) drawLane(c canvas, p lanePlan, i int, rec *recording) {
	u, o, v := c.u, rec.outcome(w.app.mode), &rec.views[w.app.mode]
	edge := theme.line
	if o.stage == working {
		edge = blend(theme.line, theme.gradient(v.way.at/w.app.mode.passes()), 0.45+0.25*wave(w.ticks, 50))
	}
	c.box(p.card, theme.chrome, edge)
	if i == w.app.selected && w.focused() {
		clr := theme.sync.fill
		basicwidgetdraw.DrawRoundedRectBorder(c.ctx, c.dst, p.card.Inset(-2), clr, clr, 2*u/5+2, 2, basicwidgetdraw.RoundedRectBorderTypeRegular)
	}
	w.drawHead(c, p, i, rec)
	if w.app.mode == analysing {
		w.drawAnalysis(c, p, rec)
	} else {
		w.drawPolish(c, p, rec)
	}
	if o.err != "" && v.foot > 0.9 {
		w.drawTrouble(c, p, i, o)
	}
}

var (
	beforeText = i18n.Message{ID: "before", Description: "The sound of a recording before Vocals changes it.", Other: "Before"}
	afterText  = i18n.Message{ID: "after", Description: "The sound of a recording after Vocals changed it.", Other: "After"}
)

// drawHead names the recording above its sound, with the rating at the right.
// A finished file has the same above its own sound.
func (w *lanes) drawHead(c canvas, p lanePlan, i int, rec *recording) {
	u, y := c.u, (p.head.Min.Y+p.head.Max.Y)/2
	o, since := rec.outcome(w.app.mode), rec.views[w.app.mode].since
	left, right := p.head.Min.X, p.head.Max.X
	about := rec.about()
	switch {
	case o.stage == waiting:
		value := c.fit(locale.Say(waitingText), 1, false, p.head.Dx()/2)
		right -= c.put(value, right, y, 1, theme.subtle, false, text.AlignEnd)
	case o.stage == working && w.app.mode == analysing:
		if way := rec.views[analysing].way.at; way > 0 {
			right -= max(c.code().put(percent(way), right, y, 1.5, theme.ink, true, text.AlignEnd), 5*u/2) + u/2
		}
		name := locale.Say(i18n.Message{ID: "analysing", Description: "Vocals measures a recording now.", Other: "Analysing"})
		right -= c.put(name, right, y, 1.1, theme.subtle, false, text.AlignEnd)
	case o.stage == finished && w.app.mode == analysing:
		right = c.rated(right, y, rec.analysis.stars, since, true)
	case o.stage == finished:
		w.drawFinished(c, image.Rect(p.right.Min.X, p.head.Min.Y, right, p.head.Max.Y), &rec.polish, since)
		right = c.rated(p.left.Max.X, y, rec.polish.result.RecordingQuality.Stars, restful, c.wide(p.left))
		about = locale.Say(beforeText)
	}
	right -= u / 2
	left += c.code().put(c.code().fit(rec.name(), 1.3, true, right-left), left, y, 1.3, theme.ink, true, text.AlignStart) + 3*u/5
	if o.current() && w.app.mode == analysing && p.note.Empty() {
		left += c.drawAdvice(left, y, right-left, &rec.analysis) + u
		c.legend(left, y, right-left)
	} else if c.measure(about, 1, false) < right-left {
		ink, bold := theme.subtle, false
		if o.stage == finished && w.app.mode == polishing {
			ink, bold = theme.raw[0], true
		}
		left += c.put(about, left, y, 1, ink, bold, text.AlignStart) + u
		if o.stage == finished && w.app.mode == analysing {
			c.legend(left, y, right-left)
		}
	}
	w.drawCopy(c, p.copy, i, rec) // A run in the other workspace keeps this result.
	if rec.busy() {
		return
	}
	ink := theme.subtle
	if w.over == (spot{i + 1, removeButton}) {
		ink = theme.end.text
		c.box(p.remove, theme.raised, theme.raised)
	}
	c.glyph("remove", p.remove.Min.Add(p.remove.Size().Div(2)), 7*u/10, ink)
}

// drawCopy is the button that copies the report. A check mark confirms it.
func (w *lanes) drawCopy(c canvas, r image.Rectangle, i int, rec *recording) {
	if r.Empty() {
		return
	}
	name, ink := "copy", theme.subtle
	if w.over == (spot{i + 1, copyButton}) {
		ink = theme.ink
		c.box(r, theme.raised, theme.raised)
	}
	if w.copied.ticks > 0 && w.copied.recording == rec && w.copied.mode == w.app.mode {
		name, ink = "check", theme.speech.text
	}
	c.glyph(name, r.Min.Add(r.Size().Div(2)), 7*c.u/10, ink)
}

// wide reports that half a lane has room for the name of a rating.
func (c canvas) wide(half image.Rectangle) bool { return half.Dx() > 24*c.u }

// drawFinished names the finished file, with its rating.
func (w *lanes) drawFinished(c canvas, r image.Rectangle, o *polish, since int) {
	u, y := c.u, (r.Min.Y+r.Max.Y)/2
	right := c.rated(r.Max.X, y, o.result.Quality.Stars, since-10, c.wide(r)) - u/3
	x := r.Min.X + c.put(locale.Say(afterText), r.Min.X, y, 1, theme.stops[1], true, text.AlignStart) + u/3
	name := filepath.Base(o.result.OutputPath)
	size := max(0.75, min(1, float64(right-x)/float64(c.code().measure(name, 1, false))))
	name = c.code().fit(name, size, false, right-x)
	x += c.code().put(name, x, y, size, theme.ink, false, text.AlignStart) + u/2
	seconds, speed := o.result.ProcessingTime.Seconds(), ""
	if o.length > 0 && seconds > 0 {
		speed = times(o.length / seconds)
	}
	if took := facts(clock(seconds), speed); c.code().measure(took, 1, false) < right-x {
		c.code().put(took, x, y, 1, theme.subtle, false, text.AlignStart)
	}
}

// waitingText is for a recording in a run while every worker is busy.
var waitingText = i18n.Message{ID: "waiting", Description: "A recording that Vocals starts soon.", Other: "Waiting for another recording to finish"}

func percent(done float64) string { return locale.Decimal(float64(int(100*min(1, done))), 0) + "%" }

// drawTrouble says what failed, beside the button for another try. The cause
// comes from the processor, in English.
func (w *lanes) drawTrouble(c canvas, p lanePlan, i int, o *outcome) {
	what := locale.Say(i18n.Message{ID: "recording-failed", Other: "Vocals could not process this recording."})
	if o.stage == finished {
		what = locale.Say(i18n.Message{ID: "report-failed", Other: "Vocals could not write every report file."})
	}
	u, button := c.u, w.retry(c, p)
	room := button.Min.X - p.foot.Min.X - u
	c.put(c.fit(what, 1.1, true, room), p.foot.Min.X, p.foot.Min.Y+u/2, 1.1, theme.warning.text, true, text.AlignStart)
	n := max(2, (p.foot.Dy()-u)/(7*u/10))
	why := c.code().lines(strings.TrimSpace(o.err), 0.9, room, n+1)
	if len(why) > n { // Long paths must not hide the cause at the end.
		why = c.code().lines(cause(strings.TrimSpace(o.err)), 0.9, room, n)
	}
	for i, line := range why {
		c.code().put(line, p.foot.Min.X, p.foot.Min.Y+13*u/10+i*7*u/10, 0.9, theme.subtle, false, text.AlignStart)
	}
	surface, ink := theme.raised, theme.ink
	if !w.canRetry(w.app.recordings[i]) {
		surface, ink = theme.chrome, theme.subtle
	} else if w.over == (spot{i + 1, retryButton}) {
		surface = blend(surface, theme.ink, 0.12)
	}
	c.box(button, surface, theme.line)
	c.put(locale.Say(retryText), (button.Min.X+button.Max.X)/2, (button.Min.Y+button.Max.Y)/2, 1, ink, true, text.AlignCenter)
}
