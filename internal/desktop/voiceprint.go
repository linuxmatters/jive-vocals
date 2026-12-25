package desktop

import (
	"context"
	"math"
	"math/bits"
	"math/cmplx"
	"sync"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/linuxmatters/jive-vocals/internal/processor"
)

const (
	window  = 2048 // The samples of one spectrum.
	pitches = 72   // The rows of a spectrogram, from low to high.
	moments = 2048 // The most columns. Longer sound gets longer columns.
	lowest  = 70.0 // In Hz.
	highest = 18000.0
)

// A moment is the sound of one column, as power.
type moment struct {
	power, peak float32
	bands       [pitches]float32
}

func (m *moment) add(o *moment) {
	m.power += o.power
	m.peak = max(m.peak, o.peak)
	for i, v := range o.bands {
		m.bands[i] += v
	}
}

func (m *moment) divide(n float32) {
	m.power /= n
	for i := range m.bands {
		m.bands[i] /= n
	}
}

// A voiceprint is the waveform and the spectrogram of a whole file. A
// goroutine reads the file, and the picture grows while it does.
type voiceprint struct {
	mu      sync.Mutex
	columns []moment
	seconds float64 // Of each column.
	done    bool    // Read to its end, without a failure.
	news    int

	// Only the window uses these.
	image  *ebiten.Image
	seen   int
	drawn  int     // The columns in the image.
	length float64 // The seconds in the image.
	whole  bool
}

// readers limits the files that Vocals reads at the same time.
var readers = make(chan struct{}, 4)

func readVoiceprint(ctx context.Context, path string) *voiceprint {
	v := &voiceprint{}
	go func() {
		select {
		case readers <- struct{}{}:
			defer func() { <-readers }()
		case <-ctx.Done():
			return
		}
		s := spectrum{print: v, each: 1}
		err := processor.ReadSamples(ctx, path, s.take)
		v.mu.Lock()
		defer v.mu.Unlock()
		v.done = err == nil
		v.news++
	}()
	return v
}

// A spectrum turns samples into columns.
type spectrum struct {
	print   *voiceprint
	samples [window]float64
	filled  int
	part    moment // The column that is not complete.
	parts   int
	each    int // The windows in one column.
	rate    int
	edges   [pitches + 1]float64 // The limits of each row, in bins.
}

func (s *spectrum) take(rate int, samples []float32) {
	if s.rate != rate {
		s.rate = rate
		top := min(highest, 0.49*float64(rate))
		for i := range s.edges {
			hertz := lowest * math.Pow(top/lowest, float64(i)/pitches)
			s.edges[i] = min(window/2, hertz*window/float64(rate)) // Some files have a very low rate.
		}
	}
	for _, v := range samples {
		s.samples[s.filled] = float64(v)
		if s.filled++; s.filled == window {
			s.filled = 0
			s.flush()
		}
	}
}

func (s *spectrum) flush() {
	m := s.measure()
	s.part.add(&m)
	if s.parts++; s.parts < s.each {
		return
	}
	s.part.divide(float32(s.parts))
	v := s.print
	v.mu.Lock()
	defer v.mu.Unlock()
	v.columns = append(v.columns, s.part)
	s.part, s.parts = moment{}, 0
	if len(v.columns) == moments {
		for i := range moments / 2 {
			pair := v.columns[2*i]
			pair.add(&v.columns[2*i+1])
			pair.divide(2)
			v.columns[i] = pair
		}
		v.columns = v.columns[:moments/2]
		s.each *= 2
	}
	v.seconds = float64(s.each*window) / float64(s.rate)
	v.news++
}

var hann = sync.OnceValue(func() (w [window]float64) {
	for i := range w {
		w[i] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/window)
	}
	return w
})

func (s *spectrum) measure() (m moment) {
	var bins [window]complex128
	shape := hann()
	power := 0.0
	for i, v := range s.samples {
		power += v * v
		m.peak = max(m.peak, float32(math.Abs(v)))
		bins[bits.Reverse16(uint16(i))>>5] = complex(v*shape[i], 0) //nolint:gosec // Below 2048, which has 11 bits.
	}
	m.power = float32(power / window)
	transform(&bins)
	at := func(i int) float64 {
		size := cmplx.Abs(bins[i]) * 4 / window // A full sine wave is 1.
		return size * size
	}
	for i := range m.bands {
		from, to := s.edges[i], s.edges[i+1]
		if to-from < 1 { // Low rows are narrower than a bin.
			low, part := math.Modf((from + to) / 2)
			m.bands[i] = float32(at(int(low))*(1-part) + at(int(low)+1)*part)
			continue
		}
		for bin := int(from); bin < int(to); bin++ {
			m.bands[i] += float32(at(bin))
		}
	}
	return m
}

// transform is a Fourier transform of values in bit-reversed order.
func transform(v *[window]complex128) {
	for size := 2; size <= window; size *= 2 {
		turn := cmplx.Rect(1, -2*math.Pi/float64(size))
		for start := 0; start < window; start += size {
			w := complex(1, 0)
			for i := start; i < start+size/2; i++ {
				a, b := v[i], v[i+size/2]*w
				v[i], v[i+size/2] = a+b, a-b
				w *= turn
			}
		}
	}
}

// height is the size of a level in the waveform. The root keeps quiet voices
// visible, and every waveform uses the same scale.
func height(amplitude float64) float64 { return math.Sqrt(min(1, amplitude)) }

// The colours of a spectrogram cover these levels, in dB.
const faint, bright = -100.0, -14.0

// refresh copies the new columns to the image. The red channel is the
// spectrogram, green is the average level and blue is the peak.
func (v *voiceprint) refresh() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.seen == v.news {
		return false
	}
	v.seen, v.drawn, v.whole = v.news, len(v.columns), v.done
	v.length = float64(v.drawn) * v.seconds
	if v.image == nil {
		v.image = ebiten.NewImage(moments, pitches)
	}
	pixels := make([]byte, 4*moments*pitches)
	for x, m := range v.columns {
		average, peak := byte(255*height(math.Sqrt(float64(m.power)))), byte(255*height(float64(m.peak)))
		for i, power := range m.bands {
			db := 10 * math.Log10(float64(power)+1e-12)
			at := 4 * ((pitches-1-i)*moments + x)
			pixels[at] = byte(255 * max(0, min(1, (db-faint)/(bright-faint))))
			pixels[at+1], pixels[at+2], pixels[at+3] = average, peak, 255
		}
	}
	v.image.WritePixels(pixels)
	return true
}
