package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/h4rv9y/mic-link/internal/session"
)

func (a *App) manualIPDialog() {
	ui.DialogBase(a.ManualOpen, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Justify(s.End), s.Background(s.RGBA(23, 63, 95, 0.4)))
		panel.Label("手动添加设备").Style(s.Width(s.Fill), s.Padding(23, 25, 25), s.Gap(12), s.Radius(15, 15, 0, 0), s.Background(paper), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Hex("#9DB3BD")))
		address := ui.NewSignal("")
		errorText := ui.NewSignal("")
		probing := ui.NewSignal(false)

		connect := func() {
			if probing.Peek() {
				return
			}
			raw := strings.TrimSpace(address.Peek())
			if raw == "" {
				errorText.Set("请输入同一局域网内设备的 IPv4 地址，例如 192.168.1.20。")
				return
			}
			errorText.Set("")
			probing.Set(true)

			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
				defer cancel()
				peer, err := a.Manager.ProbeManualIP(ctx, raw)
				if a.Window == nil {
					return
				}
				a.Window.Update(func() {
					probing.Set(false)
					if err != nil {
						errorText.Set(err.Error())
						return
					}
					dev := deviceFromPeer(peer)
					a.OpenDevice(dev)
					a.toast("已通过 IP 连接到 " + dev.Name)
				})
			}()
		}

		ui.Text("手动添加设备").Style(s.FontSize(20), bold)
		ui.Text("输入同一局域网内运行 MicLink 的设备 IPv4 地址（如需自定义端口可填写 IP:端口）。").Style(lead, s.FontSize(12), s.Padding(0, 0, 6))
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
			ui.Button("取消").Disabled(probing).Style(buttonBase).OnClick(func() { a.ManualOpen.Set(false) })
			ui.Button(func() string {
				if probing.Get() {
					return "正在查找…"
				}
				return "查找并连接"
			}).Disabled(probing).Style(primaryButton).OnClick(connect)
		})
	})
}

func (a *App) authorizationDialog() {
	ui.Dialog(a.Authorization, func(panel ui.Element) {
		panel.Label("麦克风授权请求").Style(s.Width(450), s.Padding(26), s.Gap(16), s.Radius(12), s.Background(paper), s.BorderWidth(1), s.BorderColor(s.Hex("#9DB3BD")))
		ui.Dynamic(func() {
			auth := a.PendingAuth.Get()
			if auth == nil {
				return
			}
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
				ui.Box().Style(s.Width(42), s.Height(42), s.NoShrink(true), s.Radius(999), s.Align(s.Center), s.Justify(s.Center), s.TextColor(action), s.BorderWidth(1), s.BorderColor(s.Hex("#B6C8D0"))).Children(func() {
					icon(shieldIcon, 22)
				})
				if a.AutoAcceptLAN.Get() && !auth.IsSameLAN {
					ui.Spacer()
					ui.Row().Style(
						s.Padding(4, 10), s.Radius(999),
						s.Background(soft), s.BorderWidth(1), s.BorderColor(s.Hex("#B8CAD2")),
						s.Gap(5), s.Align(s.Center),
					).Children(func() {
						ui.Box().Style(s.TextColor(s.Hex("#385F74"))).Children(func() { icon(shieldIcon, 12) })
						ui.Text("非同局域网来源 · 仍需手动确认").Style(s.FontSize(11), bold, s.TextColor(s.Hex("#385F74")), oneLine)
					})
				}
			})

			// auth.Direction is THIS machine's role:
			// "out" = remote peer wants to use THIS machine's microphone
			// "in"  = remote peer wants to share its microphone to THIS machine
			remoteUsesOurMic := auth.Direction == session.DirectionOutbound
			if remoteUsesOurMic {
				ui.Text("允许 "+auth.Peer.Name+"\n使用本机麦克风？").Style(s.FontSize(23), bold, s.LineHeight(1.35))
				ui.Text(func() string {
					return fmt.Sprintf("对方（%s）将通过局域网接收这台电脑的声音。请求编号 %s · 剩余 %s。", auth.Peer.IP, auth.RequestID, a.LiveAuthCountdown.Get())
				}).Style(lead, s.FontSize(12))
			} else {
				ui.Text("接受 "+auth.Peer.Name+"\n共享的麦克风？").Style(s.FontSize(23), bold, s.LineHeight(1.35))
				ui.Text(func() string {
					return fmt.Sprintf("对方（%s）将把麦克风实时发送到这台电脑。请求编号 %s · 剩余 %s。", auth.Peer.IP, auth.RequestID, a.LiveAuthCountdown.Get())
				}).Style(lead, s.FontSize(12))
			}

			ui.Column().Style(s.Width(s.Fill), s.Gap(6), s.Padding(14, 0), s.BorderWidth(1, 0, 1, 0), s.BorderColor(line)).Children(func() {
				ui.Text(auth.Source).Style(s.FontSize(12), bold)
				ui.Row().Style(s.Gap(7)).Children(func() {
					icon(arrowRightIcon, 15)
					ui.Text(auth.Output).Style(s.FontSize(12), bold)
				})
				ui.Text("接收用途：" + auth.Output + " · " + auth.OutputDetail).Style(small)
			})

			ui.Text("仅在本次连接期间共享，任一端都可以随时停止。").Style(lead, s.FontSize(12))

			ui.Row().Style(s.Width(s.Fill), s.Gap(9), s.Padding(6, 0, 0)).Children(func() {
				ui.Button("拒绝").Style(buttonBase, s.Grow(1)).OnClick(func() { a.RespondAuth(false) })
				label := "接受并开始接收"
				if remoteUsesOurMic {
					label = "允许本次使用"
				}
				ui.Button(label).Style(primaryButton, s.Grow(1)).OnClick(func() { a.RespondAuth(true) })
			})
		})
	})
}
