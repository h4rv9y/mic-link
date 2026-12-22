package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) View() {
	applyTheme()
	ui.Column().Style(windowStyle).Children(func() {
		a.appHeader()
		ui.Dynamic(func() {
			if errMsg := a.ControlListenError.Get(); errMsg != "" {
				ui.Row().Style(s.Width(s.Fill), s.Padding(9, 22), s.Gap(8), s.Background(warningSoft), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Hex("#D6BB88"))).Children(func() {
					ui.Box().Style(s.TextColor(warningText)).Children(func() { icon(alertIcon, 15) })
					ui.Text(errMsg).Style(s.Grow(1), s.FontSize(11), s.TextColor(warningText), s.LineHeight(1.4))
				})
			}
		})
		ui.Dynamic(func() {
			if a.AutoAcceptLAN.Get() && a.Page.Get() != "home" {
				ui.Row().Style(s.Width(s.Fill), s.Padding(8, 22), s.Gap(8), s.Align(s.Center), s.Background(infoSoft), s.BorderWidth(0, 0, 1, 0), s.BorderColor(infoBorder)).Children(func() {
					ui.Box().Style(s.TextColor(infoText)).Children(func() { icon(wifiIcon, 14) })
					ui.Text("自动接受同局域网请求已开启").Style(s.Grow(1), s.FontSize(11), bold, s.TextColor(infoText), oneLine)
					ui.Button("关闭").Style(
						s.MinHeight(26), s.Padding(0, 10), s.Radius(6),
						s.Background(s.RGBA(255, 255, 255, 0.78)), s.TextColor(infoText),
						s.BorderWidth(1), s.BorderColor(infoBorder),
						s.FontSize(11), s.FontWeight(s.Semibold),
						s.Hover(s.Background(white)),
					).OnClick(func() { a.SetAutoAcceptLAN(false) })
				})
			}
		})
		ui.ScrollView().Style(contentStyle).Children(func() {
			ui.Dynamic(func() {
				switch a.Page.Get() {
				case "configure":
					a.configurePage()
				case "pending":
					a.pendingPage()
				case "connecting":
					a.connectingPage()
				case "connected":
					a.connectedPage()
				case "interrupted":
					a.interruptedPage()
				case "result":
					a.resultPage()
				case "settings":
					a.settingsPage()
				default:
					a.homePage()
				}
			})
		})
	})
	a.manualIPDialog()
	a.authorizationDialog()
}

func (a *App) appHeader() {
	ui.Row().Style(appHeaderStyle).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			brandMark(22)
			ui.Text("MicLink").Style(s.FontSize(14), s.FontWeight(s.Bold), s.LetterSpacing(-0.2))
		})
		ui.Spacer()
		ui.Text(a.DisplayName).Style(s.FontSize(11), muted, oneLine)
		ui.Text(" · "+a.Platform).Style(s.FontSize(11), muted, oneLine)
		ui.Button("").Label("设置与设备检查").Tooltip("设置与设备检查").Style(iconButton).OnClick(a.OpenSettings).Children(func() {
			icon(settingsIcon, 18)
		})
	})
}

func pageHeading(title, description string) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(9)).Children(func() {
		ui.Text(title).Style(pageTitle)
		ui.Text(description).Style(lead)
	})
}

func sectionLabel(text string) {
	ui.Text(text).Style(fieldLabel, s.Padding(24, 0, 10))
}

func statusDot(color s.Color) ui.Element {
	return ui.Box().Style(s.Width(7), s.Height(7), s.NoShrink(true), s.Radius(999), s.Background(color))
}

func privacyNote(text string) {
	ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Gap(6), s.Padding(26, 0, 2)).Children(func() {
		ui.Box().Style(s.TextColor(mutedText)).Children(func() { icon(shieldIcon, 13) })
		ui.Text(text).Style(s.FontSize(11), s.TextColor(mutedText), s.TextAlign(s.Center), s.LineHeight(1.5))
	})
}

func backRow(label string, onClick func()) {
	ui.Row().Style(s.Width(s.Fill), s.Padding(0, 0, 14)).Children(func() {
		ui.Button("").Style(backButton, s.AlignSelf(s.Start)).OnClick(onClick).Children(func() {
			icon(arrowBackIcon, 15)
			ui.Text(label)
		})
	})
}

func infoSwitch(on *ui.Signal[bool], label string, onChange func()) ui.Element {
	el := ui.SwitchBase(on).Style(s.Width(38), s.Height(22), s.NoShrink(true), s.Radius(11)).Label(label).OnChange(onChange)
	el.Draw(func(p *ui.Painter, r ui.Rect) {
		track := s.Hex("#A5B7BF")
		var pos float32
		if on.Peek() {
			track = infoAccent
			pos = 1
		}
		p.Fill(r, track, r.H/2)
		const inset = float32(2)
		d := r.H - 2*inset
		knob := ui.Rect{X: r.X + inset + pos*(r.W-r.H), Y: r.Y + inset, W: d, H: d}
		p.Shadow(knob, d/2, 0, 1, 3, 0, s.RGBA(0, 0, 0, 0.25))
		p.Fill(knob, white, d/2)
	})
	ui.Effect(func() {
		on.Get()
		el.Repaint()
	})
	return el
}
