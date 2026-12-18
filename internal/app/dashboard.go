package app

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) homePage() {
	ui.Column().Style(viewStyle).Children(func() {
		pageHeading("附近设备", "选择一台电脑，使用它的麦克风，或把本机麦克风分享给它。")
		ui.Row().Style(s.Width(s.Fill), s.Gap(7), s.Padding(18, 0, 0)).Children(func() {
			ui.Dynamic(func() {
				if a.DiscoveryEnabled.Get() {
					statusDot(successText)
					ui.Text("同一局域网 · 1 台在线").Style(s.FontSize(11), muted)
				} else {
					statusDot(s.Hex("#9CABB2"))
					ui.Text("自动发现已关闭，可手动输入 IP").Style(s.FontSize(11), muted)
				}
			})
			ui.Spacer()
			ui.Button("").Label("刷新设备列表").Tooltip("刷新设备列表").Style(iconButton).OnClick(a.RefreshDevices).Children(func() {
				icon(refreshIcon, 16)
			})
		})
		ui.Dynamic(func() {
			if !a.DiscoveryEnabled.Get() {
				return
			}
			ui.Column().Style(s.Width(s.Fill), s.Margin(12, 0, 0), s.BorderWidth(1, 0, 0, 0), s.BorderColor(line)).Children(func() {
				for _, device := range a.Devices.Get() {
					a.deviceRow(device)
				}
			})
		})
		ui.Column().Style(s.Width(s.Fill), s.Padding(15, 0, 0)).Children(func() {
			ui.Button("").Style(manualButton).OnClick(func() { a.ManualOpen.Set(true) }).Children(func() {
				icon(plusIcon, 15)
				ui.Text("手动输入 IP")
			})
		})
		privacyNote("对方同意后才会采集和传输声音")
	})
}

func (a *App) deviceRow(device Device) {
	ui.Button("").Label(device.Name+"，"+device.Platform+"，"+device.IP).Disabled(!device.Online).Style(
		s.Width(s.Fill), s.MinHeight(76), s.Padding(14, 4), s.Gap(13), s.Justify(s.Start),
		s.Background(s.Transparent), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Hex("#D5E0E5")),
		s.Hover(s.Background(s.Hex("#EDF4F6"))),
	).OnClick(func() { a.OpenDevice(device) }).Children(func() {
		ui.Box().Style(s.Width(43), s.Height(43), s.NoShrink(true), s.Radius(10), s.Align(s.Center), s.Justify(s.Center), s.Background(s.Hex("#F3F8F9")), s.TextColor(navy), s.BorderWidth(1), s.BorderColor(s.Hex("#B8CAD2"))).Children(func() {
			if device.Platform == "macOS" {
				icon(laptopIcon, 21)
			} else {
				icon(monitorIcon, 21)
			}
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Start), s.Gap(5)).Children(func() {
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Text(device.Name).Style(s.FontSize(14), bold, oneLine)
				if device.Online {
					statusDot(successText)
				} else {
					statusDot(s.Hex("#9CABB2"))
				}
			})
			ui.Text(device.Platform + " · " + device.IP).Style(small)
		})
		if device.Online {
			ui.Text("在线").Style(s.FontSize(11), muted)
			icon(chevronIcon, 15)
		} else {
			ui.Text("离线").Style(s.FontSize(11), muted)
		}
	})
}

func (a *App) configurePage() {
	peer := a.Target.Peek()
	if peer == nil {
		a.homePage()
		return
	}
	ui.Column().Style(viewStyle).Children(func() {
		backRow("附近设备", a.Home)
		pageHeading(peer.Name, peer.Platform+" · "+peer.IP+" · 在线")
		sectionLabel("选择音频方向")
		ui.Dynamic(func() {
			direction := a.Direction.Get()
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Start)).Children(func() {
				directionOption(a.Direction, "in", "使用它的麦克风", peer.Name+" → "+a.DisplayName.Peek(), arrowDownIcon, direction == "in")
				directionOption(a.Direction, "out", "分享本机麦克风", a.DisplayName.Peek()+" → "+peer.Name, arrowUpIcon, direction == "out")
			})
		})
		ui.Dynamic(func() {
			if a.Direction.Get() == "out" {
				ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Padding(19, 0, 0)).Children(func() {
					ui.Text("本机麦克风").Style(fieldLabel)
					ui.Select(a.InputDevice, []string{"内置麦克风", "USB Audio Device", "外置声卡 · 输入 1"}).Label("本机麦克风").Style(s.Width(s.Fill))
				})
			}
		})
		ui.Dynamic(func() {
			direction := a.Direction.Get()
			mode := a.ReceiveMode.Get()
			receiverName := a.DisplayName.Peek()
			virtualName := virtualDriverName()
			if direction == "out" {
				receiverName = peer.Name
				virtualName = "BlackHole 2ch"
			}
			ui.Text(func() string {
				if direction == "in" {
					return "这台电脑如何使用声音"
				}
				return receiverName + " 如何使用声音"
			}).Style(fieldLabel, s.Padding(24, 0, 10))
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				modeOption(a.ReceiveMode, "virtual", "作为虚拟麦克风", "通过 "+virtualName+" 供 Typeless、Zoom 等应用使用", mode == "virtual")
				modeOption(a.ReceiveMode, "speakers", "仅通过扬声器试听", "直接使用 "+receiverName+" 的扬声器，不需要虚拟声卡", mode == "speakers")
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(7), s.Padding(15, 0, 0)).Children(func() {
				ui.Box().Style(s.TextColor(successText)).Children(func() { icon(checkIcon, 15) })
				if mode == "virtual" {
					ui.Text(virtualName+" 已就绪 · 48 kHz").Style(s.FontSize(11), s.TextColor(successText))
				} else {
					ui.Text(receiverName+" 默认扬声器已就绪").Style(s.FontSize(11), s.TextColor(successText))
				}
			})
		})
		ui.Column().Style(s.Width(s.Fill), s.Padding(25, 0, 0)).Children(func() {
			ui.Button(func() string {
				if a.Direction.Get() == "in" {
					return "请求使用麦克风"
				}
				return "请求分享麦克风"
			}).Style(primaryButton, s.Width(s.Fill)).OnClick(a.SendRequest).Children(func() {
				icon(arrowRightIcon, 16)
			})
		})
		ui.Text(func() string {
			if a.Direction.Get() == "in" {
				return peer.Name + " 只会在对方同意后启动采集"
			}
			return a.DisplayName.Peek() + " 只会在对方同意后启动采集"
		}).Style(s.FontSize(11), muted, s.TextAlign(s.Center), s.Padding(20, 0, 0))
	})
}

func directionOption(selected *ui.Signal[string], value, title, description string, image *ui.SVG, active bool) {
	style := s.Of(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MinHeight(74), s.Padding(12), s.Gap(9), s.Justify(s.Start), s.Align(s.Center), s.Background(paper), s.TextColor(s.Hex("#496A7B")), s.BorderWidth(1), s.BorderColor(s.Hex("#B8CAD2")), s.Radius(9))
	if active {
		style = s.Of(style, s.Padding(11), s.Background(s.Hex("#E4EEF2")), s.TextColor(navy), s.BorderWidth(2), s.BorderColor(navy))
	}
	ui.Button("").Label(title).Style(style).OnClick(func() { selected.Set(value) }).Children(func() {
		icon(image, 20)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Start), s.Gap(4)).Children(func() {
			ui.Text(title).Style(s.FontSize(12), bold)
			ui.Text(description).Style(s.FontSize(10), muted, s.LineHeight(1.4))
		})
	})
}

func modeOption(selected *ui.Signal[string], value, title, description string, active bool) {
	style := s.Of(s.Width(s.Fill), s.Padding(13), s.Gap(10), s.Justify(s.Start), s.Align(s.Start), s.Background(paper), s.BorderWidth(1), s.BorderColor(s.Hex("#BACBD3")), s.Radius(8))
	if active {
		style = s.Of(style, s.Padding(12), s.Background(s.Hex("#EDF4F6")), s.BorderWidth(2), s.BorderColor(navy))
	}
	ui.Button("").Label(title).Style(style).OnClick(func() { selected.Set(value) }).Children(func() {
		ui.Box().Style(s.Width(17), s.Height(17), s.NoShrink(true), s.Radius(999), s.Background(paper), s.BorderWidth(1), s.BorderColor(s.Hex("#91A8B3")), s.Align(s.Center), s.Justify(s.Center), s.When(active, s.BorderColor(navy))).Children(func() {
			if active {
				ui.Box().Style(s.Width(9), s.Height(9), s.Radius(999), s.Background(navy))
			}
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Start), s.Gap(4)).Children(func() {
			ui.Text(title).Style(s.FontSize(12), bold)
			ui.Text(description).Style(s.FontSize(10), muted, s.LineHeight(1.45))
		})
	})
}

func (a *App) pendingPage() {
	session := a.Session.Peek()
	if session == nil {
		a.homePage()
		return
	}
	ui.Column().Style(viewStyle).Children(func() {
		pageHeading("等待 "+session.Peer.Name+" 同意", "对方接受后，才会开始采集和发送音频。")
		statusLine("授权请求已送达", warningText, s.Hex("#AE781E"))
		routeSheet(session)
		requestMeta("请求 "+session.ID, "剩余 00:30")
		ui.Text("音频方向与接收用途已锁定。拒绝、取消或超时都不会启动麦克风。").Style(lead, s.FontSize(12), s.Padding(22, 0, 0))
		ui.Row().Style(s.Width(s.Fill), s.Gap(9), s.Padding(28, 0, 0)).Children(func() {
			ui.Button("返回设备列表").Style(quietButton).OnClick(a.Home)
			ui.Spacer()
			ui.Button("取消请求").Style(buttonBase).OnClick(func() {
				a.Home()
				a.toast("请求已取消，未启动音频")
			})
		})
		previewControls(
			previewAction{Label: "对端授权", OnClick: func() { a.Authorization.Set(true) }},
			previewAction{Label: "超时", OnClick: func() { a.FinishWithResult("timeout") }},
			previewAction{Label: "忙碌", OnClick: func() { a.FinishWithResult("busy") }},
		)
	})
}

func (a *App) connectingPage() {
	session := a.Session.Peek()
	if session == nil {
		a.homePage()
		return
	}
	ui.Column().Style(viewStyle).Children(func() {
		ui.Box().Style(s.Width(80), s.Height(80), s.AlignSelf(s.Center), s.Align(s.Center), s.Justify(s.Center), s.Radius(999), s.Background(s.Hex("#EDF3F5")), s.TextColor(action), s.BorderWidth(1), s.BorderColor(s.Hex("#AAC0CA")), s.Margin(20, 0, 25)).Children(func() {
			icon(wifiIcon, 33)
		})
		ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(9)).Children(func() {
			ui.Text("授权通过，正在连接").Style(pageTitle, s.TextAlign(s.Center))
			if session.Direction == "out" {
				ui.Text("正在打开本机麦克风并建立音频通道。").Style(lead, s.TextAlign(s.Center))
			} else {
				ui.Text("正在打开接收设备并等待实时音频。").Style(lead, s.TextAlign(s.Center))
			}
		})
		routeSheet(session)
		requestMeta("请求 "+session.ID, "48 kHz · mono")
	})
}

func (a *App) connectedPage() {
	session := a.Session.Peek()
	if session == nil {
		a.homePage()
		return
	}
	isSender := session.Direction == "out"
	ui.Column().Style(viewStyle).Children(func() {
		if isSender {
			pageHeading("正在与 "+session.Peer.Name+" 共享", "本机声音正在通过局域网发送到对端。")
		} else if session.ReceiveMode == "speakers" {
			pageHeading(session.Peer.Name+" 的麦克风已接入", "远端声音正在通过本机扬声器播放。")
		} else {
			pageHeading(session.Peer.Name+" 的麦克风已接入", "远端麦克风已经成为这台电脑的音频输入。")
		}
		ui.Row().Style(s.Gap(7), s.Padding(16, 0, 0)).Children(func() {
			statusDot(successText)
			ui.Text("已连接 · "+session.Duration).Style(s.FontSize(12), s.TextColor(successText), bold)
		})
		if isSender {
			ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Padding(14, 0, 0)).Children(func() {
				ui.Text("本机麦克风").Style(fieldLabel)
				ui.Select(a.InputDevice, []string{"内置麦克风", "USB Audio Device", "外置声卡 · 输入 1"}).Label("本机麦克风").Style(s.Width(s.Fill))
			})
		}
		routeSheet(session)
		a.audioLevel(isSender)
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Padding(18, 0, 0)).Children(func() {
			stat(session.RTT, "网络 RTT")
			stat(session.PacketLoss, "丢包")
			stat(session.Format, "16-bit · mono")
			stat(session.Rate, "累计 "+session.Total)
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Padding(18, 0, 0)).Children(func() {
			ui.Button("").Label("静音").Style(iconButton).OnClick(func() { a.Muted.Set(!a.Muted.Peek()) }).Children(func() {
				ui.Dynamic(func() {
					if a.Muted.Get() {
						icon(muteIcon, 18)
					} else {
						icon(speakerIcon, 18)
					}
				})
			})
			ui.Slider(a.Gain, -24, 24).Label("增益，0 dB 为原始音量").Style(s.Grow(1))
			ui.Text(func() string { return formatGain(a.Gain.Get()) }).Style(s.FontSize(11), muted, s.Width(48), s.TextAlign(s.End))
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Padding(20, 0, 0)).Children(func() {
			ui.Button("设备检查").Style(quietButton).OnClick(a.OpenSettings)
			ui.Button("模拟断线").Style(quietButton).OnClick(func() { a.Page.Set("interrupted") })
			ui.Spacer()
			label := "停止使用"
			if isSender {
				label = "停止共享"
			}
			ui.Button(label).Style(dangerButton).OnClick(func() {
				a.Home()
				a.toast("连接已停止，麦克风已关闭 · 界面演示")
			})
		})
	})
}

func (a *App) interruptedPage() {
	session := a.Session.Peek()
	if session == nil {
		a.homePage()
		return
	}
	ui.Column().Style(viewStyle).Children(func() {
		resultSymbol(wifiIcon, warningText, warningSoft, s.Hex("#D6BB88"))
		ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(9)).Children(func() {
			ui.Text("音频传输已中断").Style(pageTitle, s.TextAlign(s.Center))
			ui.Text("当前输出静音。两端均允许自动重连，正在保留本次授权并尝试恢复。").Style(lead, s.TextAlign(s.Center))
		})
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Gap(7), s.Padding(16, 0, 0)).Children(func() {
			statusDot(s.Hex("#AE781E"))
			ui.Text("网络暂时不可用").Style(s.FontSize(12), s.TextColor(warningText), bold)
		})
		routeSheet(session)
		requestMeta("请求 "+session.ID, "主动停止后不自动重启")
		ui.Row().Style(s.Width(s.Fill), s.Gap(9), s.Padding(24, 0, 0)).Children(func() {
			ui.Button("停止连接").Style(dangerButton).OnClick(a.Home)
			ui.Spacer()
			ui.Button("").Style(primaryButton).OnClick(func() {
				a.Page.Set("connected")
				a.toast("网络与音频连接已恢复 · 界面演示")
			}).Children(func() {
				icon(refreshIcon, 15)
				ui.Text("立即恢复")
			})
		})
	})
}

func (a *App) resultPage() {
	session := a.Session.Peek()
	if session == nil {
		a.homePage()
		return
	}
	result := a.Result.Peek()
	title := "对方拒绝了这次请求"
	copy := "没有采集或发送任何音频。你可以返回设备列表，或修改设置后重新发起。"
	image := closeIcon
	if result == "timeout" {
		title = "授权请求已超时"
		copy = "对方在 30 秒内没有回应。麦克风没有启动，你可以重新发送请求。"
		image = clockIcon
	} else if result == "busy" {
		title = "对方暂时无法处理请求"
		copy = "对端正在处理另一条同方向会话。请稍等片刻，再重新发起连接。"
		image = alertIcon
	}
	ui.Column().Style(viewStyle).Children(func() {
		resultSymbol(image, dangerText, s.Hex("#F9EAE7"), s.Hex("#C4A39E"))
		ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(9)).Children(func() {
			ui.Text(title).Style(pageTitle, s.TextAlign(s.Center))
			ui.Text(copy).Style(lead, s.TextAlign(s.Center))
		})
		routeSheet(session)
		requestMeta("请求 "+session.ID, "未开始音频传输")
		ui.Row().Style(s.Width(s.Fill), s.Gap(9), s.Padding(24, 0, 0)).Children(func() {
			ui.Button("返回设备列表").Style(buttonBase).OnClick(a.Home)
			ui.Spacer()
			ui.Button("重新发起").Style(primaryButton).OnClick(a.Retry)
		})
	})
}

func routeSheet(session *Session) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(0), s.Margin(20, 0, 0), s.BorderWidth(1, 0, 1, 0), s.BorderColor(line)).Children(func() {
		routeRow(session.Source, session.SourceDetail, "声音来源", micIcon)
		ui.Divider()
		destinationIcon := arrowRightIcon
		if session.ReceiveMode == "speakers" {
			destinationIcon = speakerIcon
		}
		routeRow(session.Output, session.OutputDetail, "接收位置", destinationIcon)
	})
}

func routeRow(title, detail, tag string, image *ui.SVG) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Padding(16, 0)).Children(func() {
		ui.Box().Style(s.Width(39), s.Height(39), s.NoShrink(true), s.Radius(10), s.Align(s.Center), s.Justify(s.Center), s.Background(s.Hex("#F3F8F9")), s.TextColor(action), s.BorderWidth(1), s.BorderColor(s.Hex("#B8CAD2"))).Children(func() {
			icon(image, 20)
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Start), s.Gap(5)).Children(func() {
			ui.Text(title).Style(s.FontSize(13), bold)
			ui.Text(detail).Style(small)
		})
		ui.Text(tag).Style(s.FontSize(10), muted, oneLine)
	})
}

func requestMeta(left, right string) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Padding(12, 0), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Hex("#A9BDC5"))).Children(func() {
		ui.Text(left).Style(s.FontSize(11), muted)
		ui.Spacer()
		ui.Text(right).Style(s.FontSize(12), bold)
	})
}

func statusLine(text string, foreground, dot s.Color) {
	ui.Row().Style(s.Gap(7), s.Padding(16, 0, 0)).Children(func() {
		statusDot(dot)
		ui.Text(text).Style(s.FontSize(12), s.TextColor(foreground), bold)
	})
}

func resultSymbol(image *ui.SVG, foreground, background, border s.Color) {
	ui.Box().Style(s.Width(64), s.Height(64), s.AlignSelf(s.Center), s.Align(s.Center), s.Justify(s.Center), s.Radius(999), s.Background(background), s.TextColor(foreground), s.BorderWidth(1), s.BorderColor(border), s.Margin(28, 0, 22)).Children(func() {
		icon(image, 29)
	})
}

func (a *App) audioLevel(isSender bool) {
	label := "远端输入电平"
	if isSender {
		label = "本机输入电平"
	}
	ui.Column().Style(s.Width(s.Fill), s.Padding(15, 0), s.Margin(20, 0, 0), s.BorderWidth(1, 0, 1, 0), s.BorderColor(line)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(0, 0, 9)).Children(func() {
			ui.Text(label).Style(s.FontSize(10), muted)
			ui.Spacer()
			ui.Dynamic(func() {
				if a.Muted.Get() {
					ui.Text("已静音").Style(s.FontSize(10), muted)
				} else {
					ui.Text("实时").Style(s.FontSize(10), muted)
				}
			})
		})
		ui.Dynamic(func() {
			muted := a.Muted.Get()
			heights := []float32{11, 23, 16, 33, 21, 39, 27, 15, 35, 42, 24, 13, 31, 20, 37, 24, 14, 28, 18, 39, 25, 15, 32, 20, 12, 27, 17, 34, 19, 12, 25, 16}
			ui.Row().Style(s.Width(s.Fill), s.Height(44), s.Gap(3), s.Align(s.Center)).Children(func() {
				for _, height := range heights {
					barHeight := height
					color := s.Color(s.Hex("#397A61"))
					if muted {
						barHeight = 4
						color = s.Hex("#9BAFB8")
					}
					ui.Box().Style(s.Grow(1), s.MaxWidth(5), s.Height(barHeight), s.MinHeight(4), s.Radius(3), s.Background(color))
				}
			})
		})
	})
}

func stat(value, label string) {
	ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Start), s.Gap(4)).Children(func() {
		ui.Text(value).Style(s.FontSize(14), bold, oneLine)
		ui.Text(label).Style(s.FontSize(10), muted, s.MaxLines(2))
	})
}

type previewAction struct {
	Label   string
	OnClick func()
}

func previewControls(actions ...previewAction) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Padding(16, 0, 0), s.Margin(22, 0, 0), s.BorderWidth(1, 0, 0, 0), s.BorderColor(line)).Children(func() {
		ui.Text("界面预览 · 模拟对端响应").Style(s.FontSize(10), muted)
		ui.Row().Style(s.Width(s.Fill), s.Gap(5), s.Wrap(true)).Children(func() {
			for _, action := range actions {
				ui.Button(action.Label).Style(quietButton, s.MinHeight(34), s.Padding(0, 9), s.FontSize(11)).OnClick(action.OnClick)
			}
		})
	})
}

func formatGain(gain float64) string {
	if gain > 0 {
		return fmt.Sprintf("+%.0f dB", gain)
	}
	return fmt.Sprintf("%.0f dB", gain)
}
