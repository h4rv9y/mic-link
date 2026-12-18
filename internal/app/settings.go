package app

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) settingsPage() {
	ui.Column().Style(viewStyle).Children(func() {
		backRow("返回", a.CloseSettings)
		pageHeading("设置与设备检查", a.DisplayName.Peek()+" · Windows")
		settingsGroup("本机", func() {
			settingRow("显示名称", func() {
				ui.TextInput(a.DisplayName).Label("本机显示名称").Style(s.Width(210))
			})
			settingRow("默认麦克风", func() {
				ui.Select(a.InputDevice, []string{"内置麦克风", "USB Audio Device", "外置声卡 · 输入 1"}).Label("默认麦克风").Style(s.Width(210))
			})
		})
		settingsGroup("连接", func() {
			settingRow("自动发现附近设备", func() {
				ui.Switch(a.DiscoveryEnabled, "").Label("自动发现附近设备")
			})
			settingRow("网络恢复后自动重连", func() {
				ui.Switch(a.AutoReconnect, "").Label("网络恢复后自动重连")
			})
			settingRow("音频 / 控制端口", func() {
				ui.Text("UDP 5000 / TCP 5001").Style(s.FontSize(11), muted)
			})
		})
		settingsGroup("设备检查", func() {
			checkRow("物理麦克风已就绪")
			checkRow(virtualDriverName() + " 输出可用 · 48 kHz")
			checkRow("麦克风权限已允许")
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Padding(16, 0, 4)).Children(func() {
				ui.Button("").Style(buttonBase, s.MinHeight(38), s.FontSize(11)).OnClick(func() {
					a.toast("界面预览：此处将打开 " + virtualDriverName() + " 官方安装页面")
				}).Children(func() {
					ui.Text("官方安装指引")
					icon(externalIcon, 13)
				})
				ui.Button(func() string {
					if a.DriverCheck.Get() == "checking" {
						return "正在检测…"
					}
					return "重新检测"
				}).Disabled(func() bool { return a.DriverCheck.Get() == "checking" }).Style(buttonBase, s.MinHeight(38), s.FontSize(11)).OnClick(func() {
					a.DriverCheck.Set("checking")
					a.later(900*time.Millisecond, func() {
						a.DriverCheck.Set("ready")
						a.toast("检测完成：麦克风、权限和虚拟声卡均可用")
					})
				}).Children(func() {
					icon(refreshIcon, 13)
				})
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Padding(22, 0, 4)).Children(func() {
			ui.Spacer()
			ui.Button("重置界面预览").Style(quietButton, s.MinHeight(36), s.FontSize(11)).OnClick(a.Reset)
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

func checkRow(label string) {
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(39), s.Gap(8)).Children(func() {
		ui.Box().Style(s.TextColor(s.Hex("#395F50"))).Children(func() { icon(checkIcon, 15) })
		ui.Text(label).Style(s.FontSize(11), s.TextColor(s.Hex("#395F50")))
	})
}
