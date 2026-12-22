package session

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/h4rv9y/mic-link/internal/audio"
	"github.com/h4rv9y/mic-link/internal/config"
	"github.com/h4rv9y/mic-link/internal/discovery"
	"github.com/h4rv9y/mic-link/internal/protocol"
)

type fakeAudioEngine struct {
	mu                sync.Mutex
	virtualReady      bool
	failPlaybackErr   error
	captureStarts     atomic.Int32
	playbackStarts    atomic.Int32
	playedNonZeroCnt  atomic.Int64
	lastPlaybackAudio atomic.Int64
}

func newFakeAudioEngine(virtualReady bool) *fakeAudioEngine {
	return &fakeAudioEngine{virtualReady: virtualReady}
}

func (f *fakeAudioEngine) Diagnose() audio.Diagnostics {
	st := audio.DriverReady
	detail := "Virtual 2ch 输出可用 · 48 kHz"
	if !f.virtualReady {
		st = audio.DriverNotInstalled
		detail = "未检测到虚拟声卡"
	}
	return audio.Diagnostics{
		PhysicalMics:        []audio.DeviceInfo{{ID: "mic-1", Name: "Test Mic", Kind: audio.DeviceKindCapture, IsDefault: true}},
		AllCaptureDevices:   []audio.DeviceInfo{{ID: "mic-1", Name: "Test Mic", Kind: audio.DeviceKindCapture, IsDefault: true}},
		PlaybackDevices:     []audio.DeviceInfo{{ID: "spk-1", Name: "Test Speakers", Kind: audio.DeviceKindPlayback, IsDefault: true}},
		VirtualDriverStatus: st,
		VirtualDriverName:   "BlackHole 2ch",
		VirtualInputName:    "BlackHole 2ch",
		VirtualDriverDetail: detail,
		VirtualInstallURL:   audio.VirtualDriverInstallURL(),
		PermissionState:     audio.PermissionGranted,
		PermissionDetail:    "麦克风权限已允许",
	}
}

func (f *fakeAudioEngine) ListCaptureDevices() ([]audio.DeviceInfo, error) {
	return f.Diagnose().PhysicalMics, nil
}

func (f *fakeAudioEngine) ListPlaybackDevices() ([]audio.DeviceInfo, error) {
	return f.Diagnose().PlaybackDevices, nil
}

type fakeCaptureStream struct {
	name   string
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func (s *fakeCaptureStream) DeviceName() string { return s.name }
func (s *fakeCaptureStream) Close() error {
	s.cancel()
	s.wg.Wait()
	return nil
}

func (f *fakeAudioEngine) StartCapture(deviceName string, route *audio.AudioRoute, meter *audio.LevelMeter, onFrame func(pcm16 []byte)) (audio.CaptureStream, error) {
	f.captureStarts.Add(1)
	if deviceName == "" {
		deviceName = "Test Mic"
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &fakeCaptureStream{name: deviceName, cancel: cancel}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		var samples [audio.FrameSamples]float32
		pcm := make([]byte, audio.FrameBytesPCM16)
		phase := 0.0
		step := 2 * math.Pi * 440.0 / float64(audio.SampleRate)
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				for i := range samples {
					samples[i] = float32(0.4 * math.Sin(phase))
					phase += step
				}
				if route != nil {
					route.Process(samples[:])
				}
				if meter != nil {
					meter.Push(samples[:])
				}
				audio.Float32ToPCM16LE(pcm, samples[:])
				if onFrame != nil {
					onFrame(pcm)
				}
			}
		}
	}()
	return s, nil
}

type fakePlaybackStream struct {
	name   string
	detail string
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func (s *fakePlaybackStream) DeviceName() string   { return s.name }
func (s *fakePlaybackStream) DeviceDetail() string { return s.detail }
func (s *fakePlaybackStream) Close() error {
	s.cancel()
	s.wg.Wait()
	return nil
}

func (f *fakeAudioEngine) StartPlayback(receiveMode string, preferredDeviceName string, jitter *audio.JitterBuffer, route *audio.AudioRoute, meter *audio.LevelMeter) (audio.PlaybackStream, error) {
	f.mu.Lock()
	failErr := f.failPlaybackErr
	f.mu.Unlock()
	if failErr != nil {
		return nil, failErr
	}
	f.playbackStarts.Add(1)

	name := "BlackHole 2ch"
	detail := "BlackHole 2ch · 48 kHz"
	if receiveMode == protocol.ReceiveModeSpeakers {
		name = "Test Speakers"
		detail = "本机扬声器试听 · 48 kHz"
	}

	ctx, cancel := context.WithCancel(context.Background())
	s := &fakePlaybackStream{name: name, detail: detail, cancel: cancel}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		adapter := audio.NewPlaybackAdapter(jitter)
		buf := make([]float32, audio.FrameSamples)
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				got := adapter.Read(buf)
				if route != nil {
					route.Process(buf)
				}
				if got {
					for _, v := range buf {
						if v > 0.05 || v < -0.05 {
							f.playedNonZeroCnt.Add(1)
							f.lastPlaybackAudio.Store(time.Now().UnixNano())
							break
						}
					}
					if meter != nil {
						meter.Push(buf)
					}
				}
			}
		}
	}()
	return s, nil
}

func (f *fakeAudioEngine) Close() error { return nil }

func newTestPeer(t *testing.T, name string, eng *fakeAudioEngine) *Manager {
	t.Helper()
	store, err := config.NewStore(filepath.Join(t.TempDir(), name+".json"))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	cfg := config.Default()
	cfg.DisplayName = name
	cfg.ControlPort = 0 // ephemeral TCP port
	cfg.AudioPort = 0   // ephemeral UDP port
	cfg.DiscoveryEnabled = false
	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	// Reload via store with ephemeral port 0 preserved directly by setting after load:
	// Note: store.Load replaces 0 with default 5001, so pick high distinct test ports via listener!
	return newTestPeerWithPorts(t, name, eng, store)
}

var nextTestPort atomic.Int32

func init() {
	nextTestPort.Store(34100)
}

func newTestPeerWithPorts(t *testing.T, name string, eng *fakeAudioEngine, store *config.Store) *Manager {
	t.Helper()
	ctrlPort := int(nextTestPort.Add(2))
	audioPort := ctrlPort + 1
	cfg := config.Default()
	cfg.DisplayName = name
	cfg.ControlPort = ctrlPort
	cfg.AudioPort = audioPort
	cfg.DiscoveryEnabled = false
	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}

	mgr, err := NewManager(Options{
		Store:            store,
		Engine:           eng,
		DisableDiscovery: true,
	})
	if err != nil {
		t.Fatalf("NewManager(%s): %v", name, err)
	}
	if snap := mgr.Snapshot(); snap.ControlListenError != "" {
		t.Fatalf("ControlListenError for %s: %s", name, snap.ControlListenError)
	}
	t.Cleanup(func() {
		_ = mgr.Close()
	})
	return mgr
}

func waitUntil(t *testing.T, timeout time.Duration, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for: %s", desc)
}

func TestEndToEndProbeAndBidirectionalAudio(t *testing.T) {
	engA := newFakeAudioEngine(true)
	engB := newFakeAudioEngine(true)
	mgrA := newTestPeer(t, "Alice-PC", engA)
	mgrB := newTestPeer(t, "Bob-Mac", engB)

	// 1. Manual IP probe from A -> B
	portB := mgrB.Snapshot().ControlPort
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	peerB, err := mgrA.ProbeManualIP(ctx, "127.0.0.1:"+itoa(portB))
	if err != nil {
		t.Fatalf("ProbeManualIP failed: %v", err)
	}
	if peerB.Name != "Bob-Mac" || !peerB.VirtualReady {
		t.Fatalf("unexpected probed peer: %+v", peerB)
	}

	// 2. Session 1: A requests to use B's microphone (A=Inbound, B=Outbound)
	if err := mgrA.StartSession(peerB, DirectionInbound, protocol.ReceiveModeVirtual); err != nil {
		t.Fatalf("StartSession(in) failed: %v", err)
	}

	waitUntil(t, 3*time.Second, "Bob receives PendingAuth", func() bool {
		return mgrB.Snapshot().PendingAuth != nil
	})
	authB := mgrB.Snapshot().PendingAuth
	if authB.Direction != DirectionOutbound || authB.Peer.Name != "Alice-PC" {
		t.Fatalf("unexpected auth on Bob: %+v", authB)
	}
	mgrB.RespondToAuthorization(authB.RequestID, true)

	waitUntil(t, 3*time.Second, "Both sides connected for session 1", func() bool {
		sA := mgrA.Snapshot().Inbound
		sB := mgrB.Snapshot().Outbound
		return sA != nil && sA.State == StateConnected && sB != nil && sB.State == StateConnected
	})

	// Wait for real UDP PCM16 audio frames to flow B -> A and play through A's jitter buffer!
	waitUntil(t, 3*time.Second, "Alice plays real remote audio from Bob", func() bool {
		return engA.playedNonZeroCnt.Load() >= 10
	})

	snapA := mgrA.Snapshot()
	if snapA.Inbound.RTTMs < 0 {
		waitUntil(t, 3*time.Second, "RTT measured", func() bool {
			s := mgrA.Snapshot().Inbound
			return s != nil && s.RTTMs >= 0
		})
	}

	// 3. Session 2 simultaneously: A also shares A's microphone to B (A=Outbound, B=Inbound)
	if err := mgrA.StartSession(peerB, DirectionOutbound, protocol.ReceiveModeSpeakers); err != nil {
		t.Fatalf("StartSession(out) concurrent failed: %v", err)
	}
	waitUntil(t, 3*time.Second, "Bob receives second PendingAuth for inbound", func() bool {
		return mgrB.Snapshot().PendingAuth != nil
	})
	authB2 := mgrB.Snapshot().PendingAuth
	if authB2.Direction != DirectionInbound {
		t.Fatalf("expected inbound auth on Bob, got %+v", authB2)
	}
	mgrB.RespondToAuthorization(authB2.RequestID, true)

	waitUntil(t, 3*time.Second, "Concurrent bidirectional sessions connected", func() bool {
		a := mgrA.Snapshot()
		b := mgrB.Snapshot()
		return a.Inbound != nil && a.Inbound.State == StateConnected &&
			a.Outbound != nil && a.Outbound.State == StateConnected &&
			b.Inbound != nil && b.Inbound.State == StateConnected &&
			b.Outbound != nil && b.Outbound.State == StateConnected
	})

	waitUntil(t, 3*time.Second, "Bob plays real remote audio from Alice", func() bool {
		return engB.playedNonZeroCnt.Load() >= 10
	})

	// Check EchoWarning on Bob (both inbound+outbound active AND inbound is speakers)
	if !mgrB.Snapshot().Inbound.EchoWarning {
		t.Fatalf("expected EchoWarning when bidirectional + speakers mode")
	}

	// 4. Stop only outbound on A; inbound on A must remain connected!
	mgrA.StopSession(DirectionOutbound)
	waitUntil(t, 3*time.Second, "Outbound stopped on A and Inbound stopped on B", func() bool {
		return mgrA.Snapshot().Outbound == nil && mgrB.Snapshot().Inbound == nil
	})
	if mgrA.Snapshot().Inbound == nil || mgrA.Snapshot().Inbound.State != StateConnected {
		t.Fatalf("stopping outbound should not affect active inbound session")
	}

	// 5. Stop remaining session cleanly
	mgrA.StopSession(DirectionInbound)
	waitUntil(t, 3*time.Second, "All sessions stopped cleanly", func() bool {
		return mgrA.Snapshot().Inbound == nil && mgrB.Snapshot().Outbound == nil
	})
}

func TestRejectAndOutputFailureNeverStartCapture(t *testing.T) {
	engA := newFakeAudioEngine(true)
	engB := newFakeAudioEngine(true)
	mgrA := newTestPeer(t, "Sender", engA)
	mgrB := newTestPeer(t, "Receiver", engB)

	peerB, err := mgrA.ProbeManualIP(context.Background(), "127.0.0.1:"+itoa(mgrB.Snapshot().ControlPort))
	if err != nil {
		t.Fatalf("ProbeManualIP: %v", err)
	}

	// Case 1: Receiver rejects request -> Sender never starts capture!
	if err := mgrA.StartSession(peerB, DirectionOutbound, protocol.ReceiveModeVirtual); err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	waitUntil(t, 3*time.Second, "Receiver sees PendingAuth", func() bool {
		return mgrB.Snapshot().PendingAuth != nil
	})
	mgrB.RespondToAuthorization(mgrB.Snapshot().PendingAuth.RequestID, false)

	waitUntil(t, 3*time.Second, "Sender sees ResultRejected", func() bool {
		r := mgrA.Snapshot().LastResult
		return r != nil && r.Kind == ResultRejected
	})
	if engA.captureStarts.Load() != 0 {
		t.Fatalf("capture must NOT start when rejected, starts=%d", engA.captureStarts.Load())
	}

	// Case 2: Receiver accepts, but opening Receiver output fails -> Sender gets ResultError and NEVER starts capture!
	engB.mu.Lock()
	engB.failPlaybackErr = errors.New("simulated virtual device open failure")
	engB.mu.Unlock()

	mgrA.ClearResult()
	if err := mgrA.StartSession(peerB, DirectionOutbound, protocol.ReceiveModeVirtual); err != nil {
		t.Fatalf("StartSession 2: %v", err)
	}
	waitUntil(t, 3*time.Second, "Receiver sees second PendingAuth", func() bool {
		return mgrB.Snapshot().PendingAuth != nil
	})
	mgrB.RespondToAuthorization(mgrB.Snapshot().PendingAuth.RequestID, true)

	waitUntil(t, 3*time.Second, "Sender receives ResultError from receiver output failure", func() bool {
		r := mgrA.Snapshot().LastResult
		return r != nil && r.Kind == ResultError
	})
	if engA.captureStarts.Load() != 0 {
		t.Fatalf("capture must NOT start when receiver output open fails, starts=%d", engA.captureStarts.Load())
	}
}

func TestBusyAndAutoReconnectResume(t *testing.T) {
	engA := newFakeAudioEngine(true)
	engB := newFakeAudioEngine(true)
	engC := newFakeAudioEngine(true)
	mgrA := newTestPeer(t, "Peer-A", engA)
	mgrB := newTestPeer(t, "Peer-B", engB)
	mgrC := newTestPeer(t, "Peer-C", engC)

	peerBForA, _ := mgrA.ProbeManualIP(context.Background(), "127.0.0.1:"+itoa(mgrB.Snapshot().ControlPort))
	peerBForC, _ := mgrC.ProbeManualIP(context.Background(), "127.0.0.1:"+itoa(mgrB.Snapshot().ControlPort))

	// A connects to use B's mic (occupying B's outbound slot)
	if err := mgrA.StartSession(peerBForA, DirectionInbound, protocol.ReceiveModeSpeakers); err != nil {
		t.Fatalf("StartSession A->B: %v", err)
	}
	waitUntil(t, 3*time.Second, "B receives auth from A", func() bool {
		return mgrB.Snapshot().PendingAuth != nil
	})
	mgrB.RespondToAuthorization(mgrB.Snapshot().PendingAuth.RequestID, true)
	waitUntil(t, 3*time.Second, "A<->B connected", func() bool {
		return mgrA.Snapshot().Inbound != nil && mgrA.Snapshot().Inbound.State == StateConnected
	})

	// C tries to also use B's mic -> must receive ConnectBusy!
	if err := mgrC.StartSession(peerBForC, DirectionInbound, protocol.ReceiveModeSpeakers); err != nil {
		t.Fatalf("StartSession C->B: %v", err)
	}
	waitUntil(t, 3*time.Second, "C receives ResultBusy", func() bool {
		r := mgrC.Snapshot().LastResult
		return r != nil && r.Kind == ResultBusy
	})

	// Simulate unexpected TCP drop between A and B -> both enter interrupted -> auto-reconnect resumes WITHOUT re-prompting!
	mgrA.mu.Lock()
	sessA := mgrA.inbound
	mgrA.mu.Unlock()
	sessA.closeConn()

	waitUntil(t, 5*time.Second, "A enters interrupted and auto-recovers to connected", func() bool {
		// Wait briefly for reconnect cycle to restore StateConnected with a new TCP conn.
		return mgrA.Snapshot().Inbound != nil &&
			mgrA.Snapshot().Inbound.State == StateInterrupted
	})

	// Trigger immediate resume (or wait for 2s auto-reconnect) -> should recover without PendingAuth on B!
	mgrA.ResumeNow(DirectionInbound)
	waitUntil(t, 5*time.Second, "A and B auto-resume back to connected", func() bool {
		sA := mgrA.Snapshot().Inbound
		sB := mgrB.Snapshot().Outbound
		return sA != nil && sA.State == StateConnected && sB != nil && sB.State == StateConnected
	})
	if mgrB.Snapshot().PendingAuth != nil {
		t.Fatalf("resume must not re-prompt authorization dialog")
	}

	mgrA.StopSession(DirectionInbound)
}

func TestGainAndMuteInboundOnly(t *testing.T) {
	eng := newFakeAudioEngine(true)
	mgr := newTestPeer(t, "Host", eng)

	peer := discovery.Peer{ID: "peer-1", Name: "Peer", IP: "127.0.0.1", ControlPort: 19999}
	inSess := newLiveSession(peer, DirectionInbound, protocol.ReceiveModeSpeakers, "req-in", 1, "tok-in", true)
	outSess := newLiveSession(peer, DirectionOutbound, protocol.ReceiveModeVirtual, "req-out", 2, "tok-out", false)

	mgr.mu.Lock()
	mgr.inbound = inSess
	mgr.outbound = outSess
	mgr.mu.Unlock()

	mgr.SetGain(DirectionInbound, 6)
	mgr.SetMuted(DirectionInbound, true)
	mgr.SetGain(DirectionOutbound, -12)
	mgr.SetMuted(DirectionOutbound, true)

	snap := mgr.Snapshot()
	if snap.Inbound == nil || snap.Inbound.GainDB != 6 || !snap.Inbound.Muted {
		t.Fatalf("expected inbound gain=6 muted=true, got %+v", snap.Inbound)
	}
	if snap.Outbound == nil || snap.Outbound.GainDB != 0 || snap.Outbound.Muted {
		t.Fatalf("expected outbound gain=0 muted=false, got %+v", snap.Outbound)
	}
}

func TestAutoAcceptLANDefaultOffAndResetsOnRestart(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "restart.json")
	store, err := config.NewStore(storePath)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	ctrlPort := int(nextTestPort.Add(2))
	cfg := config.Default()
	cfg.DisplayName = "Restart-Host"
	cfg.ControlPort = ctrlPort
	cfg.AudioPort = ctrlPort + 1
	cfg.DiscoveryEnabled = false
	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}

	mgr1, err := NewManager(Options{
		Store:            store,
		Engine:           newFakeAudioEngine(true),
		DisableDiscovery: true,
	})
	if err != nil {
		t.Fatalf("NewManager(1): %v", err)
	}
	if mgr1.AutoAcceptLAN() || mgr1.Snapshot().AutoAcceptLAN {
		t.Fatalf("expected AutoAcceptLAN to default to false")
	}

	mgr1.SetAutoAcceptLAN(true)
	if !mgr1.AutoAcceptLAN() || !mgr1.Snapshot().AutoAcceptLAN {
		t.Fatalf("expected AutoAcceptLAN to be true after SetAutoAcceptLAN(true)")
	}
	_ = mgr1.Close()

	// Verify config.json never persists the auto-accept flag.
	raw, err := os.ReadFile(storePath)
	if err != nil {
		t.Fatalf("ReadFile(%s): %v", storePath, err)
	}
	if strings.Contains(strings.ToLower(string(raw)), "auto_accept") || strings.Contains(strings.ToLower(string(raw)), "autoaccept") {
		t.Fatalf("config.json must not persist auto-accept setting, got:\n%s", string(raw))
	}

	// Simulate app restart with the same store.
	mgr2, err := NewManager(Options{
		Store:            store,
		Engine:           newFakeAudioEngine(true),
		DisableDiscovery: true,
	})
	if err != nil {
		t.Fatalf("NewManager(2): %v", err)
	}
	defer mgr2.Close()

	if mgr2.AutoAcceptLAN() || mgr2.Snapshot().AutoAcceptLAN {
		t.Fatalf("expected AutoAcceptLAN to reset to false on restart")
	}
}

func newCustomTestPeer(t *testing.T, name string, eng *fakeAudioEngine, configure func(*Options)) *Manager {
	t.Helper()
	store, err := config.NewStore(filepath.Join(t.TempDir(), name+".json"))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	ctrlPort := int(nextTestPort.Add(2))
	cfg := config.Default()
	cfg.DisplayName = name
	cfg.ControlPort = ctrlPort
	cfg.AudioPort = ctrlPort + 1
	cfg.DiscoveryEnabled = false
	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	opts := Options{
		Store:            store,
		Engine:           eng,
		DisableDiscovery: true,
	}
	if configure != nil {
		configure(&opts)
	}
	mgr, err := NewManager(opts)
	if err != nil {
		t.Fatalf("NewManager(%s): %v", name, err)
	}
	t.Cleanup(func() { _ = mgr.Close() })
	return mgr
}

func TestAutoAcceptLANSameSubnetSkipsPrompt(t *testing.T) {
	t.Run("responder_as_sender", func(t *testing.T) {
		var authCalls atomic.Int32
		var autoCalls atomic.Int32
		var lastAutoDir atomic.Value
		engA := newFakeAudioEngine(true)
		engB := newFakeAudioEngine(true)

		mgrA := newCustomTestPeer(t, "Mac-Receiver", engA, nil)
		mgrB := newCustomTestPeer(t, "Win-Sender", engB, func(o *Options) {
			o.OnIncomingAuth = func(PendingAuth) { authCalls.Add(1) }
			o.OnAutoAccepted = func(ev AutoAcceptEvent) {
				autoCalls.Add(1)
				lastAutoDir.Store(ev.Direction)
			}
		})
		mgrB.SetAutoAcceptLAN(true)

		peerB, err := mgrA.ProbeManualIP(context.Background(), "127.0.0.1:"+itoa(mgrB.Snapshot().ControlPort))
		if err != nil {
			t.Fatalf("ProbeManualIP: %v", err)
		}
		if err := mgrA.StartSession(peerB, DirectionInbound, protocol.ReceiveModeVirtual); err != nil {
			t.Fatalf("StartSession: %v", err)
		}

		waitUntil(t, 3*time.Second, "auto-accepted inbound connected", func() bool {
			sA := mgrA.Snapshot().Inbound
			sB := mgrB.Snapshot().Outbound
			return sA != nil && sA.State == StateConnected && sB != nil && sB.State == StateConnected
		})
		waitUntil(t, 3*time.Second, "audio flows to receiver", func() bool {
			return engA.playedNonZeroCnt.Load() > 0
		})

		if authCalls.Load() != 0 {
			t.Fatalf("expected OnIncomingAuth not to be called, got %d", authCalls.Load())
		}
		if autoCalls.Load() != 1 {
			t.Fatalf("expected OnAutoAccepted called once, got %d", autoCalls.Load())
		}
		if dir, _ := lastAutoDir.Load().(string); dir != DirectionOutbound {
			t.Fatalf("expected AutoAcceptEvent.Direction=%q, got %q", DirectionOutbound, dir)
		}
		if !mgrB.Snapshot().Outbound.AutoAccepted {
			t.Fatalf("expected responder outbound session AutoAccepted=true")
		}
		if mgrA.Snapshot().Inbound.AutoAccepted {
			t.Fatalf("expected initiator inbound session AutoAccepted=false")
		}

		mgrA.StopSession(DirectionInbound)
	})

	t.Run("responder_as_receiver", func(t *testing.T) {
		var authCalls atomic.Int32
		var autoCalls atomic.Int32
		var lastAutoDir atomic.Value
		engA := newFakeAudioEngine(true)
		engB := newFakeAudioEngine(true)

		mgrA := newCustomTestPeer(t, "Win-Sender", engA, nil)
		mgrB := newCustomTestPeer(t, "Mac-Receiver", engB, func(o *Options) {
			o.OnIncomingAuth = func(PendingAuth) { authCalls.Add(1) }
			o.OnAutoAccepted = func(ev AutoAcceptEvent) {
				autoCalls.Add(1)
				lastAutoDir.Store(ev.Direction)
			}
		})
		mgrB.SetAutoAcceptLAN(true)

		peerB, err := mgrA.ProbeManualIP(context.Background(), "127.0.0.1:"+itoa(mgrB.Snapshot().ControlPort))
		if err != nil {
			t.Fatalf("ProbeManualIP: %v", err)
		}
		if err := mgrA.StartSession(peerB, DirectionOutbound, protocol.ReceiveModeSpeakers); err != nil {
			t.Fatalf("StartSession: %v", err)
		}

		waitUntil(t, 3*time.Second, "auto-accepted outbound connected", func() bool {
			sA := mgrA.Snapshot().Outbound
			sB := mgrB.Snapshot().Inbound
			return sA != nil && sA.State == StateConnected && sB != nil && sB.State == StateConnected
		})
		waitUntil(t, 3*time.Second, "audio flows to receiver", func() bool {
			return engB.playedNonZeroCnt.Load() > 0
		})

		if authCalls.Load() != 0 {
			t.Fatalf("expected OnIncomingAuth not to be called, got %d", authCalls.Load())
		}
		if autoCalls.Load() != 1 {
			t.Fatalf("expected OnAutoAccepted called once, got %d", autoCalls.Load())
		}
		if dir, _ := lastAutoDir.Load().(string); dir != DirectionInbound {
			t.Fatalf("expected AutoAcceptEvent.Direction=%q, got %q", DirectionInbound, dir)
		}
		if !mgrB.Snapshot().Inbound.AutoAccepted {
			t.Fatalf("expected responder inbound session AutoAccepted=true")
		}

		mgrA.StopSession(DirectionOutbound)
	})
}

func TestAutoAcceptLANNonLANStillRequiresManualAuth(t *testing.T) {
	var authCalls atomic.Int32
	var autoCalls atomic.Int32
	engA := newFakeAudioEngine(true)
	engB := newFakeAudioEngine(true)

	mgrA := newCustomTestPeer(t, "Remote-Peer", engA, nil)
	mgrB := newCustomTestPeer(t, "Local-Host", engB, func(o *Options) {
		o.IsSameLAN = func(string) bool { return false }
		o.OnIncomingAuth = func(PendingAuth) { authCalls.Add(1) }
		o.OnAutoAccepted = func(AutoAcceptEvent) { autoCalls.Add(1) }
	})
	mgrB.SetAutoAcceptLAN(true)

	peerB, err := mgrA.ProbeManualIP(context.Background(), "127.0.0.1:"+itoa(mgrB.Snapshot().ControlPort))
	if err != nil {
		t.Fatalf("ProbeManualIP: %v", err)
	}
	if err := mgrA.StartSession(peerB, DirectionInbound, protocol.ReceiveModeSpeakers); err != nil {
		t.Fatalf("StartSession: %v", err)
	}

	waitUntil(t, 3*time.Second, "non-LAN request triggers manual auth", func() bool {
		return mgrB.Snapshot().PendingAuth != nil
	})
	pa := mgrB.Snapshot().PendingAuth
	if pa.IsSameLAN {
		t.Fatalf("expected PendingAuth.IsSameLAN=false")
	}
	if authCalls.Load() != 1 {
		t.Fatalf("expected OnIncomingAuth called once, got %d", authCalls.Load())
	}
	if autoCalls.Load() != 0 {
		t.Fatalf("expected OnAutoAccepted not to be called, got %d", autoCalls.Load())
	}

	mgrB.RespondToAuthorization(pa.RequestID, true)
	waitUntil(t, 3*time.Second, "manual approval connects", func() bool {
		sB := mgrB.Snapshot().Outbound
		return sB != nil && sB.State == StateConnected
	})
	if mgrB.Snapshot().Outbound.AutoAccepted {
		t.Fatalf("expected manually approved session AutoAccepted=false")
	}

	mgrA.StopSession(DirectionInbound)
}

func TestAutoAcceptLANBusyDoesNotPreemptActiveSession(t *testing.T) {
	engA := newFakeAudioEngine(true)
	engB := newFakeAudioEngine(true)
	engC := newFakeAudioEngine(true)

	mgrA := newCustomTestPeer(t, "Peer-A", engA, nil)
	mgrB := newCustomTestPeer(t, "Peer-B", engB, nil)
	mgrC := newCustomTestPeer(t, "Peer-C", engC, nil)
	mgrB.SetAutoAcceptLAN(true)

	peerBForA, err := mgrA.ProbeManualIP(context.Background(), "127.0.0.1:"+itoa(mgrB.Snapshot().ControlPort))
	if err != nil {
		t.Fatalf("ProbeManualIP A->B: %v", err)
	}
	peerBForC, err := mgrC.ProbeManualIP(context.Background(), "127.0.0.1:"+itoa(mgrB.Snapshot().ControlPort))
	if err != nil {
		t.Fatalf("ProbeManualIP C->B: %v", err)
	}

	if err := mgrA.StartSession(peerBForA, DirectionInbound, protocol.ReceiveModeSpeakers); err != nil {
		t.Fatalf("StartSession A->B: %v", err)
	}
	waitUntil(t, 3*time.Second, "A<->B connected via auto-accept", func() bool {
		sA := mgrA.Snapshot().Inbound
		sB := mgrB.Snapshot().Outbound
		return sA != nil && sA.State == StateConnected && sB != nil && sB.State == StateConnected
	})

	if err := mgrC.StartSession(peerBForC, DirectionInbound, protocol.ReceiveModeSpeakers); err != nil {
		t.Fatalf("StartSession C->B: %v", err)
	}
	waitUntil(t, 3*time.Second, "C receives ResultBusy", func() bool {
		r := mgrC.Snapshot().LastResult
		return r != nil && r.Kind == ResultBusy
	})

	// Ensure A's session is still alive and unaffected.
	if sB := mgrB.Snapshot().Outbound; sB == nil || sB.Peer.Name != "Peer-A" || sB.State != StateConnected {
		t.Fatalf("expected active session with Peer-A to remain connected, got %+v", sB)
	}

	mgrA.StopSession(DirectionInbound)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits [16]byte
	i := len(digits)
	for n > 0 {
		i--
		digits[i] = byte('0' + n%10)
		n /= 10
	}
	return string(digits[i:])
}
