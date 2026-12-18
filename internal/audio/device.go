package audio

import (
	"io"
	"runtime"
	"strings"
)

// DeviceKind distinguishes capture (microphone) vs playback (speaker/virtual output).
type DeviceKind string

const (
	DeviceKindCapture  DeviceKind = "capture"
	DeviceKindPlayback DeviceKind = "playback"
)

// DeviceInfo describes an OS audio endpoint.
type DeviceInfo struct {
	ID        string
	Name      string
	Kind      DeviceKind
	IsDefault bool
	IsVirtual bool
}

// VirtualDriverStatus classifies virtual loopback driver readiness.
type VirtualDriverStatus string

const (
	DriverReady              VirtualDriverStatus = "ready"
	DriverNotInstalled       VirtualDriverStatus = "not_installed"
	DriverPartialLoopback    VirtualDriverStatus = "partial_loopback"
	DriverSampleRateMismatch VirtualDriverStatus = "sample_rate_mismatch"
	DriverOpenFailed         VirtualDriverStatus = "open_failed"
	DriverPermissionError    VirtualDriverStatus = "permission_error"
)

// Diagnostics captures the result of checking microphones, virtual drivers, and OS permissions.
type Diagnostics struct {
	PhysicalMics        []DeviceInfo
	AllCaptureDevices   []DeviceInfo
	PlaybackDevices     []DeviceInfo
	VirtualOutputs      []DeviceInfo
	VirtualDriverStatus VirtualDriverStatus
	VirtualDriverName   string
	VirtualInputName    string
	VirtualDriverDetail string
	VirtualInstallURL   string
	PermissionState     PermissionState
	PermissionDetail    string
	AudioInitError      string
}

// MicReady reports whether at least one physical microphone is available.
func (d Diagnostics) MicReady() bool {
	return len(d.PhysicalMics) > 0 || len(d.AllCaptureDevices) > 0
}

// VirtualReady reports whether the virtual microphone driver is ready for 48 kHz output.
func (d Diagnostics) VirtualReady() bool {
	return d.VirtualDriverStatus == DriverReady
}

// CaptureStream is an active microphone capture stream.
type CaptureStream interface {
	io.Closer
	DeviceName() string
}

// PlaybackStream is an active audio output stream.
type PlaybackStream interface {
	io.Closer
	DeviceName() string
	DeviceDetail() string
}

// Engine abstracts OS audio device enumeration, diagnostics, capture, and playback.
type Engine interface {
	Diagnose() Diagnostics
	ListCaptureDevices() ([]DeviceInfo, error)
	ListPlaybackDevices() ([]DeviceInfo, error)
	StartCapture(deviceName string, route *AudioRoute, meter *LevelMeter, onFrame func(pcm16 []byte)) (CaptureStream, error)
	StartPlayback(receiveMode string, preferredDeviceName string, jitter *JitterBuffer, route *AudioRoute, meter *LevelMeter) (PlaybackStream, error)
	Close() error
}

// DefaultVirtualDriverName returns the expected platform virtual driver display name.
func DefaultVirtualDriverName() string {
	switch runtime.GOOS {
	case "darwin":
		return "BlackHole 2ch"
	case "windows":
		return "VB-CABLE"
	default:
		return "Virtual Audio"
	}
}

// DefaultVirtualInputName returns the expected platform virtual microphone input name
// that third-party apps (Typeless, Zoom, etc.) should select.
func DefaultVirtualInputName() string {
	switch runtime.GOOS {
	case "darwin":
		return "BlackHole 2ch"
	case "windows":
		return "CABLE Output"
	default:
		return "Virtual Input"
	}
}

// VirtualDriverInstallURL returns the official download page for the current platform's virtual driver.
func VirtualDriverInstallURL() string {
	switch runtime.GOOS {
	case "darwin":
		return "https://github.com/ExistentialAudio/BlackHole"
	case "windows":
		return "https://vb-audio.com/Cable/"
	default:
		return "https://github.com/ExistentialAudio/BlackHole"
	}
}

// IsVirtualPlaybackName checks whether a playback device name matches the platform virtual driver.
func IsVirtualPlaybackName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	switch runtime.GOOS {
	case "darwin":
		return strings.Contains(lower, "blackhole")
	case "windows":
		return strings.Contains(lower, "cable input") || strings.Contains(lower, "vb-audio virtual cable")
	default:
		return strings.Contains(lower, "blackhole") || strings.Contains(lower, "virtual") || strings.Contains(lower, "cable input")
	}
}

// IsVirtualCaptureName checks whether a capture device name matches the platform virtual driver.
func IsVirtualCaptureName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	switch runtime.GOOS {
	case "darwin":
		return strings.Contains(lower, "blackhole")
	case "windows":
		return strings.Contains(lower, "cable output") || strings.Contains(lower, "vb-audio virtual cable")
	default:
		return strings.Contains(lower, "blackhole") || strings.Contains(lower, "virtual") || strings.Contains(lower, "cable output")
	}
}

// IsAnyVirtualAudioName checks whether a device name looks like a known virtual loopback driver.
func IsAnyVirtualAudioName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	return strings.Contains(lower, "blackhole") ||
		strings.Contains(lower, "vb-audio") ||
		strings.Contains(lower, "cable input") ||
		strings.Contains(lower, "cable output")
}
