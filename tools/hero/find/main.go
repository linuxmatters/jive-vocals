// Command find ranks the 12 second passages of a recording by how much Jive
// Vocals evens them. Arguments: pairs of files, before and after.
package main

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"sync"
)

const rate, step, bars = 16000, 0.125, 96

func levels(path string) []float64 {
	cmd := exec.Command("ffmpeg", "-v", "error", "-threads", "2", "-i", path, "-ac", "1", "-ar", fmt.Sprint(rate), "-f", "f32le", "-")
	out, err := cmd.StdoutPipe()
	if err != nil {
		panic(err)
	}
	if err := cmd.Start(); err != nil {
		panic(err)
	}
	r := bufio.NewReaderSize(out, 1<<20)
	buf := make([]byte, 4*int(rate*step))
	var l []float64
	for {
		if _, err := io.ReadFull(r, buf); err != nil {
			break
		}
		sum := 0.0
		for i := 0; i < len(buf); i += 4 {
			v := float64(math.Float32frombits(binary.LittleEndian.Uint32(buf[i:])))
			sum += v * v
		}
		l = append(l, 10*math.Log10(sum/float64(len(buf)/4)+1e-12))
	}
	if err := cmd.Wait(); err != nil {
		panic(err)
	}
	return l
}

type hit struct {
	file                                 string
	at, score, sb, sa, gain, gap, speech float64
}

func spread(l []float64) (mean, dev float64) {
	for _, v := range l {
		mean += v / float64(len(l))
	}
	for _, v := range l {
		dev += (v - mean) * (v - mean) / float64(len(l))
	}
	return mean, math.Sqrt(dev)
}

func main() {
	var mu sync.Mutex
	var hits []hit
	var wg sync.WaitGroup
	gate := make(chan bool, 6)
	for i := 1; i+1 < len(os.Args); i += 2 {
		wg.Add(1)
		go func(before, after string) {
			defer wg.Done()
			gate <- true
			defer func() { <-gate }()
			b, a := levels(before), levels(after)
			var best []hit
			for s := 0; s+bars < min(len(a), len(b)); s += 4 {
				var pb, pa, quiet, gain []float64
				for w := 0; w < bars; w += 6 { // One phrase is about 0.75 s.
					var x, y float64
					n := 0.0
					for j := w; j < w+6; j++ {
						if a[s+j] > -32 {
							x, y, n = x+math.Pow(10, b[s+j]/10), y+math.Pow(10, a[s+j]/10), n+1
						}
					}
					if n >= 3 {
						pb, pa = append(pb, 10*math.Log10(x/n)), append(pa, 10*math.Log10(y/n))
						gain = append(gain, pa[len(pa)-1]-pb[len(pb)-1])
					}
				}
				speech := 0.0
				for j := range bars {
					if a[s+j] > -32 {
						speech += 1.0 / bars
					}
					if a[s+j] < -50 {
						quiet = append(quiet, b[s+j])
					}
				}
				if speech < 0.55 || speech > 0.88 || len(quiet) < 6 || len(pb) < 9 {
					continue
				}
				_, sb := spread(pb)
				_, sa := spread(pa)
				g, _ := spread(gain)
				q, _ := spread(quiet)
				best = append(best, hit{filepath.Base(before), float64(s) * step, 2*(sb-sa) + 0.3*g + 0.15*(q+70), sb, sa, g, q, speech})
			}
			sort.Slice(best, func(i, j int) bool { return best[i].score > best[j].score })
			var keep []hit
			for _, h := range best {
				near := false
				for _, k := range keep {
					near = near || math.Abs(k.at-h.at) < 12
				}
				if !near {
					keep = append(keep, h)
				}
				if len(keep) == 4 {
					break
				}
			}
			mu.Lock()
			hits = append(hits, keep...)
			mu.Unlock()
		}(os.Args[i], os.Args[i+1])
	}
	wg.Wait()
	sort.Slice(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	for _, h := range hits[:min(25, len(hits))] {
		fmt.Printf("%-20s at %7.1f  score %5.1f  uneven %4.1f -> %4.1f dB  gain %4.1f  gaps %5.1f  speech %.2f\n", h.file, h.at, h.score, h.sb, h.sa, h.gain, h.gap, h.speech)
	}
}
