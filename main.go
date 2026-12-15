package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/YahorSviarchkou/berth/internal/desktop"
	"github.com/YahorSviarchkou/berth/internal/docker"
	"github.com/YahorSviarchkou/berth/internal/events"
	"github.com/YahorSviarchkou/berth/internal/stats"
)

//go:embed all:frontend/dist
var assets embed.FS

// The binding generator reads these calls to type the events for the
// frontend, so they stay in init with constant names.
func init() {
	application.RegisterEvent[events.Change]("docker:changed")
	application.RegisterEvent[DockerState]("docker:state")
	application.RegisterEvent[[]stats.Sample]("stats:list")
	application.RegisterEvent[stats.Sample]("stats:container")
	application.RegisterEvent[LogBatch]("logs:lines")
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	// A failed connection still opens the window, so the frontend can say
	// what is wrong.
	cli, err := docker.Connect()
	if err != nil {
		log.Printf("docker: %v", err)
	} else {
		defer cli.Close()
	}

	app := application.New(application.Options{
		Name:        "Berth",
		Description: "Lightweight desktop GUI for the Docker Engine",
		Services: []application.Service{
			application.NewService(NewApp(cli, err, desktop.New())),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
	})

	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "Berth",
		Width:            1280,
		Height:           800,
		MinWidth:         960,
		MinHeight:        600,
		BackgroundColour: application.NewRGB(0x14, 0x16, 0x19),
		URL:              "/",
	})

	return app.Run()
}
