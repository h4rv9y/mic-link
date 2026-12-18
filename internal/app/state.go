package app

import (
	"runtime"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type Device struct {
	ID           string
	Name         string
	IP           string
	Platform     string
	Online       bool
	VirtualReady bool
}

type Session struct {
	Peer         Device
	Direction    string
	ReceiveMode  string
	ID           string
	Source       string
	SourceDetail string
	Output       string
	OutputDetail string
	Duration     string
	RTT          string
	PacketLoss   string
	Format       string
	Rate         string
	Total        string
}

type App struct {
	Window *mygo.Window

	Page         *ui.Signal[string]
	PreviousPage *ui.Signal[string]
	Devices      *ui.Signal[[]Device]
	Target       *ui.Signal[*Device]
	Session      *ui.Signal[*Session]
	Result       *ui.Signal[string]

	Direction     *ui.Signal[string]
	ReceiveMode   *ui.Signal[string]
	ManualOpen    *ui.Signal[bool]
	Authorization *ui.Signal[bool]

	Refreshing  *ui.Signal[bool]
	DriverCheck *ui.Signal[string]

	DisplayName      *ui.Signal[string]
	InputDevice      *ui.Signal[string]
	AutoReconnect    *ui.Signal[bool]
	DiscoveryEnabled *ui.Signal[bool]
	Gain             *ui.Signal[float64]
	Muted            *ui.Signal[bool]
}

func initialDevices() []Device {
	return []Device{
		{ID: "macbook", Name: "MacBook Pro", IP: "192.168.1.20", Platform: "macOS", Online: true, VirtualReady: true},
		{ID: "living-room", Name: "Living Room mini", IP: "192.168.1.48", Platform: "macOS", Online: false, VirtualReady: false},
	}
}

func New() *App {
	return &App{
		Page:             ui.NewSignal("home"),
		PreviousPage:     ui.NewSignal("home"),
		Devices:          ui.NewSignalFunc(initialDevices(), slices.Equal),
		Target:           ui.NewSignal[*Device](nil),
		Session:          ui.NewSignal[*Session](nil),
		Result:           ui.NewSignal(""),
		Direction:        ui.NewSignal("in"),
		ReceiveMode:      ui.NewSignal("virtual"),
		ManualOpen:       ui.NewSignal(false),
		Authorization:    ui.NewSignal(false),
		Refreshing:       ui.NewSignal(false),
		DriverCheck:      ui.NewSignal("idle"),
		DisplayName:      ui.NewSignal("Windows-PC"),
		InputDevice:      ui.NewSignal("内置麦克风"),
		AutoReconnect:    ui.NewSignal(true),
		DiscoveryEnabled: ui.NewSignal(true),
		Gain:             ui.NewSignal(0.0),
		Muted:            ui.NewSignal(false),
	}
}

func (a *App) toast(message string) {
	ui.Current().Toast(message)
}

func (a *App) later(delay time.Duration, fn func()) {
	time.AfterFunc(delay, func() {
		a.Window.Update(fn)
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
	a.later(700*time.Millisecond, func() {
		a.Refreshing.Set(false)
		a.toast("设备列表已刷新 · 演示数据")
	})
}

func (a *App) OpenDevice(device Device) {
	target := device
	a.Target.Set(&target)
	a.Direction.Set("in")
	a.ReceiveMode.Set("virtual")
	a.Session.Set(nil)
	a.Result.Set("")
	a.ManualOpen.Set(false)
	a.Page.Set("configure")
}

func (a *App) Home() {
	a.Page.Set("home")
	a.PreviousPage.Set("home")
	a.Target.Set(nil)
	a.Session.Set(nil)
	a.Result.Set("")
	a.Authorization.Set(false)
	a.ManualOpen.Set(false)
	a.Muted.Set(false)
	a.Gain.Set(0)
}

func (a *App) SendRequest() {
	peer := a.Target.Peek()
	if peer == nil {
		return
	}
	session := &Session{
		Peer:        *peer,
		Direction:   a.Direction.Peek(),
		ReceiveMode: a.ReceiveMode.Peek(),
		ID:          "ML-4821",
		Duration:    "00:01",
		RTT:         "18 ms",
		PacketLoss:  "0.0%",
		Format:      "48 kHz",
		Rate:        "96.0 kB/s",
		Total:       "96.0 kB",
	}
	if session.Direction == "in" {
		session.Source = peer.Name + " 的麦克风"
		session.SourceDetail = "MacBook 麦克风"
	} else {
		session.Source = a.DisplayName.Peek() + " 的麦克风"
		session.SourceDetail = a.InputDevice.Peek()
	}
	if session.ReceiveMode == "speakers" {
		if session.Direction == "in" {
			session.Output = a.DisplayName.Peek() + " 扬声器"
		} else {
			session.Output = peer.Name + " 扬声器"
		}
		session.OutputDetail = "本机扬声器试听 · 48 kHz"
	} else if session.Direction == "in" {
		session.Output = virtualDriverName()
		session.OutputDetail = virtualInputName() + " · 48 kHz"
	} else {
		session.Output = "BlackHole 2ch"
		session.OutputDetail = "BlackHole 2ch · 48 kHz"
	}
	a.Session.Set(session)
	a.Result.Set("")
	a.Page.Set("pending")
}

func (a *App) AcceptRequest() {
	session := a.Session.Peek()
	if session == nil {
		return
	}
	a.Authorization.Set(false)
	a.Page.Set("connecting")
	requestID := session.ID
	a.later(1100*time.Millisecond, func() {
		if a.Page.Peek() == "connecting" && a.Session.Peek() != nil && a.Session.Peek().ID == requestID {
			a.Page.Set("connected")
			a.toast("音频已连接 · 界面演示")
		}
	})
}

func (a *App) FinishWithResult(result string) {
	a.Authorization.Set(false)
	a.Result.Set(result)
	a.Page.Set("result")
}

func (a *App) Retry() {
	if session := a.Session.Peek(); session != nil {
		a.OpenDevice(session.Peer)
		return
	}
	a.Home()
}

func (a *App) OpenSettings() {
	if a.Page.Peek() != "settings" {
		a.PreviousPage.Set(a.Page.Peek())
	}
	a.Page.Set("settings")
}

func (a *App) CloseSettings() {
	page := a.PreviousPage.Peek()
	if page == "" || page == "settings" {
		page = "home"
	}
	a.Page.Set(page)
}

func (a *App) Reset() {
	a.Devices.Set(initialDevices())
	a.Refreshing.Set(false)
	a.DisplayName.Set("Windows-PC")
	a.InputDevice.Set("内置麦克风")
	a.AutoReconnect.Set(true)
	a.DiscoveryEnabled.Set(true)
	a.DriverCheck.Set("idle")
	a.Direction.Set("in")
	a.ReceiveMode.Set("virtual")
	a.Home()
	a.toast("已恢复初始界面状态")
}

func virtualDriverName() string {
	if runtime.GOOS == "darwin" {
		return "BlackHole 2ch"
	}
	return "VB-CABLE"
}

func virtualInputName() string {
	if runtime.GOOS == "darwin" {
		return "BlackHole 2ch"
	}
	return "CABLE Output"
}
