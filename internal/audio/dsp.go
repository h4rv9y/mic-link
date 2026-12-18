package audio

import (
	"math"
	"sync/atomic"
)

// VoiceProcessor applies real-time speech dynamics processing in float32 at 48 kHz:
// 1. 80 Hz DC/rumble high-pass filter (when AGC or Limiter is active)
// 2. Voice-activity-aware Auto Gain Control (AGC) targeting -16 dBFS RMS
// 3. Manual user gain trim (-24..+24 dB)
// 4. Soft-knee compressor (above -12 dBFS) + fast peak limiter (-1 dBFS ceiling)
//
// All configuration switches are atomic/lock-free so the real-time audio callback
// never blocks or allocates.
type VoiceProcessor struct {
	autoGain atomic.Bool
	limiter  atomic.Bool

	// Telemetry read by UI (atomic float64 bits).
	agcGainBits      atomic.Uint64
	limiterRedBits   atomic.Uint64

	// Internal DSP state (owned exclusively by the processing thread).
	hpfPrevIn  float32
	hpfPrevOut float32
	agcGainLin float64
	agcEnvRMS  float64
	limEnv     float64
}

// NewVoiceProcessor creates a VoiceProcessor with AGC and Limiter configured.
func NewVoiceProcessor(autoGain, limiter bool) *VoiceProcessor {
	vp := &VoiceProcessor{
		agcGainLin: 1.0,
		agcEnvRMS:  0.02,
	}
	vp.autoGain.Store(autoGain)
	vp.limiter.Store(limiter)
	vp.agcGainBits.Store(math.Float64bits(0))
	vp.limiterRedBits.Store(math.Float64bits(0))
	return vp
}

func (vp *VoiceProcessor) SetAutoGain(enabled bool) {
	vp.autoGain.Store(enabled)
}

func (vp *VoiceProcessor) AutoGain() bool {
	return vp.autoGain.Load()
}

func (vp *VoiceProcessor) SetLimiter(enabled bool) {
	vp.limiter.Store(enabled)
}

func (vp *VoiceProcessor) Limiter() bool {
	return vp.limiter.Load()
}

// CurrentAGCGainDB returns the live AGC gain currently applied in dB.
func (vp *VoiceProcessor) CurrentAGCGainDB() float64 {
	return math.Float64frombits(vp.agcGainBits.Load())
}

// CurrentLimiterReductionDB returns the recent peak gain reduction in dB (>= 0).
func (vp *VoiceProcessor) CurrentLimiterReductionDB() float64 {
	return math.Float64frombits(vp.limiterRedBits.Load())
}

// Process runs the full dynamics chain in-place on mono float32 samples at SampleRate.
func (vp *VoiceProcessor) Process(samples []float32, manualGainDB float64, muted bool) {
	if len(samples) == 0 {
		return
	}
	if muted {
		for i := range samples {
			samples[i] = 0
		}
		vp.limiterRedBits.Store(math.Float64bits(0))
		return
	}

	agcOn := vp.autoGain.Load()
	limOn := vp.limiter.Load()

	// 1. 1st-order high-pass filter (~80 Hz at 48 kHz) to strip DC offset and desk rumble.
	if agcOn || limOn {
		const alpha = float32(0.9896) // RC/(RC+dt) for fc ≈ 80 Hz @ 48 kHz
		prevIn := vp.hpfPrevIn
		prevOut := vp.hpfPrevOut
		for i, x := range samples {
			y := alpha * (prevOut + x - prevIn)
			prevIn = x
			prevOut = y
			samples[i] = y
		}
		vp.hpfPrevIn = prevIn
		vp.hpfPrevOut = prevOut
	}

	// 2. Voice-activity-aware Auto Gain Control (AGC).
	if agcOn {
		vp.applyAGC(samples)
	} else {
		// Smoothly relax AGC gain back to 1.0 when turned off.
		vp.agcGainLin += (1.0 - vp.agcGainLin) * 0.15
		vp.agcGainBits.Store(math.Float64bits(0))
	}

	// 3. Manual user gain trim (-24..+24 dB).
	if manualGainDB != 0 {
		g := GainLinear(manualGainDB)
		for i := range samples {
			samples[i] *= g
		}
	}

	// 4. Soft-knee Compressor + Fast Peak Limiter (-1.0 dBFS ceiling).
	if limOn {
		vp.applyCompressorLimiter(samples)
	} else {
		vp.limiterRedBits.Store(math.Float64bits(0))
		// Hard safety clamp to [-1, 1] when limiter is off.
		for i, s := range samples {
			if s > 1.0 {
				samples[i] = 1.0
			} else if s < -1.0 {
				samples[i] = -1.0
			}
		}
	}
}

func (vp *VoiceProcessor) applyAGC(samples []float32) {
	// Target speech RMS: -16 dBFS (~0.1585). Normal speech peaks land cleanly at -6..-2 dBFS.
	const (
		targetRMS       = 0.1585 // -16 dBFS
		voiceGateRMS    = 0.0025 // -52 dBFS: ignore pure room noise floor so silence isn't pumped
		maxBoostLin     = 15.85  // +24 dB max boost (lifts -46 dBFS mics cleanly!)
		minGainLin      = 0.25   // -12 dB max attenuation for very hot mics
		blockAttackStep = 0.20   // fast ducking (~50 ms time constant per 10ms block)
		blockBoostStep  = 0.035  // smooth, natural boost (~280 ms time constant per 10ms block)
	)

	var sumSq float64
	for _, s := range samples {
		sumSq += float64(s) * float64(s)
	}
	rms := math.Sqrt(sumSq / float64(len(samples)))

	// Scale ballistics by actual block duration relative to 10ms (480 samples).
	dtScale := float64(len(samples)) / float64(FrameSamples)
	if dtScale < 0.25 {
		dtScale = 0.25
	} else if dtScale > 4.0 {
		dtScale = 4.0
	}

	startGain := vp.agcGainLin
	targetGain := startGain

	if rms >= voiceGateRMS {
		// Update smoothed speech envelope.
		if rms > vp.agcEnvRMS {
			vp.agcEnvRMS += (rms - vp.agcEnvRMS) * math.Min(1.0, 0.35*dtScale)
		} else {
			vp.agcEnvRMS += (rms - vp.agcEnvRMS) * math.Min(1.0, 0.08*dtScale)
		}
		if vp.agcEnvRMS > 1e-6 {
			desired := targetRMS / vp.agcEnvRMS
			if desired > maxBoostLin {
				desired = maxBoostLin
			} else if desired < minGainLin {
				desired = minGainLin
			}
			// Move faster when cutting (loud shout) than when boosting (quiet speech).
			rate := blockBoostStep * dtScale
			if desired < startGain {
				rate = blockAttackStep * dtScale
			}
			if rate > 1.0 {
				rate = 1.0
			}
			targetGain = startGain + (desired-startGain)*rate
		}
	}

	// Interpolate gain linearly across samples in this block to avoid zipper noise.
	n := len(samples)
	step := (targetGain - startGain) / float64(n)
	g := startGain
	for i := 0; i < n; i++ {
		samples[i] = float32(float64(samples[i]) * g)
		g += step
	}
	vp.agcGainLin = targetGain

	gainDB := 20.0 * math.Log10(math.Max(targetGain, 1e-6))
	vp.agcGainBits.Store(math.Float64bits(gainDB))
}

func (vp *VoiceProcessor) applyCompressorLimiter(samples []float32) {
	// Stage A: Gentle compressor above -12 dBFS (0.251), 3:1 ratio, soft knee.
	// Stage B: Fast brickwall peak limiter with -1.0 dBFS ceiling (0.891) + soft tanh safety.
	const (
		compThreshLin = 0.2512 // -12 dBFS
		compRatio     = 3.0
		ceilingLin    = 0.8913 // -1.0 dBFS
		// Sample-by-sample envelope follower constants @ 48 kHz:
		// Attack ≈ 0.5 ms (instant peak catch), Release ≈ 60 ms (smooth, transparent).
		attackCoeff  = 0.0408 // 1 - exp(-1 / (0.0005 * 48000))
		releaseCoeff = 0.00035 // 1 - exp(-1 / (0.060 * 48000))
	)

	env := vp.limEnv
	maxReductionDB := 0.0

	for i, s := range samples {
		absS := math.Abs(float64(s))
		if absS > env {
			env += (absS - env) * attackCoeff
		} else {
			env += (absS - env) * releaseCoeff
		}

		gain := 1.0
		if env > compThreshLin {
			// Compute compressed target level: thresh * (env/thresh)^(1/ratio).
			over := env / compThreshLin
			compressed := compThreshLin * math.Pow(over, 1.0/compRatio)
			gain = compressed / env
		}

		// Apply fast peak limiting ceiling if compressed peak would still exceed ceilingLin.
		peakAfterComp := math.Max(env, absS) * gain
		if peakAfterComp > ceilingLin {
			gain *= ceilingLin / peakAfterComp
		}

		if gain < 1.0 {
			redDB := -20.0 * math.Log10(math.Max(gain, 1e-6))
			if redDB > maxReductionDB {
				maxReductionDB = redDB
			}
		}

		out := float64(s) * gain
		// Final soft-clip guard so nothing can ever exceed [-0.98, 0.98].
		if out > ceilingLin {
			out = ceilingLin + (0.98-ceilingLin)*math.Tanh((out-ceilingLin)/(0.98-ceilingLin))
		} else if out < -ceilingLin {
			out = -ceilingLin - (0.98-ceilingLin)*math.Tanh((-out-ceilingLin)/(0.98-ceilingLin))
		}
		samples[i] = float32(out)
	}

	vp.limEnv = env
	vp.limiterRedBits.Store(math.Float64bits(maxReductionDB))
}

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

	// Smooth channel energy envelopes.
	leftEnv = leftEnv*0.85 + rmsL*0.15
	rightEnv = rightEnv*0.85 + rmsR*0.15

	targetWL, targetWR := float32(0.5), float32(0.5)
	const activeThresh = 0.0005 // ~ -66 dBFS
	if leftEnv > activeThresh && leftEnv > rightEnv*6.0 {
		targetWL, targetWR = 1.0, 0.0
	} else if rightEnv > activeThresh && rightEnv > leftEnv*6.0 {
		targetWL, targetWR = 0.0, 1.0
	}

	// Smoothly ramp weights across the block to avoid switching clicks.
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
