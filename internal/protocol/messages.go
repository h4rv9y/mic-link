package protocol

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"time"
)

// AppVersion reports the running application version in mDNS and control messages.
// Packaged builds override this at startup from MyGo bundle metadata.
var AppVersion = "1.0.0"

const (
	ProtocolVersion = 1

	DefaultControlPort = 5001
	DefaultAudioPort   = 5000

	SampleRate      = 48000
	Channels        = 1
	BitsPerSample   = 16
	FrameDurationMs = 10
	FrameSamples    = SampleRate * FrameDurationMs / 1000 // 480
	FrameBytesPCM16 = FrameSamples * Channels * (BitsPerSample / 8)

	AuthorizationTimeout = 30 * time.Second
	PingInterval         = 2 * time.Second
	ControlReadTimeout   = 7 * time.Second
	AudioStallTimeout    = 3 * time.Second
)

// Control message types.
const (
	TypeProbeRequest   = "ProbeRequest"
	TypeProbeResponse  = "ProbeResponse"
	TypeConnectRequest = "ConnectRequest"
	TypeConnectAccept  = "ConnectAccept"
	TypeConnectReject  = "ConnectReject"
	TypeConnectBusy    = "ConnectBusy"
	TypeStart          = "Start"
	TypeStop           = "Stop"
	TypePing           = "Ping"
	TypePong           = "Pong"
	TypeError          = "Error"
)

// AudioSourceRole defines which side captures its microphone.
const (
	// RoleResponderSends: requester wants to use responder's microphone.
	RoleResponderSends = "responder_sends"
	// RoleRequesterSends: requester wants to share its microphone to responder.
	RoleRequesterSends = "requester_sends"
)

// ReceiveMode defines how the receiving device plays the remote microphone.
const (
	ReceiveModeVirtual  = "virtual"
	ReceiveModeSpeakers = "speakers"
)

// AudioFormat describes the negotiated PCM audio format.
type AudioFormat struct {
	SampleRate      int `json:"sample_rate"`
	Channels        int `json:"channels"`
	BitsPerSample   int `json:"bits_per_sample"`
	FrameDurationMs int `json:"frame_duration_ms"`
}

// DefaultAudioFormat returns the standard MicLink PCM format (48kHz / 16-bit / mono / 10ms).
func DefaultAudioFormat() AudioFormat {
	return AudioFormat{
		SampleRate:      SampleRate,
		Channels:        Channels,
		BitsPerSample:   BitsPerSample,
		FrameDurationMs: FrameDurationMs,
	}
}

// ControlMessage is the JSON envelope exchanged over TCP control connections.
type ControlMessage struct {
	Type            string `json:"type"`
	ProtocolVersion int    `json:"protocol_version"`
	AppVersion      string `json:"app_version,omitempty"`

	RequestID    string `json:"request_id,omitempty"`
	SessionID    uint64 `json:"session_id,omitempty"`
	SessionToken string `json:"session_token,omitempty"`

	DeviceID          string   `json:"device_id,omitempty"`
	DeviceName        string   `json:"device_name,omitempty"`
	Platform          string   `json:"platform,omitempty"`
	ControlPort       int      `json:"control_port,omitempty"`
	AudioPort         int      `json:"audio_port,omitempty"`
	VirtualReady      bool     `json:"virtual_ready,omitempty"`
	VirtualDriverName string   `json:"virtual_driver_name,omitempty"`
	Capabilities      []string `json:"capabilities,omitempty"`

	// Session negotiation fields.
	AudioSourceRole string       `json:"audio_source_role,omitempty"`
	ReceiveMode     string       `json:"receive_mode,omitempty"`
	SourceDevice    string       `json:"source_device,omitempty"`
	OutputDevice    string       `json:"output_device,omitempty"`
	OutputDetail    string       `json:"output_detail,omitempty"`
	AudioFormat     *AudioFormat `json:"audio_format,omitempty"`
	UDPPort         int          `json:"udp_port,omitempty"`
	AutoReconnect   bool         `json:"auto_reconnect,omitempty"`
	Resume          bool         `json:"resume,omitempty"`

	// Heartbeat & error fields.
	SentAtUnixNano int64  `json:"sent_at_unix_nano,omitempty"`
	Reason         string `json:"reason,omitempty"`
	ErrorCode      string `json:"error_code,omitempty"`
	ErrorMessage   string `json:"error_message,omitempty"`
}

// NewRequestID creates a readable short request identifier such as "ML-4821".
func NewRequestID() string {
	var b [2]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("ML-%04d", time.Now().UnixNano()%10000)
	}
	v := binary.BigEndian.Uint16(b[:]) % 10000
	return fmt.Sprintf("ML-%04d", v)
}

// NewSessionID creates a random non-zero 64-bit session ID.
func NewSessionID() uint64 {
	var b [8]byte
	for {
		if _, err := rand.Read(b[:]); err != nil {
			id := uint64(time.Now().UnixNano())
			if id != 0 {
				return id
			}
			return 1
		}
		id := binary.BigEndian.Uint64(b[:])
		if id != 0 {
			return id
		}
	}
}

// NewSessionToken creates a 128-bit random hex token for session resumption.
func NewSessionToken() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
