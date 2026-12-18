package audio

import (
	"sync"
	"time"
)

const (
	// TargetJitterFrames is the target playout depth: 50 ms (5 x 10ms frames).
	TargetJitterFrames = 5
	// MaxJitterFrames is the upper playout bound: 110 ms (11 x 10ms frames).
	MaxJitterFrames = 11
	// jitterSlots is a power-of-two slot ring larger than MaxJitterFrames.
	jitterSlots = 32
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
// drops late/overflowing packets, and outputs silence on underrun.
type JitterBuffer struct {
	mu            sync.Mutex
	slots         [jitterSlots]jitterSlot
	initialized   bool
	priming       bool
	hasPlayedOnce bool
	nextSeq       uint32
	highestSeq    uint32
	buffered      int
	targetFrames  int
	maxFrames     int

	packetsReceived uint64
	packetsLost     uint64
	packetsLate     uint64
	packetsOverflow uint64
	lastPacketAt    time.Time
}

// NewJitterBuffer creates a bounded jitter buffer with 50ms target / 110ms max depth.
func NewJitterBuffer() *JitterBuffer {
	return &JitterBuffer{
		targetFrames: TargetJitterFrames,
		maxFrames:    MaxJitterFrames,
		priming:      true,
	}
}

// Reset clears buffered audio (e.g. on session resume) while preserving cumulative counters if desired.
func (jb *JitterBuffer) Reset() {
	jb.mu.Lock()
	for i := range jb.slots {
		jb.slots[i].valid = false
	}
	jb.initialized = false
	jb.priming = true
	jb.hasPlayedOnce = false
	jb.buffered = 0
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
			if jb.buffered >= jb.targetFrames {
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

	if jb.priming && jb.buffered >= jb.targetFrames {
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
		jb.priming = true
		zeroFloat32(dst[:FrameSamples])
		return false
	}

	if jb.priming {
		if jb.buffered < jb.targetFrames {
			zeroFloat32(dst[:FrameSamples])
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
		return true
	}

	// Expected sequence is missing, while newer packets exist in the buffer.
	if int32(jb.highestSeq-jb.nextSeq) > 0 {
		jb.packetsLost++
		jb.nextSeq++
	} else {
		jb.priming = true
	}
	zeroFloat32(dst[:FrameSamples])
	return false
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
