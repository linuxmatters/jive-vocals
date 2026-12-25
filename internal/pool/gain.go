package pool

import "math"

// GainCells is the number of cells in the gauge beside the gain advice.
const GainCells = 5

// GainLevel returns the filled cells of the gauge for an input true peak. The
// cold end always shows one cell, because an empty gauge would lose the signal
// of a quiet recording. A clipping input (>= 0 dBTP) fills the gauge.
func GainLevel(inputTP float64) int {
	if inputTP >= 0 {
		return GainCells
	}
	return FilledCells(gainPosition(inputTP), GainCells, 1)
}

// gainPosition maps an input true peak (dBTP) to a position in [0,1] using
// the GainAdvice zone boundaries, so the bar's fill and colour band coincide with
// the advice category. Each band clamps at its edges.
func gainPosition(inputTP float64) float64 {
	const (
		quietTP  = -12.0
		hotTP    = -1.0
		quietLo  = -24.0
		hotHi    = 1.0
		quietPos = 0.33
		finePos  = 0.67
	)
	switch {
	case inputTP < quietTP:
		return lerpClamp(inputTP, quietLo, quietTP, 0.0, quietPos)
	case inputTP <= hotTP:
		return lerpClamp(inputTP, quietTP, hotTP, quietPos, finePos)
	default:
		return lerpClamp(inputTP, hotTP, hotHi, finePos, 1.0)
	}
}

// lerpClamp maps v from the input range [inLo,inHi] onto [outLo,outHi], clamping
// the result to the output range at the edges.
func lerpClamp(v, inLo, inHi, outLo, outHi float64) float64 {
	if inHi == inLo {
		return outLo
	}
	t := (v - inLo) / (inHi - inLo)
	t = max(0, min(1, t))
	return outLo + t*(outHi-outLo)
}

// FilledCells converts a fill fraction into a filled-cell count for a
// width-cell bar: frac is clamped to [0,1], rounded to the nearest cell, and the
// count clamped to [minFilled, width]. minFilled lets a bar pin a minimum
// visible fill (GainBar's one-pip floor); the plain bars pass 0.
func FilledCells(frac float64, width, minFilled int) int {
	frac = max(0, min(frac, 1))
	return max(minFilled, min(int(math.Round(frac*float64(width))), width))
}
