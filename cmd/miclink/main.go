package main

import (
	"log"
	"os"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/h4rv9y/mic-link/internal/app"
	"github.com/h4rv9y/mic-link/internal/protocol"
)

func main() {
	mygo.App.SetName("MicLink")
	if v := mygo.App.Version(); v != "" {
		protocol.AppVersion = v
	} else {
		mygo.App.SetVersion(protocol.AppVersion)
	}

	if os.Getenv("MICLINK_ALLOW_MULTI") != "1" {
		if !mygo.App.RequestSingleInstanceLock() {
			return
		}
	}

	application, err := app.New()
	if err != nil {
		log.Fatalf("failed to initialize MicLink: %v", err)
	}
	defer func() {
		_ = application.Close()
	}()

	mygo.App.OnSecondInstance(func(_ []string, _ string) {
		if application.Window != nil {
			application.Window.Show()
			mygo.App.Focus()
		}
	})

	mygo.App.OnBeforeQuit(func(_ *mygo.QuitEvent) {
		_ = application.Close()
	})

	mygo.Power.OnSuspend(func() {
		go application.Manager.HandleSystemSuspend()
	})
	mygo.Power.OnResume(func() {
		go application.Manager.HandleSystemResume()
	})

	mygo.App.WhenReady(func() {
		_ = mygo.App.Dock.SetIcon(app.AppIconPNG)
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:     "MicLink",
			Width:     480,
			Height:    740,
			MinWidth:  480,
			MinHeight: 620,
			StateKey:  "miclink-ui-compact",
			Content:   ui.View(application.View),
		})
		_ = win.SetIcon(app.AppIconPNG)
		application.Window = win
		win.OnClosed(func() {
			_ = application.Close()
		})
		win.Update(application.FlushInitialSnapshot)
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
