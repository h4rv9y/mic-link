package audio

import "math"

// smartStereoToMono mixes interleaved stereo float32 frames into mono without
// losing 6 dB when a single microphone is connected to only Left or Right of a
// 2-channel audio interface (e.g., Steinberg UR22C, Focusrite Scarlett).
func smartStereoToMono(dst, interleaved []float32, curWL, curWR float32, leftEnv, rightEnv float64) (float32, float32, float64, float64) {
	n := len(dst)
	if n == 0 || len(interleaved) < n*2 {
		return curWL, curWR, leftEnv, rightEnv
	}

	var sumL, sumR float64
	for i := 0; i < n; i++ {
		l := float64(interleaved[i*2])
		r := float64(interleaved[i*2+1])
		sumL += l * l
		sumR += r * r
	}
	rmsL := math.Sqrt(sumL / float64(n))
	rmsR := math.Sqrt(sumR / float64(n))

	leftEnv = leftEnv*0.85 + rmsL*0.15
	rightEnv = rightEnv*0.85 + rmsR*0.15

	targetWL, targetWR := float32(0.5), float32(0.5)
	const activeThresh = 0.0005 // ~ -66 dBFS
	if leftEnv > activeThresh && leftEnv > rightEnv*6.0 {
		targetWL, targetWR = 1.0, 0.0
	} else if rightEnv > activeThresh && rightEnv > leftEnv*6.0 {
		targetWL, targetWR = 0.0, 1.0
	}

	invN := float32(1.0) / float32(n)
	stepL := (targetWL - curWL) * invN
	stepR := (targetWR - curWR) * invN
	wL, wR := curWL, curWR
	for i := 0; i < n; i++ {
		dst[i] = interleaved[i*2]*wL + interleaved[i*2+1]*wR
		wL += stepL
		wR += stepR
	}
	return targetWL, targetWR, leftEnv, rightEnv
}

// monoLinearResampler performs stateful streaming linear resampling of mono float32
// audio from srcRate to dstRate with zero allocations per chunk.
type monoLinearResampler struct {
	step       float64
	pos        float64
	prevSample float32
	hasPrev    bool
}

func newMonoLinearResampler(srcRate, dstRate float64) *monoLinearResampler {
	if srcRate <= 0 || dstRate <= 0 {
		return &monoLinearResampler{step: 1.0}
	}
	return &monoLinearResampler{step: srcRate / dstRate}
}

// Process resamples src into dst and returns the populated sub-slice of dst.
func (r *monoLinearResampler) Process(dst, src []float32) []float32 {
	if len(src) == 0 {
		return dst[:0]
	}
	if math.Abs(r.step-1.0) < 1e-6 {
		return append(dst[:0], src...)
	}
	out := dst[:0]
	if !r.hasPrev {
		r.prevSample = src[0]
		r.hasPrev = true
	}
	n := float64(len(src))
	for r.pos < n {
		idx := int(math.Floor(r.pos))
		frac := float32(r.pos - float64(idx))
		var s0, s1 float32
		if idx <= 0 {
			s0 = r.prevSample
			s1 = src[0]
		} else {
			s0 = src[idx-1]
			s1 = src[idx]
		}
		out = append(out, s0+(s1-s0)*frac)
		r.pos += r.step
	}
	r.pos -= n
	r.prevSample = src[len(src)-1]
	return out
}
