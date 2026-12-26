// Command tune plays the music of the demo with sampled instruments.
//
//	tune SOUNDFONT OUT_DIR
//
// It writes film-funk.wav. The sounds are FluidR3
// (MIT licence). A bar is two seconds, because the film cuts on the bars.
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"log"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sort"

	"github.com/sinshu/go-meltysynth/meltysynth"
)

const (
	rate = 48000
	step = 0.125 // A sixteenth at 120 beats a minute.
)

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

type stem int

const (
	drums stem = iota
	bass
	band
	lead
	stems
)

type event struct {
	at      float64
	ch, key int32
	vel     int32
}

type song struct {
	events [stems][]event
	kicks  []float64
	swing  float64
	r      *rand.Rand
}

// Channels: one instrument each. Channel 9 is the drums.
type voice struct {
	stem    stem
	ch      int32
	program int32
	volume  int32
	pan     int32
	reverb  int32
}

func (s *song) time(bar int, st float64) float64 {
	t := st
	if int(st)%2 == 1 {
		t += s.swing
	}
	return (float64(bar)*16 + t) * step
}

// play adds a note. The length is in sixteenths.
func (s *song) play(v voice, bar int, st float64, key int, length float64, vel int) {
	at := s.time(bar, st) + s.r.Float64()*0.004
	n := int32(max(1, min(127, vel+s.r.IntN(9)-4)))
	s.events[v.stem] = append(s.events[v.stem], event{at, v.ch, int32(key), n},
		event{at + length*step*0.94, v.ch, int32(key), 0})
}

func (s *song) chord(v voice, bar int, st float64, keys []int, length float64, vel int) {
	for _, k := range keys {
		s.play(v, bar, st, k, length, vel)
	}
}

const (
	kick, snare, clap, hat, pedal, open  = 36, 38, 39, 42, 44, 46
	crash, tomLow, tomMid, tomHigh, tamb = 49, 45, 47, 50, 54
)

func (s *song) hit(v voice, bar int, st float64, key, vel int) {
	if key == kick {
		s.kicks = append(s.kicks, s.time(bar, st))
	}
	s.play(v, bar, st, key, 1, vel)
}

// Sections of the film, by bar. The music stops while the voices play, and the
// last chord is on bar 19.
const (
	opening = iota
	verse
	chorus
	rest
	build
	silent
)

const stop, again = 10, 16

func section(bar int) int {
	switch {
	case bar < 2:
		return opening
	case bar < 4:
		return verse
	case bar < 9:
		return chorus
	case bar < stop:
		return build
	case bar < again:
		return silent
	}
	return chorus
}

// beat plays the drums of one bar.
func (s *song) beat(v voice, bar, part int, kicks []float64, ghosts bool) {
	first := bar == 1 || bar == 2 || bar == 4 || bar == again
	last := bar == 3 || bar == 18
	if first {
		s.hit(v, bar, 0, crash, 104)
	}
	switch part {
	case rest:
		s.hit(v, bar, 0, kick, 112)
		s.hit(v, bar, 8, kick, 100)
		for st := 0; st < 16; st += 2 {
			s.hit(v, bar, float64(st), pedal, 62+st%4*8)
		}
		s.hit(v, bar, 4, clap, 96)
		s.hit(v, bar, 12, clap, 96)
		return
	case build:
		for st := range 16 {
			if st%4 == 0 {
				s.hit(v, bar, float64(st), kick, 100+st)
			}
			if st < 8 && st%2 == 0 || st >= 8 {
				s.hit(v, bar, float64(st), snare, 48+st*5)
			}
		}
		return
	}
	for _, k := range kicks {
		s.hit(v, bar, k, kick, 118)
	}
	for _, st := range []float64{4, 12} {
		s.hit(v, bar, st, snare, 116)
		s.hit(v, bar, st, clap, 104)
	}
	if ghosts {
		for _, st := range []float64{7, 9, 15} {
			s.hit(v, bar, st, snare, 34)
		}
	}
	for st := range 16 {
		vel := []int{88, 46, 70, 50}[st%4]
		if st == 14 || part == chorus && st%4 == 2 {
			s.hit(v, bar, float64(st), open, 78)
			continue
		}
		s.hit(v, bar, float64(st), hat, vel)
	}
	if part == chorus {
		for st := 2; st < 16; st += 4 {
			s.hit(v, bar, float64(st), tamb, 74)
		}
	}
	if last {
		for i, k := range []int{snare, snare, tomHigh, tomMid, tomLow, tomLow} {
			s.hit(v, bar, []float64{10, 11, 12, 13, 14, 15}[i], k, 92+i*5)
		}
	}
}

type harmony struct {
	root  int   // Of the bass.
	above int   // The colour note of the bass line, above the root.
	keys  []int // Close to the middle of the keyboard.
}

func funk(s *song, bars int, part func(int) int) []voice {
	s.swing = 0.12
	kit := voice{drums, 9, 0, 118, 64, 18}
	slap := voice{bass, 0, 36, 118, 64, 0}
	clav := voice{band, 1, 7, 88, 38, 22}
	guitar := voice{band, 2, 27, 80, 92, 22}
	organ := voice{band, 3, 16, 58, 64, 40}
	brass := voice{lead, 4, 61, 108, 64, 42}
	sax := voice{lead, 5, 66, 82, 52, 38}
	dm := harmony{38, 10, []int{57, 60, 65}}
	g7 := harmony{43 - 12, 10, []int{59, 62, 65}}
	bb := harmony{34, 9, []int{58, 62, 65}}
	c7 := harmony{36, 10, []int{58, 60, 64}}
	a7 := harmony{33, 10, []int{57, 61, 67}}
	low := map[int][]harmony{opening: {dm, g7}, verse: {dm, g7}, chorus: {bb, c7, dm, g7}, rest: {dm}, build: {a7}}
	from := 0
	for bar := range bars {
		p := part(bar)
		if bar > 0 && p != part(bar-1) {
			from = bar
		}
		if p == silent {
			if bar == stop { // One short hit, and then the voice.
				s.hit(kit, bar, 0, kick, 122)
				s.hit(kit, bar, 0, snare, 100)
				s.play(slap, bar, 0, 38, 1.5, 118)
				s.chord(brass, bar, 0, []int{57, 60, 65, 69}, 1.5, 112)
			}
			continue
		}
		h := low[p][(bar-from)%len(low[p])]
		s.beat(kit, bar, p, []float64{0, 4, 7, 8, 10, 12}, true)
		if p == build {
			for st := 0; st < 16; st += 2 {
				s.play(slap, bar, float64(st), h.root+st/8*12, 1.4, 104+st)
			}
			for i, st := range []float64{0, 4, 8, 10, 12, 14} {
				s.chord(brass, bar, st, []int{57 + i, 61 + i, 64 + i}, 1.4, 84+i*7)
			}
			continue
		}
		for _, n := range [][4]int{{0, 0, 2, 120}, {3, 12, 1, 104}, {6, 0, 1, 104}, {7, h.above, 1, 96}, {8, 0, 2, 118}, {10, 12, 1, 106}, {13, 7, 1, 98}, {14, h.above, 1, 104}, {15, 12, 1, 92}} {
			s.play(slap, bar, float64(n[0]), h.root+n[1], float64(n[2])*0.9, n[3])
		}
		for _, st := range []float64{2, 5, 7, 10, 13, 15} {
			s.chord(clav, bar, st, h.keys, 0.7, 84)
		}
		if p != opening && p != rest {
			for _, st := range []float64{2, 3, 6, 10, 11, 14} {
				s.chord(guitar, bar, st, []int{h.keys[1] + 12, h.keys[2] + 12}, 0.55, 82)
			}
		}
		stab := []int{h.keys[0], h.keys[1], h.keys[2], h.keys[0] + 12}
		switch p {
		case opening:
			if bar == 0 {
				s.chord(brass, bar, 0, stab, 2, 112)
			}
		case verse:
			if (bar-from)%2 == 1 {
				s.chord(brass, bar, 6, stab, 1, 100)
				s.chord(brass, bar, 8, stab, 1.6, 110)
				s.chord(brass, bar, 14, stab, 1, 104)
			}
		case chorus:
			s.chord(organ, bar, 0, h.keys, 15, 78)
			s.chord(brass, bar, 0, stab, 2.4, 114)
			s.chord(brass, bar, 3, stab, 1, 98)
			s.chord(brass, bar, 6, stab, 1.8, 108)
			// One phrase over four bars. It leaves gaps, so that it does not nag.
			line := [][][3]int{
				{{8, 74, 2}, {10, 77, 2}, {12, 74, 3}},
				{{8, 76, 2}, {10, 79, 2}, {12, 76, 3}},
				{{8, 77, 2}, {10, 81, 2}, {12, 79, 1}, {13, 77, 1}, {14, 74, 2}},
				{{8, 74, 2}, {10, 71, 2}, {12, 74, 4}},
			}[(bar-from)%4]
			for _, n := range line {
				s.play(sax, bar, float64(n[0]), n[1], float64(n[2])*0.9, 100)
				s.play(brass, bar, float64(n[0]), n[1]-12, float64(n[2])*0.9, 92)
			}
		}
	}
	s.hit(kit, bars, 0, kick, 122)
	s.hit(kit, bars, 0, crash, 116)
	s.hit(kit, bars, 0, snare, 100)
	s.play(slap, bars, 0, 29, 12, 118)
	s.chord(brass, bars, 0, []int{57, 60, 65, 69}, 3, 118)
	s.chord(organ, bars, 0, []int{57, 60, 62, 65}, 13, 84)
	s.chord(clav, bars, 0, []int{57, 60, 65}, 3, 96)
	return []voice{kit, slap, clav, guitar, organ, brass, sax}
}

func (s *song) render(font *meltysynth.SoundFont, voices []voice, st stem, n int) [2][]float64 {
	set := meltysynth.NewSynthesizerSettings(rate)
	set.BlockSize = 32
	syn, err := meltysynth.NewSynthesizer(font, set)
	check(err)
	for _, v := range voices {
		if v.stem == st {
			syn.ProcessMidiMessage(v.ch, 0xC0, v.program, 0)
			syn.ProcessMidiMessage(v.ch, 0xB0, 7, v.volume)
			syn.ProcessMidiMessage(v.ch, 0xB0, 10, v.pan)
			syn.ProcessMidiMessage(v.ch, 0xB0, 91, v.reverb)
		}
	}
	ev := s.events[st]
	sort.SliceStable(ev, func(i, j int) bool { return ev[i].at < ev[j].at })
	var out [2][]float64
	l, r := make([]float32, 32), make([]float32, 32)
	for i, next := 0, 0; i < n; i += 32 {
		for ; next < len(ev) && ev[next].at*rate <= float64(i); next++ {
			if ev[next].vel == 0 {
				syn.NoteOff(ev[next].ch, ev[next].key)
			} else {
				syn.NoteOn(ev[next].ch, ev[next].key, ev[next].vel)
			}
		}
		syn.Render(l, r)
		for k := range l {
			out[0], out[1] = append(out[0], float64(l[k])), append(out[1], float64(r[k]))
		}
	}
	return out
}

func rms(x [2][]float64) float64 {
	var sum float64
	for ch := range x {
		for _, v := range x[ch] {
			sum += v * v
		}
	}
	return math.Sqrt(sum / float64(2*len(x[0])))
}

// highpass removes what is below the frequency, one pole.
func highpass(x []float64, hz float64) {
	k := 1 - math.Exp(-2*math.Pi*hz/rate)
	var low float64
	for i, v := range x {
		low += (v - low) * k
		x[i] = v - low
	}
}

type style func(*song, int, func(int) int) []voice

func film(font *meltysynth.SoundFont, name string, play style, bars int, seconds float64, part func(int) int, out string) {
	s := &song{r: rand.New(rand.NewPCG(7, 3))}
	voices := play(s, bars, part)
	n := int(seconds * rate)
	// How loud each group is, against the drums.
	level := [stems]float64{1, 0.8, 0.62, 0.6}
	var parts [stems][2][]float64
	done := make(chan stem)
	for st := range stems {
		go func() { parts[st] = s.render(font, voices, st, n); done <- st }()
	}
	for range stems {
		<-done
	}
	// The music gives way to each kick for a moment, which makes the beat pump.
	duck := make([]float64, n)
	for i := range duck {
		duck[i] = 1
	}
	body := make([]float64, n)
	for _, at := range s.kicks {
		for i := range int(0.2 * rate) {
			k := int(at*rate) + i
			if k >= n {
				break
			}
			t := float64(i) / rate
			duck[k] = min(duck[k], 1-0.42*math.Exp(-t*16)*min(1, t*600))
			// A short low sweep under the sampled kick.
			body[k] += math.Sin(2*math.Pi*(50*t+5*(1-math.Exp(-t*36)))) * math.Exp(-t*17) * min(1, t*900)
		}
	}
	base := rms(parts[drums])
	var mix [2][]float64
	for ch := range 2 {
		mix[ch] = make([]float64, n)
		highpass(parts[band][ch], 160)
		highpass(parts[lead][ch], 200)
	}
	for st := range stems {
		if own := rms(parts[st]); own > 0 {
			g := level[st] * base / own
			for ch := range 2 {
				for i := range n {
					v := parts[st][ch][i] * g
					if st == bass {
						v = (parts[st][0][i] + parts[st][1][i]) / 2 * g
					}
					if st != drums {
						v *= duck[i]
					}
					mix[ch][i] += v
				}
			}
		}
	}
	for ch := range 2 {
		for i := range n {
			mix[ch][i] += body[i] * base * 2.2
		}
		highpass(mix[ch], 28)
		// Lift the top, so that the hats and the brass cut through small speakers.
		top := append([]float64(nil), mix[ch]...)
		highpass(top, 3500)
		for i, v := range top {
			mix[ch][i] += 0.7 * v
		}
	}
	// Drive a soft limiter, then set the peak.
	drive := 0.26 / rms(mix)
	var peak float64
	for ch := range 2 {
		for i, v := range mix[ch] {
			v = math.Tanh(v * drive)
			mix[ch][i] = v
			peak = max(peak, math.Abs(v))
		}
	}
	for ch := range 2 {
		for i := range mix[ch] {
			mix[ch][i] *= 0.84 / peak * min(1, float64(n-i)/rate/0.7)
		}
	}
	report(name, mix, bars)
	check(os.WriteFile(filepath.Join(out, name+".wav"), wav(mix), 0o600))
}

// report prints the level of each bar, and the share of low, middle and high sound.
func report(name string, x [2][]float64, bars int) {
	fmt.Printf("%-11s", name)
	for bar := 0; bar <= bars; bar++ {
		a, b := bar*2*rate, min(len(x[0]), (bar+1)*2*rate)
		fmt.Printf(" %3.0f", 20*math.Log10(rms([2][]float64{x[0][a:b], x[1][a:b]})))
	}
	lows, mids := x[0], append([]float64(nil), x[0]...)
	highpass(mids, 200)
	highs := append([]float64(nil), x[0]...)
	highpass(highs, 3000)
	e := func(v []float64) (sum float64) {
		for _, s := range v {
			sum += s * s
		}
		return
	}
	fmt.Printf("  all %.1f dB, over 200 Hz %.0f%%, over 3 kHz %.0f%%\n", 20*math.Log10(rms(x)), 100*e(mids)/e(lows), 100*e(highs)/e(lows))
}

func wav(x [2][]float64) []byte {
	var b bytes.Buffer
	n := len(x[0]) * 4
	b.WriteString("RIFF")
	check(binary.Write(&b, binary.LittleEndian, uint32(36+n)))
	b.WriteString("WAVEfmt ")
	check(binary.Write(&b, binary.LittleEndian, struct {
		Size           uint32
		Kind, Channels uint16
		Rate, ByteRate uint32
		Align, BitsPer uint16
	}{16, 1, 2, rate, rate * 4, 4, 16}))
	b.WriteString("data")
	check(binary.Write(&b, binary.LittleEndian, uint32(n)))
	for i := range x[0] {
		for ch := range 2 {
			check(binary.Write(&b, binary.LittleEndian, int16(x[ch][i]*32767)))
		}
	}
	return b.Bytes()
}

func main() {
	data, err := os.ReadFile(os.Args[1])
	check(err)
	font, err := meltysynth.NewSoundFont(bytes.NewReader(data))
	check(err)
	out := os.Args[2]
	film(font, "film-funk", funk, 19, 42, section, out)
}
