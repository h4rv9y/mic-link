package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

const (
	DefaultControlPort = 5001
	DefaultAudioPort   = 5000
)

// Config holds persisted user and device settings.
type Config struct {
	DeviceID         string `json:"device_id"`
	DisplayName      string `json:"display_name"`
	InputDeviceName  string `json:"input_device_name"`
	OutputDeviceName string `json:"output_device_name"`
	ControlPort      int    `json:"control_port"`
	AudioPort        int    `json:"audio_port"`
	DiscoveryEnabled bool   `json:"discovery_enabled"`
	AutoReconnect    bool   `json:"auto_reconnect"`
	AutoGain         *bool  `json:"auto_gain,omitempty"`
	Limiter          *bool  `json:"limiter,omitempty"`
}

func boolPtr(v bool) *bool { return &v }

// AutoGainEnabled returns whether automatic gain control is enabled (defaults to true).
func (c Config) AutoGainEnabled() bool {
	if c.AutoGain == nil {
		return true
	}
	return *c.AutoGain
}

// LimiterEnabled returns whether the compressor/limiter is enabled (defaults to true).
func (c Config) LimiterEnabled() bool {
	if c.Limiter == nil {
		return true
	}
	return *c.Limiter
}

// SetAutoGain updates the AutoGain config flag.
func (c *Config) SetAutoGain(v bool) { c.AutoGain = boolPtr(v) }

// SetLimiter updates the Limiter config flag.
func (c *Config) SetLimiter(v bool) { c.Limiter = boolPtr(v) }

// Store manages reading and writing Config on disk.
type Store struct {
	path string
}

// DefaultPath returns the default configuration file path for the current OS.
func DefaultPath() (string, error) {
	if custom := strings.TrimSpace(os.Getenv("MICLINK_CONFIG")); custom != "" {
		return custom, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "MicLink", "config.json"), nil
}

// NewStore creates a Store backed by path. If path is empty, DefaultPath is used.
func NewStore(path string) (*Store, error) {
	if path == "" {
		var err error
		path, err = DefaultPath()
		if err != nil {
			return nil, err
		}
	}
	return &Store{path: path}, nil
}

// Path returns the backing file path.
func (s *Store) Path() string {
	return s.path
}

// Default returns a freshly initialized default configuration.
func Default() Config {
	return Config{
		DeviceID:         newDeviceID(),
		DisplayName:      defaultDisplayName(),
		ControlPort:      DefaultControlPort,
		AudioPort:        DefaultAudioPort,
		DiscoveryEnabled: true,
		AutoReconnect:    true,
		AutoGain:         boolPtr(true),
		Limiter:          boolPtr(true),
	}
}

// Load reads config from disk, filling defaults and persisting if missing.
func (s *Store) Load() (Config, error) {
	cfg := Default()
	data, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			applyEnvOverrides(&cfg)
			_ = s.Save(cfg)
			return cfg, nil
		}
		applyEnvOverrides(&cfg)
		return cfg, err
	}

	if err := json.Unmarshal(data, &cfg); err != nil {
		cfg = Default()
		applyEnvOverrides(&cfg)
		return cfg, err
	}

	changed := false
	if strings.TrimSpace(cfg.DeviceID) == "" {
		cfg.DeviceID = newDeviceID()
		changed = true
	}
	if strings.TrimSpace(cfg.DisplayName) == "" {
		cfg.DisplayName = defaultDisplayName()
		changed = true
	}
	if cfg.ControlPort <= 0 || cfg.ControlPort > 65535 {
		cfg.ControlPort = DefaultControlPort
		changed = true
	}
	if cfg.AudioPort <= 0 || cfg.AudioPort > 65535 {
		cfg.AudioPort = DefaultAudioPort
		changed = true
	}
	if cfg.AutoGain == nil {
		cfg.AutoGain = boolPtr(true)
		changed = true
	}
	if cfg.Limiter == nil {
		cfg.Limiter = boolPtr(true)
		changed = true
	}
	if changed {
		_ = s.Save(cfg)
	}

	applyEnvOverrides(&cfg)
	return cfg, nil
}

// Save writes cfg atomically to disk.
func (s *Store) Save(cfg Config) error {
	if s.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func applyEnvOverrides(cfg *Config) {
	if v := strings.TrimSpace(os.Getenv("MICLINK_DEVICE_ID")); v != "" {
		cfg.DeviceID = v
	}
	if v := strings.TrimSpace(os.Getenv("MICLINK_NAME")); v != "" {
		cfg.DisplayName = v
	}
	if v := strings.TrimSpace(os.Getenv("MICLINK_CONTROL_PORT")); v != "" {
		if port, err := strconv.Atoi(v); err == nil && port > 0 && port <= 65535 {
			cfg.ControlPort = port
		}
	}
	if v := strings.TrimSpace(os.Getenv("MICLINK_AUDIO_PORT")); v != "" {
		if port, err := strconv.Atoi(v); err == nil && port > 0 && port <= 65535 {
			cfg.AudioPort = port
		}
	}
}

func defaultDisplayName() string {
	host, err := os.Hostname()
	if err != nil || strings.TrimSpace(host) == "" {
		return PlatformName() + "-Device"
	}
	host = strings.TrimSpace(host)
	host = strings.TrimSuffix(host, ".local")
	host = strings.TrimSuffix(host, ".lan")
	if host == "" {
		return PlatformName() + "-Device"
	}
	return host
}

func newDeviceID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "ml-device-fallback"
	}
	return hex.EncodeToString(b[:])
}

// PlatformName returns the human-readable OS label.
func PlatformName() string {
	switch runtime.GOOS {
	case "darwin":
		return "macOS"
	case "windows":
		return "Windows"
	default:
		return "Linux"
	}
}
