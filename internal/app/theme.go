package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	navy        = s.Hex("#173F5F")
	paper       = s.Hex("#F8FBFC")
	mutedText   = s.Hex("#526F7E")
	line        = s.Hex("#BFD0D7")
	soft        = s.Hex("#EAF1F4")
	action      = s.Hex("#B94734")
	actionHover = s.Hex("#9F3929")
	successText = s.Hex("#2E6E56")
	successSoft = s.Hex("#E4EFE9")
	warningText = s.Hex("#80540F")
	warningSoft = s.Hex("#FBF0D9")
	infoText    = s.Hex("#1E5F8A")
	infoAccent  = s.Hex("#2B7CB3")
	infoSoft    = s.Hex("#E5F1FA")
	infoIconBg  = s.Hex("#CFE4F5")
	infoBorder  = s.Hex("#9CC2DF")
	infoPillBg  = s.Hex("#D4E8F8")
	dangerText  = s.Hex("#A33D32")
	white       = s.Hex("#FFFFFF")

	windowStyle    = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Background(paper), s.TextColor(navy))
	appHeaderStyle = s.Of(s.Width(s.Fill), s.Height(62), s.NoShrink(true), s.Padding(0, 22), s.Gap(10), s.Background(s.Hex("#EDF3F5")), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Hex("#CAD8DD")))
	contentStyle   = s.Of(s.Grow(1), s.Width(s.Fill), s.Padding(25), s.Background(paper))
	viewStyle      = s.Of(s.Width(s.Fill), s.Align(s.Start))
	pageTitle      = s.Of(s.FontSize(28), s.FontWeight(s.Bold), s.TextColor(navy), s.LineHeight(1.25))
	sectionTitle   = s.Of(s.FontSize(17), s.FontWeight(s.Semibold), s.TextColor(navy))
	lead           = s.Of(s.FontSize(13), s.TextColor(mutedText), s.LineHeight(1.65))
	muted          = s.TextColor(mutedText)
	small          = s.Of(s.FontSize(11), s.TextColor(mutedText), s.LineHeight(1.45))
	bold           = s.FontWeight(s.Semibold)
	oneLine        = s.SingleLine(true)
	rowStyle       = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10))

	iconButton      = s.Of(s.Width(36), s.Height(36), s.NoShrink(true), s.Padding(0), s.Justify(s.Center), s.Background(s.Transparent), s.TextColor(s.Hex("#496A7B")), s.BorderWidth(0), s.Radius(7), s.Hover(s.Background(s.Hex("#DCE8ED"))))
	buttonBase      = s.Of(s.MinHeight(44), s.Padding(0, 17), s.Gap(7), s.Radius(7), s.Background(s.Transparent), s.TextColor(navy), s.BorderWidth(1), s.BorderColor(s.Hex("#9FB5BF")), s.FontSize(12), s.FontWeight(s.Semibold), s.Hover(s.Background(s.Hex("#E8F0F3"))))
	primaryButton   = s.Of(buttonBase, s.Background(action), s.TextColor(white), s.BorderColor(action), s.Hover(s.Background(actionHover)))
	quietButton     = s.Of(buttonBase, s.BorderWidth(0), s.TextColor(mutedText), s.Hover(s.Background(soft)))
	dangerButton    = s.Of(buttonBase, s.TextColor(dangerText), s.BorderColor(s.Hex("#C99F99")), s.Hover(s.Background(s.Hex("#F9EAE7"))))
	backButton      = s.Of(s.MinHeight(36), s.Padding(0, 9), s.Gap(5), s.Background(s.Transparent), s.TextColor(mutedText), s.BorderWidth(0), s.Radius(7), s.FontSize(12), s.Hover(s.Background(soft)))
	manualButton    = s.Of(s.Width(s.Fill), s.MinHeight(44), s.Gap(7), s.Justify(s.Center), s.Background(s.Transparent), s.TextColor(s.Hex("#385F74")), s.BorderWidth(1), s.BorderColor(s.Hex("#9DB3BD")), s.Radius(8), s.FontSize(12), s.Hover(s.Background(s.Hex("#EDF4F6"))))
	fieldLabel      = s.Of(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#486A7B")))
	settingRowStyle = s.Of(s.Width(s.Fill), s.MinHeight(56), s.Gap(14), s.Align(s.Center))
)

func applyTheme() {
	t := *ui.LightTheme()
	t.Accent = action
	t.AccentHover = actionHover
	t.AccentPressed = actionHover
	t.Background = paper
	t.Surface = paper
	t.SurfaceHover = soft
	t.Border = line
	t.Text = navy
	t.TextMuted = mutedText
	t.Radius = 7
	ui.Current().SetTheme(&t)
}
