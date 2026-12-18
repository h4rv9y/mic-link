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
