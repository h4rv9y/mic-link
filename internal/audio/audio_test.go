package audio

import (
	"math"
	"testing"
)

func TestPCM16ConversionAndGain(t *testing.T) {
	src := []float32{0, 0.25, -0.5, 0.99, -0.99}
	pcm := make([]byte, len(src)*2)
	Float32ToPCM16LE(pcm, src)

	dst := make([]float32, len(src))
	n := PCM16LEToFloat32(dst, pcm)
	if n != len(src) {
		t.Fatalf("expected %d samples, got %d", len(src), n)
	}
	for i := range src {
		if math.Abs(float64(dst[i]-src[i])) > 0.001 {
			t.Fatalf("sample %d mismatch: got %f want %f", i, dst[i], src[i])
		}
	}

	boost := []float32{0.5, -0.5}
	ApplyGainAndMute(boost, 12.0, false)
	if boost[0] != 1.0 || boost[1] != -1.0 {
		t.Fatalf("expected clamping to [-1, 1], got %v", boost)
	}

	ApplyGainAndMute(boost, 0, true)
	if boost[0] != 0 || boost[1] != 0 {
		t.Fatalf("expected silence when muted, got %v", boost)
	}
}

func TestJitterBufferReorderOverflowAndSilence(t *testing.T) {
	jb := NewJitterBuffer()
	makeFrame := func(val float32) []float32 {
		f := make([]float32, FrameSamples)
		for i := range f {
			f[i] = val
		}
		return f
	}

	// Push 5 frames out of order: 2, 0, 1, 4, 3.
	jb.PushFloat32(2, makeFrame(0.2))
	jb.PushFloat32(0, makeFrame(0.05))
	jb.PushFloat32(1, makeFrame(0.1))
	jb.PushFloat32(4, makeFrame(0.4))
	jb.PushFloat32(3, makeFrame(0.3))

	out := make([]float32, FrameSamples)
	expected := []float32{0.05, 0.1, 0.2, 0.3, 0.4}
	for i, want := range expected {
		if !jb.PopFrame(out) {
			t.Fatalf("frame %d expected audio, got silence", i)
		}
		if math.Abs(float64(out[0]-want)) > 1e-6 {
			t.Fatalf("frame %d sample mismatch: got %f want %f", i, out[0], want)
		}
	}

	// Next pop on empty buffer must fade smoothly to silence (no hard click, never repeats old frame).
	if jb.PopFrame(out) {
		t.Fatalf("expected silence on underrun")
	}
	if out[fadeSamples] != 0 || out[FrameSamples-1] != 0 {
		t.Fatalf("expected zeroed silence after 2ms fade-out, got mid=%f end=%f", out[fadeSamples], out[FrameSamples-1])
	}
	// Subsequent underrun frame must be 100% zeroed silence.
	if jb.PopFrame(out) {
		t.Fatalf("expected silence on continued underrun")
	}
	if out[0] != 0 || out[FrameSamples-1] != 0 {
		t.Fatalf("expected pure silence on continued underrun, got %f", out[0])
	}

	// Late packet (seq 1 < nextSeq 5) should be dropped.
	jb.PushFloat32(1, makeFrame(0.9))
	if st := jb.Stats(); st.PacketsLate != 1 {
		t.Fatalf("expected 1 late packet, got %d", st.PacketsLate)
	}

	// Overflow > MaxJitterFrames should drop oldest frames to stay bounded.
	for seq := uint32(5); seq < 25; seq++ {
		jb.PushFloat32(seq, makeFrame(float32(seq)*0.01))
	}
	st := jb.Stats()
	if st.PacketsDroppedOverflow == 0 {
		t.Fatalf("expected overflow drops when pushing 20 frames without popping")
	}
	if st.BufferDepthMs > MaxJitterFrames*FrameDurationMs {
		t.Fatalf("jitter buffer exceeded max depth: %d ms", st.BufferDepthMs)
	}
}

func TestPlaybackAdapterNon480ChunkSize(t *testing.T) {
	jb := NewJitterBuffer()
	for seq := uint32(0); seq < 6; seq++ {
		frame := make([]float32, FrameSamples)
		for i := range frame {
			frame[i] = float32(seq+1) * 0.1
		}
		jb.PushFloat32(seq, frame)
	}

	adapter := NewPlaybackAdapter(jb)
	// CoreAudio frequently requests 512-frame callbacks.
	chunk := make([]float32, 512)
	if !adapter.Read(chunk) {
		t.Fatalf("expected audio from PlaybackAdapter")
	}
	if math.Abs(float64(chunk[0]-0.1)) > 1e-6 {
		t.Fatalf("expected first sample from frame 0 (0.1), got %f", chunk[0])
	}
	if math.Abs(float64(chunk[479]-0.1)) > 1e-6 {
		t.Fatalf("expected sample 479 from frame 0 (0.1), got %f", chunk[479])
	}
	if math.Abs(float64(chunk[480]-0.2)) > 1e-6 {
		t.Fatalf("expected sample 480 from frame 1 (0.2), got %f", chunk[480])
	}
}

func TestMalgoEngineDiagnoseSmoke(t *testing.T) {
	eng := NewMalgoEngine()
	defer eng.Close()

	diag := eng.Diagnose()
	t.Logf("AudioInitError=%q PhysicalMics=%d PlaybackDevices=%d VirtualStatus=%s VirtualDriver=%q Detail=%q Perm=%s",
		diag.AudioInitError, len(diag.PhysicalMics), len(diag.PlaybackDevices),
		diag.VirtualDriverStatus, diag.VirtualDriverName, diag.VirtualDriverDetail, diag.PermissionState)
	if diag.AudioInitError != "" {
		t.Fatalf("malgo engine failed to initialize: %s", diag.AudioInitError)
	}
}

func TestVoiceProcessorAGCAndLimiter(t *testing.T) {
	vp := NewVoiceProcessor(true, true)

	// 1. Pure silence / very faint room noise (-66 dBFS) must NOT be boosted by AGC.
	noise := make([]float32, FrameSamples)
	for b := 0; b < 50; b++ {
		for i := range noise {
			noise[i] = 0.0005 * float32(math.Sin(float64(b*FrameSamples+i)*0.05))
		}
		vp.Process(noise, 0, false)
	}
	if gain := vp.CurrentAGCGainDB(); gain > 1.0 {
		t.Fatalf("AGC boosted noise floor below voice gate: %.2f dB", gain)
	}

	// 2. Quiet speech (-34 dBFS RMS, peak ~0.03 like an unboosted 2ch interface) should be boosted cleanly.
	frame := make([]float32, FrameSamples)
	phase := 0.0
	step := 2 * math.Pi * 300.0 / float64(SampleRate)
	var finalRMS float64
	for b := 0; b < 150; b++ {
		for i := range frame {
			frame[i] = float32(0.03 * math.Sin(phase))
			phase += step
		}
		vp.Process(frame, 0, false)
		if b == 149 {
			var sum float64
			for _, s := range frame {
				sum += float64(s) * float64(s)
			}
			finalRMS = math.Sqrt(sum / float64(len(frame)))
		}
	}
	if vp.CurrentAGCGainDB() < 10.0 {
		t.Fatalf("expected AGC to boost quiet voice by >=10 dB, got %.2f dB", vp.CurrentAGCGainDB())
	}
	if finalRMS < 0.08 {
		t.Fatalf("expected boosted voice RMS >= 0.08, got %.4f", finalRMS)
	}

	// 3. Loud shout with +18 dB manual gain must be peak-limited cleanly below 0.98.
	vpLim := NewVoiceProcessor(false, true)
	maxPeak := float32(0)
	for b := 0; b < 20; b++ {
		for i := range frame {
			frame[i] = float32(0.6 * math.Sin(phase))
			phase += step
		}
		vpLim.Process(frame, 18.0, false)
		for _, s := range frame {
			if a := float32(math.Abs(float64(s))); a > maxPeak {
				maxPeak = a
			}
		}
	}
	if maxPeak > 0.985 {
		t.Fatalf("limiter failed to contain peak: got %.4f", maxPeak)
	}
	if vpLim.CurrentLimiterReductionDB() < 6.0 {
		t.Fatalf("expected significant limiter gain reduction, got %.2f dB", vpLim.CurrentLimiterReductionDB())
	}
}

func TestSmartStereoToMono(t *testing.T) {
	// Single XLR mic plugged into Left channel only (Right channel silent).
	interleaved := make([]float32, FrameSamples*2)
	dst := make([]float32, FrameSamples)
	var leftEnv, rightEnv float64
	wL, wR := float32(0.5), float32(0.5)

	for b := 0; b < 30; b++ {
		for i := 0; i < FrameSamples; i++ {
			interleaved[i*2] = 0.2 * float32(math.Sin(float64(i)*0.1))
			interleaved[i*2+1] = 0
		}
		wL, wR, leftEnv, rightEnv = smartStereoToMono(dst, interleaved, wL, wR, leftEnv, rightEnv)
	}
	if wL != 1.0 || wR != 0.0 {
		t.Fatalf("expected left-only weights (1.0, 0.0), got (%.2f, %.2f)", wL, wR)
	}

	// Now both channels active -> should return to safe (0.5, 0.5) sum.
	for b := 0; b < 40; b++ {
		for i := 0; i < FrameSamples; i++ {
			v := 0.2 * float32(math.Sin(float64(i)*0.1))
			interleaved[i*2] = v
			interleaved[i*2+1] = v
		}
		wL, wR, leftEnv, rightEnv = smartStereoToMono(dst, interleaved, wL, wR, leftEnv, rightEnv)
	}
	if wL != 0.5 || wR != 0.5 {
		t.Fatalf("expected stereo weights (0.5, 0.5), got (%.2f, %.2f)", wL, wR)
	}
}
