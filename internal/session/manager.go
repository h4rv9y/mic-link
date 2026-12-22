package session

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/h4rv9y/mic-link/internal/audio"
	"github.com/h4rv9y/mic-link/internal/config"
	"github.com/h4rv9y/mic-link/internal/discovery"
	"github.com/h4rv9y/mic-link/internal/protocol"
	"github.com/h4rv9y/mic-link/internal/transport"
)

const (
	uiTickInterval       = 80 * time.Millisecond // ~12.5 Hz level/stat updates
	reconnectRetryPeriod = 2 * time.Second
	resumeGraceWindow    = 60 * time.Second
)

// Options configures a session Manager.
type Options struct {
	Store            *config.Store
	Engine           audio.Engine
	DisableDiscovery bool // useful in unit tests
	OnSnapshot       func(Snapshot)
	OnIncomingAuth   func(PendingAuth)
	OnAutoAccepted   func(AutoAcceptEvent)
	OnToast          func(message string)
	IsSameLAN        func(remoteIP string) bool
}

type liveSession struct {
	mu sync.Mutex

	peer         discovery.Peer
	direction    string // DirectionInbound or DirectionOutbound
	receiveMode  string // ReceiveModeVirtual or ReceiveModeSpeakers
	requestID    string
	sessionID    uint64
	sessionToken string
	initiator    bool

	state         string
	source        string
	sourceDetail  string
	output        string
	outputDetail  string
	statusMessage string

	createdAt       time.Time
	connectedAt     time.Time
	pendingExpiry   time.Time
	interruptedAt   time.Time
	peerAutoReconn  bool
	userStopped     bool
	reconnectActive bool
	autoAccepted    bool

	ctx    context.Context
	cancel context.CancelFunc

	conn         *transport.ControlConn
	udpSender    *transport.UDPSender
	udpReceiver  *transport.UDPReceiver
	capture      audio.CaptureStream
	playback     audio.PlaybackStream
	jitter       *audio.JitterBuffer
	route        *audio.AudioRoute
	meter        *audio.LevelMeter
	rttMs        atomic.Int64
	resumeSignal chan struct{}
}

func newLiveSession(peer discovery.Peer, direction, receiveMode, requestID string, sessionID uint64, token string, initiator bool) *liveSession {
	ctx, cancel := context.WithCancel(context.Background())
	ls := &liveSession{
		peer:         peer,
		direction:    direction,
		receiveMode:  receiveMode,
		requestID:    requestID,
		sessionID:    sessionID,
		sessionToken: token,
		initiator:    initiator,
		state:        StatePending,
		createdAt:    time.Now(),
		ctx:          ctx,
		cancel:       cancel,
		route:        audio.NewAudioRoute("src-"+direction, "dst-"+direction),
		meter:        audio.NewLevelMeter(),
		resumeSignal: make(chan struct{}, 1),
	}
	ls.rttMs.Store(-1)
	if direction == DirectionInbound {
		ls.jitter = audio.NewJitterBuffer()
	}
	return ls
}

func (s *liveSession) stopMedia() {
	s.mu.Lock()
	capStream := s.capture
	s.capture = nil
	playStream := s.playback
	s.playback = nil
	udpSend := s.udpSender
	s.udpSender = nil
	udpRecv := s.udpReceiver
	s.udpReceiver = nil
	s.mu.Unlock()

	if capStream != nil {
		_ = capStream.Close()
	}
	if playStream != nil {
		_ = playStream.Close()
	}
	if udpSend != nil {
		_ = udpSend.Close()
	}
	if udpRecv != nil {
		_ = udpRecv.Close()
	}
}

func (s *liveSession) closeConn() {
	s.mu.Lock()
	c := s.conn
	s.conn = nil
	s.mu.Unlock()
	if c != nil {
		_ = c.Close()
	}
}

func (s *liveSession) closeAll() {
	s.cancel()
	s.closeConn()
	s.stopMedia()
}

type incomingAuth struct {
	info       PendingAuth
	conn       *transport.ControlConn
	reqMsg     protocol.ControlMessage
	decisionCh chan bool
	canceledCh chan struct{}
	once       sync.Once
}

func (a *incomingAuth) decide(accept bool) {
	a.once.Do(func() {
		a.decisionCh <- accept
	})
}

// Manager coordinates discovery, TCP pairing/control, UDP audio streaming, and audio graph routes.
type Manager struct {
	store            *config.Store
	engine           audio.Engine
	graph            *audio.Graph
	disableDiscovery bool

	onSnapshot     func(Snapshot)
	onIncomingAuth func(PendingAuth)
	onAutoAccepted func(AutoAcceptEvent)
	onToast        func(string)
	isSameLAN      func(remoteIP string) bool

	mu               sync.Mutex
	cfg              config.Config
	autoAcceptLAN    bool // session-only; always resets to false on restart
	diag             audio.Diagnostics
	controlServer    *transport.ControlServer
	controlListenErr string
	discovery        *discovery.Service
	peers            []discovery.Peer
	discoveryErr     string

	inbound     *liveSession
	outbound    *liveSession
	pendingAuth *incomingAuth
	lastResult  *ResultEvent

	rootCtx    context.Context
	rootCancel context.CancelFunc
	wg         sync.WaitGroup
	closed     bool
}

// NewManager creates and starts the MicLink backend manager.
func NewManager(opts Options) (*Manager, error) {
	store := opts.Store
	if store == nil {
		var err error
		store, err = config.NewStore("")
		if err != nil {
			return nil, err
		}
	}
	cfg, err := store.Load()
	if err != nil {
		// Continue with defaults if config file was unreadable.
		cfg = config.Default()
	}
	eng := opts.Engine
	if eng == nil {
		eng = audio.NewEngine()
	}

	isSameLAN := opts.IsSameLAN
	if isSameLAN == nil {
		isSameLAN = defaultIsSameLAN
	}

	rootCtx, rootCancel := context.WithCancel(context.Background())
	m := &Manager{
		store:            store,
		engine:           eng,
		graph:            audio.NewGraph(),
		disableDiscovery: opts.DisableDiscovery,
		onSnapshot:       opts.OnSnapshot,
		onIncomingAuth:   opts.OnIncomingAuth,
		onAutoAccepted:   opts.OnAutoAccepted,
		onToast:          opts.OnToast,
		isSameLAN:        isSameLAN,
		cfg:              cfg,
		rootCtx:          rootCtx,
		rootCancel:       rootCancel,
	}

	m.diag = eng.Diagnose()
	m.ensureInputDeviceDefaultLocked()

	// Start TCP control listener.
	srv, err := transport.ListenControl(m.cfg.ControlPort, m.handleIncomingConn)
	if err != nil {
		m.controlListenErr = err.Error()
	} else {
		m.controlServer = srv
		m.cfg.ControlPort = srv.Port()
	}

	// Start mDNS discovery unless disabled for tests.
	if !m.disableDiscovery {
		m.discovery = discovery.NewService(m.localDiscoveryInfoLocked(), m.cfg.DiscoveryEnabled, func(peers []discovery.Peer, errMsg string) {
			m.mu.Lock()
			m.peers = peers
			m.discoveryErr = errMsg
			m.mu.Unlock()
			m.emitSnapshot()
		})
		m.discovery.Start()
	}

	// Start periodic UI ticker (~12.5 Hz) for live audio levels and session stats.
	m.wg.Add(1)
	go m.uiTickLoop()

	m.emitSnapshot()
	return m, nil
}

// Close shuts down all active sessions, listeners, discovery, and audio resources cleanly.
func (m *Manager) Close() error {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	m.closed = true
	inSess := m.inbound
	outSess := m.outbound
	m.inbound = nil
	m.outbound = nil
	pending := m.pendingAuth
	m.pendingAuth = nil
	srv := m.controlServer
	m.controlServer = nil
	disc := m.discovery
	m.mu.Unlock()

	m.rootCancel()

	if pending != nil {
		pending.decide(false)
	}
	if inSess != nil {
		m.terminateSession(inSess, "shutdown", true)
	}
	if outSess != nil {
		m.terminateSession(outSess, "shutdown", true)
	}
	if srv != nil {
		_ = srv.Close()
	}
	if disc != nil {
		disc.Stop()
	}
	m.wg.Wait()
	if m.engine != nil {
		return m.engine.Close()
	}
	return nil
}

// Snapshot returns the current immutable state snapshot.
func (m *Manager) Snapshot() Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.buildSnapshotLocked()
}

// RefreshDiagnostics re-enumerates OS audio devices, checks 48kHz virtual driver open, and re-checks permissions.
func (m *Manager) RefreshDiagnostics() audio.Diagnostics {
	diag := m.engine.Diagnose()
	m.mu.Lock()
	m.diag = diag
	m.ensureInputDeviceDefaultLocked()
	info := m.localDiscoveryInfoLocked()
	disc := m.discovery
	m.mu.Unlock()

	if disc != nil {
		disc.UpdateLocal(info)
	}
	m.emitSnapshot()
	return diag
}

// RefreshDevices triggers an immediate mDNS browse pass.
func (m *Manager) RefreshDevices() error {
	m.mu.Lock()
	enabled := m.cfg.DiscoveryEnabled
	disc := m.discovery
	m.mu.Unlock()

	if !enabled {
		return errors.New("自动发现已关闭，请手动输入 IP")
	}
	if disc != nil {
		disc.Refresh()
	}
	return nil
}

// UpdateDisplayName updates the local device display name, persists config, and updates mDNS.
func (m *Manager) UpdateDisplayName(name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	m.mu.Lock()
	if m.cfg.DisplayName == name {
		m.mu.Unlock()
		return
	}
	m.cfg.DisplayName = name
	cfg := m.cfg
	info := m.localDiscoveryInfoLocked()
	disc := m.discovery
	m.mu.Unlock()

	_ = m.store.Save(cfg)
	if disc != nil {
		disc.UpdateLocal(info)
	}
	m.emitSnapshot()
}

// SetInputDevice selects the local microphone, persists config, and hot-swaps if outbound session is live.
func (m *Manager) SetInputDevice(deviceName string) error {
	deviceName = strings.TrimSpace(deviceName)
	m.mu.Lock()
	if m.cfg.InputDeviceName == deviceName {
		m.mu.Unlock()
		return nil
	}
	m.cfg.InputDeviceName = deviceName
	cfg := m.cfg
	outSess := m.outbound
	m.mu.Unlock()

	_ = m.store.Save(cfg)

	// Hot-swap active outbound capture stream if currently streaming.
	if outSess != nil {
		outSess.mu.Lock()
		isConnected := outSess.state == StateConnected
		udpSender := outSess.udpSender
		oldCap := outSess.capture
		route := outSess.route
		meter := outSess.meter
		outSess.mu.Unlock()

		if isConnected && udpSender != nil {
			if oldCap != nil {
				_ = oldCap.Close()
			}
			newCap, err := m.engine.StartCapture(deviceName, route, meter, func(pcm16 []byte) {
				_ = udpSender.SendPCM16(pcm16)
			})
			if err != nil {
				m.notifyToast("切换麦克风失败：" + err.Error())
				return err
			}
			outSess.mu.Lock()
			outSess.capture = newCap
			outSess.sourceDetail = newCap.DeviceName()
			outSess.mu.Unlock()
		}
	}

	m.emitSnapshot()
	return nil
}

// SetDiscoveryEnabled toggles mDNS discovery and persists config.
func (m *Manager) SetDiscoveryEnabled(enabled bool) {
	m.mu.Lock()
	if m.cfg.DiscoveryEnabled == enabled {
		m.mu.Unlock()
		return
	}
	m.cfg.DiscoveryEnabled = enabled
	cfg := m.cfg
	disc := m.discovery
	m.mu.Unlock()

	_ = m.store.Save(cfg)
	if disc != nil {
		disc.SetEnabled(enabled)
	}
	m.emitSnapshot()
}

// SetAutoReconnect toggles automatic reconnection after brief network interruptions.
func (m *Manager) SetAutoReconnect(enabled bool) {
	m.mu.Lock()
	if m.cfg.AutoReconnect == enabled {
		m.mu.Unlock()
		return
	}
	m.cfg.AutoReconnect = enabled
	cfg := m.cfg
	m.mu.Unlock()

	_ = m.store.Save(cfg)
	m.emitSnapshot()
}

// AutoAcceptLAN reports whether incoming same-LAN requests are currently auto-accepted.
func (m *Manager) AutoAcceptLAN() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.autoAcceptLAN
}

// SetAutoAcceptLAN enables or disables automatic acceptance of incoming same-LAN
// requests for the current run. This setting is intentionally not persisted so
// every app restart defaults to manual confirmation.
func (m *Manager) SetAutoAcceptLAN(enabled bool) {
	m.mu.Lock()
	if m.autoAcceptLAN == enabled {
		m.mu.Unlock()
		return
	}
	m.autoAcceptLAN = enabled
	m.mu.Unlock()

	m.emitSnapshot()
}

// SetGain sets live audio gain (-24..+24 dB) on the inbound (receiver) session.
// Outbound (sender) audio is always transmitted at unity gain (0 dB).
func (m *Manager) SetGain(direction string, gainDB float64) {
	if direction != DirectionInbound {
		return
	}
	m.mu.Lock()
	sess := m.sessionForDirectionLocked(direction)
	m.mu.Unlock()
	if sess != nil && sess.route != nil {
		sess.route.SetGainDB(gainDB)
		m.emitSnapshot()
	}
}

// SetMuted toggles mute on the inbound (receiver) session.
// Outbound (sender) mute control is not exposed; receivers adjust locally.
func (m *Manager) SetMuted(direction string, muted bool) {
	if direction != DirectionInbound {
		return
	}
	m.mu.Lock()
	sess := m.sessionForDirectionLocked(direction)
	m.mu.Unlock()
	if sess != nil && sess.route != nil {
		sess.route.SetMuted(muted)
		m.emitSnapshot()
	}
}

// ProbeManualIP connects to a manually entered IPv4 (or IPv4:port) to verify MicLink availability.
func (m *Manager) ProbeManualIP(ctx context.Context, raw string) (discovery.Peer, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return discovery.Peer{}, errors.New("请输入有效的 IPv4 地址，例如 192.168.1.20")
	}

	m.mu.Lock()
	defaultPort := m.cfg.ControlPort
	localCfg := m.cfg
	m.mu.Unlock()

	host := raw
	port := defaultPort
	if h, pStr, err := net.SplitHostPort(raw); err == nil {
		host = h
		p, err := strconv.Atoi(pStr)
		if err != nil || p <= 0 || p > 65535 {
			return discovery.Peer{}, errors.New("端口号无效，请使用 1–65535")
		}
		port = p
	}

	parsed, err := netip.ParseAddr(host)
	if err != nil || !parsed.Is4() {
		return discovery.Peer{}, errors.New("请输入有效的 IPv4 地址，例如 192.168.1.20")
	}

	resp, err := transport.ProbePeer(ctx, host, port, protocol.ControlMessage{
		DeviceID:   localCfg.DeviceID,
		DeviceName: localCfg.DisplayName,
		Platform:   config.PlatformName(),
		AppVersion: protocol.AppVersion,
	})
	if err != nil {
		return discovery.Peer{}, fmt.Errorf("无法连接 %s:%d（请确认对方已打开 MicLink 且防火墙允许 TCP %d）", host, port, port)
	}
	if resp.DeviceID != "" && resp.DeviceID == localCfg.DeviceID {
		return discovery.Peer{}, errors.New("这是本机地址，请输入局域网内另一台设备的 IP")
	}

	name := strings.TrimSpace(resp.DeviceName)
	if name == "" {
		name = host
	}
	platform := strings.TrimSpace(resp.Platform)
	if platform == "" {
		platform = "Unknown"
	}
	ctrlPort := resp.ControlPort
	if ctrlPort <= 0 {
		ctrlPort = port
	}
	audioPort := resp.AudioPort
	if audioPort <= 0 {
		audioPort = protocol.DefaultAudioPort
	}
	vDriver := strings.TrimSpace(resp.VirtualDriverName)
	if vDriver == "" {
		if platform == "macOS" {
			vDriver = "BlackHole 2ch"
		} else {
			vDriver = "VB-CABLE"
		}
	}

	peer := discovery.Peer{
		ID:                resp.DeviceID,
		Name:              name,
		IP:                host,
		ControlPort:       ctrlPort,
		AudioPort:         audioPort,
		Platform:          platform,
		AppVersion:        resp.AppVersion,
		ProtocolVersion:   resp.ProtocolVersion,
		Online:            true,
		VirtualReady:      resp.VirtualReady,
		VirtualDriverName: vDriver,
		Capabilities:      resp.Capabilities,
		LastSeen:          time.Now(),
		Manual:            true,
	}
	if peer.ID == "" {
		peer.ID = "manual-" + host
	}

	if m.discovery != nil {
		m.discovery.UpsertManualPeer(peer)
	} else {
		m.mu.Lock()
		found := false
		for i := range m.peers {
			if m.peers[i].ID == peer.ID {
				m.peers[i] = peer
				found = true
				break
			}
		}
		if !found {
			m.peers = append(m.peers, peer)
		}
		m.mu.Unlock()
		m.emitSnapshot()
	}

	return peer, nil
}

// StartSession initiates a connection request to peer in the requested direction ("in" or "out").
func (m *Manager) StartSession(peer discovery.Peer, direction, receiveMode string) error {
	if direction != DirectionInbound && direction != DirectionOutbound {
		return fmt.Errorf("invalid direction %q", direction)
	}
	if receiveMode != protocol.ReceiveModeVirtual && receiveMode != protocol.ReceiveModeSpeakers {
		receiveMode = protocol.ReceiveModeVirtual
	}
	if peer.ControlPort <= 0 {
		peer.ControlPort = protocol.DefaultControlPort
	}

	// Pre-flight checks before reserving slot or dialing.
	if direction == DirectionInbound && receiveMode == protocol.ReceiveModeVirtual {
		diag := m.RefreshDiagnostics()
		if !diag.VirtualReady() {
			return errors.New(diag.VirtualDriverDetail)
		}
	}
	if direction == DirectionOutbound {
		if err := m.ensureMicReady(); err != nil {
			return err
		}
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return errors.New("应用正在退出")
	}
	if m.sessionForDirectionLocked(direction) != nil {
		m.mu.Unlock()
		if direction == DirectionInbound {
			return errors.New("当前已有正在进行的接收会话，请先停止后再发起新连接")
		}
		return errors.New("当前已有正在进行的共享会话，请先停止后再发起新连接")
	}

	cfg := m.cfg
	diag := m.diag
	reqID := protocol.NewRequestID()
	sessID := protocol.NewSessionID()
	token := protocol.NewSessionToken()
	sess := newLiveSession(peer, direction, receiveMode, reqID, sessID, token, true)
	sess.pendingExpiry = time.Now().Add(protocol.AuthorizationTimeout)

	m.populateRouteLabels(sess, cfg, diag, "", "", "")
	m.setSessionForDirectionLocked(direction, sess)
	m.lastResult = nil
	m.mu.Unlock()

	m.emitSnapshot()

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		m.runInitiatorSession(sess)
	}()
	return nil
}

// CancelPending cancels a pending outgoing request without starting audio.
func (m *Manager) CancelPending(direction string) {
	m.mu.Lock()
	sess := m.sessionForDirectionLocked(direction)
	if sess == nil {
		m.mu.Unlock()
		return
	}
	sess.mu.Lock()
	isPending := sess.state == StatePending || sess.state == StateConnecting
	sess.userStopped = true
	conn := sess.conn
	reqID := sess.requestID
	sessID := sess.sessionID
	sess.mu.Unlock()
	if !isPending {
		m.mu.Unlock()
		return
	}
	m.clearSessionIfMatchLocked(sess)
	m.mu.Unlock()

	if conn != nil {
		_ = conn.Send(protocol.ControlMessage{
			Type:      protocol.TypeStop,
			RequestID: reqID,
			SessionID: sessID,
			Reason:    "canceled",
		})
	}
	sess.closeAll()
	m.emitSnapshot()
}

// StopSession cleanly terminates an active or interrupted session and disables auto-reconnect.
func (m *Manager) StopSession(direction string) {
	m.mu.Lock()
	sess := m.sessionForDirectionLocked(direction)
	if sess == nil {
		m.mu.Unlock()
		return
	}
	m.clearSessionIfMatchLocked(sess)
	m.mu.Unlock()

	m.terminateSession(sess, "user", true)
	m.emitSnapshot()
}

// HandleSystemSuspend marks active sessions as interrupted when the OS enters sleep.
func (m *Manager) HandleSystemSuspend() {
	m.mu.Lock()
	inSess := m.inbound
	outSess := m.outbound
	m.mu.Unlock()

	if inSess != nil {
		m.enterInterrupted(inSess, "系统进入休眠，音频传输已暂停")
	}
	if outSess != nil {
		m.enterInterrupted(outSess, "系统进入休眠，音频传输已暂停")
	}
}

// HandleSystemResume triggers immediate reconnection attempts after OS wake-up.
func (m *Manager) HandleSystemResume() {
	m.mu.Lock()
	autoReconn := m.cfg.AutoReconnect
	inSess := m.inbound
	outSess := m.outbound
	disc := m.discovery
	m.mu.Unlock()

	if disc != nil {
		disc.Refresh()
	}
	if !autoReconn {
		return
	}
	if inSess != nil {
		m.ResumeNow(DirectionInbound)
	}
	if outSess != nil {
		m.ResumeNow(DirectionOutbound)
	}
}

// ResumeNow triggers an immediate reconnect attempt on an interrupted session.
func (m *Manager) ResumeNow(direction string) {
	m.mu.Lock()
	sess := m.sessionForDirectionLocked(direction)
	m.mu.Unlock()
	if sess == nil {
		return
	}
	sess.mu.Lock()
	isInterrupted := sess.state == StateInterrupted
	isInitiator := sess.initiator
	sess.mu.Unlock()
	if !isInterrupted {
		return
	}

	if isInitiator {
		select {
		case sess.resumeSignal <- struct{}{}:
		default:
		}
	} else {
		// Responder can also proactively dial initiator to resume when user clicks "立即恢复".
		m.wg.Add(1)
		go func() {
			defer m.wg.Done()
			_ = m.attemptResumeDial(sess)
		}()
	}
}

// RespondToAuthorization answers a pending incoming authorization prompt.
func (m *Manager) RespondToAuthorization(requestID string, accept bool) {
	m.mu.Lock()
	pending := m.pendingAuth
	m.mu.Unlock()
	if pending == nil {
		return
	}
	if requestID != "" && pending.info.RequestID != requestID {
		return
	}
	pending.decide(accept)
}

// ClearResult clears the terminal result banner/page state.
func (m *Manager) ClearResult() {
	m.mu.Lock()
	m.lastResult = nil
	m.mu.Unlock()
	m.emitSnapshot()
}

func (m *Manager) ensureMicReady() error {
	permState, detail := audio.CheckMicrophonePermission()
	if permState == audio.PermissionDenied {
		return errors.New(detail)
	}
	if permState == audio.PermissionNotDetermined {
		ctx, cancel := context.WithTimeout(m.rootCtx, 25*time.Second)
		defer cancel()
		st, reqDetail, err := audio.RequestMicrophonePermission(ctx)
		if err == nil && st == audio.PermissionDenied {
			return errors.New(reqDetail)
		}
	}
	return nil
}

func (m *Manager) runInitiatorSession(sess *liveSession) {
	dialCtx, cancel := context.WithTimeout(sess.ctx, 6*time.Second)
	conn, err := transport.DialControl(dialCtx, sess.peer.IP, sess.peer.ControlPort)
	cancel()
	if err != nil {
		if m.wasUserStopped(sess) {
			return
		}
		m.finishWithResult(sess, ResultError, fmt.Sprintf("无法连接到 %s（%s:%d）：%v", sess.peer.Name, sess.peer.IP, sess.peer.ControlPort, err))
		return
	}

	sess.mu.Lock()
	if sess.userStopped || sess.ctx.Err() != nil {
		sess.mu.Unlock()
		_ = conn.Close()
		return
	}
	sess.conn = conn
	sess.mu.Unlock()

	m.mu.Lock()
	cfg := m.cfg
	m.mu.Unlock()

	role := protocol.RoleResponderSends
	sourceDev := ""
	if sess.direction == DirectionOutbound {
		role = protocol.RoleRequesterSends
		sourceDev = cfg.InputDeviceName
	}
	fmtSpec := protocol.DefaultAudioFormat()
	req := protocol.ControlMessage{
		Type:            protocol.TypeConnectRequest,
		ProtocolVersion: protocol.ProtocolVersion,
		AppVersion:      protocol.AppVersion,
		RequestID:       sess.requestID,
		SessionID:       sess.sessionID,
		SessionToken:    sess.sessionToken,
		DeviceID:        cfg.DeviceID,
		DeviceName:      cfg.DisplayName,
		Platform:        config.PlatformName(),
		ControlPort:     cfg.ControlPort,
		AudioPort:       cfg.AudioPort,
		AudioSourceRole: role,
		ReceiveMode:     sess.receiveMode,
		SourceDevice:    sourceDev,
		AudioFormat:     &fmtSpec,
		AutoReconnect:   cfg.AutoReconnect,
	}

	if err := conn.Send(req); err != nil {
		if m.wasUserStopped(sess) {
			return
		}
		m.finishWithResult(sess, ResultError, "发送授权请求失败："+err.Error())
		return
	}

	// Wait for responder decision up to 30s (+2s network grace).
	resp, err := conn.Receive(protocol.AuthorizationTimeout + 2*time.Second)
	if err != nil {
		if m.wasUserStopped(sess) {
			return
		}
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			_ = conn.Send(protocol.ControlMessage{
				Type:      protocol.TypeStop,
				RequestID: sess.requestID,
				SessionID: sess.sessionID,
				Reason:    "timeout",
			})
			m.finishWithResult(sess, ResultTimeout, "")
			return
		}
		m.finishWithResult(sess, ResultError, "等待对方回应时连接中断："+err.Error())
		return
	}

	switch resp.Type {
	case protocol.TypeConnectReject:
		m.finishWithResult(sess, ResultRejected, "")
		return
	case protocol.TypeConnectBusy:
		m.finishWithResult(sess, ResultBusy, "")
		return
	case protocol.TypeError:
		m.finishWithResult(sess, ResultError, resp.ErrorMessage)
		return
	case protocol.TypeConnectAccept:
		// Proceed to open media!
	default:
		m.finishWithResult(sess, ResultError, fmt.Sprintf("收到意外控制消息：%s", resp.Type))
		return
	}

	sess.mu.Lock()
	sess.state = StateConnecting
	sess.peerAutoReconn = resp.AutoReconnect
	if resp.DeviceName != "" {
		sess.peer.Name = resp.DeviceName
	}
	if sess.direction == DirectionInbound && resp.SourceDevice != "" {
		sess.sourceDetail = resp.SourceDevice
	}
	sess.mu.Unlock()
	m.emitSnapshot()

	if sess.direction == DirectionInbound {
		if err := m.startInboundMediaAndSendStart(sess, conn); err != nil {
			_ = conn.Send(protocol.ControlMessage{
				Type:         protocol.TypeError,
				RequestID:    sess.requestID,
				SessionID:    sess.sessionID,
				ErrorMessage: err.Error(),
			})
			m.finishWithResult(sess, ResultError, err.Error())
			return
		}
	} else {
		// Sender waits for Receiver's Start message (confirming output device opened & UDP port bound).
		startMsg, err := conn.Receive(10 * time.Second)
		if err != nil {
			if m.wasUserStopped(sess) {
				return
			}
			m.finishWithResult(sess, ResultError, "等待对端打开音频输出失败："+err.Error())
			return
		}
		if startMsg.Type == protocol.TypeError {
			m.finishWithResult(sess, ResultError, startMsg.ErrorMessage)
			return
		}
		if startMsg.Type != protocol.TypeStart || startMsg.UDPPort <= 0 {
			m.finishWithResult(sess, ResultError, "对端未能启动音频接收")
			return
		}
		if err := m.startOutboundMedia(sess, startMsg); err != nil {
			_ = conn.Send(protocol.ControlMessage{
				Type:         protocol.TypeError,
				RequestID:    sess.requestID,
				SessionID:    sess.sessionID,
				ErrorMessage: err.Error(),
			})
			m.finishWithResult(sess, ResultError, err.Error())
			return
		}
	}

	m.markConnected(sess)
	m.runControlLoop(sess, conn)
}

func (m *Manager) handleIncomingConn(conn *transport.ControlConn) {
	msg, err := conn.Receive(5 * time.Second)
	if err != nil {
		_ = conn.Close()
		return
	}

	switch msg.Type {
	case protocol.TypeProbeRequest:
		m.handleProbe(conn)
		_ = conn.Close()
	case protocol.TypeConnectRequest:
		m.handleConnectRequest(conn, msg)
	default:
		_ = conn.Close()
	}
}

func (m *Manager) handleProbe(conn *transport.ControlConn) {
	m.mu.Lock()
	cfg := m.cfg
	diag := m.diag
	m.mu.Unlock()

	caps := []string{"send", "recv"}
	if diag.VirtualReady() {
		caps = append(caps, "vmic")
	}

	_ = conn.Send(protocol.ControlMessage{
		Type:              protocol.TypeProbeResponse,
		ProtocolVersion:   protocol.ProtocolVersion,
		AppVersion:        protocol.AppVersion,
		DeviceID:          cfg.DeviceID,
		DeviceName:        cfg.DisplayName,
		Platform:          config.PlatformName(),
		ControlPort:       cfg.ControlPort,
		AudioPort:         cfg.AudioPort,
		VirtualReady:      diag.VirtualReady(),
		VirtualDriverName: diag.VirtualDriverName,
		Capabilities:      caps,
	})
}

func (m *Manager) handleConnectRequest(conn *transport.ControlConn, req protocol.ControlMessage) {
	if req.ProtocolVersion != protocol.ProtocolVersion {
		_ = conn.Send(protocol.ControlMessage{
			Type:         protocol.TypeError,
			RequestID:    req.RequestID,
			SessionID:    req.SessionID,
			ErrorMessage: fmt.Sprintf("协议版本不兼容（对端 v%d，本机 v%d）", req.ProtocolVersion, protocol.ProtocolVersion),
		})
		_ = conn.Close()
		return
	}

	localDir := DirectionOutbound
	if req.AudioSourceRole == protocol.RoleRequesterSends {
		localDir = DirectionInbound
	} else if req.AudioSourceRole != protocol.RoleResponderSends {
		_ = conn.Send(protocol.ControlMessage{
			Type:         protocol.TypeError,
			RequestID:    req.RequestID,
			ErrorMessage: "无效的音频方向请求",
		})
		_ = conn.Close()
		return
	}

	if req.Resume {
		m.handleResumeRequest(conn, req, localDir)
		return
	}

	receiveMode := req.ReceiveMode
	if receiveMode != protocol.ReceiveModeVirtual && receiveMode != protocol.ReceiveModeSpeakers {
		receiveMode = protocol.ReceiveModeVirtual
	}

	peerIP := conn.RemoteIP()
	peerCtrlPort := req.ControlPort
	if peerCtrlPort <= 0 {
		peerCtrlPort = protocol.DefaultControlPort
	}
	peerName := strings.TrimSpace(req.DeviceName)
	if peerName == "" {
		peerName = peerIP
	}
	peerPlatform := strings.TrimSpace(req.Platform)
	if peerPlatform == "" {
		peerPlatform = "Unknown"
	}
	peer := discovery.Peer{
		ID:          req.DeviceID,
		Name:        peerName,
		IP:          peerIP,
		ControlPort: peerCtrlPort,
		AudioPort:   req.AudioPort,
		Platform:    peerPlatform,
		Online:      true,
		LastSeen:    time.Now(),
	}

	// Check LAN membership before locking m.mu so net.Interfaces never runs under the lock.
	sameLAN := m.isSameLAN(peerIP)

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		_ = conn.Close()
		return
	}
	// Busy check: either same direction is already occupied or another auth dialog is open.
	if m.sessionForDirectionLocked(localDir) != nil || m.pendingAuth != nil {
		m.mu.Unlock()
		_ = conn.Send(protocol.ControlMessage{
			Type:      protocol.TypeConnectBusy,
			RequestID: req.RequestID,
			SessionID: req.SessionID,
		})
		_ = conn.Close()
		return
	}

	cfg := m.cfg
	diag := m.diag
	tempSess := newLiveSession(peer, localDir, receiveMode, req.RequestID, req.SessionID, req.SessionToken, false)
	m.populateRouteLabels(tempSess, cfg, diag, req.SourceDevice, "", "")

	var sess *liveSession
	if m.autoAcceptLAN && sameLAN {
		sess = tempSess
		sess.state = StateConnecting
		sess.conn = conn
		sess.peerAutoReconn = req.AutoReconnect
		sess.autoAccepted = true
		m.setSessionForDirectionLocked(localDir, sess)
		m.lastResult = nil
		onAuto := m.onAutoAccepted
		m.mu.Unlock()

		m.emitSnapshot()
		if localDir == DirectionOutbound {
			m.notifyToast("已自动接受 " + peer.Name + " 使用本机麦克风")
		} else {
			m.notifyToast("已自动接受 " + peer.Name + " 共享的麦克风")
		}
		if onAuto != nil {
			onAuto(AutoAcceptEvent{
				RequestID:   req.RequestID,
				SessionID:   req.SessionID,
				Direction:   localDir,
				ReceiveMode: receiveMode,
				Peer:        peer,
			})
		}
	} else {
		auth := &incomingAuth{
			info: PendingAuth{
				RequestID:        req.RequestID,
				SessionID:        req.SessionID,
				Direction:        localDir,
				ReceiveMode:      receiveMode,
				Peer:             peer,
				IsSameLAN:        sameLAN,
				Source:           tempSess.source,
				SourceDetail:     tempSess.sourceDetail,
				Output:           tempSess.output,
				OutputDetail:     tempSess.outputDetail,
				ExpiresAt:        time.Now().Add(protocol.AuthorizationTimeout),
				RemainingSeconds: int(protocol.AuthorizationTimeout.Seconds()),
			},
			conn:       conn,
			reqMsg:     req,
			decisionCh: make(chan bool, 1),
			canceledCh: make(chan struct{}),
		}
		m.pendingAuth = auth
		onAuth := m.onIncomingAuth
		m.mu.Unlock()

		m.emitSnapshot()
		if onAuth != nil {
			onAuth(auth.info)
		}

		// Watch for remote cancel/disconnect while waiting for local user's decision.
		watchDone := make(chan struct{})
		go func() {
			defer close(watchDone)
			for {
				msg, err := conn.Receive(500 * time.Millisecond)
				if err != nil {
					var ne net.Error
					if errors.As(err, &ne) && ne.Timeout() {
						select {
						case <-auth.canceledCh:
							return
						default:
							continue
						}
					}
					// Remote closed connection while pending.
					auth.decide(false)
					return
				}
				if msg.Type == protocol.TypeStop {
					auth.decide(false)
					return
				}
			}
		}()

		timer := time.NewTimer(protocol.AuthorizationTimeout)
		defer timer.Stop()

		accepted := false
		timedOut := false
		select {
		case accepted = <-auth.decisionCh:
		case <-timer.C:
			timedOut = true
		case <-m.rootCtx.Done():
			accepted = false
		}

		close(auth.canceledCh)
		<-watchDone

		m.mu.Lock()
		if m.pendingAuth == auth {
			m.pendingAuth = nil
		}
		if !accepted || timedOut || m.closed {
			m.mu.Unlock()
			tempSess.cancel()
			if !timedOut {
				_ = conn.Send(protocol.ControlMessage{
					Type:      protocol.TypeConnectReject,
					RequestID: req.RequestID,
					SessionID: req.SessionID,
				})
			}
			_ = conn.Close()
			m.emitSnapshot()
			return
		}

		// Double-check direction slot is still free before reserving.
		if m.sessionForDirectionLocked(localDir) != nil {
			m.mu.Unlock()
			tempSess.cancel()
			_ = conn.Send(protocol.ControlMessage{
				Type:      protocol.TypeConnectBusy,
				RequestID: req.RequestID,
				SessionID: req.SessionID,
			})
			_ = conn.Close()
			m.emitSnapshot()
			return
		}

		sess = tempSess
		sess.state = StateConnecting
		sess.conn = conn
		sess.peerAutoReconn = req.AutoReconnect
		m.setSessionForDirectionLocked(localDir, sess)
		m.lastResult = nil
		cfg = m.cfg
		m.mu.Unlock()

		m.emitSnapshot()
	}

	m.wg.Add(1)
	defer m.wg.Done()

	if localDir == DirectionOutbound {
		// Responder is Sender: verify mic permission, send ConnectAccept, wait for Start, then capture!
		if err := m.ensureMicReady(); err != nil {
			_ = conn.Send(protocol.ControlMessage{
				Type:         protocol.TypeError,
				RequestID:    sess.requestID,
				SessionID:    sess.sessionID,
				ErrorMessage: "对端麦克风不可用：" + err.Error(),
			})
			m.finishWithResult(sess, ResultError, err.Error())
			return
		}
		if err := conn.Send(protocol.ControlMessage{
			Type:          protocol.TypeConnectAccept,
			RequestID:     sess.requestID,
			SessionID:     sess.sessionID,
			DeviceID:      cfg.DeviceID,
			DeviceName:    cfg.DisplayName,
			Platform:      config.PlatformName(),
			SourceDevice:  cfg.InputDeviceName,
			AutoReconnect: cfg.AutoReconnect,
		}); err != nil {
			m.finishWithResult(sess, ResultError, "发送同意消息失败："+err.Error())
			return
		}

		startMsg, err := conn.Receive(10 * time.Second)
		if err != nil {
			if m.wasUserStopped(sess) {
				return
			}
			m.finishWithResult(sess, ResultError, "等待对端打开音频输出失败："+err.Error())
			return
		}
		if startMsg.Type == protocol.TypeError {
			m.finishWithResult(sess, ResultError, startMsg.ErrorMessage)
			return
		}
		if startMsg.Type != protocol.TypeStart || startMsg.UDPPort <= 0 {
			m.finishWithResult(sess, ResultError, "对端未能启动音频接收")
			return
		}
		if err := m.startOutboundMedia(sess, startMsg); err != nil {
			_ = conn.Send(protocol.ControlMessage{
				Type:         protocol.TypeError,
				RequestID:    sess.requestID,
				SessionID:    sess.sessionID,
				ErrorMessage: err.Error(),
			})
			m.finishWithResult(sess, ResultError, err.Error())
			return
		}
	} else {
		// Responder is Receiver: open output & UDP first; only send ConnectAccept + Start if it succeeds!
		if receiveMode == protocol.ReceiveModeVirtual {
			diag := m.RefreshDiagnostics()
			if !diag.VirtualReady() {
				_ = conn.Send(protocol.ControlMessage{
					Type:         protocol.TypeError,
					RequestID:    sess.requestID,
					SessionID:    sess.sessionID,
					ErrorMessage: "对端虚拟声卡未就绪：" + diag.VirtualDriverDetail,
				})
				m.finishWithResult(sess, ResultError, diag.VirtualDriverDetail)
				return
			}
		}

		udpPort, outName, outDetail, err := m.openInboundMedia(sess)
		if err != nil {
			_ = conn.Send(protocol.ControlMessage{
				Type:         protocol.TypeError,
				RequestID:    sess.requestID,
				SessionID:    sess.sessionID,
				ErrorMessage: "对端打开输出设备失败：" + err.Error(),
			})
			m.finishWithResult(sess, ResultError, err.Error())
			return
		}

		if err := conn.Send(protocol.ControlMessage{
			Type:          protocol.TypeConnectAccept,
			RequestID:     sess.requestID,
			SessionID:     sess.sessionID,
			DeviceID:      cfg.DeviceID,
			DeviceName:    cfg.DisplayName,
			Platform:      config.PlatformName(),
			AutoReconnect: cfg.AutoReconnect,
		}); err != nil {
			m.finishWithResult(sess, ResultError, "发送同意消息失败："+err.Error())
			return
		}
		if err := conn.Send(protocol.ControlMessage{
			Type:         protocol.TypeStart,
			RequestID:    sess.requestID,
			SessionID:    sess.sessionID,
			UDPPort:      udpPort,
			OutputDevice: outName,
			OutputDetail: outDetail,
		}); err != nil {
			m.finishWithResult(sess, ResultError, "发送开始消息失败："+err.Error())
			return
		}
	}

	m.markConnected(sess)
	m.runControlLoop(sess, conn)
}

func (m *Manager) handleResumeRequest(conn *transport.ControlConn, req protocol.ControlMessage, localDir string) {
	m.mu.Lock()
	sess := m.sessionForDirectionLocked(localDir)
	cfg := m.cfg
	m.mu.Unlock()

	if sess == nil || req.SessionToken == "" {
		_ = conn.Send(protocol.ControlMessage{Type: protocol.TypeConnectReject, RequestID: req.RequestID, SessionID: req.SessionID})
		_ = conn.Close()
		return
	}

	sess.mu.Lock()
	valid := (sess.state == StateInterrupted || sess.state == StateConnected) &&
		!sess.userStopped &&
		sess.sessionID == req.SessionID &&
		sess.sessionToken == req.SessionToken
	var oldConn *transport.ControlConn
	if valid {
		oldConn = sess.conn
		sess.conn = conn
		sess.state = StateConnecting
		sess.statusMessage = "正在恢复音频通道…"
	}
	sess.mu.Unlock()

	if !valid {
		_ = conn.Send(protocol.ControlMessage{Type: protocol.TypeConnectReject, RequestID: req.RequestID, SessionID: req.SessionID})
		_ = conn.Close()
		return
	}

	// Close superseded control connection and restart media cleanly.
	if oldConn != nil {
		_ = oldConn.Close()
	}
	sess.stopMedia()
	m.emitSnapshot()

	m.wg.Add(1)
	defer m.wg.Done()

	if localDir == DirectionOutbound {
		if err := conn.Send(protocol.ControlMessage{
			Type:          protocol.TypeConnectAccept,
			RequestID:     sess.requestID,
			SessionID:     sess.sessionID,
			DeviceID:      cfg.DeviceID,
			DeviceName:    cfg.DisplayName,
			Platform:      config.PlatformName(),
			SourceDevice:  cfg.InputDeviceName,
			AutoReconnect: cfg.AutoReconnect,
			Resume:        true,
		}); err != nil {
			m.enterInterrupted(sess, "恢复连接失败："+err.Error())
			return
		}
		startMsg, err := conn.Receive(10 * time.Second)
		if err != nil || startMsg.Type != protocol.TypeStart || startMsg.UDPPort <= 0 {
			m.enterInterrupted(sess, "等待对端恢复输出失败")
			return
		}
		if err := m.startOutboundMedia(sess, startMsg); err != nil {
			m.enterInterrupted(sess, err.Error())
			return
		}
	} else {
		udpPort, outName, outDetail, err := m.openInboundMedia(sess)
		if err != nil {
			_ = conn.Send(protocol.ControlMessage{
				Type:         protocol.TypeError,
				RequestID:    sess.requestID,
				SessionID:    sess.sessionID,
				ErrorMessage: err.Error(),
			})
			m.enterInterrupted(sess, err.Error())
			return
		}
		if err := conn.Send(protocol.ControlMessage{
			Type:          protocol.TypeConnectAccept,
			RequestID:     sess.requestID,
			SessionID:     sess.sessionID,
			DeviceID:      cfg.DeviceID,
			DeviceName:    cfg.DisplayName,
			Platform:      config.PlatformName(),
			AutoReconnect: cfg.AutoReconnect,
			Resume:        true,
		}); err != nil {
			m.enterInterrupted(sess, err.Error())
			return
		}
		if err := conn.Send(protocol.ControlMessage{
			Type:         protocol.TypeStart,
			RequestID:    sess.requestID,
			SessionID:    sess.sessionID,
			UDPPort:      udpPort,
			OutputDevice: outName,
			OutputDetail: outDetail,
			Resume:       true,
		}); err != nil {
			m.enterInterrupted(sess, err.Error())
			return
		}
	}

	m.markConnected(sess)
	m.notifyToast("网络与音频连接已恢复")
	m.runControlLoop(sess, conn)
}

func (m *Manager) openInboundMedia(sess *liveSession) (int, string, string, error) {
	m.mu.Lock()
	cfg := m.cfg
	m.mu.Unlock()

	if sess.jitter != nil {
		sess.jitter.Reset()
	}

	udpRecv, err := transport.NewUDPReceiver(cfg.AudioPort)
	if err != nil {
		return 0, "", "", err
	}

	playStream, err := m.engine.StartPlayback(sess.receiveMode, cfg.OutputDeviceName, sess.jitter, sess.route, sess.meter)
	if err != nil {
		_ = udpRecv.Close()
		return 0, "", "", err
	}

	udpRecv.Start(sess.ctx, sess.sessionID, sess.peer.IP, func(seq uint32, pcm16 []byte) {
		sess.jitter.PushPCM16(seq, pcm16)
	})

	sess.mu.Lock()
	sess.udpReceiver = udpRecv
	sess.playback = playStream
	sess.output = playStream.DeviceName()
	sess.outputDetail = playStream.DeviceDetail()
	sess.mu.Unlock()

	destType := audio.DestVirtualMicrophone
	if sess.receiveMode == protocol.ReceiveModeSpeakers {
		destType = audio.DestPhysicalOutput
	}
	m.graph.SetRoute(
		audio.AudioSource{
			ID:        "src-in",
			Type:      audio.SourceRemoteMicrophone,
			SessionID: sess.sessionID,
			Format:    audio.InternalFormat(),
			Enabled:   true,
		},
		audio.AudioDestination{
			ID:        "dst-in",
			Type:      destType,
			DeviceID:  playStream.DeviceName(),
			SessionID: sess.sessionID,
			Format:    audio.InternalFormat(),
			Enabled:   true,
		},
		sess.route,
	)

	return udpRecv.LocalPort(), playStream.DeviceName(), playStream.DeviceDetail(), nil
}

func (m *Manager) startInboundMediaAndSendStart(sess *liveSession, conn *transport.ControlConn) error {
	udpPort, outName, outDetail, err := m.openInboundMedia(sess)
	if err != nil {
		return err
	}
	return conn.Send(protocol.ControlMessage{
		Type:         protocol.TypeStart,
		RequestID:    sess.requestID,
		SessionID:    sess.sessionID,
		UDPPort:      udpPort,
		OutputDevice: outName,
		OutputDetail: outDetail,
	})
}

func (m *Manager) startOutboundMedia(sess *liveSession, startMsg protocol.ControlMessage) error {
	m.mu.Lock()
	cfg := m.cfg
	m.mu.Unlock()

	udpSend, err := transport.NewUDPSender(sess.peer.IP, startMsg.UDPPort, sess.sessionID)
	if err != nil {
		return err
	}

	capStream, err := m.engine.StartCapture(cfg.InputDeviceName, sess.route, sess.meter, func(pcm16 []byte) {
		_ = udpSend.SendPCM16(pcm16)
	})
	if err != nil {
		_ = udpSend.Close()
		return err
	}

	sess.mu.Lock()
	sess.udpSender = udpSend
	sess.capture = capStream
	sess.sourceDetail = capStream.DeviceName()
	if startMsg.OutputDevice != "" {
		sess.output = startMsg.OutputDevice
	}
	if startMsg.OutputDetail != "" {
		sess.outputDetail = startMsg.OutputDetail
	}
	sess.mu.Unlock()

	m.graph.SetRoute(
		audio.AudioSource{
			ID:        "src-out",
			Type:      audio.SourceLocalMicrophone,
			DeviceID:  capStream.DeviceName(),
			SessionID: sess.sessionID,
			Format:    audio.InternalFormat(),
			Enabled:   true,
		},
		audio.AudioDestination{
			ID:          "dst-out",
			Type:        audio.DestNetworkOutput,
			PeerAddress: udpSend.RemoteAddr(),
			SessionID:   sess.sessionID,
			Format:      audio.InternalFormat(),
			Enabled:     true,
		},
		sess.route,
	)
	return nil
}

func (m *Manager) markConnected(sess *liveSession) {
	sess.mu.Lock()
	sess.state = StateConnected
	sess.statusMessage = ""
	sess.reconnectActive = false
	if sess.connectedAt.IsZero() {
		sess.connectedAt = time.Now()
	}
	sess.mu.Unlock()
	m.emitSnapshot()
}

func (m *Manager) runControlLoop(sess *liveSession, conn *transport.ControlConn) {
	loopCtx, loopCancel := context.WithCancel(sess.ctx)
	defer loopCancel()

	// Heartbeat ping goroutine.
	pingDone := make(chan struct{})
	go func() {
		defer close(pingDone)
		ticker := time.NewTicker(protocol.PingInterval)
		defer ticker.Stop()

		// Send an immediate ping so RTT populates right away.
		_ = conn.Send(protocol.ControlMessage{
			Type:           protocol.TypePing,
			RequestID:      sess.requestID,
			SessionID:      sess.sessionID,
			SentAtUnixNano: time.Now().UnixNano(),
		})

		for {
			select {
			case <-loopCtx.Done():
				return
			case <-ticker.C:
				if err := conn.Send(protocol.ControlMessage{
					Type:           protocol.TypePing,
					RequestID:      sess.requestID,
					SessionID:      sess.sessionID,
					SentAtUnixNano: time.Now().UnixNano(),
				}); err != nil {
					_ = conn.Close()
					return
				}

				// For receiver, also check audio stall while TCP is alive.
				if sess.direction == DirectionInbound && sess.jitter != nil {
					st := sess.jitter.Stats()
					sess.mu.Lock()
					connAge := time.Since(sess.connectedAt)
					curState := sess.state
					if connAge > protocol.AudioStallTimeout+500*time.Millisecond {
						stalled := st.LastPacketAt.IsZero() || time.Since(st.LastPacketAt) > protocol.AudioStallTimeout
						if stalled && curState == StateConnected {
							sess.state = StateInterrupted
							sess.statusMessage = "未收到远端音频数据包，当前输出静音"
							sess.mu.Unlock()
							m.emitSnapshot()
							continue
						}
						if !stalled && curState == StateInterrupted && sess.conn == conn {
							sess.state = StateConnected
							sess.statusMessage = ""
							sess.mu.Unlock()
							m.emitSnapshot()
							continue
						}
					}
					sess.mu.Unlock()
				}
			}
		}
	}()

	for {
		msg, err := conn.Receive(protocol.ControlReadTimeout)
		if err != nil {
			loopCancel()
			<-pingDone
			if m.wasUserStopped(sess) || m.isClosed() {
				return
			}
			// If another newer connection already took over via resume, exit quietly.
			sess.mu.Lock()
			replacedByNewer := sess.conn != nil && sess.conn != conn
			sess.mu.Unlock()
			if replacedByNewer {
				return
			}
			m.enterInterrupted(sess, "控制连接中断，正在尝试恢复")
			return
		}

		switch msg.Type {
		case protocol.TypePing:
			_ = conn.Send(protocol.ControlMessage{
				Type:           protocol.TypePong,
				RequestID:      sess.requestID,
				SessionID:      sess.sessionID,
				SentAtUnixNano: msg.SentAtUnixNano,
			})
		case protocol.TypePong:
			if msg.SentAtUnixNano > 0 {
				rtt := time.Since(time.Unix(0, msg.SentAtUnixNano)).Milliseconds()
				if rtt < 0 {
					rtt = 0
				}
				sess.rttMs.Store(rtt)
			}
		case protocol.TypeStop:
			loopCancel()
			<-pingDone
			m.mu.Lock()
			m.clearSessionIfMatchLocked(sess)
			m.mu.Unlock()
			sess.closeAll()
			m.graph.RemoveRoute("src-"+sess.direction, "dst-"+sess.direction)
			m.recordResult(sess, ResultStopped, "对方已停止本次音频连接")
			m.notifyToast("对方已停止本次连接")
			m.emitSnapshot()
			return
		case protocol.TypeError:
			loopCancel()
			<-pingDone
			m.finishWithResult(sess, ResultError, msg.ErrorMessage)
			return
		}
	}
}

func (m *Manager) enterInterrupted(sess *liveSession, reason string) {
	if m.wasUserStopped(sess) || m.isClosed() {
		return
	}

	sess.closeConn()
	// Stop active capture/UDP on interruption so no stale audio sends; playback outputs silence.
	sess.stopMedia()

	m.mu.Lock()
	autoReconn := m.cfg.AutoReconnect
	stillActive := m.sessionForDirectionLocked(sess.direction) == sess
	m.mu.Unlock()
	if !stillActive {
		return
	}

	sess.mu.Lock()
	sess.state = StateInterrupted
	sess.interruptedAt = time.Now()
	sess.statusMessage = reason
	sess.reconnectActive = autoReconn
	isInitiator := sess.initiator
	sess.mu.Unlock()
	m.emitSnapshot()

	if isInitiator {
		m.runReconnectLoop(sess)
	} else {
		// Responder waits for initiator to resume up to resumeGraceWindow.
		m.wg.Add(1)
		go func() {
			defer m.wg.Done()
			timer := time.NewTimer(resumeGraceWindow)
			defer timer.Stop()
			select {
			case <-sess.ctx.Done():
				return
			case <-timer.C:
				sess.mu.Lock()
				stillInterrupted := sess.state == StateInterrupted && !sess.userStopped
				sess.mu.Unlock()
				if stillInterrupted {
					m.finishWithResult(sess, ResultError, "网络长时间中断，连接已自动关闭")
				}
			}
		}()
	}
}

func (m *Manager) runReconnectLoop(sess *liveSession) {
	ticker := time.NewTicker(reconnectRetryPeriod)
	defer ticker.Stop()
	deadline := time.Now().Add(resumeGraceWindow)

	for {
		select {
		case <-sess.ctx.Done():
			return
		case <-sess.resumeSignal:
			if m.attemptResumeDial(sess) {
				return
			}
		case <-ticker.C:
			m.mu.Lock()
			autoReconn := m.cfg.AutoReconnect
			m.mu.Unlock()

			sess.mu.Lock()
			sess.reconnectActive = autoReconn
			stillInterrupted := sess.state == StateInterrupted && !sess.userStopped
			sess.mu.Unlock()
			if !stillInterrupted {
				return
			}
			if !autoReconn {
				m.emitSnapshot()
				continue
			}
			if time.Now().After(deadline) {
				m.finishWithResult(sess, ResultError, "网络长时间未恢复，连接已停止")
				return
			}
			if m.attemptResumeDial(sess) {
				return
			}
		}
	}
}

func (m *Manager) attemptResumeDial(sess *liveSession) bool {
	if m.wasUserStopped(sess) || m.isClosed() {
		return true
	}
	sess.mu.Lock()
	if sess.state != StateInterrupted {
		sess.mu.Unlock()
		return true
	}
	sess.mu.Unlock()

	dialCtx, cancel := context.WithTimeout(sess.ctx, 3*time.Second)
	conn, err := transport.DialControl(dialCtx, sess.peer.IP, sess.peer.ControlPort)
	cancel()
	if err != nil {
		return false
	}

	m.mu.Lock()
	cfg := m.cfg
	m.mu.Unlock()

	role := protocol.RoleResponderSends
	if sess.direction == DirectionOutbound {
		role = protocol.RoleRequesterSends
	}
	fmtSpec := protocol.DefaultAudioFormat()
	if err := conn.Send(protocol.ControlMessage{
		Type:            protocol.TypeConnectRequest,
		ProtocolVersion: protocol.ProtocolVersion,
		AppVersion:      protocol.AppVersion,
		RequestID:       sess.requestID,
		SessionID:       sess.sessionID,
		SessionToken:    sess.sessionToken,
		DeviceID:        cfg.DeviceID,
		DeviceName:      cfg.DisplayName,
		Platform:        config.PlatformName(),
		ControlPort:     cfg.ControlPort,
		AudioPort:       cfg.AudioPort,
		AudioSourceRole: role,
		ReceiveMode:     sess.receiveMode,
		SourceDevice:    cfg.InputDeviceName,
		AudioFormat:     &fmtSpec,
		AutoReconnect:   cfg.AutoReconnect,
		Resume:          true,
	}); err != nil {
		_ = conn.Close()
		return false
	}

	resp, err := conn.Receive(5 * time.Second)
	if err != nil || resp.Type != protocol.TypeConnectAccept {
		_ = conn.Close()
		return false
	}

	sess.mu.Lock()
	if sess.userStopped || sess.ctx.Err() != nil {
		sess.mu.Unlock()
		_ = conn.Close()
		return true
	}
	sess.conn = conn
	sess.state = StateConnecting
	sess.mu.Unlock()

	if sess.direction == DirectionInbound {
		if err := m.startInboundMediaAndSendStart(sess, conn); err != nil {
			_ = conn.Close()
			sess.mu.Lock()
			sess.conn = nil
			sess.state = StateInterrupted
			sess.mu.Unlock()
			return false
		}
	} else {
		startMsg, err := conn.Receive(8 * time.Second)
		if err != nil || startMsg.Type != protocol.TypeStart || startMsg.UDPPort <= 0 {
			_ = conn.Close()
			sess.mu.Lock()
			sess.conn = nil
			sess.state = StateInterrupted
			sess.mu.Unlock()
			return false
		}
		if err := m.startOutboundMedia(sess, startMsg); err != nil {
			_ = conn.Close()
			sess.mu.Lock()
			sess.conn = nil
			sess.state = StateInterrupted
			sess.mu.Unlock()
			return false
		}
	}

	m.markConnected(sess)
	m.notifyToast("网络与音频连接已恢复")
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		m.runControlLoop(sess, conn)
	}()
	return true
}

func (m *Manager) finishWithResult(sess *liveSession, kind, message string) {
	m.mu.Lock()
	m.clearSessionIfMatchLocked(sess)
	m.mu.Unlock()

	sess.closeAll()
	m.graph.RemoveRoute("src-"+sess.direction, "dst-"+sess.direction)
	m.recordResult(sess, kind, message)
	m.emitSnapshot()
}

func (m *Manager) recordResult(sess *liveSession, kind, message string) {
	sess.mu.Lock()
	ev := &ResultEvent{
		Peer:         sess.peer,
		Direction:    sess.direction,
		ReceiveMode:  sess.receiveMode,
		RequestID:    sess.requestID,
		Source:       sess.source,
		SourceDetail: sess.sourceDetail,
		Output:       sess.output,
		OutputDetail: sess.outputDetail,
		Kind:         kind,
		Message:      message,
		OccurredAt:   time.Now(),
	}
	sess.mu.Unlock()

	m.mu.Lock()
	m.lastResult = ev
	m.mu.Unlock()
}

func (m *Manager) terminateSession(sess *liveSession, reason string, sendStop bool) {
	sess.mu.Lock()
	sess.userStopped = true
	conn := sess.conn
	reqID := sess.requestID
	sessID := sess.sessionID
	dir := sess.direction
	sess.mu.Unlock()

	if sendStop && conn != nil {
		_ = conn.Send(protocol.ControlMessage{
			Type:      protocol.TypeStop,
			RequestID: reqID,
			SessionID: sessID,
			Reason:    reason,
		})
	}
	sess.closeAll()
	m.graph.RemoveRoute("src-"+dir, "dst-"+dir)
}

func (m *Manager) wasUserStopped(sess *liveSession) bool {
	sess.mu.Lock()
	defer sess.mu.Unlock()
	return sess.userStopped
}

func (m *Manager) isClosed() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.closed
}

func (m *Manager) uiTickLoop() {
	defer m.wg.Done()
	ticker := time.NewTicker(uiTickInterval)
	defer ticker.Stop()

	for {
		select {
		case <-m.rootCtx.Done():
			return
		case <-ticker.C:
			m.mu.Lock()
			active := m.inbound != nil || m.outbound != nil || m.pendingAuth != nil
			m.mu.Unlock()
			if active {
				m.emitSnapshot()
			}
		}
	}
}

func (m *Manager) emitSnapshot() {
	if m.onSnapshot == nil {
		return
	}
	snap := m.Snapshot()
	m.onSnapshot(snap)
}

func (m *Manager) notifyToast(msg string) {
	if m.onToast != nil && msg != "" {
		m.onToast(msg)
	}
}

func (m *Manager) buildSnapshotLocked() Snapshot {
	peers := make([]discovery.Peer, len(m.peers))
	copy(peers, m.peers)

	snap := Snapshot{
		Config:             m.cfg,
		Platform:           config.PlatformName(),
		Peers:              peers,
		DiscoveryError:     m.discoveryErr,
		ControlListenError: m.controlListenErr,
		ControlPort:        m.cfg.ControlPort,
		AudioPort:          m.cfg.AudioPort,
		Diagnostics:        m.diag,
		AutoAcceptLAN:      m.autoAcceptLAN,
	}

	bothActive := m.inbound != nil && m.outbound != nil
	if m.inbound != nil {
		snap.Inbound = buildSessionSnapshot(m.inbound, bothActive)
	}
	if m.outbound != nil {
		snap.Outbound = buildSessionSnapshot(m.outbound, bothActive)
	}
	if m.pendingAuth != nil {
		pa := m.pendingAuth.info
		rem := int(time.Until(pa.ExpiresAt).Seconds())
		if rem < 0 {
			rem = 0
		}
		pa.RemainingSeconds = rem
		snap.PendingAuth = &pa
	}
	if m.lastResult != nil {
		res := *m.lastResult
		snap.LastResult = &res
	}
	return snap
}

func buildSessionSnapshot(sess *liveSession, bothActive bool) *SessionSnapshot {
	sess.mu.Lock()
	defer sess.mu.Unlock()

	snap := &SessionSnapshot{
		Peer:                sess.peer,
		Direction:           sess.direction,
		ReceiveMode:         sess.receiveMode,
		RequestID:           sess.requestID,
		SessionID:           sess.sessionID,
		State:               sess.state,
		Initiator:           sess.initiator,
		Source:              sess.source,
		SourceDetail:        sess.sourceDetail,
		Output:              sess.output,
		OutputDetail:        sess.outputDetail,
		StartedAt:           sess.connectedAt,
		FormatText:          "48 kHz",
		PacketLossText:      "0.0%",
		RateText:            "0.0 kB/s",
		TotalText:           "0.0 kB",
		AutoReconnectActive: sess.reconnectActive,
		AutoAccepted:        sess.autoAccepted,
		StatusMessage:       sess.statusMessage,
		EchoWarning:         bothActive && sess.direction == DirectionInbound && sess.receiveMode == protocol.ReceiveModeSpeakers,
	}

	if sess.state == StatePending {
		rem := int(time.Until(sess.pendingExpiry).Seconds())
		if rem < 0 {
			rem = 0
		}
		snap.PendingRemainingSec = rem
	}
	if !sess.connectedAt.IsZero() {
		snap.Duration = FormatDuration(time.Since(sess.connectedAt))
	} else {
		snap.Duration = "00:00"
	}

	rtt := sess.rttMs.Load()
	snap.RTTMs = rtt
	if rtt >= 0 {
		snap.RTTText = fmt.Sprintf("%d ms", rtt)
	} else {
		snap.RTTText = "--"
	}

	if sess.route != nil {
		snap.GainDB = sess.route.GainDB()
		snap.Muted = sess.route.Muted()
	}
	if sess.meter != nil {
		snap.Levels = sess.meter.Bars()
	}

	if sess.direction == DirectionInbound {
		if sess.jitter != nil {
			js := sess.jitter.Stats()
			snap.PacketLossText = fmt.Sprintf("%.1f%%", js.PacketLossPercent())
			snap.BufferDepthMs = js.BufferDepthMs
		}
		if sess.udpReceiver != nil {
			ts := sess.udpReceiver.Stats()
			snap.RateText = FormatRate(ts.BytesPerSec)
			snap.TotalText = FormatBytes(ts.BytesTotal)
		}
	} else if sess.udpSender != nil {
		ts := sess.udpSender.Stats()
		snap.RateText = FormatRate(ts.BytesPerSec)
		snap.TotalText = FormatBytes(ts.BytesTotal)
	}

	return snap
}

func (m *Manager) populateRouteLabels(sess *liveSession, cfg config.Config, diag audio.Diagnostics, remoteSrc, remoteOut, remoteOutDetail string) {
	if sess.direction == DirectionInbound {
		sess.source = sess.peer.Name + " 的麦克风"
		if remoteSrc != "" {
			sess.sourceDetail = remoteSrc
		} else {
			sess.sourceDetail = sess.peer.Platform + " 麦克风"
		}
		if sess.receiveMode == protocol.ReceiveModeSpeakers {
			sess.output = cfg.DisplayName + " 扬声器"
			sess.outputDetail = "本机扬声器试听 · 48 kHz"
		} else {
			sess.output = diag.VirtualDriverName
			sess.outputDetail = diag.VirtualInputName + " · 48 kHz"
		}
	} else {
		sess.source = cfg.DisplayName + " 的麦克风"
		if cfg.InputDeviceName != "" {
			sess.sourceDetail = cfg.InputDeviceName
		} else {
			sess.sourceDetail = "系统默认麦克风"
		}
		if sess.receiveMode == protocol.ReceiveModeSpeakers {
			sess.output = sess.peer.Name + " 扬声器"
			sess.outputDetail = "对端扬声器试听 · 48 kHz"
		} else {
			vName := remoteOut
			if vName == "" {
				vName = sess.peer.VirtualDriverName
			}
			if vName == "" {
				if sess.peer.Platform == "macOS" {
					vName = "BlackHole 2ch"
				} else {
					vName = "VB-CABLE"
				}
			}
			sess.output = vName
			if remoteOutDetail != "" {
				sess.outputDetail = remoteOutDetail
			} else {
				sess.outputDetail = vName + " · 48 kHz"
			}
		}
	}
}

func (m *Manager) ensureInputDeviceDefaultLocked() {
	if m.cfg.InputDeviceName != "" {
		// Verify configured device still exists; keep it if present.
		for _, d := range m.diag.AllCaptureDevices {
			if d.Name == m.cfg.InputDeviceName {
				return
			}
		}
	}
	for _, d := range m.diag.PhysicalMics {
		if d.IsDefault {
			m.cfg.InputDeviceName = d.Name
			return
		}
	}
	if len(m.diag.PhysicalMics) > 0 {
		m.cfg.InputDeviceName = m.diag.PhysicalMics[0].Name
	} else if len(m.diag.AllCaptureDevices) > 0 {
		m.cfg.InputDeviceName = m.diag.AllCaptureDevices[0].Name
	}
}

func (m *Manager) localDiscoveryInfoLocked() discovery.LocalInfo {
	return discovery.LocalInfo{
		DeviceID:          m.cfg.DeviceID,
		DisplayName:       m.cfg.DisplayName,
		Platform:          config.PlatformName(),
		AppVersion:        protocol.AppVersion,
		ProtocolVersion:   protocol.ProtocolVersion,
		ControlPort:       m.cfg.ControlPort,
		AudioPort:         m.cfg.AudioPort,
		VirtualReady:      m.diag.VirtualReady(),
		VirtualDriverName: m.diag.VirtualDriverName,
	}
}

func (m *Manager) sessionForDirectionLocked(dir string) *liveSession {
	if dir == DirectionInbound {
		return m.inbound
	}
	return m.outbound
}

func (m *Manager) setSessionForDirectionLocked(dir string, sess *liveSession) {
	if dir == DirectionInbound {
		m.inbound = sess
	} else {
		m.outbound = sess
	}
}

func (m *Manager) clearSessionIfMatchLocked(sess *liveSession) {
	if sess == nil {
		return
	}
	if m.inbound == sess {
		m.inbound = nil
	}
	if m.outbound == sess {
		m.outbound = nil
	}
}
