package session

import (
	"fmt"
	"time"

	"github.com/h4rv9y/mic-link/internal/audio"
	"github.com/h4rv9y/mic-link/internal/config"
	"github.com/h4rv9y/mic-link/internal/discovery"
)

const (
	DirectionInbound  = "in"
	DirectionOutbound = "out"

	StateIdle        = "idle"
	StatePending     = "pending"
	StateConnecting  = "connecting"
	StateConnected   = "connected"
	StateInterrupted = "interrupted"

	ResultRejected = "rejected"
	ResultTimeout  = "timeout"
	ResultBusy     = "busy"
	ResultError    = "error"
	ResultStopped  = "stopped"
)

// PendingAuth represents an incoming authorization request from a remote peer.
type PendingAuth struct {
	RequestID        string
	SessionID        uint64
	Direction        string // local role: "out" (remote uses our mic) or "in" (remote shares mic to us)
	ReceiveMode      string
	Peer             discovery.Peer
	IsSameLAN        bool
	Source           string
	SourceDetail     string
	Output           string
	OutputDetail     string
	ExpiresAt        time.Time
	RemainingSeconds int
}

// AutoAcceptEvent describes an incoming connection request that was accepted
// automatically because AutoAcceptLAN was enabled and the peer is on the same LAN.
type AutoAcceptEvent struct {
	RequestID   string
	SessionID   uint64
	Direction   string
	ReceiveMode string
	Peer        discovery.Peer
}

// SessionSnapshot is an immutable UI-friendly view of one active or pending session.
type SessionSnapshot struct {
	Peer                discovery.Peer
	Direction           string // "in" (receiving) or "out" (sending)
	ReceiveMode         string // "virtual" or "speakers"
	RequestID           string
	SessionID           uint64
	State               string // pending, connecting, connected, interrupted
	Initiator           bool
	Source              string
	SourceDetail        string
	Output              string
	OutputDetail        string
	StartedAt           time.Time
	Duration            string
	PendingRemainingSec int
	RTTMs               int64 // < 0 if not yet measured
	RTTText             string
	PacketLossText      string
	BufferDepthMs       int
	FormatText          string
	RateText            string
	TotalText           string
	GainDB              float64
	Muted               bool
	Levels              [audio.MeterBarCount]float32
	AutoReconnectActive bool
	AutoAccepted        bool
	StatusMessage       string
	EchoWarning         bool
}

// ResultEvent captures a terminal outcome to show on the result screen.
type ResultEvent struct {
	Peer         discovery.Peer
	Direction    string
	ReceiveMode  string
	RequestID    string
	Source       string
	SourceDetail string
	Output       string
	OutputDetail string
	Kind         string // rejected, timeout, busy, error, stopped
	Message      string
	OccurredAt   time.Time
}

// Snapshot is the complete immutable state pushed from Session Manager to the UI.
type Snapshot struct {
	Config             config.Config
	Platform           string
	Peers              []discovery.Peer
	DiscoveryError     string
	ControlListenError string
	ControlPort        int
	AudioPort          int
	Diagnostics        audio.Diagnostics
	AutoAcceptLAN      bool
	Inbound            *SessionSnapshot
	Outbound           *SessionSnapshot
	PendingAuth        *PendingAuth
	LastResult         *ResultEvent
}

// FormatDuration renders an elapsed duration as MM:SS or H:MM:SS.
func FormatDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	secs := int(d.Seconds())
	h := secs / 3600
	m := (secs % 3600) / 60
	s := secs % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%02d:%02d", m, s)
}

// FormatRate renders bytes/sec into a concise kB/s or MB/s string.
func FormatRate(bytesPerSec float64) string {
	if bytesPerSec <= 0 {
		return "0.0 kB/s"
	}
	if bytesPerSec >= 1_000_000 {
		return fmt.Sprintf("%.2f MB/s", bytesPerSec/1_000_000)
	}
	return fmt.Sprintf("%.1f kB/s", bytesPerSec/1_000)
}

// FormatBytes renders cumulative bytes into kB, MB, or GB.
func FormatBytes(total uint64) string {
	switch {
	case total >= 1_000_000_000:
		return fmt.Sprintf("%.2f GB", float64(total)/1_000_000_000)
	case total >= 1_000_000:
		return fmt.Sprintf("%.1f MB", float64(total)/1_000_000)
	default:
		return fmt.Sprintf("%.1f kB", float64(total)/1_000)
	}
}
