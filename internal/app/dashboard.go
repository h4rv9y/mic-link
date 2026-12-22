package app

import (
	"fmt"
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/h4rv9y/mic-link/internal/audio"
	"github.com/h4rv9y/mic-link/internal/session"
)

func (a *App) homePage() {
	ui.Column().Style(viewStyle).Children(func() {
		pageHeading("附近设备", "选择一台电脑，使用它的麦克风，或把本机麦克风分享给它。")
		a.autoAcceptLANCard()
		a.activeSessionsBanner()
		ui.Row().Style(s.Width(s.Fill), s.Gap(7), s.Padding(18, 0, 0)).Children(func() {
			ui.Dynamic(func() {
				if !a.DiscoveryEnabled.Get() {
					statusDot(s.Hex("#9CABB2"))
					ui.Text("自动发现已关闭，可手动输入 IP").Style(s.FontSize(11), muted)
					return
				}
				if errMsg := a.DiscoveryError.Get(); errMsg != "" {
					statusDot(s.Hex("#AE781E"))
					ui.Text(errMsg).Style(s.FontSize(11), s.TextColor(warningText))
					return
				}
				onlineCount := 0
				for _, d := range a.Devices.Get() {
					if d.Online {
						onlineCount++
					}
				}
				statusDot(successText)
				if onlineCount > 0 {
					ui.Text(fmt.Sprintf("同一局域网 · %d 台在线", onlineCount)).Style(s.FontSize(11), muted)
				} else {
					ui.Text("正在搜索同一局域网内的 MicLink 设备…").Style(s.FontSize(11), muted)
				}
			})
			ui.Spacer()
			ui.Button("").Label("刷新设备列表").Tooltip("刷新设备列表").Disabled(a.Refreshing).Style(iconButton).OnClick(a.RefreshDevices).Children(func() {
				icon(refreshIcon, 16)
			})
		})
		ui.Dynamic(func() {
			devices := a.Devices.Get()
			if !a.DiscoveryEnabled.Get() && len(devices) == 0 {
				return
			}
			ui.Column().Style(s.Width(s.Fill), s.Margin(12, 0, 0), s.BorderWidth(1, 0, 0, 0), s.BorderColor(line)).Children(func() {
				if len(devices) == 0 {
					ui.Column().Style(s.Width(s.Fill), s.Padding(24, 8), s.Gap(6), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Hex("#D5E0E5"))).Children(func() {
						ui.Text("暂未发现附近设备").Style(s.FontSize(13), bold)
						ui.Text("请确认另一台电脑已启动 MicLink 且位于同一局域网，或直接手动输入 IP 连接。").Style(small, s.TextAlign(s.Center))
					})
					return
				}
				for _, device := range devices {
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
		ui.Dynamic(func() {
			if a.AutoAcceptLAN.Get() {
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Align(s.Center), s.Gap(6), s.Padding(26, 0, 2)).Children(func() {
					ui.Box().Style(s.TextColor(infoText)).Children(func() { icon(wifiIcon, 13) })
					ui.Text("同局域网设备可直接连接 · 非同局域网仍需手动同意").Style(s.FontSize(11), s.TextColor(infoText), s.TextAlign(s.Center), s.LineHeight(1.5))
				})
				return
			}
			privacyNote("对方同意后才会采集和传输声音")
		})
	})
}

func (a *App) autoAcceptLANCard() {
	ui.Dynamic(func() {
		on := a.AutoAcceptLAN.Get()
		bg := s.Hex("#EDF4F6")
		border := line
		iconBg := s.Hex("#E2EDF1")
		iconColor := navy
		descColor := mutedText
		cardIcon := shieldIcon
		descText := "关闭 · 收到请求时需手动点击同意"
		if on {
			bg = infoSoft
			border = infoBorder
			iconBg = infoIconBg
			iconColor = infoText
			descColor = infoText
			cardIcon = wifiIcon
			descText = "已开启 · 同局域网设备可直接连接"
		}
		ui.Row().Style(
			s.Width(s.Fill), s.Margin(18, 0, 0), s.Padding(13, 14), s.Gap(12), s.Align(s.Center),
			s.Radius(10), s.Background(bg), s.BorderWidth(1), s.BorderColor(border),
		).Children(func() {
			ui.Box().Style(
				s.Width(34), s.Height(34), s.NoShrink(true), s.Radius(8),
				s.Align(s.Center), s.Justify(s.Center),
				s.Background(iconBg), s.TextColor(iconColor),
			).Children(func() {
				icon(cardIcon, 18)
			})
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(7)).Children(func() {
					ui.Text("自动接受同局域网请求").Style(s.FontSize(13), bold, s.TextColor(navy), oneLine)
					if on {
						ui.Box().Style(
							s.Padding(2, 7), s.Radius(999),
							s.Background(infoPillBg), s.BorderWidth(1), s.BorderColor(infoBorder),
						).Children(func() {
							ui.Text("已开启").Style(s.FontSize(10), bold, s.TextColor(infoText), oneLine)
						})
					}
				})
				ui.Text(descText).Style(s.FontSize(11), s.TextColor(descColor), s.LineHeight(1.45))
			})
			infoSwitch(a.AutoAcceptLAN, "自动接受同局域网请求", a.UpdateAutoAcceptLAN)
		})
	})
}

func (a *App) activeSessionsBanner() {
	ui.Dynamic(func() {
		inSess := a.InboundSession.Get()
		outSess := a.OutboundSession.Get()
		if inSess == nil && outSess == nil {
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Padding(16, 0, 0)).Children(func() {
			ui.Text("当前会话").Style(fieldLabel)
			if inSess != nil {
				a.activeSessionChip(inSess, "正在使用 · "+inSess.Peer.Name)
			}
			if outSess != nil {
				a.activeSessionChip(outSess, "正在共享 · "+outSess.Peer.Name)
			}
		})
	})
}

func (a *App) activeSessionChip(sess *Session, title string) {
	dotColor := successText
	bg := successSoft
	border := s.Hex("#A8CAB9")
	if sess.State == session.StateInterrupted {
		dotColor = s.Hex("#AE781E")
		bg = warningSoft
		border = s.Hex("#D6BB88")
	} else if sess.State == session.StatePending || sess.State == session.StateConnecting {
		dotColor = action
		bg = soft
		border = line
	}
	dir := sess.Direction
	ui.Button("").Style(
		s.Width(s.Fill), s.MinHeight(46), s.Padding(10, 12), s.Gap(9), s.Justify(s.Start),
		s.Background(bg), s.BorderWidth(1), s.BorderColor(border), s.Radius(9),
	).OnClick(func() { a.FocusSession(dir) }).Children(func() {
		statusDot(dotColor)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Start), s.Gap(2)).Children(func() {
			ui.Text(title).Style(s.FontSize(12), bold, oneLine)
			ui.Text(sess.Source+" → "+sess.Output).Style(s.FontSize(10), muted, oneLine)
		})
		icon(chevronIcon, 15)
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
				directionOption(a.Direction, session.DirectionInbound, "使用它的麦克风", peer.Name+" → "+a.DisplayName.Peek(), arrowDownIcon, direction == session.DirectionInbound)
				directionOption(a.Direction, session.DirectionOutbound, "分享本机麦克风", a.DisplayName.Peek()+" → "+peer.Name, arrowUpIcon, direction == session.DirectionOutbound)
			})
		})
		ui.Dynamic(func() {
			if a.Direction.Get() == session.DirectionOutbound {
				ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Padding(19, 0, 0)).Children(func() {
					ui.Text("本机麦克风").Style(fieldLabel)
					ui.Select(a.InputDevice, a.InputOptions).Label("本机麦克风").Style(s.Width(s.Fill)).OnChange(a.UpdateInputDevice)
				})
				diag := a.Diagnostics.Get()
				if diag.PermissionState == audio.PermissionDenied {
					ui.Row().Style(s.Width(s.Fill), s.Gap(7), s.Padding(10, 0, 0)).Children(func() {
						ui.Box().Style(s.TextColor(dangerText)).Children(func() { icon(alertIcon, 15) })
						ui.Text(diag.PermissionDetail).Style(s.Grow(1), s.FontSize(11), s.TextColor(dangerText))
						ui.Button("打开权限设置").Style(quietButton, s.MinHeight(30), s.Padding(0, 8), s.FontSize(11)).OnClick(a.RequestOrOpenMicPermission)
					})
				}
			}
		})
		ui.Dynamic(func() {
			direction := a.Direction.Get()
			mode := a.ReceiveMode.Get()
			diag := a.Diagnostics.Get()
			receiverName := a.DisplayName.Peek()
			virtualName := diag.VirtualDriverName
			if virtualName == "" {
				virtualName = virtualDriverName()
			}
			if direction == session.DirectionOutbound {
				receiverName = peer.Name
				if peer.VirtualDriverName != "" {
					virtualName = peer.VirtualDriverName
				} else if peer.Platform == "macOS" {
					virtualName = "BlackHole 2ch"
				} else {
					virtualName = "VB-CABLE"
				}
			}
			ui.Text(func() string {
				if direction == session.DirectionInbound {
					return "这台电脑如何使用声音"
				}
				return receiverName + " 如何使用声音"
			}).Style(fieldLabel, s.Padding(24, 0, 10))
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				modeOption(a.ReceiveMode, "virtual", "作为虚拟麦克风", "通过 "+virtualName+" 供 Typeless、Zoom 等应用使用", mode == "virtual")
				modeOption(a.ReceiveMode, "speakers", "仅通过扬声器试听", "直接使用 "+receiverName+" 的扬声器，不需要虚拟声卡", mode == "speakers")
			})

			// Real readiness status + installation guidance if virtual driver is missing.
			if mode == "virtual" {
				if direction == session.DirectionInbound {
					if diag.VirtualReady() {
						ui.Row().Style(s.Width(s.Fill), s.Gap(7), s.Padding(15, 0, 0)).Children(func() {
							ui.Box().Style(s.TextColor(successText)).Children(func() { icon(checkIcon, 15) })
							ui.Text(diag.VirtualDriverDetail).Style(s.FontSize(11), s.TextColor(successText))
						})
					} else {
						ui.Column().Style(s.Width(s.Fill), s.Gap(10), s.Padding(14), s.Margin(14, 0, 0), s.Radius(8), s.Background(warningSoft), s.BorderWidth(1), s.BorderColor(s.Hex("#D6BB88"))).Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Gap(7)).Children(func() {
								ui.Box().Style(s.TextColor(warningText)).Children(func() { icon(alertIcon, 15) })
								ui.Text(diag.VirtualDriverDetail).Style(s.Grow(1), s.FontSize(11), s.TextColor(warningText), s.LineHeight(1.45))
							})
							ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Wrap(true)).Children(func() {
								ui.Button("").Style(buttonBase, s.MinHeight(34), s.Padding(0, 11), s.FontSize(11)).OnClick(a.OpenVirtualInstallPage).Children(func() {
									ui.Text("打开官方安装页面")
									icon(externalIcon, 12)
								})
								ui.Button(func() string {
									if a.DriverCheck.Get() == "checking" {
										return "正在检测…"
									}
									return "重新检测"
								}).Disabled(func() bool { return a.DriverCheck.Get() == "checking" }).Style(buttonBase, s.MinHeight(34), s.Padding(0, 11), s.FontSize(11)).OnClick(a.RefreshDiagnostics).Children(func() {
									icon(refreshIcon, 12)
								})
							})
						})
					}
				} else {
					if peer.VirtualReady {
						ui.Row().Style(s.Width(s.Fill), s.Gap(7), s.Padding(15, 0, 0)).Children(func() {
							ui.Box().Style(s.TextColor(successText)).Children(func() { icon(checkIcon, 15) })
							ui.Text(peer.Name+" 的 "+virtualName+" 已就绪 · 48 kHz").Style(s.FontSize(11), s.TextColor(successText))
						})
					} else {
						ui.Row().Style(s.Width(s.Fill), s.Gap(7), s.Padding(15, 0, 0)).Children(func() {
							ui.Box().Style(s.TextColor(warningText)).Children(func() { icon(alertIcon, 15) })
							ui.Text(peer.Name+" 未检测到 "+virtualName+"，对方可能无法以虚拟麦克风接收").Style(s.Grow(1), s.FontSize(11), s.TextColor(warningText), s.LineHeight(1.45))
						})
					}
				}
			} else {
				ui.Row().Style(s.Width(s.Fill), s.Gap(7), s.Padding(15, 0, 0)).Children(func() {
					ui.Box().Style(s.TextColor(successText)).Children(func() { icon(checkIcon, 15) })
					ui.Text(receiverName+" 默认扬声器已就绪").Style(s.FontSize(11), s.TextColor(successText))
				})
				if direction == session.DirectionInbound && a.OutboundSession.Get() != nil {
					ui.Row().Style(s.Width(s.Fill), s.Gap(7), s.Padding(8, 0, 0)).Children(func() {
						ui.Box().Style(s.TextColor(warningText)).Children(func() { icon(alertIcon, 14) })
						ui.Text("当前正在双向传输，使用扬声器试听可能产生回声，建议改用耳机或虚拟麦克风。").Style(s.Grow(1), s.FontSize(11), s.TextColor(warningText), s.LineHeight(1.45))
					})
				}
			}
		})
		ui.Column().Style(s.Width(s.Fill), s.Padding(25, 0, 0)).Children(func() {
			ui.Button(func() string {
				if a.Direction.Get() == session.DirectionInbound {
					return "请求使用麦克风"
				}
				return "请求分享麦克风"
			}).Disabled(func() bool {
				dir := a.Direction.Get()
				mode := a.ReceiveMode.Get()
				diag := a.Diagnostics.Get()
				if dir == session.DirectionInbound && mode == "virtual" && !diag.VirtualReady() {
					return true
				}
				if dir == session.DirectionOutbound && diag.PermissionState == audio.PermissionDenied {
					return true
				}
				return false
			}).Style(primaryButton, s.Width(s.Fill)).OnClick(a.SendRequest).Children(func() {
				icon(arrowRightIcon, 16)
			})
		})
		ui.Text(func() string {
			if a.Direction.Get() == session.DirectionInbound {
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
	ui.Dynamic(func() {
		sess := a.FocusedSession()
		if sess == nil {
			a.homePage()
			return
		}
		ui.Column().Style(viewStyle).Children(func() {
			pageHeading("等待 "+sess.Peer.Name+" 同意", "对方接受后，才会开始采集和发送音频。")
			statusLine("授权请求已送达", warningText, s.Hex("#AE781E"))
			routeSheet(sess)
			ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Padding(12, 0), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Hex("#A9BDC5"))).Children(func() {
				ui.Text("请求 "+sess.ID).Style(s.FontSize(11), muted)
				ui.Spacer()
				ui.Text(a.LivePendingCountdown).Style(s.FontSize(12), bold)
			})
			ui.Text("音频方向与接收用途已锁定。拒绝、取消或超时都不会启动麦克风。").Style(lead, s.FontSize(12), s.Padding(22, 0, 0))
			ui.Row().Style(s.Width(s.Fill), s.Gap(9), s.Padding(28, 0, 0)).Children(func() {
				ui.Button("返回设备列表").Style(quietButton).OnClick(a.Home)
				ui.Spacer()
				ui.Button("取消请求").Style(buttonBase).OnClick(a.CancelPending)
			})
		})
	})
}

func (a *App) connectingPage() {
	ui.Dynamic(func() {
		sess := a.FocusedSession()
		if sess == nil {
			a.homePage()
			return
		}
		ui.Column().Style(viewStyle).Children(func() {
			ui.Box().Style(s.Width(80), s.Height(80), s.AlignSelf(s.Center), s.Align(s.Center), s.Justify(s.Center), s.Radius(999), s.Background(s.Hex("#EDF3F5")), s.TextColor(action), s.BorderWidth(1), s.BorderColor(s.Hex("#AAC0CA")), s.Margin(20, 0, 25)).Children(func() {
				icon(wifiIcon, 33)
			})
			ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(9)).Children(func() {
				ui.Text("授权通过，正在连接").Style(pageTitle, s.TextAlign(s.Center))
				if sess.Direction == session.DirectionOutbound {
					ui.Text("正在打开本机麦克风并建立音频通道。").Style(lead, s.TextAlign(s.Center))
				} else {
					ui.Text("正在打开接收设备并等待实时音频。").Style(lead, s.TextAlign(s.Center))
				}
			})
			routeSheet(sess)
			requestMeta("请求 "+sess.ID, "48 kHz · mono")
		})
	})
}

func (a *App) connectedPage() {
	ui.Dynamic(func() {
		sess := a.FocusedSession()
		if sess == nil {
			a.homePage()
			return
		}
		inSess := a.InboundSession.Get()
		outSess := a.OutboundSession.Get()
		isSender := sess.Direction == session.DirectionOutbound

		ui.Column().Style(viewStyle).Children(func() {
			// Show direction switcher when both inbound & outbound sessions are active simultaneously.
			if inSess != nil && outSess != nil {
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Padding(0, 0, 14)).Children(func() {
					a.sessionSwitchTab("正在使用（"+inSess.Peer.Name+"）", session.DirectionInbound, !isSender)
					a.sessionSwitchTab("正在共享（"+outSess.Peer.Name+"）", session.DirectionOutbound, isSender)
				})
			}

			if isSender {
				pageHeading("正在与 "+sess.Peer.Name+" 共享", "本机声音正在通过局域网发送到对端。")
			} else if sess.ReceiveMode == "speakers" {
				pageHeading(sess.Peer.Name+" 的麦克风已接入", "远端声音正在通过本机扬声器播放。")
			} else {
				pageHeading(sess.Peer.Name+" 的麦克风已接入", "远端麦克风已经成为这台电脑的音频输入。")
			}

			ui.Row().Style(s.Width(s.Fill), s.Gap(7), s.Align(s.Center), s.Padding(16, 0, 0)).Children(func() {
				statusDot(successText)
				ui.Text(func() string { return "已连接 · " + a.LiveDuration.Get() }).Style(s.FontSize(12), s.TextColor(successText), bold)
				ui.Spacer()
				if sess.AutoAccepted {
					ui.Box().Style(
						s.Padding(2, 8), s.Radius(999),
						s.Background(infoSoft), s.BorderWidth(1), s.BorderColor(infoBorder),
					).Children(func() {
						ui.Text("已自动接受").Style(s.FontSize(10), bold, s.TextColor(infoText), oneLine)
					})
				}
				if !isSender {
					ui.Text(a.LiveBufferDepth).Style(s.FontSize(11), muted)
				}
			})

			if sess.EchoWarning {
				ui.Row().Style(s.Width(s.Fill), s.Gap(7), s.Padding(10, 12), s.Margin(12, 0, 0), s.Radius(8), s.Background(warningSoft), s.BorderWidth(1), s.BorderColor(s.Hex("#D6BB88"))).Children(func() {
					ui.Box().Style(s.TextColor(warningText)).Children(func() { icon(alertIcon, 15) })
					ui.Text("双向传输同时监听扬声器可能产生回声，建议使用耳机或虚拟麦克风。").Style(s.Grow(1), s.FontSize(11), s.TextColor(warningText), s.LineHeight(1.4))
				})
			}

			if isSender {
				ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Padding(14, 0, 0)).Children(func() {
					ui.Text("本机麦克风").Style(fieldLabel)
					ui.Select(a.InputDevice, a.InputOptions).Label("本机麦克风").Style(s.Width(s.Fill)).OnChange(a.UpdateInputDevice)
				})
			}

			routeSheet(sess)
			a.audioLevel(isSender)

			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Padding(18, 0, 0)).Children(func() {
				statSignal(a.LiveRTT, "网络 RTT")
				statSignal(a.LivePacketLoss, "丢包")
				stat(sess.Format, "16-bit · mono")
				statSignalLabel(a.LiveRate, a.LiveTotal)
			})

			if !isSender {
				ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Padding(18, 0, 0)).Children(func() {
					ui.Button("").Label("静音").Style(iconButton).OnClick(a.ToggleInboundMute).Children(func() {
						ui.Dynamic(func() {
							if a.Muted.Get() {
								icon(muteIcon, 18)
							} else {
								icon(speakerIcon, 18)
							}
						})
					})
					ui.Slider(a.Gain, -24, 24).Label("增益，0 dB 为原始音量").Style(s.Grow(1)).OnChange(func() {
						a.SetInboundGain(a.Gain.Peek())
					})
					ui.Text(func() string { return formatGain(a.Gain.Get()) }).Style(s.FontSize(11), muted, s.Width(48), s.TextAlign(s.End))
				})
			}

			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Padding(20, 0, 0)).Children(func() {
				ui.Button("设备列表").Style(quietButton).OnClick(a.Home)
				ui.Button("设备检查").Style(quietButton).OnClick(a.OpenSettings)
				ui.Spacer()
				label := "停止使用"
				if isSender {
					label = "停止共享"
				}
				ui.Button(label).Style(dangerButton).OnClick(a.StopActiveSession)
			})
		})
	})
}

func (a *App) sessionSwitchTab(label, dir string, active bool) {
	style := s.Of(s.Grow(1), s.Basis(0), s.MinHeight(34), s.Padding(0, 10), s.Radius(7), s.FontSize(11), s.Background(soft), s.TextColor(mutedText), s.BorderWidth(1), s.BorderColor(line))
	if active {
		style = s.Of(style, s.Background(s.Hex("#E4EEF2")), s.TextColor(navy), s.FontWeight(s.Semibold), s.BorderColor(navy))
	}
	ui.Button(label).Style(style).OnClick(func() { a.FocusSession(dir) })
}

func (a *App) interruptedPage() {
	ui.Dynamic(func() {
		sess := a.FocusedSession()
		if sess == nil {
			a.homePage()
			return
		}
		ui.Column().Style(viewStyle).Children(func() {
			resultSymbol(wifiIcon, warningText, warningSoft, s.Hex("#D6BB88"))
			ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(9)).Children(func() {
				ui.Text("音频传输已中断").Style(pageTitle, s.TextAlign(s.Center))
				if sess.AutoReconnectActive {
					ui.Text("当前输出静音。已保留本次授权并正在自动尝试恢复连接。").Style(lead, s.TextAlign(s.Center))
				} else {
					ui.Text("当前输出静音。自动重连未开启，你可以点击立即恢复或停止连接。").Style(lead, s.TextAlign(s.Center))
				}
			})
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Gap(7), s.Padding(16, 0, 0)).Children(func() {
				statusDot(s.Hex("#AE781E"))
				status := sess.StatusMessage
				if status == "" {
					status = "网络暂时不可用"
				}
				ui.Text(status).Style(s.FontSize(12), s.TextColor(warningText), bold)
			})
			routeSheet(sess)
			requestMeta("请求 "+sess.ID, "主动停止后不自动重启")
			ui.Row().Style(s.Width(s.Fill), s.Gap(9), s.Padding(24, 0, 0)).Children(func() {
				ui.Button("停止连接").Style(dangerButton).OnClick(a.StopActiveSession)
				ui.Spacer()
				ui.Button("").Style(primaryButton).OnClick(a.ResumeActiveSession).Children(func() {
					icon(refreshIcon, 15)
					ui.Text("立即恢复")
				})
			})
		})
	})
}

func (a *App) resultPage() {
	ui.Dynamic(func() {
		res := a.LastResult.Get()
		if res == nil {
			a.homePage()
			return
		}

		title := "对方拒绝了这次请求"
		copyText := "没有采集或发送任何音频。你可以返回设备列表，或修改设置后重新发起。"
		image := closeIcon
		metaRight := "未开始音频传输"

		switch res.Kind {
		case session.ResultTimeout:
			title = "授权请求已超时"
			copyText = "对方在 30 秒内没有回应。麦克风没有启动，你可以重新发送请求。"
			image = clockIcon
		case session.ResultBusy:
			title = "对方暂时无法处理请求"
			copyText = "对端正在处理另一条同方向会话。请稍等片刻，再重新发起连接。"
			image = alertIcon
		case session.ResultStopped:
			title = "连接已停止"
			copyText = "对方结束了本次音频会话，本机音频资源已全部释放。"
			metaRight = "已安全断开"
		case session.ResultError:
			title = "连接未能建立"
			if res.Message != "" {
				copyText = res.Message
			} else {
				copyText = "音频设备或网络连接发生错误，没有启动麦克风传输。"
			}
			image = alertIcon
		}

		displaySess := &Session{
			Peer:         deviceFromPeer(res.Peer),
			Direction:    res.Direction,
			ReceiveMode:  res.ReceiveMode,
			ID:           res.RequestID,
			Source:       res.Source,
			SourceDetail: res.SourceDetail,
			Output:       res.Output,
			OutputDetail: res.OutputDetail,
		}

		ui.Column().Style(viewStyle).Children(func() {
			resultSymbol(image, dangerText, s.Hex("#F9EAE7"), s.Hex("#C4A39E"))
			ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(9)).Children(func() {
				ui.Text(title).Style(pageTitle, s.TextAlign(s.Center))
				ui.Text(copyText).Style(lead, s.TextAlign(s.Center))
			})
			routeSheet(displaySess)
			requestMeta("请求 "+res.RequestID, metaRight)
			ui.Row().Style(s.Width(s.Fill), s.Gap(9), s.Padding(24, 0, 0)).Children(func() {
				ui.Button("返回设备列表").Style(buttonBase).OnClick(a.Home)
				ui.Spacer()
				ui.Button("重新发起").Style(primaryButton).OnClick(a.Retry)
			})
		})
	})
}

func routeSheet(sess *Session) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(0), s.Margin(20, 0, 0), s.BorderWidth(1, 0, 1, 0), s.BorderColor(line)).Children(func() {
		routeRow(sess.Source, sess.SourceDetail, "声音来源", micIcon)
		ui.Divider()
		destinationIcon := arrowRightIcon
		if sess.ReceiveMode == "speakers" {
			destinationIcon = speakerIcon
		}
		routeRow(sess.Output, sess.OutputDetail, "接收位置", destinationIcon)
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
				if !isSender && a.Muted.Get() {
					ui.Text("已静音").Style(s.FontSize(10), muted)
				} else {
					ui.Text("实时").Style(s.FontSize(10), muted)
				}
			})
		})
		ui.Dynamic(func() {
			mutedNow := !isSender && a.Muted.Get()
			levels := a.LiveLevels.Get()
			ui.Row().Style(s.Width(s.Fill), s.Height(44), s.Gap(3), s.Align(s.Center)).Children(func() {
				for _, lvl := range levels {
					barHeight := float32(4) + lvl*38
					color := s.Color(s.Hex("#397A61"))
					if mutedNow {
						barHeight = 4
						color = s.Hex("#9BAFB8")
					} else if lvl > 0.85 {
						color = action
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

func statSignal(value *ui.Signal[string], label string) {
	ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Start), s.Gap(4)).Children(func() {
		ui.Text(value).Style(s.FontSize(14), bold, oneLine)
		ui.Text(label).Style(s.FontSize(10), muted, s.MaxLines(2))
	})
}

func statSignalLabel(value, label *ui.Signal[string]) {
	ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Start), s.Gap(4)).Children(func() {
		ui.Text(value).Style(s.FontSize(14), bold, oneLine)
		ui.Text(label).Style(s.FontSize(10), muted, s.MaxLines(2))
	})
}

func formatGain(gain float64) string {
	rounded := math.Round(gain)
	if rounded == 0 {
		return "0 dB"
	}
	if rounded > 0 {
		return fmt.Sprintf("+%.0f dB", rounded)
	}
	return fmt.Sprintf("%.0f dB", rounded)
}
