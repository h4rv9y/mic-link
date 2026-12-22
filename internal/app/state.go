package app

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/h4rv9y/mic-link/internal/audio"
	"github.com/h4rv9y/mic-link/internal/config"
	"github.com/h4rv9y/mic-link/internal/discovery"
	"github.com/h4rv9y/mic-link/internal/session"
)

type Device struct {
	ID                string
	Name              string
	IP                string
	ControlPort       int
	AudioPort         int
	Platform          string
	Online            bool
	VirtualReady      bool
	VirtualDriverName string
}

func deviceFromPeer(p discovery.Peer) Device {
	return Device{
		ID:                p.ID,
		Name:              p.Name,
		IP:                p.IP,
		ControlPort:       p.ControlPort,
		AudioPort:         p.AudioPort,
		Platform:          p.Platform,
		Online:            p.Online,
		VirtualReady:      p.VirtualReady,
		VirtualDriverName: p.VirtualDriverName,
	}
}

func (d Device) toPeer() discovery.Peer {
	return discovery.Peer{
		ID:                d.ID,
		Name:              d.Name,
		IP:                d.IP,
		ControlPort:       d.ControlPort,
		AudioPort:         d.AudioPort,
		Platform:          d.Platform,
		Online:            d.Online,
		VirtualReady:      d.VirtualReady,
		VirtualDriverName: d.VirtualDriverName,
	}
}

type Session struct {
	Peer                Device
	Direction           string
	ReceiveMode         string
	ID                  string
	State               string
	Source              string
	SourceDetail        string
	Output              string
	OutputDetail        string
	Duration            string
	PendingRemainingSec int
	RTT                 string
	PacketLoss          string
	BufferDepthMs       int
	Format              string
	Rate                string
	Total               string
	GainDB              float64
	Muted               bool
	Levels              [audio.MeterBarCount]float32
	AutoReconnectActive bool
	AutoAccepted        bool
	StatusMessage       string
	EchoWarning         bool
}

func sessionFromSnapshot(s *session.SessionSnapshot) *Session {
	if s == nil {
		return nil
	}
	return &Session{
		Peer:                deviceFromPeer(s.Peer),
		Direction:           s.Direction,
		ReceiveMode:         s.ReceiveMode,
		ID:                  s.RequestID,
		State:               s.State,
		Source:              s.Source,
		SourceDetail:        s.SourceDetail,
		Output:              s.Output,
		OutputDetail:        s.OutputDetail,
		Duration:            s.Duration,
		PendingRemainingSec: s.PendingRemainingSec,
		RTT:                 s.RTTText,
		PacketLoss:          s.PacketLossText,
		BufferDepthMs:       s.BufferDepthMs,
		Format:              s.FormatText,
		Rate:                s.RateText,
		Total:               s.TotalText,
		GainDB:              s.GainDB,
		Muted:               s.Muted,
		Levels:              s.Levels,
		AutoReconnectActive: s.AutoReconnectActive,
		AutoAccepted:        s.AutoAccepted,
		StatusMessage:       s.StatusMessage,
		EchoWarning:         s.EchoWarning,
	}
}

// sessionStructEqual compares only structural fields so high-frequency stats/levels
// do not recreate interactive controls (sliders, selects, buttons) at 12.5 Hz.
func sessionStructEqual(a, b *Session) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.ID == b.ID &&
		a.State == b.State &&
		a.Direction == b.Direction &&
		a.ReceiveMode == b.ReceiveMode &&
		a.Peer.ID == b.Peer.ID &&
		a.Peer.Name == b.Peer.Name &&
		a.Peer.IP == b.Peer.IP &&
		a.Source == b.Source &&
		a.SourceDetail == b.SourceDetail &&
		a.Output == b.Output &&
		a.OutputDetail == b.OutputDetail &&
		a.AutoReconnectActive == b.AutoReconnectActive &&
		a.AutoAccepted == b.AutoAccepted &&
		a.StatusMessage == b.StatusMessage &&
		a.EchoWarning == b.EchoWarning
}

func pendingAuthStructEqual(a, b *session.PendingAuth) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.RequestID == b.RequestID &&
		a.SessionID == b.SessionID &&
		a.Direction == b.Direction &&
		a.ReceiveMode == b.ReceiveMode &&
		a.IsSameLAN == b.IsSameLAN &&
		a.Peer.Name == b.Peer.Name &&
		a.Source == b.Source &&
		a.Output == b.Output
}

func diagnosticsEqual(a, b audio.Diagnostics) bool {
	return a.VirtualDriverStatus == b.VirtualDriverStatus &&
		a.VirtualDriverName == b.VirtualDriverName &&
		a.VirtualInputName == b.VirtualInputName &&
		a.VirtualDriverDetail == b.VirtualDriverDetail &&
		a.PermissionState == b.PermissionState &&
		a.PermissionDetail == b.PermissionDetail &&
		a.AudioInitError == b.AudioInitError &&
		len(a.PhysicalMics) == len(b.PhysicalMics) &&
		len(a.AllCaptureDevices) == len(b.AllCaptureDevices)
}

func resultEqual(a, b *session.ResultEvent) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.RequestID == b.RequestID &&
		a.Kind == b.Kind &&
		a.Message == b.Message &&
		a.OccurredAt.Equal(b.OccurredAt)
}

type App struct {
	Window  *mygo.Window
	Manager *session.Manager

	Platform           string
	Page               *ui.Signal[string]
	PreviousPage       *ui.Signal[string]
	ActiveDirection    *ui.Signal[string]
	Devices            *ui.Signal[[]Device]
	DiscoveryError     *ui.Signal[string]
	ControlListenError *ui.Signal[string]
	ControlPort        *ui.Signal[int]
	AudioPort          *ui.Signal[int]
	Diagnostics        *ui.Signal[audio.Diagnostics]
	InputOptions       *ui.Signal[[]string]

	Target          *ui.Signal[*Device]
	InboundSession  *ui.Signal[*Session]
	OutboundSession *ui.Signal[*Session]
	PendingAuth     *ui.Signal[*session.PendingAuth]
	LastResult      *ui.Signal[*session.ResultEvent]

	// High-frequency telemetry signals updated at ~12.5 Hz without rebuilding interactive controls.
	LiveDuration         *ui.Signal[string]
	LiveRTT              *ui.Signal[string]
	LivePacketLoss       *ui.Signal[string]
	LiveBufferDepth      *ui.Signal[string]
	LiveRate             *ui.Signal[string]
	LiveTotal            *ui.Signal[string]
	LiveLevels           *ui.Signal[[audio.MeterBarCount]float32]
	LivePendingCountdown *ui.Signal[string]
	LiveAuthCountdown    *ui.Signal[string]

	Direction     *ui.Signal[string]
	ReceiveMode   *ui.Signal[string]
	ManualOpen    *ui.Signal[bool]
	Authorization *ui.Signal[bool]

	Refreshing  *ui.Signal[bool]
	DriverCheck *ui.Signal[string]

	DisplayName      *ui.Signal[string]
	InputDevice      *ui.Signal[string]
	AutoReconnect    *ui.Signal[bool]
	AutoAcceptLAN    *ui.Signal[bool]
	DiscoveryEnabled *ui.Signal[bool]
	Gain             *ui.Signal[float64]
	Muted            *ui.Signal[bool]

	// UI coordination state (accessed only on UI thread except snapMu).
	snapMu           sync.Mutex
	pendingSnap      *session.Snapshot
	snapScheduled    bool
	userBrowsingHome bool
	lastResultTime   time.Time
	lastInboundID    string
	lastOutboundID   string
}

func New() (*App, error) {
	a := &App{
		Platform:             config.PlatformName(),
		Page:                 ui.NewSignal("home"),
		PreviousPage:         ui.NewSignal("home"),
		ActiveDirection:      ui.NewSignal(session.DirectionInbound),
		Devices:              ui.NewSignalFunc([]Device{}, slices.Equal),
		DiscoveryError:       ui.NewSignal(""),
		ControlListenError:   ui.NewSignal(""),
		ControlPort:          ui.NewSignal(config.DefaultControlPort),
		AudioPort:            ui.NewSignal(config.DefaultAudioPort),
		Diagnostics:          ui.NewSignalFunc(audio.Diagnostics{}, diagnosticsEqual),
		InputOptions:         ui.NewSignalFunc([]string{}, slices.Equal),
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
		ReceiveMode:          ui.NewSignal("virtual"),
		ManualOpen:           ui.NewSignal(false),
		Authorization:        ui.NewSignal(false),
		Refreshing:           ui.NewSignal(false),
		DriverCheck:          ui.NewSignal("idle"),
		DisplayName:          ui.NewSignal(""),
		InputDevice:          ui.NewSignal(""),
		AutoReconnect:        ui.NewSignal(true),
		AutoAcceptLAN:        ui.NewSignal(false),
		DiscoveryEnabled:     ui.NewSignal(true),
		Gain:                 ui.NewSignal(0.0),
		Muted:                ui.NewSignal(false),
	}

	mgr, err := session.NewManager(session.Options{
		OnSnapshot:     a.enqueueSnapshot,
		OnIncomingAuth: a.handleIncomingAuthNotification,
		OnAutoAccepted: a.handleAutoAcceptedNotification,
		OnToast:        a.toastAsync,
	})
	if err != nil {
		return nil, err
	}
	a.Manager = mgr

	initial := mgr.Snapshot()
	a.DisplayName.Set(initial.Config.DisplayName)
	a.InputDevice.Set(initial.Config.InputDeviceName)
	a.AutoReconnect.Set(initial.Config.AutoReconnect)
	a.DiscoveryEnabled.Set(initial.Config.DiscoveryEnabled)
	a.applySnapshot(initial)

	return a, nil
}

// Close releases all backend audio, discovery, and network resources.
func (a *App) Close() error {
	if a.Manager != nil {
		return a.Manager.Close()
	}
	return nil
}

func (a *App) enqueueSnapshot(snap session.Snapshot) {
	a.snapMu.Lock()
	cp := snap
	a.pendingSnap = &cp
	if a.snapScheduled || a.Window == nil {
		a.snapMu.Unlock()
		return
	}
	a.snapScheduled = true
	win := a.Window
	a.snapMu.Unlock()

	win.Update(func() {
		a.snapMu.Lock()
		latest := a.pendingSnap
		a.pendingSnap = nil
		a.snapScheduled = false
		a.snapMu.Unlock()
		if latest != nil {
			a.applySnapshot(*latest)
		}
	})
}

// FlushInitialSnapshot applies any snapshot queued before Window was attached.
func (a *App) FlushInitialSnapshot() {
	if a.Manager == nil {
		return
	}
	a.applySnapshot(a.Manager.Snapshot())
}

func (a *App) handleIncomingAuthNotification(auth session.PendingAuth) {
	if a.Window != nil && !a.Window.IsFocused() {
		title := auth.Peer.Name + " 请求麦克风连接"
		body := "点击 MicLink 查看并决定是否允许"
		if auth.Direction == session.DirectionInbound {
			title = auth.Peer.Name + " 请求共享麦克风"
		}
		if n := mygo.NewNotification(mygo.NotificationOptions{
			Title: title,
			Body:  body,
		}); n != nil {
			n.Show()
		}
	}
}

func (a *App) handleAutoAcceptedNotification(ev session.AutoAcceptEvent) {
	if a.Window != nil && !a.Window.IsFocused() {
		title := "已自动接受 " + ev.Peer.Name + " 使用本机麦克风"
		body := "来源 " + ev.Peer.IP + "（同局域网）· 点击 MicLink 可查看或停止共享"
		if ev.Direction == session.DirectionInbound {
			title = "已自动接受 " + ev.Peer.Name + " 共享的麦克风"
			body = "来源 " + ev.Peer.IP + "（同局域网）· 点击 MicLink 可查看或停止使用"
		}
		if n := mygo.NewNotification(mygo.NotificationOptions{
			Title: title,
			Body:  body,
		}); n != nil {
			n.Show()
		}
	}
}

func (a *App) applySnapshot(snap session.Snapshot) {
	devices := make([]Device, 0, len(snap.Peers))
	for _, p := range snap.Peers {
		devices = append(devices, deviceFromPeer(p))
	}
	a.Devices.Set(devices)
	a.DiscoveryError.Set(snap.DiscoveryError)
	a.ControlListenError.Set(snap.ControlListenError)
	a.ControlPort.Set(snap.ControlPort)
	a.AudioPort.Set(snap.AudioPort)
	a.Diagnostics.Set(snap.Diagnostics)
	a.AutoAcceptLAN.Set(snap.AutoAcceptLAN)

	inputOpts := make([]string, 0, len(snap.Diagnostics.PhysicalMics))
	for _, d := range snap.Diagnostics.PhysicalMics {
		inputOpts = append(inputOpts, d.Name)
	}
	if len(inputOpts) == 0 {
		for _, d := range snap.Diagnostics.AllCaptureDevices {
			inputOpts = append(inputOpts, d.Name)
		}
	}
	if len(inputOpts) == 0 {
		inputOpts = []string{"未检测到麦克风"}
	}
	a.InputOptions.Set(inputOpts)

	if snap.Config.InputDeviceName != "" && a.InputDevice.Peek() != snap.Config.InputDeviceName {
		a.InputDevice.Set(snap.Config.InputDeviceName)
	}

	inSess := sessionFromSnapshot(snap.Inbound)
	outSess := sessionFromSnapshot(snap.Outbound)
	a.InboundSession.Set(inSess)
	a.OutboundSession.Set(outSess)

	a.PendingAuth.Set(snap.PendingAuth)
	a.Authorization.Set(snap.PendingAuth != nil)
	if snap.PendingAuth != nil {
		a.LiveAuthCountdown.Set(fmt.Sprintf("00:%02d", snap.PendingAuth.RemainingSeconds))
	}

	newIn := inSess != nil && inSess.ID != a.lastInboundID
	newOut := outSess != nil && outSess.ID != a.lastOutboundID
	if inSess != nil {
		a.lastInboundID = inSess.ID
	} else {
		a.lastInboundID = ""
	}
	if outSess != nil {
		a.lastOutboundID = outSess.ID
	} else {
		a.lastOutboundID = ""
	}
	if newIn {
		a.ActiveDirection.Set(session.DirectionInbound)
		a.userBrowsingHome = false
		a.syncControlsFromSession(inSess)
	} else if newOut {
		a.ActiveDirection.Set(session.DirectionOutbound)
		a.userBrowsingHome = false
	}

	if a.ActiveDirection.Peek() == session.DirectionInbound && inSess == nil && outSess != nil {
		a.ActiveDirection.Set(session.DirectionOutbound)
	} else if a.ActiveDirection.Peek() == session.DirectionOutbound && outSess == nil && inSess != nil {
		a.ActiveDirection.Set(session.DirectionInbound)
		a.syncControlsFromSession(inSess)
	}

	// Update high-frequency telemetry for the currently focused session.
	focusedRaw := inSess
	if a.ActiveDirection.Peek() == session.DirectionOutbound {
		if outSess != nil {
			focusedRaw = outSess
		}
	} else if inSess == nil {
		focusedRaw = outSess
	}
	if focusedRaw != nil {
		a.updateLiveTelemetry(focusedRaw)
	}

	if snap.LastResult != nil && !snap.LastResult.OccurredAt.Equal(a.lastResultTime) {
		a.lastResultTime = snap.LastResult.OccurredAt
		a.LastResult.Set(snap.LastResult)
		if a.Page.Peek() != "settings" {
			a.userBrowsingHome = false
			a.Page.Set("result")
		}
		return
	}

	curPage := a.Page.Peek()
	if curPage == "settings" || curPage == "result" {
		return
	}

	focused := focusedRaw

	if focused == nil {
		if curPage == "pending" || curPage == "connecting" || curPage == "connected" || curPage == "interrupted" {
			a.Page.Set("home")
		}
		return
	}

	if a.userBrowsingHome && (curPage == "home" || curPage == "configure") {
		return
	}

	switch focused.State {
	case session.StatePending:
		if curPage != "pending" {
			a.Page.Set("pending")
		}
	case session.StateConnecting:
		if curPage != "connecting" {
			a.Page.Set("connecting")
		}
	case session.StateConnected:
		if curPage != "connected" {
			a.syncControlsFromSession(focused)
			a.Page.Set("connected")
		}
	case session.StateInterrupted:
		if curPage != "interrupted" {
			a.Page.Set("interrupted")
		}
	}
}

func (a *App) updateLiveTelemetry(s *Session) {
	if s == nil {
		return
	}
	a.LiveDuration.Set(s.Duration)
	a.LiveRTT.Set(s.RTT)
	a.LivePacketLoss.Set(s.PacketLoss)
	a.LiveBufferDepth.Set(fmt.Sprintf("缓冲 %d ms", s.BufferDepthMs))
	a.LiveRate.Set(s.Rate)
	a.LiveTotal.Set("累计 " + s.Total)
	a.LiveLevels.Set(s.Levels)
	a.LivePendingCountdown.Set(fmt.Sprintf("剩余 00:%02d", s.PendingRemainingSec))
}

func (a *App) syncControlsFromSession(s *Session) {
	if s == nil || s.Direction != session.DirectionInbound {
		return
	}
	a.Gain.Set(s.GainDB)
	a.Muted.Set(s.Muted)
}

// SetInboundGain applies the user's live gain adjustment to the inbound audio route.
func (a *App) SetInboundGain(gainDB float64) {
	if a.Manager == nil {
		return
	}
	a.Manager.SetGain(session.DirectionInbound, gainDB)
}

// ToggleInboundMute toggles mute on the inbound audio route.
func (a *App) ToggleInboundMute() {
	muted := !a.Muted.Peek()
	a.Muted.Set(muted)
	if a.Manager == nil {
		return
	}
	a.Manager.SetMuted(session.DirectionInbound, muted)
}

func (a *App) UpdateDisplayName() {
	v := a.DisplayName.Peek()
	if v == "" || a.Manager == nil {
		return
	}
	go a.Manager.UpdateDisplayName(v)
}

func (a *App) UpdateInputDevice() {
	v := a.InputDevice.Peek()
	if v == "" || v == "未检测到麦克风" || a.Manager == nil {
		return
	}
	go func() {
		_ = a.Manager.SetInputDevice(v)
	}()
}

func (a *App) UpdateDiscoveryEnabled() {
	if a.Manager == nil {
		return
	}
	v := a.DiscoveryEnabled.Peek()
	go a.Manager.SetDiscoveryEnabled(v)
}

func (a *App) UpdateAutoReconnect() {
	if a.Manager == nil {
		return
	}
	v := a.AutoReconnect.Peek()
	go a.Manager.SetAutoReconnect(v)
}

func (a *App) SetAutoAcceptLAN(enabled bool) {
	a.AutoAcceptLAN.Set(enabled)
	a.UpdateAutoAcceptLAN()
}

func (a *App) UpdateAutoAcceptLAN() {
	if a.Manager == nil {
		return
	}
	v := a.AutoAcceptLAN.Peek()
	a.Manager.SetAutoAcceptLAN(v)
	if v {
		a.toast("已开启：将自动接受同局域网的连接请求")
	} else {
		a.toast("已关闭：收到连接请求时将需要手动确认")
	}
}

// FocusedSession returns the currently focused active session (reactive via Get).
func (a *App) FocusedSession() *Session {
	dir := a.ActiveDirection.Get()
	if dir == session.DirectionOutbound {
		if s := a.OutboundSession.Get(); s != nil {
			return s
		}
		return a.InboundSession.Get()
	}
	if s := a.InboundSession.Get(); s != nil {
		return s
	}
	return a.OutboundSession.Get()
}

// FocusSession switches the UI to show the active session for dir ("in" or "out").
func (a *App) FocusSession(dir string) {
	a.ActiveDirection.Set(dir)
	a.userBrowsingHome = false
	var target *Session
	if a.Manager != nil {
		snap := a.Manager.Snapshot()
		if dir == session.DirectionOutbound {
			target = sessionFromSnapshot(snap.Outbound)
		} else {
			target = sessionFromSnapshot(snap.Inbound)
		}
	}
	if target == nil {
		if dir == session.DirectionOutbound {
			target = a.OutboundSession.Peek()
		} else {
			target = a.InboundSession.Peek()
		}
	}
	if target == nil {
		a.Page.Set("home")
		return
	}
	a.syncControlsFromSession(target)
	a.updateLiveTelemetry(target)
	switch target.State {
	case session.StatePending:
		a.Page.Set("pending")
	case session.StateConnecting:
		a.Page.Set("connecting")
	case session.StateInterrupted:
		a.Page.Set("interrupted")
	default:
		a.Page.Set("connected")
	}
}

func (a *App) toast(message string) {
	if message == "" {
		return
	}
	ui.Current().Toast(message)
}

func (a *App) toastAsync(message string) {
	if message == "" || a.Window == nil {
		return
	}
	a.Window.Update(func() {
		a.toast(message)
	})
}

func (a *App) RefreshDevices() {
	if a.Refreshing.Peek() {
		return
	}
	if !a.DiscoveryEnabled.Peek() {
		a.toast("自动发现已关闭，请手动输入 IP")
		return
	}
	a.Refreshing.Set(true)
	go func() {
		_ = a.Manager.RefreshDevices()
		time.Sleep(1200 * time.Millisecond)
		if a.Window != nil {
			a.Window.Update(func() {
				a.Refreshing.Set(false)
				a.toast("已刷新局域网设备列表")
			})
		}
	}()
}

func (a *App) RefreshDiagnostics() {
	if a.DriverCheck.Peek() == "checking" {
		return
	}
	a.DriverCheck.Set("checking")
	go func() {
		diag := a.Manager.RefreshDiagnostics()
		if a.Window != nil {
			a.Window.Update(func() {
				a.DriverCheck.Set("ready")
				if diag.MicReady() && diag.VirtualReady() && diag.PermissionState != audio.PermissionDenied {
					a.toast("检测完成：麦克风、权限和虚拟声卡均可用")
				} else if !diag.VirtualReady() {
					a.toast("检测完成：" + diag.VirtualDriverDetail)
				} else if diag.PermissionState == audio.PermissionDenied {
					a.toast("检测完成：" + diag.PermissionDetail)
				} else {
					a.toast("检测完成，请查看各项状态")
				}
			})
		}
	}()
}

func (a *App) OpenVirtualInstallPage() {
	url := a.Diagnostics.Peek().VirtualInstallURL
	if url == "" {
		url = audio.VirtualDriverInstallURL()
	}
	if err := mygo.Shell.OpenExternal(url); err != nil {
		a.toast("无法打开浏览器：" + err.Error())
	}
}

func (a *App) RequestOrOpenMicPermission() {
	diag := a.Diagnostics.Peek()
	if diag.PermissionState == audio.PermissionDenied {
		if err := audio.OpenMicrophoneSettings(); err != nil {
			a.toast("无法打开系统权限设置：" + err.Error())
		}
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		_, detail, _ := audio.RequestMicrophonePermission(ctx)
		a.Manager.RefreshDiagnostics()
		a.toastAsync(detail)
	}()
}

func (a *App) OpenDevice(device Device) {
	target := device
	a.Target.Set(&target)
	if a.InboundSession.Peek() != nil && a.OutboundSession.Peek() == nil {
		a.Direction.Set(session.DirectionOutbound)
	} else {
		a.Direction.Set(session.DirectionInbound)
	}
	if a.Diagnostics.Peek().VirtualReady() {
		a.ReceiveMode.Set("virtual")
	} else {
		a.ReceiveMode.Set("speakers")
	}
	a.ManualOpen.Set(false)
	a.userBrowsingHome = true
	a.Page.Set("configure")
}

func (a *App) Home() {
	a.userBrowsingHome = true
	a.Manager.ClearResult()
	a.LastResult.Set(nil)
	a.Target.Set(nil)
	a.ManualOpen.Set(false)
	a.Page.Set("home")
	a.PreviousPage.Set("home")
}

func (a *App) SendRequest() {
	peer := a.Target.Peek()
	if peer == nil {
		return
	}
	dir := a.Direction.Peek()
	mode := a.ReceiveMode.Peek()
	peerCopy := peer.toPeer()

	go func() {
		if err := a.Manager.StartSession(peerCopy, dir, mode); err != nil {
			a.toastAsync(err.Error())
		}
	}()
}

func (a *App) CancelPending() {
	dir := a.ActiveDirection.Peek()
	go func() {
		a.Manager.CancelPending(dir)
		a.toastAsync("请求已取消，未启动音频")
	}()
	a.Home()
}

func (a *App) StopActiveSession() {
	dir := a.ActiveDirection.Peek()
	go func() {
		a.Manager.StopSession(dir)
		if dir == session.DirectionOutbound {
			a.toastAsync("共享已停止，麦克风已关闭")
		} else {
			a.toastAsync("接收已停止，音频输出已关闭")
		}
	}()
}

func (a *App) ResumeActiveSession() {
	dir := a.ActiveDirection.Peek()
	a.Manager.ResumeNow(dir)
	a.toast("正在尝试重新连接…")
}

func (a *App) RespondAuth(accept bool) {
	auth := a.PendingAuth.Peek()
	if auth == nil {
		return
	}
	a.Authorization.Set(false)
	a.Manager.RespondToAuthorization(auth.RequestID, accept)
}

func (a *App) Retry() {
	if res := a.LastResult.Peek(); res != nil {
		dev := deviceFromPeer(res.Peer)
		a.Manager.ClearResult()
		a.LastResult.Set(nil)
		a.OpenDevice(dev)
		a.Direction.Set(res.Direction)
		a.ReceiveMode.Set(res.ReceiveMode)
		return
	}
	a.Home()
}

func (a *App) OpenSettings() {
	if a.Page.Peek() != "settings" {
		a.PreviousPage.Set(a.Page.Peek())
	}
	a.Page.Set("settings")
	go a.Manager.RefreshDiagnostics()
}

func (a *App) CloseSettings() {
	page := a.PreviousPage.Peek()
	if page == "" || page == "settings" {
		page = "home"
	}
	a.Page.Set(page)
}

func virtualDriverName() string {
	return audio.DefaultVirtualDriverName()
}

func virtualInputName() string {
	return audio.DefaultVirtualInputName()
}

func formatPorts(audioPort, controlPort int) string {
	return fmt.Sprintf("UDP %d / TCP %d", audioPort, controlPort)
}
