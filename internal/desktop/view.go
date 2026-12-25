package desktop

import (
	"math"

	"github.com/linuxmatters/jive-vocals/internal/processor"
)

// A view holds the values that move on the screen towards their real ones. A
// step is one tick, so 60 of them take one second.
type view struct {
	stage       stage
	age         int     // The steps since the recording arrived.
	since       int     // The steps since it finished.
	foot, split float64 // How far the lower row and the right half are open.
	note        float64 // And the row with the advice.
	way         glide   // How far the work is. Each pass is 1.
	wipe        float64 // How much of the finished sound shows.
	level       glide   // In dB.
	peak        float64
	lit         [stages]float64
}

const (
	arrive  = 30
	settle  = 55  // The numbers have reached their new value.
	restful = 100 // Nothing moves after this.
)

// A glide follows a value that arrives in uneven steps. It changes its speed
// slowly, as a mass on a damped spring does, so the steps do not show.
type glide struct{ at, speed float64 }

// follow moves for one tick, and reports whether it moved. A higher time makes it
// calmer, and it stays about that number of ticks behind.
func (g *glide) follow(to, time float64) bool {
	if math.Abs(to-g.at) < 0.0005 && math.Abs(g.speed) < 0.0005 {
		moved := g.at != to
		*g = glide{at: to}
		return moved
	}
	w, apart := 2/time, g.at-to
	left := 1 / (1 + w + 0.48*w*w + 0.235*w*w*w) // Close to exp(-w).
	pull := g.speed + w*apart
	g.at = to + (apart+pull)*left
	g.speed = (g.speed - w*pull) * left
	if apart != 0 && (g.at-to)*apart < 0 { // Never beyond the real value.
		*g = glide{at: to}
	}
	return true
}

// Ticks for a glide.
const (
	steady  = 30 // Longer than the time between two reports of the processor.
	attack  = 12
	release = 34
)

// place divides the way into the pass, from 1, and the part of the sound that it
// has read. The first pass ends with a step that reads nothing.
func (v *view) place(mode workspace) (pass int, reach float64) {
	pass = min(int(mode.passes()), int(v.way.at)+1)
	reach = v.way.at - float64(pass-1)
	if pass == int(processor.PassAnalysis) {
		reach = min(1, reach/processor.BandPhaseProgressStart)
	}
	return pass, reach
}

// ease moves a value a part of the way, and reports whether it moved.
func ease(v *float64, to, rate float64) bool {
	if math.Abs(to-*v) < 0.002 {
		moved := *v != to
		*v = to
		return moved
	}
	*v += (to - *v) * rate
	return true
}

// smooth slows a movement at its end.
func smooth(at float64) float64 {
	at = 1 - max(0, min(1, at))
	return 1 - at*at*at
}

// tick moves the view of a recording, and reports whether the picture changed.
func (r *recording) tick(mode workspace) bool {
	moved := r.before.refresh()
	if r.after != nil && r.after.refresh() {
		moved = true
	}
	v, o := &r.views[mode], r.outcome(mode)
	if v.age < arrive {
		v.age++
		moved = true
	}
	if o.stage != v.stage {
		v.since, v.wipe = restful, 1 // An older result is not news.
		fresh := v.stage == working
		switch {
		case o.stage == working:
			v.way, v.level, v.peak, v.lit = glide{}, glide{at: quietest}, quietest, [stages]float64{}
		case o.stage == finished && fresh:
			v.since, v.wipe = 0, 0
		default:
			v.way = glide{at: 1}
		}
		v.stage = o.stage
	}
	open := func(yes bool) float64 {
		if yes {
			return 1
		}
		return 0
	}
	active := o.stage == working || o.stage == finished
	moved = ease(&v.foot, open(active || o.err != ""), 0.14) || moved
	moved = ease(&v.split, open(active && mode == polishing), 0.12) || moved
	moved = ease(&v.note, open(o.current() && mode == analysing), 0.12) || moved
	if v.since < restful {
		v.since++
		moved = true
	}
	if v.wipe < 1 && r.after != nil {
		v.wipe = min(1, v.wipe+1.0/75)
		moved = true
	}
	if o.stage != working {
		if mode == analysing { // The light reaches the end of the sound.
			moved = v.way.follow(1, steady/3) || moved
		}
		return moved
	}
	v.work(r, mode)
	return true
}

// work moves what shows the progress of a worker.
func (v *view) work(r *recording, mode workspace) {
	level, way := r.analysis.level, r.analysis.done
	if mode == polishing {
		level, way = r.polish.level, r.polish.done*float64(passes)
		before := 1.0
		for i, l := range links(&r.polish.chain) { // The stages light one after another.
			if l.set && before > 0.4 {
				ease(&v.lit[i], 1, 0.12)
			}
			before = v.lit[i]
		}
	}
	v.way.follow(way, steady)
	pace := float64(release)
	if level > v.level.at {
		pace = attack
	}
	v.level.follow(max(quietest, level), pace)
	v.peak = max(v.level.at, v.peak-0.12)
}
