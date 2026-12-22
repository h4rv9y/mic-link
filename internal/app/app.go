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
