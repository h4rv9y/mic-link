package app

import (
	"net/netip"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) manualIPDialog() {
	ui.DialogBase(a.ManualOpen, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Justify(s.End), s.Background(s.RGBA(23, 63, 95, 0.4)))
		panel.Label("手动添加设备").Style(s.Width(s.Fill), s.Padding(23, 25, 25), s.Gap(12), s.Radius(15, 15, 0, 0), s.Background(paper), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Hex("#9DB3BD")))
		address := ui.NewSignal("")
		errorText := ui.NewSignal("")
		connect := func() {
			ip := strings.TrimSpace(address.Peek())
			parsed, err := netip.ParseAddr(ip)
			if err != nil || !parsed.Is4() {
				errorText.Set("请输入有效的 IPv4 地址，例如 192.168.1.20。")
				return
			}
			for _, device := range a.Devices.Peek() {
				if device.IP == ip && device.Online {
					a.OpenDevice(device)
					a.toast("已通过 IP 找到 " + device.Name)
					return
				}
			}
			errorText.Set("未发现 " + ip + "。请检查地址，或输入 MacBook Pro 的 192.168.1.20。")
		}
		ui.Text("手动添加设备").Style(s.FontSize(20), bold)
		ui.Text("输入同一局域网内设备的 IPv4 地址。本演示可连接 MacBook Pro（192.168.1.20）。").Style(lead, s.FontSize(12), s.Padding(0, 0, 6))
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Text("设备 IP").Style(fieldLabel)
			ui.TextInput(address).Placeholder("例如 192.168.1.20").Keyboard(ui.KeyboardURL).OnSubmit(connect).Label("设备 IP").Style(s.Width(s.Fill))
			ui.Dynamic(func() {
				if errorText.Get() != "" {
					ui.Text(errorText.Get()).Style(s.FontSize(11), s.TextColor(dangerText), s.LineHeight(1.5))
				}
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(9), s.Padding(8, 0, 0)).Children(func() {
			ui.Button("取消").Style(buttonBase).OnClick(func() { a.ManualOpen.Set(false) })
			ui.Button("查找并连接").Style(primaryButton).OnClick(connect)
		})
	})
}

func (a *App) authorizationDialog() {
	ui.Dialog(a.Authorization, func(panel ui.Element) {
		session := a.Session.Peek()
		if session == nil {
			return
		}
		panel.Label("麦克风授权请求").Style(s.Width(450), s.Padding(26), s.Gap(16), s.Radius(12), s.Background(paper), s.BorderWidth(1), s.BorderColor(s.Hex("#9DB3BD")))
		ui.Box().Style(s.Width(42), s.Height(42), s.Radius(999), s.Align(s.Center), s.Justify(s.Center), s.TextColor(action), s.BorderWidth(1), s.BorderColor(s.Hex("#B6C8D0"))).Children(func() {
			icon(shieldIcon, 22)
		})
		incomingUse := session.Direction == "in"
		if incomingUse {
			ui.Text("允许 "+a.DisplayName.Peek()+"\n使用本机麦克风？").Style(s.FontSize(23), bold, s.LineHeight(1.35))
			ui.Text("对方将通过局域网接收这台电脑的声音。本次请求编号为 "+session.ID+"。").Style(lead, s.FontSize(12))
		} else {
			ui.Text("接受 "+a.DisplayName.Peek()+"\n共享的麦克风？").Style(s.FontSize(23), bold, s.LineHeight(1.35))
			ui.Text("对方将把本机麦克风实时发送到这台电脑。本次请求编号为 "+session.ID+"。").Style(lead, s.FontSize(12))
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(6), s.Padding(14, 0), s.BorderWidth(1, 0, 1, 0), s.BorderColor(line)).Children(func() {
			ui.Text(session.Source).Style(s.FontSize(12), bold)
			ui.Row().Style(s.Gap(7)).Children(func() {
				icon(arrowRightIcon, 15)
				ui.Text(session.Output).Style(s.FontSize(12), bold)
			})
			ui.Text("接收用途：" + session.Output + " · " + session.OutputDetail).Style(small)
		})
		ui.Text("仅在本次连接期间共享，任一端都可以随时停止。").Style(lead, s.FontSize(12))
		ui.Row().Style(s.Width(s.Fill), s.Gap(9), s.Padding(6, 0, 0)).Children(func() {
			ui.Button("拒绝").Style(buttonBase, s.Grow(1)).OnClick(func() { a.FinishWithResult("rejected") })
			label := "接受并开始接收"
			if incomingUse {
				label = "允许本次使用"
			}
			ui.Button(label).Style(primaryButton, s.Grow(1)).OnClick(a.AcceptRequest)
		})
	})
}
