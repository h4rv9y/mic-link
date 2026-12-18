package audio

import (
	"encoding/binary"
	"math"
	"sync"

	"github.com/h4rv9y/mic-link/internal/protocol"
)

const (
	SampleRate      = protocol.SampleRate
	Channels        = protocol.Channels
	FrameDurationMs = protocol.FrameDurationMs
	FrameSamples    = protocol.FrameSamples
	FrameBytesPCM16 = protocol.FrameBytesPCM16

	MeterBarCount = 32
)

// Format describes an audio stream format.
type Format struct {
	SampleRate int
	Channels   int
	BitDepth   int
}

// InternalFormat is the float32 processing format used inside the audio graph.
func InternalFormat() Format {
	return Format{SampleRate: SampleRate, Channels: Channels, BitDepth: 32}
}

// NetworkFormat is the PCM16 mono wire format sent over UDP.
func NetworkFormat() Format {
	return Format{SampleRate: SampleRate, Channels: Channels, BitDepth: 16}
}

// GainLinear converts gain in dB (-24..+24) to a linear amplitude multiplier.
func GainLinear(db float64) float32 {
	if db == 0 {
		return 1.0
	}
	return float32(math.Pow(10.0, db/20.0))
}

// ApplyGainAndMute applies gain and mute to samples in-place with [-1, 1] clamping.
func ApplyGainAndMute(samples []float32, gainDB float64, muted bool) {
	if muted {
		for i := range samples {
			samples[i] = 0
		}
		return
	}
	if gainDB == 0 {
		return
	}
	g := GainLinear(gainDB)
	for i, s := range samples {
		v := s * g
		if v > 1.0 {
			v = 1.0
		} else if v < -1.0 {
			v = -1.0
		}
		samples[i] = v
	}
}

// Float32ToPCM16LE converts float32 [-1, 1] samples into signed 16-bit little-endian PCM bytes.
func Float32ToPCM16LE(dst []byte, src []float32) {
	n := len(src)
	if len(dst) < n*2 {
		n = len(dst) / 2
	}
	for i := 0; i < n; i++ {
		v := src[i]
		if v > 1.0 {
			v = 1.0
		} else if v < -1.0 {
			v = -1.0
		}
		var s int16
		if v >= 1.0 {
			s = 32767
		} else if v <= -1.0 {
			s = -32768
		} else {
			s = int16(v * 32767.0)
		}
		binary.LittleEndian.PutUint16(dst[i*2:i*2+2], uint16(s))
	}
}

// PCM16LEToFloat32 converts signed 16-bit little-endian PCM bytes into float32 [-1, 1] samples.
func PCM16LEToFloat32(dst []float32, src []byte) int {
	n := len(src) / 2
	if n > len(dst) {
		n = len(dst)
	}
	for i := 0; i < n; i++ {
		s := int16(binary.LittleEndian.Uint16(src[i*2 : i*2+2]))
		dst[i] = float32(s) / 32768.0
	}
	return n
}

// BytesToFloat32LE decodes raw IEEE-754 little-endian float32 bytes into dst.
func BytesToFloat32LE(dst []float32, src []byte) int {
	n := len(src) / 4
	if n > len(dst) {
		n = len(dst)
	}
	for i := 0; i < n; i++ {
		bits := binary.LittleEndian.Uint32(src[i*4 : i*4+4])
		dst[i] = math.Float32frombits(bits)
	}
	return n
}

// Float32LEToBytes encodes float32 samples into raw IEEE-754 little-endian bytes.
func Float32LEToBytes(dst []byte, src []float32) {
	n := len(src)
	if len(dst) < n*4 {
		n = len(dst) / 4
	}
	for i := 0; i < n; i++ {
		binary.LittleEndian.PutUint32(dst[i*4:i*4+4], math.Float32bits(src[i]))
	}
}

// LevelMeter tracks rolling normalized audio levels (0..1) across 32 bars
// without allocations in the hot audio path.
type LevelMeter struct {
	mu      sync.Mutex
	history [MeterBarCount]float32
	head    int
	current float32
	peak    float32
	frames  int
}

// NewLevelMeter creates an initialized LevelMeter.
func NewLevelMeter() *LevelMeter {
	return &LevelMeter{}
}

// Push analyzes a slice of float32 samples and updates the meter.
// Safe to call from an audio callback or processing goroutine.
func (m *LevelMeter) Push(samples []float32) {
	if m == nil || len(samples) == 0 {
		return
	}
	var sumSq float64
	var peak float32
	for _, s := range samples {
		a := s
		if a < 0 {
			a = -a
		}
		if a > peak {
			peak = a
		}
		sumSq += float64(s) * float64(s)
	}
	rms := math.Sqrt(sumSq / float64(len(samples)))
	norm := rmsToNormalized(rms)

	m.mu.Lock()
	// Smooth instantaneous reading, and push into rolling bar history every ~30ms (3 frames).
	if norm > m.current {
		m.current = norm
	} else {
		m.current = m.current*0.75 + norm*0.25
	}
	if peak > m.peak {
		m.peak = peak
	}
	m.frames++
	if m.frames >= 3 {
		m.history[m.head] = m.current
		m.head = (m.head + 1) % MeterBarCount
		m.frames = 0
		m.current *= 0.65
	}
	m.mu.Unlock()
}

// PushSilence feeds silence into the meter so bars naturally decay.
func (m *LevelMeter) PushSilence() {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.current *= 0.5
	m.frames++
	if m.frames >= 3 {
		m.history[m.head] = m.current
		m.head = (m.head + 1) % MeterBarCount
		m.frames = 0
	}
	m.mu.Unlock()
}

// Reset clears the meter history to zero.
func (m *LevelMeter) Reset() {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.history = [MeterBarCount]float32{}
	m.head = 0
	m.current = 0
	m.peak = 0
	m.frames = 0
	m.mu.Unlock()
}

// Bars returns the 32 recent normalized bar levels (0..1) from oldest to newest.
func (m *LevelMeter) Bars() [MeterBarCount]float32 {
	var out [MeterBarCount]float32
	if m == nil {
		return out
	}
	m.mu.Lock()
	for i := 0; i < MeterBarCount; i++ {
		idx := (m.head + i) % MeterBarCount
		out[i] = m.history[idx]
	}
	m.mu.Unlock()
	return out
}

func rmsToNormalized(rms float64) float32 {
	if rms <= 1e-6 {
		return 0
	}
	db := 20.0 * math.Log10(rms)
	// Map -54 dBFS .. -4 dBFS into 0.0 .. 1.0
	const minDB = -54.0
	const maxDB = -4.0
	norm := (db - minDB) / (maxDB - minDB)
	if norm < 0 {
		return 0
	}
	if norm > 1 {
		return 1
	}
	return float32(norm)
}
