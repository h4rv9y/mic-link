package main

import (
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/h4rv9y/mic-link/internal/app"
)

func main() {
	prototype := app.New()
	mygo.App.WhenReady(func() {
		prototype.Window = mygo.NewWindow(mygo.WindowOptions{
			Title:     "MicLink",
			Width:     480,
			Height:    740,
			MinWidth:  480,
			MinHeight: 620,
			StateKey:  "miclink-ui-compact",
			Content:   ui.View(prototype.View),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
