package app

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/h4rv9y/mic-link/internal/audio"
)

func (a *App) settingsPage() {
	ui.Column().Style(viewStyle).Children(func() {
		backRow("返回", a.CloseSettings)
		pageHeading("设置与设备检查", a.DisplayName.Peek()+" · "+a.Platform)
		settingsGroup("本机", func() {
			settingRow("显示名称", func() {
				ui.TextInput(a.DisplayName).Label("本机显示名称").Style(s.Width(210)).OnChange(a.UpdateDisplayName)
			})
			settingRow("默认麦克风", func() {
				ui.Select(a.InputDevice, a.InputOptions).Label("默认麦克风").Style(s.Width(210)).OnChange(a.UpdateInputDevice)
			})
		})
		settingsGroup("连接", func() {
			settingRow("自动发现附近设备", func() {
				ui.Switch(a.DiscoveryEnabled, "").Label("自动发现附近设备").OnChange(a.UpdateDiscoveryEnabled)
			})
			settingRow("网络恢复后自动重连", func() {
				ui.Switch(a.AutoReconnect, "").Label("网络恢复后自动重连").OnChange(a.UpdateAutoReconnect)
			})
			ui.Row().Style(settingRowStyle, s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Hex("#D8E3E7"))).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
					ui.Text("自动接受同局域网请求").Style(s.FontSize(12))
					ui.Dynamic(func() {
						if a.AutoAcceptLAN.Get() {
							ui.Text("已开启 · 同局域网设备可直接连接，非同局域网仍需确认").Style(s.FontSize(10), s.TextColor(infoText), s.LineHeight(1.4))
						} else {
							ui.Text("关闭 · 与首页开关实时同步，每次启动默认关闭").Style(s.FontSize(10), muted, s.LineHeight(1.4))
						}
					})
				})
				infoSwitch(a.AutoAcceptLAN, "自动接受同局域网请求", a.UpdateAutoAcceptLAN)
			})
			settingRow("音频 / 控制端口", func() {
				ui.Text(func() string {
					return formatPorts(a.AudioPort.Get(), a.ControlPort.Get())
				}).Style(s.FontSize(11), muted)
			})
		})
		settingsGroup("设备检查", func() {
			ui.Dynamic(func() {
				diag := a.Diagnostics.Get()

				// 1. Physical microphone check
				if diag.MicReady() {
					micCount := len(diag.PhysicalMics)
					if micCount > 0 {
						checkRowStatus(fmt.Sprintf("物理麦克风已就绪（检测到 %d 个设备）", micCount), "ok")
					} else {
						checkRowStatus("音频输入设备已就绪", "ok")
					}
				} else {
					checkRowStatus("未检测到可用的物理麦克风", "error")
				}

				// 2. Virtual driver check (BlackHole / VB-CABLE)
				if diag.VirtualReady() {
					checkRowStatus(diag.VirtualDriverDetail, "ok")
				} else if diag.VirtualDriverStatus == audio.DriverNotInstalled {
					checkRowStatus(diag.VirtualDriverDetail, "warn")
				} else {
					checkRowStatus(diag.VirtualDriverDetail, "error")
				}

				// 3. OS Microphone permission check
				switch diag.PermissionState {
				case audio.PermissionGranted:
					checkRowStatus(diag.PermissionDetail, "ok")
				case audio.PermissionDenied:
					ui.Row().Style(s.Width(s.Fill), s.MinHeight(39), s.Gap(8)).Children(func() {
						ui.Box().Style(s.TextColor(dangerText)).Children(func() { icon(alertIcon, 15) })
						ui.Text(diag.PermissionDetail).Style(s.Grow(1), s.FontSize(11), s.TextColor(dangerText), s.LineHeight(1.4))
						ui.Button("打开系统设置").Style(quietButton, s.MinHeight(30), s.Padding(0, 8), s.FontSize(11)).OnClick(a.RequestOrOpenMicPermission)
					})
				default:
					ui.Row().Style(s.Width(s.Fill), s.MinHeight(39), s.Gap(8)).Children(func() {
						ui.Box().Style(s.TextColor(warningText)).Children(func() { icon(alertIcon, 15) })
						ui.Text(diag.PermissionDetail).Style(s.Grow(1), s.FontSize(11), s.TextColor(warningText), s.LineHeight(1.4))
						ui.Button("请求权限").Style(quietButton, s.MinHeight(30), s.Padding(0, 8), s.FontSize(11)).OnClick(a.RequestOrOpenMicPermission)
					})
				}

				// 4. Control port listener status
				if errMsg := a.ControlListenError.Get(); errMsg != "" {
					checkRowStatus(errMsg, "error")
				} else {
					checkRowStatus(fmt.Sprintf("控制通道监听正常 · TCP %d", a.ControlPort.Get()), "ok")
				}
			})

			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Padding(16, 0, 4)).Children(func() {
				ui.Button("").Style(buttonBase, s.MinHeight(38), s.FontSize(11)).OnClick(a.OpenVirtualInstallPage).Children(func() {
					ui.Text("官方安装指引")
					icon(externalIcon, 13)
				})
				ui.Button(func() string {
					if a.DriverCheck.Get() == "checking" {
						return "正在检测…"
					}
					return "重新检测"
				}).Disabled(func() bool { return a.DriverCheck.Get() == "checking" }).Style(buttonBase, s.MinHeight(38), s.FontSize(11)).OnClick(a.RefreshDiagnostics).Children(func() {
					icon(refreshIcon, 13)
				})
			})
		})
	})
}

func settingsGroup(title string, body func()) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(23, 0, 0)).Children(func() {
		ui.Text(title).Style(s.FontSize(12), bold, s.TextColor(s.Hex("#496A7B")), s.Padding(0, 0, 8))
		body()
	})
}

func settingRow(label string, control func()) {
	ui.Row().Style(settingRowStyle, s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Hex("#D8E3E7"))).Children(func() {
		ui.Text(label).Style(s.Grow(1), s.FontSize(12))
		control()
	})
}

func checkRowStatus(label, level string) {
	color := s.Color(s.Hex("#395F50"))
	img := checkIcon
	switch level {
	case "warn":
		color = warningText
		img = alertIcon
	case "error":
		color = dangerText
		img = alertIcon
	}
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(39), s.Gap(8)).Children(func() {
		ui.Box().Style(s.TextColor(color)).Children(func() { icon(img, 15) })
		ui.Text(label).Style(s.Grow(1), s.FontSize(11), s.TextColor(color), s.LineHeight(1.4))
	})
}
