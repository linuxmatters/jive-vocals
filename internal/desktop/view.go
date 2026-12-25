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
	reach       float64 // The place of the light in the picture.
	pass        int
	wipe        float64 // How much of the finished sound shows.
	level, peak float64 // In dB.
	lit         [stages]float64
}

const (
	arrive  = 30
	settle  = 55  // The numbers have reached their new value.
	restful = 100 // Nothing moves after this.
)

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
		if o.stage == finished && v.stage == working {
			v.since, v.wipe = 0, 0
		}
		if o.stage == working {
			v.reach, v.pass, v.level, v.peak, v.lit = 0, 0, quietest, quietest, [stages]float64{}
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
	if v.since < restful {
		v.since++
		moved = true
	}
	if v.wipe < 1 && r.after != nil {
		v.wipe = min(1, v.wipe+1.0/75)
		moved = true
	}
	if o.stage != working {
		return moved
	}
	level, progress := r.analysis.level, r.analysis.done
	if mode == polishing {
		level, progress = r.polish.level, r.polish.progress
		if v.pass != r.polish.pass {
			v.pass, v.reach = r.polish.pass, 0
		}
		before := 1.0
		for i, l := range links(&r.polish.chain) { // The stages light one after another.
			if l.set && before > 0.4 {
				ease(&v.lit[i], 1, 0.12)
			}
			before = v.lit[i]
		}
	}
	if mode == analysing || v.pass == int(processor.PassAnalysis) {
		progress = min(1, progress/processor.BandPhaseProgressStart)
	}
	ease(&v.reach, progress, 0.12)
	ease(&v.level, max(quietest, level), 0.18)
	v.peak = max(v.level, v.peak-0.12)
	return true
}
