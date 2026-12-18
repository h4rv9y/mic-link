package audio

import (
	"sync"
	"time"
)

const (
	// TargetJitterFrames is the initial low-latency playout depth: 50 ms (5 x 10ms frames).
	TargetJitterFrames = 5
	// MaxAdaptiveTargetFrames is the upper adaptive target when Wi-Fi spikes occur: 110 ms.
	MaxAdaptiveTargetFrames = 11
	// MaxJitterFrames is the hard upper playout bound before dropping oldest packets: 160 ms.
	MaxJitterFrames = 16
	// jitterSlots is a power-of-two slot ring larger than MaxJitterFrames.
	jitterSlots = 64
	// fadeSamples is a 2 ms fade-in / fade-out (96 samples @ 48 kHz) to prevent clicks on underrun.
	fadeSamples = 96
)

// JitterStats summarizes network playout health for a receive session.
type JitterStats struct {
	PacketsReceived        uint64
	PacketsLost            uint64
	PacketsLate            uint64
	PacketsDroppedOverflow uint64
	BufferDepthMs          int
	LastPacketAt           time.Time
}

// PacketLossPercent returns the loss percentage over received + lost packets.
func (s JitterStats) PacketLossPercent() float64 {
	total := s.PacketsReceived + s.PacketsLost
	if total == 0 {
		return 0
	}
	return float64(s.PacketsLost) * 100.0 / float64(total)
}

type jitterSlot struct {
	valid   bool
	seq     uint32
	samples [FrameSamples]float32
}

// JitterBuffer buffers incoming 10ms mono float32 frames, handles reordering,
// adapts to Wi-Fi burst jitter, drops late/overflowing packets, and smoothly fades
// to silence on underrun without audible clicks or replaying old audio.
type JitterBuffer struct {
	mu            sync.Mutex
	slots         [jitterSlots]jitterSlot
	initialized   bool
	priming       bool
	hasPlayedOnce bool
	inUnderrun    bool
	lastSample    float32
	nextSeq       uint32
	highestSeq    uint32
	buffered      int
	targetFrames  int
	reprimeFrames int
	maxFrames     int
	cleanStreak   int

	packetsReceived uint64
	packetsLost     uint64
	packetsLate     uint64
	packetsOverflow uint64
	lastPacketAt    time.Time
}

// NewJitterBuffer creates an adaptive bounded jitter buffer (50–110 ms target, 160 ms max).
func NewJitterBuffer() *JitterBuffer {
	return &JitterBuffer{
		targetFrames:  TargetJitterFrames,
		reprimeFrames: TargetJitterFrames,
		maxFrames:     MaxJitterFrames,
		priming:       true,
	}
}

// Reset clears buffered audio (e.g. on session resume).
func (jb *JitterBuffer) Reset() {
	jb.mu.Lock()
	for i := range jb.slots {
		jb.slots[i].valid = false
	}
	jb.initialized = false
	jb.priming = true
	jb.hasPlayedOnce = false
	jb.inUnderrun = false
	jb.lastSample = 0
	jb.buffered = 0
	jb.targetFrames = TargetJitterFrames
	jb.reprimeFrames = TargetJitterFrames
	jb.cleanStreak = 0
	jb.mu.Unlock()
}

// PushPCM16 decodes a 10ms PCM16LE mono frame and inserts it at sequence seq.
func (jb *JitterBuffer) PushPCM16(seq uint32, pcm16 []byte) {
	if len(pcm16) != FrameBytesPCM16 {
		return
	}
	var samples [FrameSamples]float32
	PCM16LEToFloat32(samples[:], pcm16)
	jb.PushFloat32(seq, samples[:])
}

// PushFloat32 inserts a 10ms float32 frame at sequence seq.
func (jb *JitterBuffer) PushFloat32(seq uint32, samples []float32) {
	if len(samples) != FrameSamples {
		return
	}
	now := time.Now()

	jb.mu.Lock()
	defer jb.mu.Unlock()

	jb.lastPacketAt = now
	jb.packetsReceived++

	if !jb.initialized {
		jb.initialized = true
		jb.priming = true
		jb.nextSeq = seq
		jb.highestSeq = seq
		jb.storeSlotLocked(seq, samples)
		return
	}

	diffFromNext := int32(seq - jb.nextSeq)
	if diffFromNext < 0 {
		// Before any frame has ever been played out, accept slightly earlier out-of-order packets.
		if !jb.hasPlayedOnce && jb.priming && -diffFromNext < int32(jb.maxFrames) {
			jb.nextSeq = seq
			jb.storeSlotLocked(seq, samples)
			if jb.buffered >= jb.reprimeFrames {
				jb.priming = false
			}
			return
		}
		// Packet arrived too late for playout.
		jb.packetsLate++
		return
	}

	// If a huge forward jump occurs (e.g., after brief network stall), resync cleanly.
	if diffFromNext >= jitterSlots {
		for i := range jb.slots {
			jb.slots[i].valid = false
		}
		jb.buffered = 0
		jb.nextSeq = seq
		jb.highestSeq = seq
		jb.priming = true
		jb.reprimeFrames = jb.targetFrames
		jb.storeSlotLocked(seq, samples)
		return
	}

	if int32(seq-jb.highestSeq) > 0 {
		jb.highestSeq = seq
	}
	jb.storeSlotLocked(seq, samples)

	// Drop oldest frames if backlog exceeds maxFrames so latency stays bounded.
	span := int(int32(jb.highestSeq-jb.nextSeq)) + 1
	if span > jb.maxFrames {
		newNext := jb.highestSeq - uint32(jb.targetFrames-1)
		for int32(newNext-jb.nextSeq) > 0 {
			idx := jb.nextSeq & (jitterSlots - 1)
			if jb.slots[idx].valid && jb.slots[idx].seq == jb.nextSeq {
				jb.slots[idx].valid = false
				jb.buffered--
				jb.packetsOverflow++
			}
			jb.nextSeq++
		}
	}

	if jb.priming && jb.buffered >= jb.reprimeFrames {
		jb.priming = false
	}
}

func (jb *JitterBuffer) storeSlotLocked(seq uint32, samples []float32) {
	idx := seq & (jitterSlots - 1)
	if !jb.slots[idx].valid || jb.slots[idx].seq != seq {
		jb.buffered++
	}
	jb.slots[idx].valid = true
	jb.slots[idx].seq = seq
	copy(jb.slots[idx].samples[:], samples)
}

// PopFrame writes the next 480 samples into dst.
// Returns true if real audio was popped, or false if silence was written.
func (jb *JitterBuffer) PopFrame(dst []float32) bool {
	if len(dst) < FrameSamples {
		return false
	}

	jb.mu.Lock()
	defer jb.mu.Unlock()

	if !jb.initialized || jb.buffered == 0 {
		if jb.hasPlayedOnce && !jb.inUnderrun {
			// Adaptively raise target depth to absorb recurring Wi-Fi jitter spikes.
			if jb.targetFrames < MaxAdaptiveTargetFrames {
				jb.targetFrames += 2
				if jb.targetFrames > MaxAdaptiveTargetFrames {
					jb.targetFrames = MaxAdaptiveTargetFrames
				}
			}
			// Re-prime quickly (30-40ms) while letting bursts fill up to targetFrames.
			jb.reprimeFrames = jb.targetFrames
			if jb.reprimeFrames > 4 {
				jb.reprimeFrames = 4
			}
			jb.cleanStreak = 0
		}
		jb.priming = true
		jb.writeFadeOutSilenceLocked(dst[:FrameSamples])
		return false
	}

	if jb.priming {
		if jb.buffered < jb.reprimeFrames {
			jb.writeFadeOutSilenceLocked(dst[:FrameSamples])
			return false
		}
		jb.priming = false
	}

	idx := jb.nextSeq & (jitterSlots - 1)
	if jb.slots[idx].valid && jb.slots[idx].seq == jb.nextSeq {
		copy(dst[:FrameSamples], jb.slots[idx].samples[:])
		jb.slots[idx].valid = false
		jb.buffered--
		jb.nextSeq++
		jb.hasPlayedOnce = true

		if jb.inUnderrun {
			// Smooth 2ms fade-in from silence to avoid audible clicks.
			for i := 0; i < fadeSamples && i < FrameSamples; i++ {
				dst[i] *= float32(i) / float32(fadeSamples)
			}
			jb.inUnderrun = false
		}
		jb.lastSample = dst[FrameSamples-1]

		// Gradually relax adaptive target back down during clean streaming (~5s streak).
		jb.cleanStreak++
		if jb.cleanStreak >= 500 && jb.targetFrames > TargetJitterFrames {
			jb.targetFrames--
			jb.cleanStreak = 0
		}
		return true
	}

	// Expected sequence is missing, while newer packets exist in the buffer.
	if int32(jb.highestSeq-jb.nextSeq) > 0 {
		jb.packetsLost++
		jb.nextSeq++
	} else {
		jb.priming = true
	}
	jb.cleanStreak = 0
	jb.writeFadeOutSilenceLocked(dst[:FrameSamples])
	return false
}

func (jb *JitterBuffer) writeFadeOutSilenceLocked(dst []float32) {
	zeroFloat32(dst)
	if !jb.inUnderrun && jb.lastSample != 0 {
		// Smooth 2ms ramp down from lastSample to 0 so underruns don't click.
		start := jb.lastSample
		for i := 0; i < fadeSamples && i < len(dst); i++ {
			dst[i] = start * float32(fadeSamples-1-i) / float32(fadeSamples)
		}
		jb.lastSample = 0
	}
	jb.inUnderrun = true
}

// Stats returns a snapshot of jitter buffer counters and current depth in ms.
func (jb *JitterBuffer) Stats() JitterStats {
	jb.mu.Lock()
	defer jb.mu.Unlock()
	return JitterStats{
		PacketsReceived:        jb.packetsReceived,
		PacketsLost:            jb.packetsLost,
		PacketsLate:            jb.packetsLate,
		PacketsDroppedOverflow: jb.packetsOverflow,
		BufferDepthMs:          jb.buffered * FrameDurationMs,
		LastPacketAt:           jb.lastPacketAt,
	}
}

// PlaybackAdapter adapts 480-sample jitter buffer frames to arbitrary OS callback frame sizes
// (e.g., 256, 480, 512 frames on CoreAudio or WASAPI) with zero allocations.
type PlaybackAdapter struct {
	jb     *JitterBuffer
	buf    [FrameSamples]float32
	offset int
	avail  int
}

// NewPlaybackAdapter wraps jb for pull-based playback callbacks.
func NewPlaybackAdapter(jb *JitterBuffer) *PlaybackAdapter {
	return &PlaybackAdapter{jb: jb}
}

// Read fills dst with float32 samples from the jitter buffer, writing silence on underrun.
// Returns true if any non-silent frame was consumed.
func (p *PlaybackAdapter) Read(dst []float32) bool {
	gotAudio := false
	written := 0
	for written < len(dst) {
		if p.avail == 0 {
			if p.jb.PopFrame(p.buf[:]) {
				gotAudio = true
			}
			p.offset = 0
			p.avail = FrameSamples
		}
		n := len(dst) - written
		if n > p.avail {
			n = p.avail
		}
		copy(dst[written:written+n], p.buf[p.offset:p.offset+n])
		p.offset += n
		p.avail -= n
		written += n
	}
	return gotAudio
}

func zeroFloat32(s []float32) {
	for i := range s {
		s[i] = 0
	}
}
