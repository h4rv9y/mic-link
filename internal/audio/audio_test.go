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

	route := NewAudioRoute("src", "dst")
	route.SetGainDB(6.0)
	route.SetGainDB(math.NaN())
	if route.GainDB() != 6.0 {
		t.Fatalf("expected NaN gain to be ignored, got %v", route.GainDB())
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

func TestAudioEngineDiagnoseSmoke(t *testing.T) {
	eng := NewEngine()
	defer eng.Close()

	caps, err := eng.ListCaptureDevices()
	if err != nil {
		t.Fatalf("ListCaptureDevices failed: %v", err)
	}
	plays, err := eng.ListPlaybackDevices()
	if err != nil {
		t.Fatalf("ListPlaybackDevices failed: %v", err)
	}

	diag := eng.Diagnose()
	t.Logf("AudioInitError=%q Caps=%d Plays=%d PhysicalMics=%d PlaybackDevices=%d VirtualStatus=%s VirtualDriver=%q Detail=%q Perm=%s",
		diag.AudioInitError, len(caps), len(plays), len(diag.PhysicalMics), len(diag.PlaybackDevices),
		diag.VirtualDriverStatus, diag.VirtualDriverName, diag.VirtualDriverDetail, diag.PermissionState)
	if diag.AudioInitError != "" {
		t.Fatalf("audio engine failed to initialize: %s", diag.AudioInitError)
	}
}

func TestMonoLinearResampler(t *testing.T) {
	// 1:1 passthrough
	r1 := newMonoLinearResampler(48000, 48000)
	src := []float32{0.1, 0.2, 0.3, 0.4}
	out := r1.Process(nil, src)
	if len(out) != len(src) {
		t.Fatalf("expected %d samples, got %d", len(src), len(out))
	}
	for i := range src {
		if out[i] != src[i] {
			t.Fatalf("sample %d mismatch: got %f want %f", i, out[i], src[i])
		}
	}

	// 44.1 kHz -> 48 kHz over 1 second (44100 input -> ~48000 output)
	rUp := newMonoLinearResampler(44100, 48000)
	var dst []float32
	totalOut := 0
	chunk := make([]float32, 441)
	for c := 0; c < 100; c++ {
		for i := range chunk {
			chunk[i] = 0.5
		}
		dst = rUp.Process(dst, chunk)
		totalOut += len(dst)
		for _, v := range dst {
			if math.Abs(float64(v-0.5)) > 1e-5 {
				t.Fatalf("expected constant DC 0.5 after resample, got %f", v)
			}
		}
	}
	if totalOut < 47990 || totalOut > 48010 {
		t.Fatalf("expected ~48000 resampled samples, got %d", totalOut)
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
