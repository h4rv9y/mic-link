package app

import (
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/h4rv9y/mic-link/internal/audio"
	"github.com/h4rv9y/mic-link/internal/config"
	"github.com/h4rv9y/mic-link/internal/discovery"
	"github.com/h4rv9y/mic-link/internal/protocol"
	"github.com/h4rv9y/mic-link/internal/session"
)

type stubCaptureStream struct{ name string }

func (s *stubCaptureStream) Close() error       { return nil }
func (s *stubCaptureStream) DeviceName() string { return s.name }

type stubPlaybackStream struct{ name, detail string }

func (s *stubPlaybackStream) Close() error         { return nil }
func (s *stubPlaybackStream) DeviceName() string   { return s.name }
func (s *stubPlaybackStream) DeviceDetail() string { return s.detail }

type stubAudioEngine struct{}

func (e *stubAudioEngine) Diagnose() audio.Diagnostics {
	return audio.Diagnostics{
		PhysicalMics:        []audio.DeviceInfo{{ID: "mic-1", Name: "Test Mic", Kind: audio.DeviceKindCapture, IsDefault: true}},
		AllCaptureDevices:   []audio.DeviceInfo{{ID: "mic-1", Name: "Test Mic", Kind: audio.DeviceKindCapture, IsDefault: true}},
		PlaybackDevices:     []audio.DeviceInfo{{ID: "spk-1", Name: "Test Speakers", Kind: audio.DeviceKindPlayback, IsDefault: true}},
		VirtualOutputs:      []audio.DeviceInfo{{ID: "virt-1", Name: "BlackHole 2ch", Kind: audio.DeviceKindPlayback, IsVirtual: true}},
		VirtualDriverStatus: audio.DriverReady,
		VirtualDriverName:   "BlackHole 2ch",
		VirtualInputName:    "BlackHole 2ch",
		VirtualDriverDetail: "BlackHole 2ch 输出可用 · 48 kHz",
		PermissionState:     audio.PermissionGranted,
		PermissionDetail:    "已授权",
	}
}

func (e *stubAudioEngine) ListCaptureDevices() ([]audio.DeviceInfo, error) {
	return e.Diagnose().PhysicalMics, nil
}

func (e *stubAudioEngine) ListPlaybackDevices() ([]audio.DeviceInfo, error) {
	return e.Diagnose().PlaybackDevices, nil
}

func (e *stubAudioEngine) StartCapture(deviceName string, _ *audio.AudioRoute, _ *audio.LevelMeter, _ func([]byte)) (audio.CaptureStream, error) {
	if deviceName == "" {
		deviceName = "Test Mic"
	}
	return &stubCaptureStream{name: deviceName}, nil
}

func (e *stubAudioEngine) StartPlayback(_ string, _ string, _ *audio.JitterBuffer, _ *audio.AudioRoute, _ *audio.LevelMeter) (audio.PlaybackStream, error) {
	return &stubPlaybackStream{name: "Test Speakers", detail: "本机扬声器试听 · 48 kHz"}, nil
}

func (e *stubAudioEngine) Close() error { return nil }

func newTestAppAndPeer(t *testing.T) (*App, *session.Manager, func()) {
	t.Helper()

	dir := t.TempDir()
	storeA, err := config.NewStore(filepath.Join(dir, "a.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfgA := config.Default()
	cfgA.DisplayName = "Receiver"
	cfgA.ControlPort = 35100
	cfgA.AudioPort = 35101
	cfgA.DiscoveryEnabled = false
	if err := storeA.Save(cfgA); err != nil {
		t.Fatal(err)
	}

	storeB, err := config.NewStore(filepath.Join(dir, "b.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfgB := config.Default()
	cfgB.DisplayName = "Sender"
	cfgB.ControlPort = 35102
	cfgB.AudioPort = 35103
	cfgB.DiscoveryEnabled = false
	if err := storeB.Save(cfgB); err != nil {
		t.Fatal(err)
	}

	mgrB, err := session.NewManager(session.Options{
		Store:            storeB,
		Engine:           &stubAudioEngine{},
		DisableDiscovery: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	a := &App{
		Platform:             config.PlatformName(),
		Page:                 ui.NewSignal("home"),
		PreviousPage:         ui.NewSignal("home"),
		ActiveDirection:      ui.NewSignal(session.DirectionInbound),
		Devices:              ui.NewSignalFunc([]Device{}, func(x, y []Device) bool { return len(x) == len(y) }),
		DiscoveryError:       ui.NewSignal(""),
		ControlListenError:   ui.NewSignal(""),
		ControlPort:          ui.NewSignal(config.DefaultControlPort),
		AudioPort:            ui.NewSignal(config.DefaultAudioPort),
		Diagnostics:          ui.NewSignalFunc(audio.Diagnostics{}, diagnosticsEqual),
		InputOptions:         ui.NewSignalFunc([]string{}, func(x, y []string) bool { return len(x) == len(y) }),
		Target:               ui.NewSignal[*Device](nil),
		InboundSession:       ui.NewSignalFunc[*Session](nil, sessionStructEqual),
		OutboundSession:      ui.NewSignalFunc[*Session](nil, sessionStructEqual),
		PendingAuth:          ui.NewSignalFunc[*session.PendingAuth](nil, pendingAuthStructEqual),
		LastResult:           ui.NewSignalFunc[*session.ResultEvent](nil, resultEqual),
		LiveDuration:         ui.NewSignal("00:00"),
		LiveRTT:              ui.NewSignal("--"),
		LivePacketLoss:       ui.NewSignal("0.0%"),
		LiveBufferDepth:      ui.NewSignal("缓冲 0 ms"),
		LiveRate:             ui.NewSignal("0.0 kB/s"),
		LiveTotal:            ui.NewSignal("累计 0.0 kB"),
		LiveLevels:           ui.NewSignal([audio.MeterBarCount]float32{}),
		LivePendingCountdown: ui.NewSignal("剩余 00:30"),
		LiveAuthCountdown:    ui.NewSignal("00:30"),
		Direction:            ui.NewSignal(session.DirectionInbound),
		ReceiveMode:          ui.NewSignal("speakers"),
		ManualOpen:           ui.NewSignal(false),
		Authorization:        ui.NewSignal(false),
		Refreshing:           ui.NewSignal(false),
		DriverCheck:          ui.NewSignal("idle"),
		DisplayName:          ui.NewSignal("Receiver"),
		InputDevice:          ui.NewSignal("Test Mic"),
		AutoReconnect:        ui.NewSignal(true),
		AutoAcceptLAN:        ui.NewSignal(false),
		DiscoveryEnabled:     ui.NewSignal(false),
		Gain:                 ui.NewSignal(0.0),
		Muted:                ui.NewSignal(false),
	}

	mgrA, err := session.NewManager(session.Options{
		Store:            storeA,
		Engine:           &stubAudioEngine{},
		DisableDiscovery: true,
	})
	if err != nil {
		_ = mgrB.Close()
		t.Fatal(err)
	}
	a.Manager = mgrA
	a.applySnapshot(mgrA.Snapshot())

	cleanup := func() {
		_ = mgrA.Close()
		_ = mgrB.Close()
	}
	return a, mgrB, cleanup
}

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("condition not met before timeout")
}

func TestVolumeChangePersistsAcrossNavigationAndDirectionFallback(t *testing.T) {
	a, mgrB, cleanup := newTestAppAndPeer(t)
	defer cleanup()

	snapB := mgrB.Snapshot()
	peerB := discovery.Peer{
		ID:          snapB.Config.DeviceID,
		Name:        snapB.Config.DisplayName,
		IP:          "127.0.0.1",
		ControlPort: snapB.ControlPort,
		AudioPort:   snapB.AudioPort,
		Platform:    "macOS",
		Online:      true,
	}

	// Start an inbound session on Receiver (mgrA) from Sender (mgrB).
	if err := a.Manager.StartSession(peerB, session.DirectionInbound, protocol.ReceiveModeSpeakers); err != nil {
		t.Fatalf("StartSession inbound: %v", err)
	}
	waitUntil(t, 3*time.Second, func() bool {
		return mgrB.Snapshot().PendingAuth != nil
	})
	mgrB.RespondToAuthorization(mgrB.Snapshot().PendingAuth.RequestID, true)
	waitUntil(t, 3*time.Second, func() bool {
		s := a.Manager.Snapshot().Inbound
		return s != nil && s.State == session.StateConnected
	})

	tt := ui.NewTester(a.View, 480, 740)
	defer tt.Close()

	a.applySnapshot(a.Manager.Snapshot())
	tt.Frame()

	// 1. Adjust volume slider via pointer drag and verify Manager route updates immediately.
	sliderRect, ok := tt.Find("增益，0 dB 为原始音量")
	if !ok {
		t.Fatal("expected gain slider on connected inbound page")
	}
	from := ui.Point{X: sliderRect.X + sliderRect.W*0.5, Y: sliderRect.Y + sliderRect.H*0.5}
	to := ui.Point{X: sliderRect.X + sliderRect.W*0.8, Y: sliderRect.Y + sliderRect.H*0.5}
	tt.Drag(from, to)
	tt.Frame()

	gotGainUI := a.Gain.Peek()
	gotGainMgr := a.Manager.Snapshot().Inbound.GainDB
	if gotGainUI <= 1.0 {
		t.Fatalf("expected positive gain after dragging right, got UI=%.2f", gotGainUI)
	}
	if math.Abs(gotGainMgr-gotGainUI) > 1e-6 {
		t.Fatalf("manager gain mismatch: UI=%.4f, Manager=%.4f", gotGainUI, gotGainMgr)
	}

	// 2. Navigate back to Home ("设备列表") and return via FocusSession("in").
	// Previously, stale a.InboundSession.Peek() + broken syncingControls reset gain back to 0 dB.
	if err := tt.Click("设备列表"); err != nil {
		t.Fatalf("click 设备列表: %v", err)
	}
	tt.Frame()
	if err := tt.Click("正在使用 · Sender"); err != nil {
		t.Fatalf("click active session chip: %v", err)
	}
	tt.Frame()

	if math.Abs(a.Gain.Peek()-gotGainUI) > 1e-6 {
		t.Fatalf("UI gain reset after returning from home: got %.4f, want %.4f", a.Gain.Peek(), gotGainUI)
	}
	if math.Abs(a.Manager.Snapshot().Inbound.GainDB-gotGainUI) > 1e-6 {
		t.Fatalf("Manager gain reset after returning from home: got %.4f, want %.4f", a.Manager.Snapshot().Inbound.GainDB, gotGainUI)
	}

	// 3. Toggle mute and verify it persists across home -> FocusSession round-trip.
	if err := tt.Click("静音"); err != nil {
		t.Fatalf("click 静音: %v", err)
	}
	tt.Frame()
	if !a.Muted.Peek() || !a.Manager.Snapshot().Inbound.Muted {
		t.Fatalf("expected muted=true on UI and Manager, got UI=%v Manager=%v", a.Muted.Peek(), a.Manager.Snapshot().Inbound.Muted)
	}
	if err := tt.Click("设备列表"); err != nil {
		t.Fatalf("click 设备列表 (2): %v", err)
	}
	tt.Frame()
	if err := tt.Click("正在使用 · Sender"); err != nil {
		t.Fatalf("click active session chip (2): %v", err)
	}
	tt.Frame()
	if !a.Muted.Peek() || !a.Manager.Snapshot().Inbound.Muted {
		t.Fatalf("mute state lost after FocusSession: UI=%v Manager=%v", a.Muted.Peek(), a.Manager.Snapshot().Inbound.Muted)
	}

	// Unmute and simulate ActiveDirection lagging as "out" while Inbound is displayed via fallback.
	if err := tt.Click("静音"); err != nil {
		t.Fatalf("click unmute: %v", err)
	}
	tt.Frame()
	a.ActiveDirection.Set(session.DirectionOutbound)
	tt.Frame()

	// Dragging the visible inbound slider must STILL update Manager even if ActiveDirection was "out".
	sliderRect, ok = tt.Find("增益，0 dB 为原始音量")
	if !ok {
		t.Fatal("expected gain slider when FocusedSession falls back to inbound")
	}
	tt.ClickAt(ui.Point{X: sliderRect.X + sliderRect.W*0.25, Y: sliderRect.Y + sliderRect.H*0.5})
	tt.Frame()

	newGainUI := a.Gain.Peek()
	newGainMgr := a.Manager.Snapshot().Inbound.GainDB
	if newGainUI >= -1.0 {
		t.Fatalf("expected negative gain after clicking left side of slider, got %.2f", newGainUI)
	}
	if math.Abs(newGainMgr-newGainUI) > 1e-6 {
		t.Fatalf("volume change dropped when ActiveDirection was out: UI=%.4f Manager=%.4f", newGainUI, newGainMgr)
	}

	// 4. Start an outbound session simultaneously, switch tabs out -> in, and verify gain persists.
	if err := a.Manager.StartSession(peerB, session.DirectionOutbound, protocol.ReceiveModeSpeakers); err != nil {
		t.Fatalf("StartSession outbound: %v", err)
	}
	waitUntil(t, 3*time.Second, func() bool {
		return mgrB.Snapshot().PendingAuth != nil
	})
	mgrB.RespondToAuthorization(mgrB.Snapshot().PendingAuth.RequestID, true)
	waitUntil(t, 3*time.Second, func() bool {
		s := a.Manager.Snapshot().Outbound
		return s != nil && s.State == session.StateConnected
	})

	a.applySnapshot(a.Manager.Snapshot())
	tt.Frame()

	// New outbound session took focus; switch back to inbound tab.
	if err := tt.Click("正在使用（Sender）"); err != nil {
		t.Fatalf("click inbound switch tab: %v", err)
	}
	tt.Frame()

	if math.Abs(a.Gain.Peek()-newGainUI) > 1e-6 {
		t.Fatalf("UI gain lost after bidirectional tab switch: got %.4f, want %.4f", a.Gain.Peek(), newGainUI)
	}
	if math.Abs(a.Manager.Snapshot().Inbound.GainDB-newGainUI) > 1e-6 {
		t.Fatalf("Manager gain lost after bidirectional tab switch: got %.4f, want %.4f", a.Manager.Snapshot().Inbound.GainDB, newGainUI)
	}

	// 5. Switch to outbound tab, open Settings, stop outbound while in Settings, return from Settings.
	if err := tt.Click("正在共享（Sender）"); err != nil {
		t.Fatalf("click outbound switch tab: %v", err)
	}
	tt.Frame()
	a.OpenSettings()
	tt.Frame()
	a.Manager.StopSession(session.DirectionOutbound)
	waitUntil(t, 3*time.Second, func() bool {
		return a.Manager.Snapshot().Outbound == nil
	})
	a.applySnapshot(a.Manager.Snapshot())
	tt.Frame()
	a.CloseSettings()
	tt.Frame()

	if a.ActiveDirection.Peek() != session.DirectionInbound {
		t.Fatalf("expected ActiveDirection reconciled to inbound after outbound ended in settings, got %q", a.ActiveDirection.Peek())
	}
	if math.Abs(a.Gain.Peek()-newGainUI) > 1e-6 {
		t.Fatalf("UI gain drifted after settings round-trip: got %.4f, want %.4f", a.Gain.Peek(), newGainUI)
	}

	// Dragging again after settings round-trip must still update Manager.
	sliderRect, ok = tt.Find("增益，0 dB 为原始音量")
	if !ok {
		t.Fatal("expected gain slider after returning from settings")
	}
	tt.ClickAt(ui.Point{X: sliderRect.X + sliderRect.W*0.75, Y: sliderRect.Y + sliderRect.H*0.5})
	tt.Frame()
	finalUI := a.Gain.Peek()
	finalMgr := a.Manager.Snapshot().Inbound.GainDB
	if finalUI <= 0 || math.Abs(finalMgr-finalUI) > 1e-6 {
		t.Fatalf("expected positive gain synced after settings round-trip: UI=%.4f Manager=%.4f", finalUI, finalMgr)
	}
}

func TestFormatGain(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{0, "0 dB"},
		{-0.3, "0 dB"},
		{0.3, "0 dB"},
		{6.2, "+6 dB"},
		{-12.4, "-12 dB"},
	}
	for _, tc := range cases {
		if got := formatGain(tc.in); got != tc.want {
			t.Errorf("formatGain(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
