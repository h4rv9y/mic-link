package config

import (
	"path/filepath"
	"testing"
)

func TestStoreLoadSaveRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "MicLink", "config.json")
	store, err := NewStore(path)
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}

	cfg, err := store.Load()
	if err != nil {
		t.Fatalf("initial Load failed: %v", err)
	}
	if cfg.DeviceID == "" {
		t.Fatalf("expected non-empty generated DeviceID")
	}
	if cfg.ControlPort != DefaultControlPort || cfg.AudioPort != DefaultAudioPort {
		t.Fatalf("unexpected default ports: %d / %d", cfg.ControlPort, cfg.AudioPort)
	}

	cfg.DisplayName = "Studio-Mac"
	cfg.InputDeviceName = "USB Mic"
	cfg.AutoReconnect = false
	cfg.DiscoveryEnabled = false
	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	reloaded, err := store.Load()
	if err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	if reloaded.DeviceID != cfg.DeviceID ||
		reloaded.DisplayName != "Studio-Mac" ||
		reloaded.InputDeviceName != "USB Mic" ||
		reloaded.AutoReconnect != false ||
		reloaded.DiscoveryEnabled != false {
		t.Fatalf("reloaded config mismatch: got %+v want %+v", reloaded, cfg)
	}
}
