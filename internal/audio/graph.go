package audio

import (
	"math"
	"sync"
	"sync/atomic"
)

// SourceType enumerates audio source categories in the routing graph.
type SourceType string

const (
	SourceLocalMicrophone  SourceType = "LocalMicrophone"
	SourceRemoteMicrophone SourceType = "RemoteMicrophone"
	SourceApplicationAudio SourceType = "ApplicationAudio"
)

// DestinationType enumerates audio destination categories in the routing graph.
type DestinationType string

const (
	DestPhysicalOutput    DestinationType = "PhysicalOutput"
	DestVirtualMicrophone DestinationType = "VirtualMicrophone"
	DestNetworkOutput     DestinationType = "NetworkOutput"
)

// AudioSource represents a logical audio input node.
type AudioSource struct {
	ID        string
	Type      SourceType
	DeviceID  string
	SessionID uint64
	Format    Format
	Enabled   bool
}

// AudioDestination represents a logical audio output node.
type AudioDestination struct {
	ID          string
	Type        DestinationType
	DeviceID    string
	SessionID   uint64
	PeerAddress string
	Format      Format
	Enabled     bool
}

// AudioRoute connects one source to one destination with lock-free gain, mute,
// and speech dynamics processing (AGC + compressor/limiter).
type AudioRoute struct {
	SourceID      string
	DestinationID string
	gainBits      atomic.Uint64
	muted         atomic.Bool
	processor     *VoiceProcessor
}

// NewAudioRoute creates a route initialized at 0 dB, unmuted, with AGC & limiter enabled.
func NewAudioRoute(sourceID, destinationID string) *AudioRoute {
	r := &AudioRoute{
		SourceID:      sourceID,
		DestinationID: destinationID,
		processor:     NewVoiceProcessor(false, true),
	}
	r.SetGainDB(0)
	return r
}

// SetAutoGain enables or disables voice-activity-aware auto gain control.
func (r *AudioRoute) SetAutoGain(enabled bool) {
	if r != nil && r.processor != nil {
		r.processor.SetAutoGain(enabled)
	}
}

// AutoGain reports whether auto gain control is enabled on this route.
func (r *AudioRoute) AutoGain() bool {
	if r == nil || r.processor == nil {
		return false
	}
	return r.processor.AutoGain()
}

// SetLimiter enables or disables the compressor/limiter on this route.
func (r *AudioRoute) SetLimiter(enabled bool) {
	if r != nil && r.processor != nil {
		r.processor.SetLimiter(enabled)
	}
}

// Limiter reports whether the compressor/limiter is enabled on this route.
func (r *AudioRoute) Limiter() bool {
	if r == nil || r.processor == nil {
		return false
	}
	return r.processor.Limiter()
}

// CurrentAGCGainDB returns the live AGC gain currently applied in dB.
func (r *AudioRoute) CurrentAGCGainDB() float64 {
	if r == nil || r.processor == nil {
		return 0
	}
	return r.processor.CurrentAGCGainDB()
}

// CurrentLimiterReductionDB returns recent limiter gain reduction in dB (>= 0).
func (r *AudioRoute) CurrentLimiterReductionDB() float64 {
	if r == nil || r.processor == nil {
		return 0
	}
	return r.processor.CurrentLimiterReductionDB()
}

// SetGainDB sets the route gain in decibels, clamped to [-24, +24].
func (r *AudioRoute) SetGainDB(db float64) {
	if db < -24 {
		db = -24
	} else if db > 24 {
		db = 24
	}
	r.gainBits.Store(math.Float64bits(db))
}

// GainDB returns the current route gain in decibels.
func (r *AudioRoute) GainDB() float64 {
	return math.Float64frombits(r.gainBits.Load())
}

// SetMuted sets whether the route is muted.
func (r *AudioRoute) SetMuted(muted bool) {
	r.muted.Store(muted)
}

// Muted reports whether the route is muted.
func (r *AudioRoute) Muted() bool {
	return r.muted.Load()
}

// Process applies this route's dynamics (AGC/limiter), manual gain, and mute in-place.
func (r *AudioRoute) Process(samples []float32) {
	if r == nil {
		return
	}
	if r.processor != nil {
		r.processor.Process(samples, r.GainDB(), r.Muted())
		return
	}
	ApplyGainAndMute(samples, r.GainDB(), r.Muted())
}

// Graph maintains logical sources, destinations, and routes for the application.
// The initial release activates up to one outbound route and one inbound route simultaneously,
// while preserving the structure for future multi-route mixing.
type Graph struct {
	mu           sync.RWMutex
	sources      map[string]AudioSource
	destinations map[string]AudioDestination
	routes       map[string]*AudioRoute
}

// NewGraph creates an empty audio routing graph.
func NewGraph() *Graph {
	return &Graph{
		sources:      make(map[string]AudioSource),
		destinations: make(map[string]AudioDestination),
		routes:       make(map[string]*AudioRoute),
	}
}

// SetRoute registers or updates a source, destination, and connecting route.
func (g *Graph) SetRoute(src AudioSource, dst AudioDestination, route *AudioRoute) {
	g.mu.Lock()
	g.sources[src.ID] = src
	g.destinations[dst.ID] = dst
	g.routes[routeKey(src.ID, dst.ID)] = route
	g.mu.Unlock()
}

// RemoveRoute removes a route and its associated nodes.
func (g *Graph) RemoveRoute(sourceID, destinationID string) {
	g.mu.Lock()
	delete(g.routes, routeKey(sourceID, destinationID))
	delete(g.sources, sourceID)
	delete(g.destinations, destinationID)
	g.mu.Unlock()
}

func routeKey(srcID, dstID string) string {
	return srcID + "->" + dstID
}
